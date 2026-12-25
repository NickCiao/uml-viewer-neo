package python

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// Python's mutation tool is mutmut. It finds the code and the tests by
// itself, and takes its settings from the repo's own pyproject.toml or
// setup.cfg. It writes no one report: it keeps mutated copies of the code
// in a folder of its own, and beside each a .meta file that says how each
// mutant of that file ended, and where it is. umlv gathers those into one
// report when mutmut has ended well.
func mutateCommand(root string) metrics.Command {
	c := metrics.Command{
		Args:   []string{"mutmut", "run"},
		Report: ".umlv/raw/python.mutants.json",
		Gather: gather,
	}
	if _, err := os.Stat(filepath.Join(root, workFolder)); err != nil {
		c.Note = "mutmut keeps its mutated copies of the code in " + workFolder + "/, which is best left out of version control"
	}
	return c
}

// workFolder is where mutmut keeps its work, in the folder it runs in,
// unless its mutants_dir setting says otherwise; and metaEnding ends the
// name of what it writes there of one code file's mutants.
const (
	workFolder = "mutants"
	metaEnding = ".py.meta"
	statsFile  = "mutmut-stats.json"
)

// mutmutWork reports whether dir is a folder mutmut keeps its work in: one
// with what mutmut wrote of some file's mutants in it, or of its tests.
// A folder that is only called mutants is the repo's own.
func mutmutWork(dir string) bool {
	found := false
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir
		}
		if !d.IsDir() && (strings.HasSuffix(d.Name(), metaEnding) || d.Name() == statsFile) {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// meta is what umlv reads of what mutmut writes of one file's mutants: how
// the tests ended for each, by its name, and from mutmut 3.9 on the span
// of the code it changes, which starts with its line.
type meta struct {
	Exits map[string]*int  `json:"exit_code_by_key"`
	Spans map[string][]int `json:"source_span_by_key"`
}

// gathered is the report umlv makes of a mutmut run: every mutant mutmut
// has of every code file that is still there, as mutmut wrote it. A file's
// name is relative to the folder mutmut ran in, which is the source's.
type gathered struct {
	Schema int            `json:"schema_version"`
	Tool   string         `json:"tool"`
	Files  []gatheredFile `json:"files"`
}

type gatheredFile struct {
	Name    string           `json:"file_name"`
	Mutants []gatheredMutant `json:"mutants"`
}

// A mutant's exit code is that of the tests run on it, and null for one
// mutmut has not tried.
type gatheredMutant struct {
	Name string `json:"name"`
	Exit *int   `json:"exit_code"`
	Line int    `json:"line"`
}

// gather makes the report of what mutmut left in dir.
func gather(dir, report string) error {
	work := filepath.Join(dir, workFolder)
	if st, err := os.Stat(work); err != nil || !st.IsDir() {
		return fmt.Errorf("mutmut left no %s/ folder, and umlv reads its results only there: mutmut's mutants_dir setting puts them elsewhere", workFolder)
	}
	out := gathered{Schema: ownSchema, Tool: "mutmut", Files: []gatheredFile{}}
	err := filepath.WalkDir(work, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, metaEnding) {
			return err
		}
		f, err := fileOf(dir, path)
		if len(f.Mutants) > 0 {
			out.Files = append(out.Files, f)
		}
		return err
	})
	if err != nil {
		return fmt.Errorf("could not read what mutmut left: %w", err)
	}
	data, err := json.MarshalIndent(out, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(report, append(data, '\n'), 0o644)
}

// fileOf is what the .meta file at path says of the mutants of its code
// file in dir: none, when the code file is gone, for what mutmut keeps of
// it is then of no code.
func fileOf(dir, path string) (gatheredFile, error) {
	file, err := filepath.Rel(filepath.Join(dir, workFolder), strings.TrimSuffix(path, ".meta"))
	if err != nil {
		return gatheredFile{}, err
	}
	if _, err := os.Stat(filepath.Join(dir, file)); err != nil {
		return gatheredFile{}, nil
	}
	mutants, err := mutantsOf(path)
	if err != nil {
		return gatheredFile{}, fmt.Errorf("%s: %w", filepath.ToSlash(filepath.Join(workFolder, file+".meta")), err)
	}
	return gatheredFile{filepath.ToSlash(file), mutants}, nil
}

// mutantsOf reads one .meta file's mutants, in the order of their names.
func mutantsOf(path string) ([]gatheredMutant, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var m meta
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if len(m.Exits) > 0 && m.Spans == nil {
		return nil, errors.New("it does not say where its mutants are, which mutmut does from 3.9 on (pip install --upgrade mutmut)")
	}
	var out []gatheredMutant
	for _, name := range slices.Sorted(maps.Keys(m.Exits)) {
		mutant := gatheredMutant{Name: name, Exit: m.Exits[name]}
		if span := m.Spans[name]; len(span) > 0 {
			mutant.Line = span[0]
		}
		out = append(out, mutant)
	}
	return out, nil
}

// How the tests ended on a mutant, as mutmut reads their exit code, for
// the mutants umlv counts: they failed, they passed, or mutmut found no
// test that runs the function.
var fates = map[int]metrics.Fate{
	1: metrics.Killed, 3: metrics.Killed,
	0: metrics.Survived,
	5: metrics.Uncovered, 33: metrics.Uncovered,
}

// The codes of a mutant mutmut left untried: it was stopped, or its
// settings skip the mutant. And the code of one its type checker turned
// down before any test ran.
var (
	untried   = map[int]bool{2: true, 34: true}
	illTyped  = 37
	ownSchema = 1
)

// What umlv makes of a mutant: it is counted by its fate, or mutmut could
// not judge it, or left it untried, or it is no mutant at all.
type verdict int

const (
	counted verdict = iota
	unjudged
	skipped
	noMutant
)

// judge reads the exit code of the tests mutmut ran on a mutant.
func judge(exit *int) (metrics.Fate, verdict) {
	switch {
	case exit == nil || untried[*exit]:
		return 0, skipped
	case *exit == illTyped:
		return 0, noMutant
	}
	if fate, judged := fates[*exit]; judged {
		return fate, counted
	}
	return 0, unjudged
}

// ReadMutants reads the report umlv gathers of a mutmut run. A mutant
// whose tests timed out or crashed, or ended in a way mutmut finds
// suspicious, is counted as unjudged; one mutmut has not tried, or was
// told to skip, as skipped; and one the type checker turned down is no
// mutant at all, as one that does not compile is none in Go.
func ReadMutants(data []byte) (metrics.Mutations, error) {
	var r gathered
	if err := json.Unmarshal(data, &r); err != nil {
		return metrics.Mutations{}, err
	}
	if r.Schema != ownSchema || r.Tool != "mutmut" {
		return metrics.Mutations{}, fmt.Errorf("it says schema_version %d of %q, and umlv reads %d of \"mutmut\", which umlv --mutate writes", r.Schema, r.Tool, ownSchema)
	}
	var out metrics.Mutations
	for _, f := range r.Files {
		for _, m := range f.Mutants {
			if err := take(&out, f.Name, m); err != nil {
				return metrics.Mutations{}, err
			}
		}
	}
	return out, nil
}

// take adds one mutant of file to what is read of the report.
func take(out *metrics.Mutations, file string, m gatheredMutant) error {
	switch fate, how := judge(m.Exit); {
	case how == skipped:
		out.Skipped++
	case how == unjudged:
		out.Unjudged++
	case how == counted && (file == "" || m.Line < 1):
		return fmt.Errorf("it has a mutant, %q, with no file or no line", m.Name)
	case how == counted:
		out.Mutants = append(out.Mutants, metrics.Mutant{File: file, Line: m.Line, Fate: fate})
	}
	return nil
}

func readMutants(data []byte, _ string, _ facts.Scan) (metrics.Mutations, error) {
	return ReadMutants(data)
}
