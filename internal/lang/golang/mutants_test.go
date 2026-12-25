package golang

import (
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// testdata/mutants.json is what `gremlins unleash --output` wrote of the
// sample shop, as cover.out is what its tests did.
func TestReadMutantsReadsAGremlinsReport(t *testing.T) {
	data, err := os.ReadFile("testdata/mutants.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadMutants(data)
	if err != nil {
		t.Fatal(err)
	}
	want := metrics.Mutations{Mutants: []metrics.Mutant{
		{File: "internal/cart/cart.go", Line: 15, Fate: metrics.Killed},
		{File: "internal/cart/cart.go", Line: 15, Fate: metrics.Killed},
		{File: "shop.go", Line: 13, Fate: metrics.Survived},
	}}
	byFile := func(m metrics.Mutations) map[string][]metrics.Mutant {
		out := map[string][]metrics.Mutant{}
		for _, mu := range m.Mutants {
			out[mu.File] = append(out[mu.File], mu)
		}
		return out
	}
	if !reflect.DeepEqual(byFile(got), byFile(want)) || got.Unjudged != 0 {
		t.Fatalf("mutants = %+v", got)
	}
}

func mutant(status string, line int) string {
	return fmt.Sprintf(`{"id": "module/a/a.go:F:KIND#%d", "status": %q, "line": %d}`, line, status, line)
}

func reportOf(file string, mutants ...string) []byte {
	return []byte(fmt.Sprintf(`{"schema_version": 1, "files": [{"file_name": %q, "mutations": [%s]}]}`, file, strings.Join(mutants, ",")))
}

func TestReadMutantsCountsTheMutantsGremlinsJudgedAndTellsThoseItCouldNot(t *testing.T) {
	got, err := ReadMutants(reportOf("a/a.go",
		mutant("KILLED", 1),
		mutant("LIVED", 2),
		mutant("NOT COVERED", 3),
		// tested, and no verdict: neither killed nor not
		mutant("TIMED OUT", 4),
		mutant("RUN TIMED OUT", 4),
		mutant("ERRORED", 4),
		mutant("FLAKY", 4),
		mutant("A STATUS OF A LATER GREMLINS", 4),
		// no mutant to judge: it does not compile, or the repo said to leave it
		mutant("NOT VIABLE", 5),
		mutant("SKIPPED", 5),
	))
	if err != nil {
		t.Fatal(err)
	}
	want := metrics.Mutations{Unjudged: 5, Mutants: []metrics.Mutant{
		// the file is the one the report lists the mutants under, as the folder gremlins ran in has it:
		// a mutant's ID has it as the module does, which is another where the source is below its go.mod
		{File: "a/a.go", Line: 1, Fate: metrics.Killed},
		{File: "a/a.go", Line: 2, Fate: metrics.Survived},
		{File: "a/a.go", Line: 3, Fate: metrics.Uncovered},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mutants = %+v", got)
	}
	// as Windows writes a path
	if got, err := ReadMutants(reportOf(`a\b\b.go`, mutant("KILLED", 7))); err != nil || !reflect.DeepEqual(got.Mutants, []metrics.Mutant{{File: "a/b/b.go", Line: 7, Fate: metrics.Killed}}) {
		t.Fatalf("with backslashes: %+v, %v", got, err)
	}
}

func TestReadMutantsRefusesWhatIsNoReportOfARun(t *testing.T) {
	cases := []struct{ name, report, want string }{
		{"not JSON", "KILLED a.go:3", "invalid character"},
		{"no schema", `{"files": []}`, "schema_version 0"},
		{"a later schema", `{"schema_version": 2, "files": []}`, "schema_version 2"},
		{"a dry run", string(reportOf("a.go", mutant("NOT COVERED", 1), mutant("RUNNABLE", 2))), "dry run"},
		{"a mutant with no file", string(reportOf("", mutant("KILLED", 6))), "line 6 of a file with no name"},
	}
	for _, c := range cases {
		got, err := ReadMutants([]byte(c.report))
		if err == nil || !strings.Contains(err.Error(), c.want) || len(got.Mutants) != 0 {
			t.Errorf("%s: %+v, error %v, want one with %q", c.name, got, err, c.want)
		}
	}
	// a mutant that was not judged needs no file: nothing is counted of it
	if got, err := ReadMutants(reportOf("", mutant("ERRORED", 1), mutant("SKIPPED", 1))); err != nil || got.Unjudged != 1 {
		t.Errorf("unjudged mutants of no file: %+v, %v", got, err)
	}
	// a run that found nothing to mutate is a report all the same
	if got, err := ReadMutants([]byte(`{"schema_version": 1}`)); err != nil || len(got.Mutants) != 0 || got.Unjudged != 0 {
		t.Errorf("an empty report: %+v, %v", got, err)
	}
}

// testdata/mutants.below.json is what gremlins wrote when it ran in the
// sample's internal folder, below the go.mod: the files are told from
// there, and the IDs from the module.
func TestReadMutantsTellsFilesFromTheFolderGremlinsRanIn(t *testing.T) {
	data, err := os.ReadFile("testdata/mutants.below.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadMutants(data)
	want := []metrics.Mutant{{File: "cart/cart.go", Line: 15, Fate: metrics.Killed}, {File: "cart/cart.go", Line: 15, Fate: metrics.Killed}}
	if err != nil || !reflect.DeepEqual(got.Mutants, want) {
		t.Fatalf("mutants = %+v, %v", got, err)
	}
	if !strings.Contains(string(data), `"internal/cart/cart.go:Cart.Full:`) {
		t.Fatal("the report's IDs are no longer told from the module: the test shows nothing")
	}
}

func TestGoIsMutatedByGremlinsWhichIsToldWhereToWrite(t *testing.T) {
	c := Lang.Mutate("anywhere")
	if !reflect.DeepEqual(c.Args, []string{"gremlins", "unleash", "--output", "{report}"}) || c.Report != ".umlv/raw/go.mutants.json" {
		t.Fatalf("command = %+v", c)
	}
	data, _ := os.ReadFile("testdata/mutants.json")
	if got, err := Lang.ReadMutants(data, "anywhere", facts.Scan{}); err != nil || len(got.Mutants) != 3 {
		t.Fatalf("the language reads its own report: %+v, %v", got, err)
	}
	if !strings.Contains(Lang.MutateHint, "gremlins") {
		t.Fatalf("hint = %q", Lang.MutateHint)
	}
}
