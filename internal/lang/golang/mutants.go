package golang

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// Go's mutation tool is gremlins. It finds the module's packages and tests
// by itself, and takes its settings from the repo's own .gremlins.yaml, so
// umlv only says where the report goes.
func mutateCommand(string) metrics.Command {
	return metrics.Command{
		Args:   []string{"gremlins", "unleash", "--output", "{report}"},
		Report: ".umlv/raw/go.mutants.json",
	}
}

// report is what umlv reads of a gremlins report. A file's name is relative
// to the folder gremlins ran in, which is the source's: where the source is
// below its go.mod, a mutant's ID is not, being relative to the module.
type report struct {
	Schema int `json:"schema_version"`
	Files  []struct {
		Name      string `json:"file_name"`
		Mutations []struct {
			Status string `json:"status"`
			Line   int    `json:"line"`
		} `json:"mutations"`
	} `json:"files"`
}

// How gremlins says a mutant ended, for the ones umlv counts.
var fates = map[string]metrics.Fate{
	"KILLED":      metrics.Killed,
	"LIVED":       metrics.Survived,
	"NOT COVERED": metrics.Uncovered,
}

// What gremlins says of a mutant that was none to judge: one that does not
// compile, and one the repo told it to leave alone.
var none = map[string]bool{"NOT VIABLE": true, "SKIPPED": true}

// ReadMutants reads the report `gremlins unleash --output` writes. A
// mutant gremlins tested and could not judge, because its tests timed out,
// could not be run, or did not fail twice, is counted as unjudged, as
// gremlins counts it toward neither of its own scores.
func ReadMutants(data []byte) (metrics.Mutations, error) {
	var r report
	if err := json.Unmarshal(data, &r); err != nil {
		return metrics.Mutations{}, err
	}
	if r.Schema != 1 {
		return metrics.Mutations{}, fmt.Errorf("it says schema_version %d, and umlv reads 1, which gremlins writes from 0.9 on", r.Schema)
	}
	var out metrics.Mutations
	for _, f := range r.Files {
		file := strings.ReplaceAll(f.Name, `\`, "/")
		for _, m := range f.Mutations {
			fate, judged := fates[m.Status]
			switch {
			case m.Status == "RUNNABLE":
				return metrics.Mutations{}, errors.New("it is of a dry run, which judges no mutant")
			case none[m.Status]:
			case !judged:
				out.Unjudged++
			case file == "":
				return metrics.Mutations{}, fmt.Errorf("it has a mutant on line %d of a file with no name", m.Line)
			default:
				out.Mutants = append(out.Mutants, metrics.Mutant{File: file, Line: m.Line, Fate: fate})
			}
		}
	}
	return out, nil
}

func readMutants(data []byte, _ string, _ facts.Scan) (metrics.Mutations, error) {
	return ReadMutants(data)
}
