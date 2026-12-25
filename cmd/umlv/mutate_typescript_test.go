package main

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

// stryker puts a stand-in for Stryker among the packages of the repo in
// dir: its program, which node runs as umlv has it run, does what the
// script says in the folder umlv runs it in. No test needs Stryker
// installed.
func stryker(t *testing.T, dir, script string) {
	t.Helper()
	const program = `const { spawnSync } = require('node:child_process')
const args = process.argv.slice(2).join(' ')
if (args !== 'run --reporters json,progress --cleanTempDir always') {
  console.error('not as Stryker is run: ' + args)
  process.exit(2)
}
const ran = spawnSync('sh', ['-c', %s], { stdio: 'inherit' })
process.exit(ran.status === null ? 1 : ran.status)
`
	files(t, dir, map[string]string{
		strykerProgram: fmt.Sprintf(program, strconv.Quote(script)),
		"node_modules/@stryker-mutator/core/package.json": `{"name": "@stryker-mutator/core", "bin": {"stryker": "./bin/stryker.js"}}`,
	})
}

const strykerProgram = "node_modules/@stryker-mutator/core/bin/stryker.js"

// strykerWrites is a script that writes, where Stryker writes its report,
// the one Stryker 10.2 wrote of the TypeScript sample. Each run's is a
// space longer than the one before, so that one is told from another on a
// disk that keeps the time of a writing to the second.
func strykerWrites(t *testing.T) string {
	t.Helper()
	report, err := filepath.Abs("../../internal/lang/typescript/testdata/mutation.json")
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf(`mkdir -p reports/mutation && runs="$(cat reports/runs 2>/dev/null || true) " && printf '%%s' "$runs" > reports/runs &&
		cp '%s' reports/mutation/mutation.json && cat reports/runs >> reports/mutation/mutation.json`, report)
}

const (
	runsStryker  = "umlv: running node " + strykerProgram + " run --reporters json,progress --cleanTempDir always\n"
	strykerNeeds = "TypeScript's and JavaScript's mutants are made by Stryker (7 or later), which needs the repo's tests to pass, and its JSON report left where it writes it (no jsonReporter.fileName).\n"
	tsLamps      = "mutants: 3 red, 1 amber, 1 green, 0 unlit"
	tsReport     = ".umlv/raw/typescript.mutants.json"
	theirReport  = "reports/mutation/mutation.json"
)

func TestMutateRunsStrykerOnATypeScriptRepoAndLightsTheSecondLamps(t *testing.T) {
	dir := copySample(t, "typescript")
	// it runs in the source's folder, with the programs of the repo's packages on PATH, as npx has them
	stryker(t, dir, "[ -f package.json ] || { echo 'not run in the source' >&2; exit 3; }\n"+
		`case "$PATH" in "$PWD/node_modules/.bin:"*) ;; *) echo "the packages' programs are not first on PATH: $PATH" >&2; exit 4 ;; esac`+"\n"+strykerWrites(t))
	out, errOut, p := scan(t, dir, "--mutate")
	if errOut != runsStryker || !strings.Contains(out, tsLamps) {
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

	// a run after has its own report read, and a plain scan reads that without Stryker
	if out, errOut, _ = scan(t, dir, "--mutate"); errOut != runsStryker || !strings.Contains(out, tsLamps) {
		t.Fatalf("a second run: summary %q, stderr %q", out, errOut)
	}
	stryker(t, dir, "echo 'run by a plain scan' >&2; exit 9")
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
		{"it ends well and writes none where umlv reads it", "true",
			"umlv: Stryker wrote no reports/mutation/mutation.json in this run, and umlv reads its report only there: its jsonReporter.fileName setting puts the report elsewhere, " +
				"and it writes none of a dry run (dryRunOnly) or of a run that finds no tests (allowEmpty)\n" + gone + "%.0s"},
	} {
		dir := copySample(t, "typescript")
		stryker(t, dir, strykerWrites(t))
		scan(t, dir, "--mutate")
		before, _ := os.ReadFile(filepath.Join(dir, theirReport))
		stryker(t, dir, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		want := runsStryker + fmt.Sprintf(c.said, filepath.Join(dir, filepath.FromSlash(tsReport)))
		if errOut != want || strings.Contains(out, "mutants") || p.Mutation != nil || there(dir, tsReport) {
			t.Errorf("%s: summary %q, stderr %q, mutation %+v", c.name, out, errOut, p.Mutation)
		}
		if after, _ := os.ReadFile(filepath.Join(dir, theirReport)); len(before) == 0 || string(after) != string(before) {
			t.Errorf("%s: Stryker's own report was touched", c.name)
		}
	}
}

func TestStrykerAmongAWorkspacesPackagesMutatesAProjectBelowIt(t *testing.T) {
	shop := copyTree(t, "../../internal/lang/typescript/testdata/shop", "my repo/packages/shop")
	dir := filepath.Dir(filepath.Dir(shop))
	// the workspace keeps its packages in its own folder, and the project has none
	stryker(t, dir, "[ -f package.json ] && [ -d src/cart ] || { echo 'not run in the source' >&2; exit 3; }\n"+strykerWrites(t))
	out, errOut, p := scan(t, dir, "--mutate")
	runs := "umlv: running node " + filepath.Join("..", "..", filepath.FromSlash(strykerProgram)) + " run --reporters json,progress --cleanTempDir always in packages/shop\n"
	if errOut != runs || !strings.Contains(out, tsLamps) {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	if !there(dir, ".umlv/raw/packages/shop/typescript.mutants.json") || !there(shop, theirReport) || there(shop, ".umlv") {
		t.Fatal("the report is not kept in the repo's own folder, or Stryker's is not where it ran")
	}
	for _, m := range p.Modules {
		if m.ID == "packages/shop/src/cart/basket.ts" && !reflect.DeepEqual(m.Mutation, lamp(facts.Amber, 6, 2, 0)) {
			t.Errorf("%s: second lamp = %+v", m.ID, m.Mutation)
		}
	}
}

func TestAStrykerReportOfSomeLinesOfAFileIsRefused(t *testing.T) {
	dir := copySample(t, "typescript")
	const part = `mkdir -p reports/mutation && echo '{"schemaVersion": "1.0", "config": {"mutate": ["src/pricing.ts:1-4"]}, "files": {"src/pricing.ts": {"mutants": [{"status": "Killed", "location": {"start": {"line": 3}}}]}}}' > reports/mutation/mutation.json`
	stryker(t, dir, part)
	out, errOut, p := scan(t, dir, "--mutate")
	const refused = "umlv: could not read the mutation report: it is of a run whose mutate setting names some lines of a file (src/pricing.ts:1-4), and a lamp is read from all of a file's mutants\n"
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
	out, errOut, p := scan(t, dir, "--mutate")
	const missing = "umlv: stryker is not installed or not on PATH; run `npm install` if the repo's package.json lists @stryker-mutator/core; " +
		"otherwise set it up in the repo with `npm init stryker@latest`, which installs it with the plugin for the repo's test runner\n"
	if errOut != runsStryker+missing || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
	// the older report is kept, for Stryker never ran: the scans after read it as before
	if out, errOut, p = scan(t, dir); !strings.Contains(out, tsLamps) || errOut != "" || !p.Mutation.StaleKnown {
		t.Fatalf("read again: summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
}
