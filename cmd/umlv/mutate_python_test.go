package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

// mutmut puts a program of that name first on PATH, in place of the real
// one, which no test needs installed. It does what the script says, in the
// folder umlv runs it in.
func mutmut(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	asRun := "[ \"$1\" = run ] && [ $# = 1 ] || { echo \"not as mutmut is run: $*\" >&2; exit 2; }\n"
	if err := os.WriteFile(filepath.Join(bin, "mutmut"), []byte("#!/bin/sh\n"+asRun+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// leaves is a script that leaves, in mutants/, what mutmut 3.10 wrote of
// the Python sample: a .meta file for each of its code files.
func leaves(t *testing.T) string {
	t.Helper()
	meta, err := filepath.Abs("../../internal/lang/python/testdata/mutmut")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("mkdir -p mutants && cp -R '%s/.' mutants/", meta)
}

const (
	runsMutmut   = "umlv: running mutmut run\n"
	mutmutNote   = "umlv: mutmut keeps its mutated copies of the code in mutants/, which is best left out of version control\n"
	mutmutNeeds  = "Python's mutants are made by mutmut, which needs `python3 -m pytest` to pass.\n"
	pythonLamps  = "mutants: 0 red, 2 amber, 2 green, 1 unlit"
	pythonReport = ".umlv/raw/python.mutants.json"
)

// there is whether the file is in dir.
func there(dir, file string) bool {
	_, err := os.Stat(filepath.Join(dir, filepath.FromSlash(file)))
	return err == nil
}

func TestMutateRunsMutmutOnAPythonRepoAndLightsTheSecondLamps(t *testing.T) {
	dir := copySample(t, "python")
	mutmut(t, "[ -f pyproject.toml ] || { echo 'not run in the source' >&2; exit 3; }\n"+leaves(t))
	out, errOut, p := scan(t, dir, "--mutate")
	// the person is told once where mutmut keeps its work, as it first makes the folder
	if !strings.Contains(errOut, runsMutmut+mutmutNote) || !strings.Contains(out, pythonLamps) {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	// mutmut's folder holds copies of the code, and none of them is a module
	want := map[string]*facts.Mutation{
		"src/shop/__init__.py":      lamp(facts.Green, 0, 0, 0),
		"src/shop/cart/__init__.py": lamp(facts.Green, 0, 0, 0),
		"src/shop/cart/basket.py":   lamp(facts.Amber, 3, 1, 0),
		"src/shop/checkout.py":      lamp(facts.Amber, 3, 0, 2),
		"src/shop/pricing.py":       nil, // mutmut makes no mutant of its one function
	}
	got, functions := map[string]*facts.Mutation{}, map[string]*facts.Mutants{}
	for _, m := range p.Modules {
		got[m.ID] = m.Mutation
		for _, f := range m.Functions {
			functions[f.Name] = f.Mutants
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("second lamps = %v", got)
	}
	for name, mutants := range map[string]*facts.Mutants{
		"Basket.add": {Survived: 1}, "Basket.full": {Killed: 2}, "run": {Killed: 3}, "never_called": {Uncovered: 2}, "total": nil,
	} {
		if !reflect.DeepEqual(functions[name], mutants) {
			t.Errorf("%s: mutants = %+v, want %+v", name, functions[name], mutants)
		}
	}
	if !there(dir, pythonReport) || !there(dir, ".umlv/raw/python.mutated.json") || !there(dir, "mutants/src/shop/checkout.py.meta") {
		t.Fatal("the report umlv gathered, what it knows of it, or mutmut's own folder is not there")
	}

	// a run after says no more of the folder, and a plain scan reads the report without mutmut
	if _, errOut, _ = scan(t, dir, "--mutate"); !strings.Contains(errOut, runsMutmut) || strings.Contains(errOut, mutmutNote) {
		t.Fatalf("a second run: stderr %q", errOut)
	}
	mutmut(t, "echo 'run by a plain scan' >&2; exit 9")
	if out, errOut, p = scan(t, dir); !strings.Contains(out, pythonLamps) || strings.Contains(errOut, "mutmut") || len(p.Modules) != 5 {
		t.Fatalf("a plain scan: summary %q, stderr %q, %d modules", out, errOut, len(p.Modules))
	}
	add(t, dir, "src/shop/checkout.py", "\n# more\n")
	const stale = "umlv: 1 file has changed since the mutation tool last ran, so the mutants of its functions are not counted: src/shop/checkout.py. Run umlv --mutate to measure them again.\n"
	if out, errOut, _ = scan(t, dir); !strings.Contains(errOut, stale) || !strings.Contains(out, "mutants: 0 red, 1 amber, 2 green, 2 unlit") {
		t.Fatalf("with checkout.py changed: summary %q, stderr %q", out, errOut)
	}
}

func TestMutmutThatFailsHasNoReportMadeOfWhatItLeftBefore(t *testing.T) {
	// Where the tests fail, mutmut stops with its results of the run before
	// still in its folder: a report of them would pass for one of this run.
	dir := copySample(t, "python")
	mutmut(t, leaves(t))
	scan(t, dir, "--mutate")
	mutmut(t, "exit 1")
	out, errOut, p := scan(t, dir, "--mutate")
	want := runsMutmut +
		"umlv: the mutation tool exited with code 1; using whatever report it wrote\n" +
		"umlv: the mutation tool wrote no mutation report, so the one before it is removed\n" +
		"umlv: no mutation report at " + filepath.Join(dir, filepath.FromSlash(pythonReport)) + ". " + mutmutNeeds
	if !strings.Contains(errOut, want) || strings.Contains(out, "mutants") || p.Mutation != nil || there(dir, pythonReport) {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
	if !there(dir, "mutants/src/shop/checkout.py.meta") {
		t.Fatal("mutmut's own folder was touched")
	}
}

func TestMutmutThatLeavesNothingAReportCanBeMadeOfIsSaid(t *testing.T) {
	const older = `mkdir -p mutants/src/shop && echo '{"exit_code_by_key": {"shop.checkout.x_run__mutmut_1": 1}}' > mutants/src/shop/checkout.py.meta`
	for _, c := range []struct{ name, script, want string }{
		{"its folder is elsewhere", "true",
			"umlv: mutmut left no mutants/ folder, and umlv reads its results only there: mutmut's mutants_dir setting puts them elsewhere\n"},
		{"a mutmut before 3.9", older,
			"umlv: could not read what mutmut left: mutants/src/shop/checkout.py.meta: it does not say where its mutants are, which mutmut does from 3.9 on (pip install --upgrade mutmut)\n"},
	} {
		dir := copySample(t, "python")
		mutmut(t, leaves(t))
		scan(t, dir, "--mutate") // a report of an earlier run is in place
		if err := os.RemoveAll(filepath.Join(dir, "mutants")); err != nil {
			t.Fatal(err)
		}
		mutmut(t, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		// mutmut ran to its end and there is no report of the run: the one before it goes, as after any such run
		want := c.want + "umlv: the mutation tool wrote no mutation report, so the one before it is removed\n" +
			"umlv: no mutation report at " + filepath.Join(dir, filepath.FromSlash(pythonReport)) + ". " + mutmutNeeds
		if !strings.Contains(errOut, want) || strings.Contains(out, "mutants") || p.Mutation != nil || there(dir, pythonReport) {
			t.Errorf("%s: summary %q, stderr %q, mutation %+v", c.name, out, errOut, p.Mutation)
		}
	}
}

func TestMutateWithoutMutmutSaysHowToInstallIt(t *testing.T) {
	dir := copySample(t, "python")
	mutmut(t, leaves(t))
	scan(t, dir, "--mutate") // an older report is in place
	// a PATH with Python on it, which the scan needs, and nothing else
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3 on PATH")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte(fmt.Sprintf("#!/bin/sh\nexec '%s' \"$@\"\n", python)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	out, errOut, p := scan(t, dir, "--mutate")
	const missing = "umlv: mutmut is not installed or not on PATH; install it in the repo's Python environment with `pip install mutmut`\n"
	if !strings.HasSuffix(errOut, runsMutmut+missing) || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
	// the older report is kept, for mutmut never ran: the scans after read it as before
	if out, _, p = scan(t, dir); !strings.Contains(out, pythonLamps) || !p.Mutation.StaleKnown {
		t.Fatalf("read again: summary %q, mutation %+v", out, p.Mutation)
	}
}
