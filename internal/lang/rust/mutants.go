package rust

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// Rust's mutation tool is cargo-mutants. It builds and tests each mutant
// in a copy of the workspace, and takes its settings from the repo's own
// .cargo/mutants.toml, so umlv says only what to mutate and where its
// results go: every package of the workspace, as the tests' coverage is
// taken of every one, and into the run's own folder, so that no
// mutants.out is left in the repo.
//
// It ends with 2 when a mutant was missed and with 3 when one timed out,
// which is what it found and no failure: only a run that could not be
// made, as when the tests fail with no mutant in the code, is one.
func mutateCommand(string) metrics.Command {
	c := metrics.Command{
		Args:    []string{"cargo", "mutants", "--workspace", "--output", "{reportdir}"},
		Report:  ".umlv/raw/rust.mutants.json",
		Gather:  afterCargoMutants,
		Verdict: []int{2, 3},
	}
	if !installed() {
		c.Missing = "cargo-mutants"
	}
	return c
}

// installed is whether Cargo would find cargo-mutants: it looks for a
// command of its own that is not built in among its installed programs,
// and then on PATH.
func installed() bool {
	if _, err := exec.LookPath(program); err == nil {
		return true
	}
	home := os.Getenv("CARGO_HOME")
	if home == "" {
		user, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		home = filepath.Join(user, ".cargo")
	}
	for _, name := range []string{program, program + ".exe"} {
		if st, err := os.Stat(filepath.Join(home, "bin", name)); err == nil && !st.IsDir() {
			return true
		}
	}
	return false
}

// program is the program Cargo runs for `cargo mutants`. theirFolder is
// the folder cargo-mutants makes where it is told to write, and
// theirOutcomes the file in it that says how each mutant ended.
const (
	program       = "cargo-mutants"
	theirFolder   = "mutants.out"
	theirOutcomes = "outcomes.json"
)

// afterCargoMutants makes the report of what cargo-mutants wrote in the
// run's own folder: its outcomes, as they are. The rest of what it wrote
// there, a log and a diff for every mutant, is cleared away with the
// folder. A cargo-mutants that ended badly and wrote no outcomes has said
// why itself; one that ended well and wrote none found nothing to mutate.
func afterCargoMutants(string) func(report string, failed bool) error {
	return func(report string, failed bool) error {
		theirs := filepath.Join(filepath.Dir(report), theirFolder)
		defer os.RemoveAll(theirs)
		err := os.Rename(filepath.Join(theirs, theirOutcomes), report)
		switch {
		case err == nil || !errors.Is(err, fs.ErrNotExist):
			return err
		case failed:
			return nil
		}
		return errors.New("cargo-mutants wrote no outcomes, as it does when it finds no mutant to try: the examine and exclude settings of the repo's .cargo/mutants.toml can leave it none")
	}
}

// outcomes is what umlv reads of the outcomes.json cargo-mutants writes.
// It is written again as each mutant ends, and has the time the run ended
// only when it did.
type outcomes struct {
	Version  *string `json:"cargo_mutants_version"`
	End      *string `json:"end_time"`
	Outcomes []struct {
		Scenario json.RawMessage `json:"scenario"`
		Summary  string          `json:"summary"`
	} `json:"outcomes"`
}

// mutant is the scenario of an outcome that is of a mutant: the other is
// the tests as they are, which is the word "Baseline". A file is named by
// its path from the root of the workspace.
type mutant struct {
	Mutant *struct {
		File string `json:"file"`
		Span struct {
			Start struct {
				Line int `json:"line"`
			} `json:"start"`
		} `json:"span"`
	} `json:"Mutant"`
}

// How cargo-mutants says a mutant ended, for the ones umlv counts. It
// runs all the tests on every mutant, so it has no word for one that no
// test runs: that one is missed, as it is.
var fates = map[string]metrics.Fate{
	"CaughtMutant": metrics.Killed,
	"MissedMutant": metrics.Survived,
}

// ReadMutants reads the outcomes.json of a cargo-mutants run. below is
// the scanned folder's path from the root of its workspace, "" where it
// is that root: the mutants of files outside the folder are left out, and
// the others named by their paths in it. A mutant whose tests timed out
// is counted as unjudged, as is any cargo-mutants gives another word for;
// one that does not build is no mutant at all.
//
// Outcomes of a run that did not reach its end are refused, for they are
// of some of the mutants only, and so are those of a run whose tests
// failed with no mutant in the code, which tried none.
func ReadMutants(data []byte, below string) (metrics.Mutations, error) {
	var r outcomes
	if err := json.Unmarshal(data, &r); err != nil {
		return metrics.Mutations{}, err
	}
	switch {
	case r.Version == nil:
		return metrics.Mutations{}, errors.New("it does not say which cargo-mutants wrote it, and umlv reads what 26.0 and later write")
	case r.End == nil:
		return metrics.Mutations{}, errors.New("it is of a run that did not reach its end, and a lamp is read from all the mutants")
	}
	var out metrics.Mutations
	for _, o := range r.Outcomes {
		var s mutant
		switch tests := ""; {
		case json.Unmarshal(o.Scenario, &tests) == nil && o.Summary == "Success":
			continue // the tests as they are, which passed
		case json.Unmarshal(o.Scenario, &tests) == nil:
			return metrics.Mutations{}, errors.New("it is of a run in which the tests failed or hung with no mutant in the code, so no mutant was tried")
		case json.Unmarshal(o.Scenario, &s) != nil || s.Mutant == nil:
			return metrics.Mutations{}, fmt.Errorf("it has an outcome that is of no mutant, nor of the tests as they are: %s", o.Scenario)
		}
		named, line := strings.ReplaceAll(s.Mutant.File, `\`, "/"), s.Mutant.Span.Start.Line
		file, in := inFolder(named, below)
		fate, judged := fates[o.Summary]
		switch {
		case o.Summary == "Unviable":
		case named == "":
			return metrics.Mutations{}, fmt.Errorf("it has a mutant on line %d of a file with no name", line)
		case !in:
		case !judged:
			out.Unjudged++
		default:
			out.Mutants = append(out.Mutants, metrics.Mutant{File: file, Line: line, Fate: fate})
		}
	}
	return out, nil
}

// inFolder is the file's path from the folder below the root of the
// workspace, of a file named from that root, and whether it is in the
// folder at all.
func inFolder(file, below string) (string, bool) {
	if below == "" {
		return file, true
	}
	return strings.CutPrefix(file, below+"/")
}

// readMutants reads the outcomes for the source at root. Where its
// workspace starts is Cargo's to say.
func readMutants(data []byte, root string, _ facts.Scan) (metrics.Mutations, error) {
	return ReadMutants(data, belowWorkspace(root))
}

// belowWorkspace is the folder's path from the root of the workspace it
// is in, with forward slashes, and "" where it is that root or Cargo
// cannot say: a package alone is a workspace of its own. A package can
// name a workspace that starts in a folder beside its own, and is then
// told by the way there from that root, which is the start of no file's
// name: cargo-mutants mutates no package outside the workspace's folder.
func belowWorkspace(root string) string {
	root, err := filepath.Abs(root)
	if err != nil {
		return ""
	}
	cmd := exec.Command("cargo", "locate-project", "--workspace", "--message-format", "plain")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "RUSTUP_AUTO_INSTALL=0") // as the scan asks: nothing is installed to read a report
	manifest, err := cmd.Output()
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(real(filepath.Dir(strings.TrimSpace(string(manifest)))), real(root))
	if err != nil || rel == "." {
		return ""
	}
	return filepath.ToSlash(rel)
}
