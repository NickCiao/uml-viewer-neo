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

	"github.com/BurntSushi/toml"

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
	return metrics.Command{
		Args:    []string{"cargo", "mutants", "--workspace", "--output", "{reportdir}"},
		Report:  ".umlv/raw/rust.mutants.json",
		Ready:   fit,
		Gather:  afterCargoMutants,
		Verdict: []int{2, 3},
	}
}

// oldest is the first cargo-mutants whose outcomes say which wrote them
// and when the run ended, and so whether it did.
const oldest = 26

// fit is what there is against a run of cargo-mutants in the folder,
// asked as one is about to begin. Cargo has no such command, which it is
// asked and not guessed at; or the cargo-mutants it has is older than
// umlv reads, which a run of hours would else find out at its end; or the
// repo's settings keep a run to the mutants they name. A version that
// cannot be told is let run: its outcomes say what they are.
func fit(dir string) error {
	version, err := asked(dir, "mutants", "--version")
	switch major := 0; {
	case err != nil && strings.Contains(version, "no such command"):
		return &facts.MissingToolError{Tool: program}
	case err != nil:
		return fmt.Errorf("cargo could not run cargo-mutants (%v): %s", err, said(version))
	default:
		if n, _ := fmt.Sscanf(version, program+" %d", &major); n == 1 && major < oldest {
			return fmt.Errorf("%s is installed, and umlv reads what %d.0 and later write: upgrade it with `cargo install --locked cargo-mutants`", strings.TrimSpace(version), oldest)
		}
	}
	return named(dir)
}

// asked is what Cargo answers in the folder: what it printed, or of a
// failure, what it said of why. It is told to install nothing, as the
// scan tells it.
func asked(dir string, args ...string) (string, error) {
	cmd := exec.Command("cargo", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "RUSTUP_AUTO_INSTALL=0")
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return string(exit.Stderr), err
	}
	return string(out), err
}

// settings is what umlv reads of the repo's settings for cargo-mutants,
// which it takes from .cargo/mutants.toml at the root of the workspace.
type settings struct {
	ExamineRe []string `toml:"examine_re"`
}

// named is what there is against a run under the repo's settings. Its
// examine_re keeps cargo-mutants to the mutants whose names match, and a
// name has the line and the column in it: a lamp would speak for a whole
// function on the word of the few that were named, and the outcomes do
// not say that the run was so kept. Settings that leave mutants out are
// the repo's choice of what is worth trying. A file that cannot be read
// is cargo-mutants' to turn down, as is a folder Cargo knows no
// workspace of.
func named(dir string) error {
	root, err := workspace(dir)
	if err != nil {
		return nil
	}
	var s settings
	if _, err := toml.DecodeFile(filepath.Join(root, ".cargo", "mutants.toml"), &s); err != nil || len(s.ExamineRe) == 0 {
		return nil
	}
	return errors.New("the examine_re setting in the repo's .cargo/mutants.toml keeps cargo-mutants to the mutants it names, and a lamp is read from all the mutants: no run is made while it is set")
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
// why itself, and that is any way but well: a code that tells of mutants
// missed tells of nothing with no outcomes. One that ended well and wrote
// none found nothing to mutate.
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
			return metrics.Mutations{}, errors.New("it is of a run in which the build or the tests failed, or the tests hung, with no mutant in the code, so no mutant was tried")
		case json.Unmarshal(o.Scenario, &s) != nil || s.Mutant == nil:
			return metrics.Mutations{}, fmt.Errorf("it has an outcome that is of no mutant, nor of the tests as they are: %s", o.Scenario)
		}
		named, line := s.Mutant.File, s.Mutant.Span.Start.Line // with forward slashes on every system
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
// workspace starts is Cargo's to say, and with no word of it the files
// cannot be told: a package below the root would be given the mutants of
// another.
func readMutants(data []byte, root string, _ facts.Scan) (metrics.Mutations, error) {
	below, err := belowWorkspace(root)
	if err != nil {
		return metrics.Mutations{}, err
	}
	return ReadMutants(data, below)
}

// belowWorkspace is the folder's path from the root of the workspace it
// is in, with forward slashes, and "" where it is that root: a package
// alone is a workspace of its own. A member that lies outside the
// workspace's folder is told by the way there from the root, which is the
// start of no file's name; cargo-mutants cannot run such a workspace at
// all, for it copies the workspace's folder alone.
func belowWorkspace(root string) (string, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	top, err := workspace(root)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(real(top), real(root))
	if err != nil || rel == "." {
		return "", err
	}
	return filepath.ToSlash(rel), nil
}

// workspace is the root of the workspace the folder is in, as Cargo says.
func workspace(dir string) (string, error) {
	manifest, err := asked(dir, "locate-project", "--workspace", "--message-format", "plain")
	if err != nil {
		return "", fmt.Errorf("cargo did not say where the workspace starts, by which the files are named (%v): %s", err, said(manifest))
	}
	return filepath.Dir(strings.TrimSpace(manifest)), nil
}
