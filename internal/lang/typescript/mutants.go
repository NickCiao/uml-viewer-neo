package typescript

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// JavaScript's and TypeScript's mutation tool is Stryker. It takes its
// settings from the repo's own stryker.config file, and runs the tests by
// `npm test` when that names no runner. umlv asks it for two things over
// those: its JSON report, with its progress on the terminal in place of
// the reporters the repo lists for its own runs; and to clear away its
// copies of the code however the run ends, which Stryker can be told from
// 7.0 on. The copy it otherwise leaves in .stryker-tmp when the tests fail
// has the tests in it too, and vitest would take them for more tests the
// next time it runs.
func mutateCommand(root string) metrics.Command {
	c := metrics.Command{
		Args:   []string{"npx", "stryker", "run", "--reporters", "json,progress", "--cleanTempDir", "always"},
		Report: ".umlv/raw/typescript.mutants.json",
		Gather: afterStryker,
	}
	if !installed(root) {
		c.Missing = "stryker"
		return c
	}
	if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(theirReport))); err != nil {
		c.Note = "Stryker writes its own copy of the report in " + filepath.Dir(theirReport) + "/, which is best left out of version control"
	}
	return c
}

// theirReport is where Stryker writes its JSON report, in the folder it
// runs in, unless the repo's jsonReporter.fileName setting says otherwise.
// It can be told another place only by a settings file.
const theirReport = "reports/mutation/mutation.json"

// sandboxes is the folder Stryker keeps its copies of the repo in while it
// runs, and leaves one in when a run of the repo's own fails.
const sandboxes = ".stryker-tmp"

// installed is whether Stryker is among the packages of the project at
// root, or of a folder above it, as it is where a workspace keeps them
// together. npx would otherwise offer to fetch a package of that name.
func installed(root string) bool {
	dir, err := filepath.Abs(root)
	for err == nil {
		if _, err := os.Stat(filepath.Join(dir, "node_modules", "@stryker-mutator", "core", "package.json")); err == nil {
			return true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return false
}

// afterStryker takes the report Stryker wrote for the run's own, when it
// wrote one since the run began: it writes one of a run whose score is
// under the repo's own threshold, and then ends badly. The one that was
// there before is of an earlier run. A Stryker that ended well and wrote
// none there was told another place.
func afterStryker(dir string) func(report string, failed bool) error {
	theirs := filepath.Join(dir, filepath.FromSlash(theirReport))
	before := metrics.WritingOf(theirs)
	return func(report string, failed bool) error {
		switch {
		case metrics.WritingOf(theirs).Since(before):
			return copyFile(theirs, report)
		case failed:
			return nil
		}
		return fmt.Errorf("Stryker wrote no %s, and umlv reads its report only there: its jsonReporter.fileName setting puts it elsewhere", theirReport)
	}
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// strykerReport is what umlv reads of Stryker's JSON report, which is of
// the mutation testing report schema. A file is told by its path from the
// project's root, which is the folder Stryker ran in. The report has the
// settings of the run in it.
type strykerReport struct {
	Schema string `json:"schemaVersion"`
	Root   string `json:"projectRoot"`
	Config struct {
		Mutate     []any `json:"mutate"`
		DryRunOnly bool  `json:"dryRunOnly"`
	} `json:"config"`
	Files map[string]struct {
		Mutants []struct {
			Status   string `json:"status"`
			Location struct {
				Start struct {
					Line int `json:"line"`
				} `json:"start"`
			} `json:"location"`
		} `json:"mutants"`
	} `json:"files"`
}

// How Stryker says a mutant ended, for the ones umlv counts. One whose
// tests ran out of time is not among them, as it is not for any tool:
// Stryker's own score takes it for noticed.
var fates = map[string]metrics.Fate{
	"Killed":     metrics.Killed,
	"Survived":   metrics.Survived,
	"NoCoverage": metrics.Uncovered,
}

// What Stryker left untried: a mutant its settings or a comment in the
// code told it to ignore, and one it had not come to.
var untried = map[string]bool{"Ignored": true, "Pending": true}

// lineRange ends a pattern of Stryker's mutate setting that keeps the run
// to some lines of a file: src/app.ts:10-20, or 10:4-20:8 with columns.
var lineRange = regexp.MustCompile(`:\d+(:\d+)?-\d+(:\d+)?$`)

// part is the pattern that kept the run to a part of a file's mutants, if
// one did.
func (r strykerReport) part() (pattern string, kept bool) {
	for _, p := range r.Config.Mutate {
		if s, _ := p.(string); lineRange.MatchString(s) {
			return s, true
		}
	}
	return "", false
}

// ReadMutants reads Stryker's JSON report. A mutant whose tests ran out of
// time or could not be run is counted as unjudged; one Stryker was told to
// ignore, or had not come to, as skipped; and one that does not compile is
// no mutant at all. A report of a run kept to some lines of a file is refused, as one
// of gremlins' is: the mutants in a few lines say too little of a whole
// function. So is one of a dry run, which tries no mutant.
func ReadMutants(data []byte) (metrics.Mutations, error) {
	var r strykerReport
	if err := json.Unmarshal(data, &r); err != nil {
		return metrics.Mutations{}, err
	}
	if major, _, _ := strings.Cut(r.Schema, "."); major != "1" && major != "2" {
		return metrics.Mutations{}, fmt.Errorf("it says schemaVersion %q, and umlv reads versions 1 and 2", r.Schema)
	}
	if r.Config.DryRunOnly {
		return metrics.Mutations{}, errors.New("it is of a dry run, which judges no mutant")
	}
	if pattern, kept := r.part(); kept {
		return metrics.Mutations{}, fmt.Errorf("it is of a run that Stryker's mutate setting kept to a part of a file (%s), and a lamp is read from all of its mutants", pattern)
	}
	var out metrics.Mutations
	for _, name := range slices.Sorted(maps.Keys(r.Files)) {
		file := r.fromRoot(name)
		for _, m := range r.Files[name].Mutants {
			fate, judged := fates[m.Status]
			switch {
			case m.Status == "CompileError":
			case untried[m.Status]:
				out.Skipped++
			case !judged:
				out.Unjudged++
			default:
				out.Mutants = append(out.Mutants, metrics.Mutant{File: file, Line: m.Location.Start.Line, Fate: fate})
			}
		}
	}
	return out, nil
}

// fromRoot is a file of the report by its path from the project's root,
// with forward slashes: as the report has it, but for one told in full.
func (r strykerReport) fromRoot(name string) string {
	if root := strings.TrimSuffix(filepath.ToSlash(r.Root), "/") + "/"; root != "/" {
		name = strings.TrimPrefix(filepath.ToSlash(name), root)
	}
	return strings.ReplaceAll(name, `\`, "/")
}

func readMutants(data []byte, _ string, _ facts.Scan) (metrics.Mutations, error) {
	return ReadMutants(data)
}
