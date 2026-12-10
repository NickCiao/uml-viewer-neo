package typescript

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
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

// The flags that have Node's own runner write an lcov report. The second
// reporter shows the tests passing or failing; the others print the whole
// report as well.
var nodeArgs = []string{"node", "--test", "--experimental-test-coverage", "--test-reporter=lcov", "--test-reporter-destination={report}",
	"--test-reporter=dot", "--test-reporter-destination=stdout"}

// coverageCommand runs the tests with vitest or jest when package.json
// depends on one. When it names neither, Node's own runner runs the tests
// written for it, if there are any.
func coverageCommand(root string) metrics.Command {
	c := metrics.Command{Report: reportDir + "/coverage-final.json"}
	switch namedRunner(root) {
	case "vitest":
		c.Args = []string{"npx", "vitest", "run", "--coverage.enabled", "--coverage.reporter=json", "--coverage.reportsDirectory={reportdir}"}
	case "jest":
		c.Args = []string{"npx", "jest", "--coverage", "--coverageReporters=json", "--coverageDirectory={reportdir}"}
	default:
		if tests := nodeTests(root); len(tests) > 0 {
			c.Report = reportDir + "/lcov.info"
			c.Args = append(slices.Clone(nodeArgs), named(tests)...)
		}
	}
	return c
}

// namedRunner is "vitest" or "jest" when package.json depends on it; vitest
// when on both.
func namedRunner(root string) string {
	var pkg struct{ Dependencies, DevDependencies map[string]string }
	data, _ := os.ReadFile(filepath.Join(root, "package.json"))
	json.Unmarshal(data, &pkg)
	for _, name := range []string{"vitest", "jest"} {
		if pkg.Dependencies[name] != "" || pkg.DevDependencies[name] != "" {
			return name
		}
	}
	return ""
}

// The files `node --test` runs when it is given none: a.test.js, a-test.js,
// a_test.js, test-a.js and test.js, as .mjs and .cjs too, and every script
// under a folder named test.
var nodeTestName = regexp.MustCompile(`^(test|test-.+|.+[._-]test)\.[cm]?js$`)

var script = regexp.MustCompile(`\.[cm]?js$`)

// How a script takes in node:test, the runner's own module: by import, by
// require, or by import().
var takesNodeTest = regexp.MustCompile(`\b(from|import|require)\s*\(?\s*['"` + "`" + `]node:test['"` + "`" + `]`)

// Folders that hold no test of the project's own: the ones the scanner
// leaves out, but for those that tests are kept in.
var notTheProjects = map[string]bool{
	"node_modules": true, "dist": true, "build": true, "out": true, "coverage": true, "vendor": true, "tmp": true, "temp": true,
	"__mocks__": true, "__fixtures__": true, "e2e": true, "fixtures": true, "mutants": true, "reports": true,
	"testdata": true, "third_party": true, "site-packages": true, "venv": true, "htmlcov": true, "_build": true, "__pycache__": true,
}

// nodeTests is the tests under root written for Node's own runner: the
// files `node --test` would run by their names that take in node:test.
// The runner is handed these and no others, so a test written for another
// runner, or a script that only sits in a test folder, is not run as one.
func nodeTests(root string) []string {
	var tests []string
	filepath.WalkDir(root, func(file string, entry fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(root, file)
		switch {
		case err != nil:
		case entry.IsDir():
			if rel != "." && (notTheProjects[entry.Name()] || strings.HasPrefix(entry.Name(), ".")) {
				return filepath.SkipDir
			}
		case nodeRuns(filepath.ToSlash(rel)) && takesIn(file, takesNodeTest):
			tests = append(tests, filepath.ToSlash(rel))
		}
		return nil
	})
	return tests
}

// nodeRuns is whether `node --test` takes the file at rel for a test.
func nodeRuns(rel string) bool {
	inTestFolder := strings.HasPrefix(rel, "test/") || strings.Contains(rel, "/test/")
	return nodeTestName.MatchString(path.Base(rel)) || inTestFolder && script.MatchString(rel)
}

// takesIn is whether the file's text has a match of the pattern.
func takesIn(file string, pattern *regexp.Regexp) bool {
	data, _ := os.ReadFile(file)
	return pattern.Match(data)
}

// The longest list of files to name on one command line; Windows takes
// 32,767 characters in all.
const longestList = 24000

// named is the files as the runner can be told of them, or none when it
// has to find them itself: Node 21 and later read each as a pattern, so a
// name with *, ?, [ or { in it would not be found; and a command line can
// only be so long.
func named(files []string) []string {
	list := strings.Join(files, " ")
	if strings.ContainsAny(list, "*?[{") || len(list) > longestList {
		return nil
	}
	return files
}

// readCoverage reads either report: istanbul's JSON, or the lcov Node's own
// runner writes. Node counts a line as run unless code that never ran
// covers the whole of it, so its report is read by function.
func readCoverage(report []byte, root string, _ facts.Scan) (metrics.Coverage, error) {
	if bytes.HasPrefix(bytes.TrimSpace(report), []byte("{")) {
		return ReadIstanbul(report, root)
	}
	return metrics.ReadLCOV(report, root, true)
}
