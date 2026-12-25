package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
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
// the Python sample: a .meta file for each of its code files, and its
// stats, which it writes anew in every run.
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
	const (
		elsewhere = "umlv: mutmut wrote no mutants/mutmut-stats.json in this run, and umlv reads its results only in mutants/: mutmut's mutants_dir setting puts them elsewhere\n"
		older     = `rm -r mutants && mkdir -p mutants/src/shop && echo '{"function_hashes": {"shop.checkout.x_run": "1"}}' > mutants/mutmut-stats.json &&
			echo '{"exit_code_by_key": {"shop.checkout.x_run__mutmut_1": 1}}' > mutants/src/shop/checkout.py.meta`
	)
	for _, c := range []struct{ name, script, want string }{
		{"its folder is elsewhere", "rm -r mutants", elsewhere},
		// the folder of the runs before the repo had it moved is still there, and none of this run's
		{"its folder is elsewhere, and the one before is left", "true", elsewhere},
		{"a mutmut before 3.9", older,
			"umlv: could not read what mutmut left: mutants/src/shop/checkout.py.meta: it does not say where its mutants are: upgrade mutmut to 3.9 or later (pip install --upgrade mutmut), delete mutants/ and run umlv --mutate again\n"},
		// mutmut writes a .meta whole after every mutant, and one that is killed as it writes leaves it empty
		{"a file torn as mutmut was stopped", leaves(t) + " && : > mutants/src/shop/checkout.py.meta",
			"umlv: could not read what mutmut left: mutants/src/shop/checkout.py.meta: unexpected end of JSON input: delete mutants/ and run umlv --mutate again\n"},
	} {
		dir := copySample(t, "python")
		mutmut(t, leaves(t))
		scan(t, dir, "--mutate") // a report of an earlier run is in place
		mutmut(t, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		// mutmut ran to its end and there is no report of the run: the one before it goes, as after any such
		// run. Why has been said, and it is not that the tests fail.
		want := runsMutmut + c.want + "umlv: the mutation tool wrote no mutation report, so the one before it is removed\n"
		if !strings.Contains(errOut, want) || strings.Contains(errOut, "no mutation report at") || strings.Contains(errOut, "pytest") {
			t.Errorf("%s: stderr %q", c.name, errOut)
		}
		if strings.Contains(out, "mutants") || p.Mutation != nil || there(dir, pythonReport) {
			t.Errorf("%s: summary %q, mutation %+v", c.name, out, p.Mutation)
		}
	}
}

func TestTheMutantsOfAFileMutmutNoLongerMutatesAreNotCounted(t *testing.T) {
	// mutmut keeps what it wrote of a file's mutants when its settings come
	// to leave the file out, and says in its stats which functions it
	// mutated this time.
	dir := copySample(t, "python")
	mutmut(t, leaves(t))
	if out, _, _ := scan(t, dir, "--mutate"); !strings.Contains(out, pythonLamps) {
		t.Fatalf("summary %q", out)
	}
	mutmut(t, leaves(t)+` && echo '{"function_hashes": {"shop.checkout.x_run": "1eec5aa959f3", "shop.checkout.x_never_called": "3b7ae3afb678"}}' > mutants/mutmut-stats.json`)
	out, _, p := scan(t, dir, "--mutate")
	if !strings.Contains(out, "mutants: 0 red, 1 amber, 2 green, 2 unlit") || !there(dir, "mutants/src/shop/cart/basket.py.meta") {
		t.Fatalf("summary %q", out)
	}
	for _, m := range p.Modules {
		if want := map[string]*facts.Mutation{"src/shop/cart/basket.py": nil, "src/shop/checkout.py": lamp(facts.Amber, 3, 0, 2)}; m.ID == "src/shop/cart/basket.py" || m.ID == "src/shop/checkout.py" {
			if !reflect.DeepEqual(m.Mutation, want[m.ID]) {
				t.Errorf("%s: second lamp = %+v", m.ID, m.Mutation)
			}
		}
	}
}

func TestAPythonSourceInASubFolderIsMutatedThereAndMutmutsFolderIsNoneOfTheRepos(t *testing.T) {
	shop := copyTree(t, "../../internal/lang/python/testdata/shop", "my repo/services/shop")
	dir := filepath.Dir(filepath.Dir(shop))
	files(t, dir, map[string]string{
		"go.mod":         "module example.com/repo\n\ngo 1.22\n",
		"tool/tool.go":   "package tool\n\nfunc Run() int { return 1 }\n",
		"web/index.html": "<p>hello</p>\n",
	})
	// mutmut copies what is beside the code it mutates, a file that marks another language's project among it
	mutmut(t, "[ -f pyproject.toml ] || { echo 'not run in the source' >&2; exit 3; }\n"+leaves(t)+
		" && mkdir -p mutants/src/shop/web && echo '{}' > mutants/src/shop/web/package.json && echo 'export const x = 1' > mutants/src/shop/web/index.ts"+
		" && cp pyproject.toml mutants/ && mkdir -p mutants/src/shop/cart && cp src/shop/cart/basket.py mutants/src/shop/cart/")
	out, errOut, p := scan(t, dir, "--mutate")
	if !strings.Contains(errOut, "umlv: running mutmut run in services/shop\n"+mutmutNote) || !strings.Contains(errOut, "umlv: running gremlins unleash") {
		t.Fatalf("stderr %q", errOut)
	}
	if !there(dir, ".umlv/raw/services/shop/python.mutants.json") || !there(dir, ".umlv/raw/services/shop/python.mutated.json") || there(shop, ".umlv") {
		t.Fatal("the report is not kept in the repo's own folder")
	}
	want := map[string]*facts.Mutation{
		"services/shop/src/shop/__init__.py":      lamp(facts.Green, 0, 0, 0),
		"services/shop/src/shop/cart/__init__.py": lamp(facts.Green, 0, 0, 0),
		"services/shop/src/shop/cart/basket.py":   lamp(facts.Amber, 3, 1, 0),
		"services/shop/src/shop/checkout.py":      lamp(facts.Amber, 3, 0, 2),
		"services/shop/src/shop/pricing.py":       nil,
		"example.com/repo/tool":                   nil, // gremlins is not on PATH
	}
	got := map[string]*facts.Mutation{}
	for _, m := range p.Modules {
		got[m.ID] = m.Mutation
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("summary %q, second lamps = %v", out, got)
	}
	// the scans after find the same modules: none of mutmut's copies, in any language
	if _, _, p = scan(t, dir); len(p.Modules) != len(want) {
		t.Fatalf("a scan after mutmut has %d modules", len(p.Modules))
	}
}

func TestWhatCouldNotBeGatheredOfARunThatWasStoppedIsNotSaid(t *testing.T) {
	// A stop may reach umlv just after the tool ended of it: what the tool
	// left is then of half a run, and the report before it stays.
	lost := &metrics.GatherError{Err: errors.New("could not read what mutmut left")}
	var said strings.Builder
	if !mutating.ended(context.Background(), lost, &said) || said.String() != "umlv: could not read what mutmut left\n" {
		t.Fatalf("of a run that ran to its end: %q", said.String())
	}
	stopped, stop := context.WithCancel(context.Background())
	stop()
	said.Reset()
	if mutating.ended(stopped, lost, &said) || said.String() != "" {
		t.Fatalf("of a run that was stopped: it counts as ended, or said %q", said.String())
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
	// nothing is said of the folder a mutmut that is not there would make
	if _, errOut, _ = scan(t, copySample(t, "python"), "--mutate"); !strings.HasSuffix(errOut, runsMutmut+missing) || strings.Contains(errOut, "mutants/") {
		t.Fatalf("in a repo mutmut never ran in: stderr %q", errOut)
	}
	// the older report is kept, for mutmut never ran: the scans after read it as before
	if out, _, p = scan(t, dir); !strings.Contains(out, pythonLamps) || !p.Mutation.StaleKnown {
		t.Fatalf("read again: summary %q, mutation %+v", out, p.Mutation)
	}
}
