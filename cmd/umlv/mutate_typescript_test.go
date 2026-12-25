package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

// stryker has the repo in dir look as one with Stryker installed, and puts
// a program called npx first on PATH, in place of the real one, which does
// what the script says in the folder umlv runs it in. No test needs
// Stryker installed.
func stryker(t *testing.T, dir, script string) {
	t.Helper()
	files(t, dir, map[string]string{"node_modules/@stryker-mutator/core/package.json": "{}"})
	npx(t, script)
}

// npx puts a program of that name first on PATH. It is to be run as umlv
// runs Stryker.
func npx(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	asRun := "[ \"$*\" = 'stryker run --reporters json,progress --cleanTempDir always' ] || { echo \"not as Stryker is run: $*\" >&2; exit 2; }\n"
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte("#!/bin/sh\n"+asRun+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// strykerWrites is a script that writes, where Stryker writes its report,
// the one Stryker 10.2 wrote of the TypeScript sample.
func strykerWrites(t *testing.T) string {
	t.Helper()
	report, err := filepath.Abs("../../internal/lang/typescript/testdata/mutation.json")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("mkdir -p reports/mutation && cp '%s' reports/mutation/mutation.json", report)
}

const (
	runsStryker  = "umlv: running npx stryker run --reporters json,progress --cleanTempDir always\n"
	strykerNote  = "umlv: Stryker writes its own copy of the report in reports/mutation/, which is best left out of version control\n"
	strykerNeeds = "TypeScript's and JavaScript's mutants are made by Stryker (7 or later), which needs the repo's tests to pass.\n"
	tsLamps      = "mutants: 3 red, 1 amber, 1 green, 0 unlit"
	tsReport     = ".umlv/raw/typescript.mutants.json"
	theirReport  = "reports/mutation/mutation.json"
)

func TestMutateRunsStrykerOnATypeScriptRepoAndLightsTheSecondLamps(t *testing.T) {
	dir := copySample(t, "typescript")
	stryker(t, dir, "[ -f package.json ] || { echo 'not run in the source' >&2; exit 3; }\n"+strykerWrites(t))
	out, errOut, p := scan(t, dir, "--mutate")
	// the person is told once where Stryker keeps a report of its own
	if !strings.Contains(errOut, runsStryker+strykerNote) || !strings.Contains(out, tsLamps) {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	want := map[string]*facts.Mutation{
		"src/cart/basket.ts": lamp(facts.Amber, 6, 2, 0),
		"src/cart/index.ts":  lamp(facts.Green, 0, 0, 0), // it has no functions to mutate
		"src/checkout.ts":    lamp(facts.Red, 0, 7, 2),
		"src/index.ts":       lamp(facts.Red, 0, 0, 2),
		"src/pricing.ts":     lamp(facts.Red, 0, 2, 2),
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
		"Basket.add": {Killed: 1, Survived: 1}, "Basket.full": {Killed: 5}, "run": {Survived: 6},
		"neverCalled": {Survived: 1, Uncovered: 2}, "discounts.half": {Uncovered: 2},
	} {
		if !reflect.DeepEqual(functions[name], mutants) {
			t.Errorf("%s: mutants = %+v, want %+v", name, functions[name], mutants)
		}
	}
	// umlv keeps a copy of the report with its own, and Stryker's stays where Stryker wrote it
	for _, kept := range []string{tsReport, ".umlv/raw/typescript.mutated.json", theirReport} {
		if !there(dir, kept) {
			t.Errorf("%s is not there", kept)
		}
	}

	// a run after says no more of where Stryker writes, and a plain scan reads the report without Stryker
	if _, errOut, _ = scan(t, dir, "--mutate"); !strings.Contains(errOut, runsStryker) || strings.Contains(errOut, strykerNote) {
		t.Fatalf("a second run: stderr %q", errOut)
	}
	npx(t, "echo 'run by a plain scan' >&2; exit 9")
	if out, errOut, _ = scan(t, dir); !strings.Contains(out, tsLamps) || strings.Contains(errOut, "tryker") {
		t.Fatalf("a plain scan: summary %q, stderr %q", out, errOut)
	}
	add(t, dir, "src/pricing.ts", "\n// more\n")
	const stale = "umlv: 1 file has changed since the mutation tool last ran, so the mutants of its functions are not counted: src/pricing.ts. Run umlv --mutate to measure them again.\n"
	if out, errOut, _ = scan(t, dir); !strings.Contains(errOut, stale) || !strings.Contains(out, "mutants: 2 red, 1 amber, 1 green, 1 unlit") {
		t.Fatalf("with pricing.ts changed: summary %q, stderr %q", out, errOut)
	}
}

func TestAStrykerRunUnderTheReposThresholdHasItsReportRead(t *testing.T) {
	// Stryker writes its report and then ends badly, where the repo's own settings say what score is too low.
	dir := copySample(t, "typescript")
	stryker(t, dir, strykerWrites(t)+"\nexit 1")
	out, errOut, _ := scan(t, dir, "--mutate")
	if !strings.Contains(errOut, "umlv: the mutation tool exited with code 1; using whatever report it wrote\n") || !strings.Contains(out, tsLamps) {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
}

func TestAStrykerThatWritesNoReportHasNoneReadOfTheRunBefore(t *testing.T) {
	const gone = "umlv: the mutation tool wrote no mutation report, so the one before it is removed\n"
	for _, c := range []struct{ name, script, said string }{
		// where the tests fail, Stryker stops before any mutant, with the report of its last run still there
		{"the tests fail", "exit 1", "umlv: the mutation tool exited with code 1; using whatever report it wrote\n" + gone +
			"umlv: no mutation report at %s. " + strykerNeeds},
		// why there is none has been said, and it is not that the tests fail
		{"its report is told another place", "true",
			"umlv: Stryker wrote no reports/mutation/mutation.json, and umlv reads its report only there: its jsonReporter.fileName setting puts it elsewhere\n" + gone + "%.0s"},
	} {
		dir := copySample(t, "typescript")
		stryker(t, dir, strykerWrites(t))
		scan(t, dir, "--mutate")
		before, _ := os.ReadFile(filepath.Join(dir, theirReport))
		npx(t, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		want := runsStryker + fmt.Sprintf(c.said, filepath.Join(dir, filepath.FromSlash(tsReport)))
		if !strings.HasSuffix(errOut, want) || strings.Contains(out, "mutants") || p.Mutation != nil || there(dir, tsReport) {
			t.Errorf("%s: summary %q, stderr %q, mutation %+v", c.name, out, errOut, p.Mutation)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, theirReport)); len(before) == 0 || string(after) != string(before) {
			t.Errorf("%s: Stryker's own report was touched", c.name)
		}
	}
}

func TestAStrykerReportOfSomeLinesOfAFileIsRefused(t *testing.T) {
	dir := copySample(t, "typescript")
	const part = `mkdir -p reports/mutation && echo '{"schemaVersion": "1.0", "config": {"mutate": ["src/pricing.ts:1-4"]}, "files": {"src/pricing.ts": {"mutants": [{"status": "Killed", "location": {"start": {"line": 3}}}]}}}' > reports/mutation/mutation.json`
	stryker(t, dir, part)
	out, errOut, p := scan(t, dir, "--mutate")
	const refused = "umlv: could not read the mutation report: it is of a run that Stryker's mutate setting kept to a part of a file (src/pricing.ts:1-4), and a lamp is read from all of its mutants\n"
	if !strings.HasSuffix(errOut, refused) || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
}

func TestMutateWithoutStrykerSaysHowToSetItUp(t *testing.T) {
	dir := copySample(t, "typescript")
	stryker(t, dir, strykerWrites(t))
	scan(t, dir, "--mutate") // an older report is in place
	if err := os.RemoveAll(filepath.Join(dir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	// npx is there, and would offer to fetch a package called stryker: it is not asked
	npx(t, "echo 'npx was run' >&2; exit 9")
	out, errOut, p := scan(t, dir, "--mutate")
	const missing = "umlv: stryker is not installed or not on PATH; set it up in the repo with `npm init stryker@latest`, which installs it with the plugin for the repo's test runner\n"
	if errOut != runsStryker+missing || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
	// the older report is kept, for Stryker never ran: the scans after read it as before
	if out, errOut, p = scan(t, dir); !strings.Contains(out, tsLamps) || errOut != "" || !p.Mutation.StaleKnown {
		t.Fatalf("read again: summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
}
