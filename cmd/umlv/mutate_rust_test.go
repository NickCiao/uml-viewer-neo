package main

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

// cargoMutants puts a cargo-mutants first on PATH, in place of the real
// one, which no test needs installed, and with it a cargo that runs it for
// `cargo mutants`, as Cargo does, and is the real one for all else, which
// the scan needs. It does what the script says: $OUT is the folder umlv
// told it to make its mutants.out in. Asked for its version, it is the
// one the outcomes in testdata were written by.
func cargoMutants(t *testing.T, script string) { cargoMutantsOf(t, "27.1.0", script) }

// cargoMutantsOf is cargoMutants for a cargo-mutants of the version given.
func cargoMutantsOf(t *testing.T, version, script string) {
	t.Helper()
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("no cargo to read the Rust package with")
	}
	bin := t.TempDir()
	asRun := "[ \"$*\" = 'mutants --version' ] && { echo 'cargo-mutants " + version + "'; exit 0; }\n" +
		"[ \"$1\" = mutants ] && [ \"$2\" = --workspace ] && [ \"$3\" = --output ] && [ $# = 4 ] || { echo \"not as cargo-mutants is run: $*\" >&2; exit 1; }\nOUT=\"$4\"\n"
	for name, text := range map[string]string{
		"cargo-mutants": asRun + script + "\n",
		"cargo":         fmt.Sprintf("[ \"$1\" = mutants ] && exec \"$(dirname \"$0\")/cargo-mutants\" \"$@\"\nexec '%s' \"$@\"\n", cargo),
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// rustOutcomes is what cargo-mutants wrote of the Rust sample, by its full
// path.
func rustOutcomes(t *testing.T, name string) string {
	t.Helper()
	file, err := filepath.Abs(filepath.Join("../../internal/lang/rust/testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return file
}

// outcomes is a script that writes its mutants.out as cargo-mutants does:
// the outcomes, and a log and a list beside them.
func outcomes(from string) string {
	return fmt.Sprintf("mkdir -p \"$OUT/mutants.out/log\" && cp '%s' \"$OUT/mutants.out/outcomes.json\" && echo built > \"$OUT/mutants.out/log/baseline.log\" && echo '[]' > \"$OUT/mutants.out/mutants.json\"", from)
}

// outcomesOf is a script that writes outcomes of a run that reached its
// end, of the mutants given, each as "<file>:<line> <summary>".
func outcomesOf(mutants ...string) string {
	list := []string{`{"scenario": "Baseline", "summary": "Success"}`}
	for _, m := range mutants {
		at, summary, _ := strings.Cut(m, " ")
		file, line, _ := strings.Cut(at, ":")
		list = append(list, fmt.Sprintf(`{"scenario": {"Mutant": {"file": %q, "span": {"start": {"line": %s}}}}, "summary": %q}`, file, line, summary))
	}
	return fmt.Sprintf("mkdir -p \"$OUT/mutants.out\" && cat > \"$OUT/mutants.out/outcomes.json\" <<'END'\n{\"cargo_mutants_version\": \"27.1.0\", \"end_time\": \"2026-12-25T22:50:31Z\", \"outcomes\": [%s]}\nEND", strings.Join(list, ", "))
}

const (
	runsCargoMutants = "umlv: running cargo mutants --workspace --output {reportdir}\n"
	rustNeeds        = "Rust's mutants are made by cargo-mutants (26 or later), which needs the workspace to build and its tests to pass in a copy of its folder.\n"
	rustLamps        = "mutants: 6 red, 1 amber, 0 green, 1 unlit"
	rustReport       = ".umlv/raw/rust.mutants.json"
	noRustReport     = "umlv: the mutation tool wrote no mutation report, so the one before it is removed\n"
)

// calledIn is the paths under dir of everything with that name.
func calledIn(t *testing.T, dir, name string) []string {
	t.Helper()
	var found []string
	filepath.WalkDir(dir, func(file string, entry fs.DirEntry, err error) error {
		if err == nil && entry.Name() == name {
			found = append(found, file)
		}
		return nil
	})
	return found
}

func TestMutateRunsCargoMutantsOnARustRepoAndLightsTheSecondLamps(t *testing.T) {
	dir := copySample(t, "rust")
	// a mutant timed out, so cargo-mutants ends with 3: that is what it found, and no failure
	cargoMutants(t, "[ -f Cargo.toml ] || { echo 'not run in the source' >&2; exit 1; }\n"+outcomes(rustOutcomes(t, "outcomes.json"))+"\nexit 3")
	out, errOut, p := scan(t, dir, "--mutate")
	const timedOut = "umlv: the mutation tool could not judge 1 of the rust mutants, as when its tests time out; it is counted neither way\n"
	if errOut != runsCargoMutants+timedOut || !strings.Contains(out, rustLamps) {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	want := map[string]*facts.Mutation{
		"src/cart/basket.rs": lamp(facts.Red, 6, 11, 0),
		"src/cart/mod.rs":    lamp(facts.Red, 4, 5, 0),
		"src/checkout.rs":    lamp(facts.Red, 8, 8, 0), // and one that timed out, which is in neither count
		"src/cli.rs":         lamp(facts.Red, 0, 1, 0),
		"src/lib.rs":         nil, // its one mutant does not build
		"src/main.rs":        lamp(facts.Red, 0, 1, 0),
		"src/money.rs":       lamp(facts.Amber, 3, 2, 0),
		"src/pricing.rs":     lamp(facts.Red, 0, 15, 0),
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
		"Money::add": {Killed: 2}, "Money::cents": {Survived: 2}, "Till::ring": {Killed: 6, Survived: 3}, "open": nil, "Till::new": nil,
	} {
		if !reflect.DeepEqual(functions[name], mutants) {
			t.Errorf("%s: mutants = %+v, want %+v", name, functions[name], mutants)
		}
	}
	// the report is cargo-mutants' outcomes as it wrote them, and nothing else of its folder is kept anywhere
	theirs, _ := os.ReadFile(rustOutcomes(t, "outcomes.json"))
	if report, err := os.ReadFile(filepath.Join(dir, rustReport)); err != nil || !bytes.Equal(report, theirs) || !there(dir, ".umlv/raw/rust.mutated.json") {
		t.Fatalf("the report: %v", err)
	}
	if found := append(calledIn(t, dir, "mutants.out"), calledIn(t, dir, "baseline.log")...); len(found) != 0 {
		t.Fatalf("left in the repo: %v", found)
	}
	if entries, _ := os.ReadDir(filepath.Join(dir, ".umlv", "running")); len(entries) != 0 {
		t.Fatalf("left of the run: %v", entries)
	}

	// a plain scan reads the report without cargo-mutants
	cargoMutants(t, "echo 'run by a plain scan' >&2; exit 9")
	if out, errOut, p = scan(t, dir); !strings.Contains(out, rustLamps) || errOut != "" || len(p.Modules) != 8 {
		t.Fatalf("a plain scan: summary %q, stderr %q, %d modules", out, errOut, len(p.Modules))
	}
	add(t, dir, "src/money.rs", "\n// more\n")
	const stale = "umlv: 1 file has changed since the mutation tool last ran, so the mutants of its functions are not counted: src/money.rs. Run umlv --mutate to measure them again.\n"
	if out, errOut, _ = scan(t, dir); !strings.Contains(errOut, stale) || !strings.Contains(out, "mutants: 6 red, 0 amber, 0 green, 2 unlit") {
		t.Fatalf("with money.rs changed: summary %q, stderr %q", out, errOut)
	}
}

func TestHowCargoMutantsEndsSaysWhatItFoundOrThatItFailed(t *testing.T) {
	missed := outcomesOf("src/money.rs:16 CaughtMutant", "src/money.rs:16 MissedMutant")
	for _, c := range []struct {
		name, script, said string
		lit                bool
	}{
		{"every mutant caught", missed, "", true},
		{"a mutant missed", missed + "\nexit 2", "", true},
		{"a mutant timed out", missed + "\nexit 3", "", true},
		// under no setting of the repo's does it end otherwise with its outcomes whole: but what it wrote is what is read
		{"an error of its own, with its outcomes whole", missed + "\nexit 70", "umlv: the mutation tool exited with code 70; using whatever report it wrote\n", true},
		{"the tests fail as they are", `mkdir -p "$OUT/mutants.out" && echo '{"cargo_mutants_version": "27.1.0", "end_time": "t", "outcomes": [{"scenario": "Baseline", "summary": "Failure"}]}' > "$OUT/mutants.out/outcomes.json"; exit 4`,
			"umlv: the mutation tool exited with code 4; using whatever report it wrote\n" +
				"umlv: could not read the mutation report: it is of a run in which the build or the tests failed, or the tests hung, with no mutant in the code, so no mutant was tried\n", false},
		// its outcomes are written again as each mutant ends: one that is killed leaves those of the mutants so far
		{"killed part way", `mkdir -p "$OUT/mutants.out" && echo '{"cargo_mutants_version": "27.1.0", "end_time": null, "outcomes": [{"scenario": "Baseline", "summary": "Success"}]}' > "$OUT/mutants.out/outcomes.json"; kill -9 $$`,
			"umlv: could not read the mutation report: it is of a run that did not reach its end, and a lamp is read from all the mutants\n", false},
	} {
		dir := copySample(t, "rust")
		cargoMutants(t, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		if !strings.HasPrefix(errOut, runsCargoMutants) || !strings.HasSuffix(errOut, c.said) || (c.said == "" && errOut != runsCargoMutants) {
			t.Errorf("%s: stderr %q", c.name, errOut)
		}
		if lit := strings.Contains(out, "mutants: 1 red, 0 amber, 0 green, 7 unlit"); lit != c.lit || (p.Mutation != nil) != c.lit {
			t.Errorf("%s: summary %q, mutation %+v", c.name, out, p.Mutation)
		}
		// a report that is refused has said what is the matter with it: what the tool needs is for one that wrote none
		if strings.Contains(errOut, "cargo-mutants (26 or later)") || !there(dir, rustReport) {
			t.Errorf("%s: stderr %q, report there: %v", c.name, errOut, there(dir, rustReport))
		}
	}
}

func TestACargoMutantsThatWritesNoOutcomesHasNoneReadOfTheRunBefore(t *testing.T) {
	for _, c := range []struct{ name, script, want string }{
		// it makes its folder and its list of mutants, which is empty, and ends well
		{"nothing to mutate", `mkdir -p "$OUT/mutants.out/log" && echo '[]' > "$OUT/mutants.out/mutants.json"`,
			"umlv: cargo-mutants wrote no outcomes, as it does when it finds no mutant to try: the examine and exclude settings of the repo's .cargo/mutants.toml can leave it none\n" + noRustReport},
		{"the repo's settings cannot be read", "echo 'Error: parse toml' >&2; exit 1",
			"umlv: the mutation tool exited with code 1; using whatever report it wrote\n" + noRustReport + "umlv: no mutation report at "},
		// the code that tells of a mutant missed tells of none without the outcomes: it is of a failure, as any other
		{"it ends as if a mutant were missed, with no outcomes", "echo 'error: unexpected argument' >&2; exit 2",
			"umlv: the mutation tool exited with code 2; using whatever report it wrote\n" + noRustReport + "umlv: no mutation report at "},
	} {
		dir := copySample(t, "rust")
		cargoMutants(t, outcomes(rustOutcomes(t, "outcomes.json")))
		scan(t, dir, "--mutate") // a report of an earlier run is in place
		cargoMutants(t, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		if !strings.HasPrefix(errOut, runsCargoMutants) || !strings.Contains(errOut, c.want) || strings.Contains(out, "mutants") || p.Mutation != nil || there(dir, rustReport) {
			t.Errorf("%s: summary %q, stderr %q, mutation %+v", c.name, out, errOut, p.Mutation)
		}
		// what the tool needs is said of one that failed, and not of one that said why it has no outcomes
		if failed := strings.Contains(c.script, "exit "); strings.HasSuffix(errOut, ". "+rustNeeds) != failed {
			t.Errorf("%s: stderr %q", c.name, errOut)
		}
		if found := calledIn(t, dir, "mutants.out"); len(found) != 0 {
			t.Errorf("%s: left in the repo: %v", c.name, found)
		}
	}
}

func TestARustPackageBelowItsWorkspaceHasItsOwnMutantsCounted(t *testing.T) {
	ws := filepath.Join(t.TempDir(), "my workspace")
	pkg := "[package]\nname = %q\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	files(t, ws, map[string]string{
		"Cargo.toml":   "[workspace]\nmembers = [\"a\", \"b\"]\nresolver = \"2\"\n",
		"a/Cargo.toml": fmt.Sprintf(pkg, "a"),
		"a/src/lib.rs": "pub fn double(n: u32) -> u32 {\n    n * 2\n}\n",
		"b/Cargo.toml": fmt.Sprintf(pkg, "b"),
		"b/src/lib.rs": "pub fn is_big(n: u32) -> bool {\n    n > 100\n}\n",
	})
	// cargo-mutants names each file from the root of the workspace, and --workspace has it mutate every package
	cargoMutants(t, "[ -f Cargo.toml ] || { echo 'not run in the source' >&2; exit 1; }\n"+outcomes(rustOutcomes(t, "outcomes.below.json"))+"\nexit 2")
	out, errOut, p := scan(t, filepath.Join(ws, "a"), "--mutate")
	if errOut != runsCargoMutants || !strings.Contains(out, "mutants: 0 red, 0 amber, 1 green, 0 unlit") {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	if len(p.Modules) != 1 || !reflect.DeepEqual(p.Modules[0].Mutation, lamp(facts.Green, 4, 0, 0)) || p.Modules[0].ID != "src/lib.rs" {
		t.Fatalf("modules = %+v", p.Modules)
	}
	// from the root of the workspace the same outcomes are of both packages
	out, errOut, p = scan(t, ws, "--mutate")
	if errOut != runsCargoMutants || !strings.Contains(out, "mutants: 1 red, 0 amber, 1 green, 0 unlit") || len(p.Modules) != 2 {
		t.Fatalf("from the root: summary %q, stderr %q, modules %+v", out, errOut, p.Modules)
	}
}

func TestARustSourceInASubFolderIsMutatedThereAndNothingIsLeftInIt(t *testing.T) {
	shop := copyTree(t, "../../internal/lang/rust/testdata/shop", "my repo/tools/shop")
	dir := filepath.Dir(filepath.Dir(shop))
	files(t, dir, map[string]string{".umlv/policy.toml": "[[sources]]\nlang = \"rust\"\nroot = \"tools/shop\"\n"})
	cargoMutants(t, "[ -f Cargo.toml ] || { echo 'not run in the source' >&2; exit 1; }\n"+outcomes(rustOutcomes(t, "outcomes.json"))+"\nexit 3")
	out, errOut, p := scan(t, dir, "--mutate")
	if !strings.HasPrefix(errOut, "umlv: running cargo mutants --workspace --output {reportdir} in tools/shop\n") || !strings.Contains(out, rustLamps) {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	if !there(dir, ".umlv/raw/tools/shop/rust.mutants.json") || there(shop, ".umlv") || len(calledIn(t, dir, "mutants.out")) != 0 {
		t.Fatalf("the report is not in the repo's own folder, or something is left in the source's: %v", calledIn(t, dir, "mutants.out"))
	}
	// the report tells its files from the source's folder, and the page from the repo's
	for _, m := range p.Modules {
		if m.ID == "tools/shop/src/money.rs" && reflect.DeepEqual(m.Mutation, lamp(facts.Amber, 3, 2, 0)) {
			return
		}
	}
	t.Fatalf("modules = %+v", p.Modules)
}

func TestMutateWithoutCargoMutantsSaysHowToInstallIt(t *testing.T) {
	cargo, _ := exec.LookPath("cargo") // the real one, before a stand-in is put in front of it
	dir := copySample(t, "rust")
	cargoMutants(t, outcomes(rustOutcomes(t, "outcomes.json")))
	scan(t, dir, "--mutate") // an older report is in place
	// a PATH with Cargo on it, which the scan needs, and nothing else: and nothing among Cargo's own programs
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "cargo"), []byte(fmt.Sprintf("#!/bin/sh\nexec '%s' \"$@\"\n", cargo)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Setenv("CARGO_HOME", t.TempDir())
	out, errOut, p := scan(t, dir, "--mutate")
	const missing = "umlv: cargo-mutants is not installed or not on PATH; install it with `cargo install --locked cargo-mutants`\n"
	// Cargo is asked for its cargo-mutants and says it has none: no run is made, and the older report is not read
	if errOut != runsCargoMutants+missing || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
	// it is kept all the same, for the tool never ran: the scans after read it as before
	if out, errOut, _ = scan(t, dir); !strings.Contains(out, rustLamps) || errOut != "" {
		t.Fatalf("read again: summary %q, stderr %q", out, errOut)
	}
}

func TestWhatIsAgainstARunOfCargoMutantsIsSaidBeforeItAndNothingIsRun(t *testing.T) {
	const (
		tooOld = "umlv: cargo-mutants 25.3.1 is installed, and umlv reads what 26.0 and later write: upgrade it with `cargo install --locked cargo-mutants`\n"
		named  = "umlv: the examine_re setting in the repo's .cargo/mutants.toml keeps cargo-mutants to the mutants it names, and a lamp is read from all the mutants: no run is made while it is set\n"
	)
	for _, c := range []struct{ name, version, settings, said string }{
		// its outcomes would not say whether the run reached its end, which a run of hours would find out at its end
		{"a cargo-mutants older than umlv reads", "25.3.1", "", tooOld},
		// a run kept to the mutants a pattern names would light a lamp on the word of those few
		{"settings that keep a run to the mutants they name", "27.1.0", "examine_re = ['src/money\\.rs:16']\n", named},
	} {
		dir := copySample(t, "rust")
		cargoMutants(t, outcomes(rustOutcomes(t, "outcomes.json")))
		scan(t, dir, "--mutate") // an older report is in place
		before, err := os.ReadFile(filepath.Join(dir, rustReport))
		if err != nil {
			t.Fatal(err)
		}
		if c.settings != "" {
			if err := os.MkdirAll(filepath.Join(dir, ".cargo"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".cargo", "mutants.toml"), []byte(c.settings), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		ran := filepath.Join(t.TempDir(), "ran.txt")
		cargoMutantsOf(t, c.version, "echo ran > '"+ran+"'; "+outcomesOf("src/money.rs:16 CaughtMutant"))
		out, errOut, p := scan(t, dir, "--mutate")
		if errOut != runsCargoMutants+c.said || strings.Contains(out, "mutants") || p.Mutation != nil {
			t.Errorf("%s: summary %q, stderr %q, mutation %+v", c.name, out, errOut, p.Mutation)
		}
		// nothing was found out: no run was made, and the older report is kept as it was
		after, _ := os.ReadFile(filepath.Join(dir, rustReport))
		if _, err := os.Stat(ran); err == nil || !bytes.Equal(after, before) {
			t.Errorf("%s: ran: %v, report kept: %v", c.name, err == nil, bytes.Equal(after, before))
		}
		// the scans after read it as before
		if out, errOut, _ = scan(t, dir); !strings.Contains(out, rustLamps) || errOut != "" {
			t.Errorf("%s: read again: summary %q, stderr %q", c.name, out, errOut)
		}
	}
}
