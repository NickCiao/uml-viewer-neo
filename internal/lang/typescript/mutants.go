package typescript

import (
	"encoding/json"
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
//
// What runs is Stryker's own program, of the repo's packages, as `npx
// stryker run` has it run, but by node and not through npx. npx does not
// pass a stop on to what it runs: Stryker would run on after umlv had gone,
// and write a report that a later run could take for its own. And where
// the repo has no Stryker, npx offers to fetch a package of that name.
func mutateCommand(root string) metrics.Command {
	program, found := stryker(root)
	c := metrics.Command{
		Args:   []string{"node", program, "run", "--reporters", "json,progress", "--cleanTempDir", "always"},
		Env:    []string{"PATH=" + withPrograms(root)},
		Report: ".umlv/raw/typescript.mutants.json",
		Gather: afterStryker,
	}
	if !found {
		c.Missing = "stryker"
	}
	return c
}

// theirReport is where Stryker writes its JSON report, in the folder it
// runs in, unless the repo's jsonReporter.fileName setting says otherwise.
// It can be told another place only by a settings file.
const theirReport = "reports/mutation/mutation.json"

// sandboxes is the folder Stryker keeps its copies of the repo in while it
// runs. It leaves one there when a run of the repo's own fails, and when a
// run is stopped.
const sandboxes = ".stryker-tmp"

// strykerPackage is Stryker among a project's packages, and strykerProgram
// the program in it, for a package that does not say.
const (
	strykerPackage = "node_modules/@stryker-mutator/core"
	strykerProgram = "bin/stryker.js"
)

// above is the folder at root as it really is, with every folder above it,
// the nearest first. Node looks for a project's packages from where a
// folder really is, so one that is reached by a link is followed first.
func above(root string) []string {
	dir, err := filepath.Abs(root)
	if err != nil {
		return nil
	}
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}
	dirs := []string{dir}
	for parent := filepath.Dir(dir); parent != dir; dir, parent = parent, filepath.Dir(parent) {
		dirs = append(dirs, parent)
	}
	return dirs
}

// stryker is Stryker's program among the packages of the project at root,
// or of a folder above it, as it is where a workspace keeps them together:
// by its path from root, for node to run there. Where no project has it,
// found is false, and the path is where it would be at root.
func stryker(root string) (program string, found bool) {
	dirs := above(root)
	for _, dir := range dirs {
		pkg := filepath.Join(dir, filepath.FromSlash(strykerPackage))
		data, err := os.ReadFile(filepath.Join(pkg, "package.json"))
		if err != nil {
			continue
		}
		program = filepath.Join(pkg, programOf(data))
		if rel, err := filepath.Rel(dirs[0], program); err == nil {
			program = rel
		}
		return program, true
	}
	return filepath.FromSlash(strykerPackage + "/" + strykerProgram), false
}

// programOf is the program a package.json of Stryker's names as the one
// `stryker` runs, by its path in the package.
func programOf(pkg []byte) string {
	var named struct {
		Bin json.RawMessage `json:"bin"`
	}
	json.Unmarshal(pkg, &named)
	var one string
	if json.Unmarshal(named.Bin, &one) != nil {
		var byName map[string]string
		json.Unmarshal(named.Bin, &byName)
		one = byName["stryker"]
	}
	if one == "" {
		one = strykerProgram
	}
	return filepath.FromSlash(one)
}

// withPrograms is PATH with the programs of the project's packages first
// on it, those of the nearest folder first, as npx and npm's scripts have
// it: Stryker runs the repo's own build and test commands, and they name
// such programs.
func withPrograms(root string) string {
	var dirs []string
	for _, dir := range above(root) {
		dirs = append(dirs, filepath.Join(dir, "node_modules", ".bin"))
	}
	return strings.Join(append(dirs, os.Getenv("PATH")), string(os.PathListSeparator))
}

// afterStryker takes the report Stryker wrote for the run's own, when it
// wrote one since the run began: it writes one of a run whose score is
// under the repo's own threshold, and then ends badly. The one that was
// there before is of an earlier run. A Stryker that ended well and wrote
// none there was told another place, or to try no mutant.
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
		return fmt.Errorf("Stryker wrote no %s in this run, and umlv reads its report only there: its jsonReporter.fileName setting puts the report elsewhere, "+
			"and it writes none of a dry run (dryRunOnly) or of a run that finds no tests (allowEmpty)", theirReport)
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
		Mutate []any `json:"mutate"`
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

// lineRange ends a pattern of Stryker's mutate setting that names some
// lines of a file: src/app.ts:10-20, or 10:4-20:8 with columns.
var lineRange = regexp.MustCompile(`:\d+(:\d+)?-\d+(:\d+)?$`)

// part is the pattern that names a part of a file, if one does. Stryker
// mutates the whole of the file all the same where another pattern takes
// it in, which the report does not say: such a run is taken for one of a
// part too.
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
// no mutant at all. A report of a run whose settings name some lines of a
// file is refused, as one of gremlins' is: the mutants in a few lines say
// too little of a whole function. (A dry run tries no mutant, and Stryker
// writes no report of one.)
func ReadMutants(data []byte) (metrics.Mutations, error) {
	var r strykerReport
	if err := json.Unmarshal(data, &r); err != nil {
		return metrics.Mutations{}, err
	}
	if major, _, _ := strings.Cut(r.Schema, "."); major != "1" && major != "2" {
		return metrics.Mutations{}, fmt.Errorf("it says schemaVersion %q, and umlv reads versions 1 and 2", r.Schema)
	}
	if pattern, kept := r.part(); kept {
		return metrics.Mutations{}, fmt.Errorf("it is of a run whose mutate setting names some lines of a file (%s), and a lamp is read from all of a file's mutants", pattern)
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
