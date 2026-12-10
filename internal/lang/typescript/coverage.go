package typescript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

const reportDir = ".umlv/raw/ts-coverage"

// ReadIstanbul reads istanbul's coverage-final.json, which vitest and jest
// both write: one unit per statement, with its column, so a one-line arrow
// function's body can be told from its declaration. Paths are absolute;
// files outside root are ignored.
func ReadIstanbul(data []byte, root string) (metrics.Coverage, error) {
	var report map[string]struct {
		StatementMap map[string]struct {
			Start struct{ Line, Column int } `json:"start"`
		} `json:"statementMap"`
		S map[string]int `json:"s"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return metrics.Coverage{}, fmt.Errorf("istanbul report: %w", err)
	}
	cov := metrics.Coverage{Files: map[string]bool{}}
	for abs, file := range report {
		rel, ok := relative(root, abs)
		if !ok {
			continue
		}
		cov.Files[rel] = true
		for id, st := range file.StatementMap {
			cov.Units = append(cov.Units, metrics.Unit{File: rel, Line: st.Start.Line, Col: st.Start.Column, Weight: 1, Hit: file.S[id] > 0})
		}
	}
	sort.Slice(cov.Units, func(i, j int) bool {
		a, b := cov.Units[i], cov.Units[j]
		if a.File != b.File {
			return a.File < b.File
		}
		if a.Line != b.Line {
			return a.Line < b.Line
		}
		return a.Col < b.Col
	})
	return cov, nil
}

// relative is file relative to root with forward slashes, or false when it
// lies outside. Symlinks are resolved first: on macOS /tmp is /private/tmp.
func relative(root, file string) (string, bool) {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if f, err := filepath.EvalSymlinks(file); err == nil {
		file = f
	}
	rel, err := filepath.Rel(root, file)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

func coverageCommand(root string) metrics.Command {
	c := metrics.Command{Report: reportDir + "/coverage-final.json"}
	switch testRunner(root) {
	case "vitest":
		c.Args = []string{"npx", "vitest", "run", "--coverage.enabled", "--coverage.reporter=json", "--coverage.reportsDirectory={reportdir}"}
	case "jest":
		c.Args = []string{"npx", "jest", "--coverage", "--coverageReporters=json", "--coverageDirectory={reportdir}"}
	case "node":
		// the second reporter shows the tests passing or failing; the others print the whole report as well
		c.Report = reportDir + "/lcov.info"
		c.Args = []string{"node", "--test", "--experimental-test-coverage", "--test-reporter=lcov", "--test-reporter-destination={report}",
			"--test-reporter=dot", "--test-reporter-destination=stdout"}
	}
	return c
}

// testRunner is "vitest" or "jest" when package.json depends on it, and
// "node" when it names neither and a test of the project is written for
// Node's own test runner.
func testRunner(root string) string {
	var pkg struct{ Dependencies, DevDependencies map[string]string }
	data, _ := os.ReadFile(filepath.Join(root, "package.json"))
	json.Unmarshal(data, &pkg)
	for _, name := range []string{"vitest", "jest"} {
		if pkg.Dependencies[name] != "" || pkg.DevDependencies[name] != "" {
			return name
		}
	}
	if usesNodeTest(root) {
		return "node"
	}
	return ""
}

// The files `node --test` runs when it is given none: a.test.js, a-test.js,
// a_test.js, test-a.js and test.js, as .mjs and .cjs too, and every script
// under a folder named test.
var nodeTestName = regexp.MustCompile(`^(test|test-.+|.+[._-]test)\.[cm]?js$`)

var script = regexp.MustCompile(`\.[cm]?js$`)

// Folders that hold no test of the project's own.
var notTheProjects = map[string]bool{"node_modules": true, "vendor": true, "dist": true, "build": true, "out": true, "coverage": true}

// usesNodeTest is whether a file under root that `node --test` would run
// names node:test, the runner's own module. A project whose tests are
// named that way for another runner is left alone.
func usesNodeTest(root string) bool {
	found := false
	filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, file)
		switch {
		case err != nil:
		case entry.IsDir():
			if rel != "." && (notTheProjects[entry.Name()] || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
		case nodeRuns(filepath.ToSlash(rel)) && mentions(file, "node:test"):
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

// nodeRuns is whether `node --test` takes the file at rel for a test.
func nodeRuns(rel string) bool {
	inTestFolder := strings.HasPrefix(rel, "test/") || strings.Contains(rel, "/test/")
	return nodeTestName.MatchString(filepath.Base(rel)) || inTestFolder && script.MatchString(rel)
}

// mentions is whether the file has the text in it.
func mentions(file, text string) bool {
	data, _ := os.ReadFile(file)
	return bytes.Contains(data, []byte(text))
}

// readCoverage reads either report: istanbul's JSON, or the lcov Node's own
// runner writes, which counts a function's first line as run once the file
// is loaded.
func readCoverage(report []byte, root string, _ facts.Scan) (metrics.Coverage, error) {
	if bytes.HasPrefix(bytes.TrimSpace(report), []byte("{")) {
		return ReadIstanbul(report, root)
	}
	return metrics.ReadLCOV(report, root, true)
}
