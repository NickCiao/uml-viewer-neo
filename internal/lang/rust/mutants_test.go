package rust

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// testdata/outcomes.json is what cargo-mutants 27.1.0 wrote of the sample
// when umlv ran it: 71 mutants, of which 21 were caught, 43 missed, 6 did
// not build and 1 timed out. testdata/outcomes.below.json is what it wrote
// from a package "a" of a workspace that has a package "b" beside it.
func outcomesOf(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// aCargo puts a cargo first on PATH that answers as the script says, in
// place of the real one: $1 is what it is asked.
func aCargo(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "cargo"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestTheMutationCommandRunsCargoMutantsOverTheWorkspaceIntoTheRunsOwnFolder(t *testing.T) {
	c := Lang.Mutate("")
	if got := strings.Join(c.Args, " "); got != "cargo mutants --workspace --output {reportdir}" || c.Report != ".umlv/raw/rust.mutants.json" {
		t.Fatalf("command = %+v", c)
	}
	// a mutant that was missed, and one that timed out, are what it found; anything else it ends with is a failure.
	// What there is against a run is asked as one begins, of Cargo, and not as the command is made
	if !reflect.DeepEqual(c.Verdict, []int{2, 3}) || c.Gather == nil || c.Ready == nil || c.Missing != "" || c.Note != "" || len(c.Env) != 0 {
		t.Fatalf("command = %+v", c)
	}
	if !strings.Contains(Lang.MutateHint, "cargo-mutants (26 or later)") || !strings.Contains(Lang.MutateHint, "to build and its tests to pass in a copy") {
		t.Fatalf("hint = %q", Lang.MutateHint)
	}
}

func TestCargoIsAskedForItsCargoMutantsBeforeARun(t *testing.T) {
	dir := t.TempDir()
	ready := Lang.Mutate("").Ready
	// Cargo's own word is what says it has none: where it looks for one is its own affair
	aCargo(t, "echo 'error: no such command: `mutants`' >&2; echo >&2; echo 'help: view all installed commands with `cargo --list`' >&2; exit 101")
	var missing *facts.MissingToolError
	if err := ready(dir); !errors.As(err, &missing) || missing.Tool != "cargo-mutants" {
		t.Fatalf("with no such command: %v", err)
	}
	// a Cargo that fails another way has not said that, and what it did say is passed on
	aCargo(t, "echo \"error: toolchain 'nightly-2020-01-01' is not installed\" >&2; exit 1")
	if err := ready(dir); err == nil || errors.As(err, &missing) || !strings.Contains(err.Error(), "cargo could not run cargo-mutants") || !strings.Contains(err.Error(), "toolchain 'nightly-2020-01-01' is not installed") {
		t.Fatalf("with a Cargo that fails: %v", err)
	}
	// one older than umlv reads is said before the run, which could take hours to find it out
	// asked as the scan asks: a look at what is installed installs nothing
	answers := "[ \"$RUSTUP_AUTO_INSTALL\" = 0 ] || { echo 'left to install a toolchain' >&2; exit 9; }\n" +
		"case \"$1\" in mutants) [ \"$2\" = --version ] && [ $# = 2 ] || exit 9; echo \"cargo-mutants $VERSION\";; locate-project) echo \"$WORKSPACE/Cargo.toml\";; *) exit 9;; esac"
	aCargo(t, answers)
	t.Setenv("WORKSPACE", dir)
	for version, want := range map[string]string{
		"25.3.1": "cargo-mutants 25.3.1 is installed, and umlv reads what 26.0 and later write: upgrade it with `cargo install --locked cargo-mutants`",
		"1.0.0":  "cargo-mutants 1.0.0 is installed, and umlv reads what 26.0 and later write: upgrade it with `cargo install --locked cargo-mutants`",
		"26.0.0": "", "27.1.0": "", "100.0.0": "",
		"of no version one can tell": "", // let run: its outcomes say what they are
	} {
		t.Setenv("VERSION", version)
		if err := ready(dir); (err == nil) != (want == "") || err != nil && err.Error() != want {
			t.Errorf("with cargo-mutants %s: %v", version, err)
		}
	}
}

func TestSettingsThatKeepARunToTheMutantsTheyNameAreAgainstIt(t *testing.T) {
	// cargo-mutants reads the settings at the root of the workspace, wherever it is run
	ws := t.TempDir()
	member := filepath.Join(ws, "crates", "a")
	for _, dir := range []string{filepath.Join(ws, ".cargo"), filepath.Join(member, ".cargo")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	aCargo(t, "case \"$1\" in mutants) echo 'cargo-mutants 27.1.0';; locate-project) echo \"$WORKSPACE/Cargo.toml\";; *) exit 9;; esac")
	t.Setenv("WORKSPACE", ws)
	ready, theirs := Lang.Mutate("").Ready, filepath.Join(ws, ".cargo", "mutants.toml")
	const against = "the examine_re setting in the repo's .cargo/mutants.toml keeps cargo-mutants to the mutants it names, and a lamp is read from all the mutants: no run is made while it is set"
	for settings, want := range map[string]string{
		"examine_re = ['src/lib\\.rs:2:5']\n":                                      against,
		"timeout_multiplier = 2.0\nexamine_re = [\"replace .* -> bool\", \"x\"]\n": against,
		"examine_re = []\n":                                          "",
		"exclude_re = [\"impl Debug\"]\n":                            "", // what the repo leaves out is its choice of what is worth trying
		"examine_globs = [\"src/cart/*.rs\"]\n":                      "", // whole files: the others have no mutants
		"exclude_globs = [\"src/main.rs\"]\ntest_workspace = true\n": "",
		"":                    "",
		"examine_re = 3\n":    "", // cargo-mutants turns that down itself
		"examine_re = [\"x\"": "",
	} {
		if err := os.WriteFile(theirs, []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, dir := range []string{ws, member} {
			if err := ready(dir); (err == nil) != (want == "") || err != nil && err.Error() != want {
				t.Errorf("with %q, from %s: %v", settings, dir, err)
			}
		}
	}
	// with no settings there is nothing against it, whatever a package below the root has of its own
	if err := os.Remove(theirs); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(member, ".cargo", "mutants.toml"), []byte("examine_re = [\"x\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ready(member); err != nil {
		t.Fatalf("with settings of the package's own, which cargo-mutants does not read: %v", err)
	}
	// and where Cargo knows of no workspace, cargo-mutants is left to say so
	t.Setenv("WORKSPACE", "")
	aCargo(t, "case \"$1\" in mutants) echo 'cargo-mutants 27.1.0';; *) echo 'error: could not find `Cargo.toml`' >&2; exit 101;; esac")
	if err := ready(ws); err != nil {
		t.Fatalf("with no workspace: %v", err)
	}
}

func TestReadMutantsReadsWhatCargoMutantsWroteOfTheSample(t *testing.T) {
	report, err := ReadMutants(outcomesOf(t, "outcomes.json"), "")
	if err != nil {
		t.Fatal(err)
	}
	fates := map[metrics.Fate]int{}
	for _, m := range report.Mutants {
		fates[m.Fate]++
	}
	// the 6 that did not build are no mutants, and the 1 that timed out is not judged
	if want := map[metrics.Fate]int{metrics.Killed: 21, metrics.Survived: 43}; !reflect.DeepEqual(fates, want) || report.Unjudged != 1 || report.Skipped != 0 {
		t.Fatalf("fates = %v, unjudged %d, skipped %d", fates, report.Unjudged, report.Skipped)
	}
	// a mutant is on the line cargo-mutants changed, in the file as the workspace names it
	if first := report.Mutants[0]; first != (metrics.Mutant{File: "src/main.rs", Line: 4, Fate: metrics.Survived}) {
		t.Fatalf("first = %+v", first)
	}
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("no cargo to read the Rust package with")
	}
	scan, err := Scan("testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	got := metrics.Mutated(scan, &report)
	want := facts.Mutated{
		"src/cart/basket.rs": {"Basket::add": {Killed: 4, Survived: 5}, "Basket::parse": {Survived: 2}, "Basket::price": {Killed: 2}, "Line::total": {Survived: 4}},
		"src/cart/mod.rs":    {"limit": {Killed: 2}, "rules::max": {Killed: 2}, "rules::hidden::secret": {Survived: 5}},
		"src/checkout.rs":    {"Till::total": {Killed: 2}, "Till::ring": {Killed: 6, Survived: 3}, "pay": {Survived: 5}},
		"src/cli.rs":         {"run": {Survived: 1}},
		"src/lib.rs":         {}, // its one mutant did not build
		"src/main.rs":        {"main": {Survived: 1}},
		"src/money.rs":       {"Money::fmt": {Killed: 1}, "Money::add": {Killed: 2}, "Money::cents": {Survived: 2}},
		"src/pricing.rs":     {"Priced::label": {Survived: 3}, "Taxed::tax": {Survived: 2}, "discount": {Survived: 10}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mutated = %+v", got)
	}
}

func TestAPackageBelowItsWorkspaceHasItsOwnMutantsByItsOwnPaths(t *testing.T) {
	// cargo-mutants names a file from the root of the workspace, wherever it was run
	whole, err := ReadMutants(outcomesOf(t, "outcomes.below.json"), "")
	if err != nil || len(whole.Mutants) != 9 || whole.Mutants[0].File != "a/src/lib.rs" || whole.Mutants[8].File != "b/src/lib.rs" {
		t.Fatalf("from the workspace's root: %+v, err %v", whole, err)
	}
	own, err := ReadMutants(outcomesOf(t, "outcomes.below.json"), "a")
	if err != nil || len(own.Mutants) != 4 {
		t.Fatalf("from the package: %+v, err %v", own, err)
	}
	for _, m := range own.Mutants {
		if m != (metrics.Mutant{File: "src/lib.rs", Line: 2, Fate: metrics.Killed}) {
			t.Fatalf("mutant = %+v", m)
		}
	}
	// a folder is told from one whose name starts as it does, and one deeper has more of the path cut
	for below, want := range map[string]int{"b": 5, "a/src": 4, "": 9, "c": 0, "a/sr": 0, "a/src/lib.rs": 0} {
		if got, err := ReadMutants(outcomesOf(t, "outcomes.below.json"), below); err != nil || len(got.Mutants) != want {
			t.Errorf("below %q: %d mutants, err %v, want %d", below, len(got.Mutants), err, want)
		}
	}
	// what is outside the folder is no mutant of it, whatever became of it
	outside := run(`"end_time": "t"`, mutantAt("b/src/lib.rs", 2, "Timeout"), mutantAt("a/src/lib.rs", 2, "Timeout"))
	if got, err := ReadMutants([]byte(outside), "a"); err != nil || got.Unjudged != 1 || len(got.Mutants) != 0 {
		t.Fatalf("a mutant outside that timed out: %+v, err %v", got, err)
	}
}

// run is the outcomes.json of a run, with the fields given and the
// outcomes after the tests as they are, which passed.
func run(fields string, outcomes ...string) string {
	all := append([]string{`{"scenario": "Baseline", "summary": "Success"}`}, outcomes...)
	return `{"cargo_mutants_version": "27.1.0", ` + fields + `, "outcomes": [` + strings.Join(all, ", ") + `]}`
}

// mutantAt is the outcome of a mutant on a line of a file.
func mutantAt(file string, line int, summary string) string {
	return `{"scenario": {"Mutant": {"file": ` + quoted(file) + `, "span": {"start": {"line": ` + strconv.Itoa(line) + `, "column": 5}}}}, "summary": "` + summary + `"}`
}

func quoted(s string) string { return `"` + strings.ReplaceAll(s, `\`, `\\`) + `"` }

func TestEachWordOfCargoMutantsIsCountedAsItMeans(t *testing.T) {
	const ended = `"end_time": "2026-12-25T22:50:31Z"`
	cases := []struct {
		name, summary string
		want          metrics.Mutations
	}{
		{"caught", "CaughtMutant", metrics.Mutations{Mutants: []metrics.Mutant{{File: "src/a.rs", Line: 7, Fate: metrics.Killed}}}},
		{"missed", "MissedMutant", metrics.Mutations{Mutants: []metrics.Mutant{{File: "src/a.rs", Line: 7, Fate: metrics.Survived}}}},
		{"one that does not build", "Unviable", metrics.Mutations{}},
		{"one whose tests timed out", "Timeout", metrics.Mutations{Unjudged: 1}},
		{"a word of a later cargo-mutants", "Flaky", metrics.Mutations{Unjudged: 1}},
		{"a word that is not a mutant's", "Success", metrics.Mutations{Unjudged: 1}},
	}
	for _, c := range cases {
		got, err := ReadMutants([]byte(run(ended, mutantAt("src/a.rs", 7, c.summary))), "")
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: %+v, err %v", c.name, got, err)
		}
	}
	// a run with no mutant that built has none, and that is no error
	if got, err := ReadMutants([]byte(run(ended)), ""); err != nil || !reflect.DeepEqual(got, metrics.Mutations{}) {
		t.Fatalf("no mutants: %+v, err %v", got, err)
	}
}

func TestOutcomesALampCannotBeReadFromAreRefused(t *testing.T) {
	const ended = `"end_time": "2026-12-25T22:50:31Z"`
	caught := mutantAt("src/a.rs", 7, "CaughtMutant")
	cases := []struct{ name, report, want string }{
		{"not JSON", "ERROR interrupted", "invalid character"},
		// before 26.0 the outcomes did not say when the run ended, so one that was stopped could not be told
		{"of an older cargo-mutants", `{"outcomes": [` + caught + `], "total_mutants": 1}`,
			"it does not say which cargo-mutants wrote it, and umlv reads what 26.0 and later write"},
		// the outcomes are written again as each mutant ends: the end is there only of a run that reached it
		{"of a run that was killed", run(`"end_time": null`, caught), "it is of a run that did not reach its end, and a lamp is read from all the mutants"},
		{"with no end at all", `{"cargo_mutants_version": "27.1.0", "outcomes": [` + caught + `]}`, "it is of a run that did not reach its end, and a lamp is read from all the mutants"},
		{"the tests fail as they are", `{"cargo_mutants_version": "27.1.0", ` + ended + `, "outcomes": [{"scenario": "Baseline", "summary": "Failure"}]}`,
			"it is of a run in which the build or the tests failed, or the tests hung, with no mutant in the code, so no mutant was tried"},
		{"the tests hang as they are", `{"cargo_mutants_version": "27.1.0", ` + ended + `, "outcomes": [{"scenario": "Baseline", "summary": "Timeout"}]}`,
			"it is of a run in which the build or the tests failed, or the tests hung, with no mutant in the code, so no mutant was tried"},
		{"an outcome of something else", run(ended, `{"scenario": {"Shard": 2}, "summary": "CaughtMutant"}`),
			`it has an outcome that is of no mutant, nor of the tests as they are: {"Shard": 2}`},
		{"a mutant of no file", run(ended, mutantAt("", 12, "MissedMutant")), "it has a mutant on line 12 of a file with no name"},
	}
	for _, c := range cases {
		got, err := ReadMutants([]byte(c.report), "")
		if err == nil || !strings.Contains(err.Error(), c.want) || !reflect.DeepEqual(got, metrics.Mutations{}) {
			t.Errorf("%s: %+v, err %v", c.name, got, err)
		}
	}
	// a mutant of no file that did not build is no mutant, and nothing is the matter with it
	if got, err := ReadMutants([]byte(run(ended, mutantAt("", 12, "Unviable"))), ""); err != nil || !reflect.DeepEqual(got, metrics.Mutations{}) {
		t.Fatalf("one that did not build: %+v, err %v", got, err)
	}
}

// ran is the run's own folder as cargo-mutants leaves it, with the files
// given in its mutants.out, and where the report is to go.
func ran(t *testing.T, files map[string]string) (own, report string) {
	t.Helper()
	own = t.TempDir()
	for name, text := range files {
		file := filepath.Join(own, "mutants.out", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return own, filepath.Join(own, "rust.mutants.json")
}

// left is the names of what is in the folder.
func left(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestTheReportIsCargoMutantsOutcomesAndTheRestOfWhatItWroteIsClearedAway(t *testing.T) {
	for _, failed := range []bool{false, true} {
		own, report := ran(t, map[string]string{"outcomes.json": "the outcomes", "log/baseline.log": "a log", "diff/a.diff": "a diff", "mutants.json": "[]", "lock.json": "{}"})
		if err := Lang.Mutate("").Gather("anywhere")(report, failed); err != nil {
			t.Fatal(err)
		}
		// a run under the repo's own break threshold, or one that timed out, has its outcomes read as any other
		if got, _ := os.ReadFile(report); string(got) != "the outcomes" || !reflect.DeepEqual(left(t, own), []string{"rust.mutants.json"}) {
			t.Fatalf("failed %v: report %q, left %v", failed, got, left(t, own))
		}
	}
}

func TestACargoMutantsThatWroteNoOutcomesHasNoReport(t *testing.T) {
	// one that found nothing to mutate ends well, and writes the rest of its folder all the same
	own, report := ran(t, map[string]string{"mutants.json": "[]", "lock.json": "{}", "log/x": ""})
	err := Lang.Mutate("").Gather("anywhere")(report, false)
	if err == nil || !strings.HasPrefix(err.Error(), "cargo-mutants wrote no outcomes, as it does when it finds no mutant to try") || !strings.Contains(err.Error(), ".cargo/mutants.toml") {
		t.Fatalf("err = %v", err)
	}
	if got := left(t, own); len(got) != 0 {
		t.Fatalf("left %v", got)
	}
	// one that ended badly has said why itself: as when Cargo could not start it, and it made no folder
	for _, files := range []map[string]string{{"lock.json": "{}"}, nil} {
		own, report = ran(t, files)
		if err := Lang.Mutate("").Gather("anywhere")(report, true); err != nil {
			t.Fatalf("ended badly, with %v: %v", files, err)
		}
		if got := left(t, own); len(got) != 0 {
			t.Fatalf("ended badly, with %v: left %v", files, got)
		}
	}
	// outcomes that cannot be moved are an error, and no report
	own, report = ran(t, map[string]string{"outcomes.json/in": "a folder of that name"})
	if err := os.Mkdir(report, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(report, "kept"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Lang.Mutate("").Gather("anywhere")(report, false); err == nil || strings.Contains(err.Error(), "finds no mutant") {
		t.Fatalf("with a folder in the report's place: %v", err)
	}
}

func TestCargoSaysWhereTheWorkspaceOfAFolderStarts(t *testing.T) {
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("no cargo to ask")
	}
	ws := t.TempDir()
	pkg := "[package]\nname = %q\nversion = \"0.1.0\"\nedition = \"2021\"\n"
	for name, text := range map[string]string{
		"Cargo.toml":         "[workspace]\nmembers = [\"a\", \"tools/b\"]\nresolver = \"2\"\n",
		"a/Cargo.toml":       strings.ReplaceAll(pkg, "%q", `"a"`),
		"a/src/lib.rs":       "",
		"tools/b/Cargo.toml": strings.ReplaceAll(pkg, "%q", `"b"`),
		"tools/b/src/lib.rs": "",
		"alone/Cargo.toml":   strings.ReplaceAll(pkg, "%q", `"alone"`) + "\n[workspace]\n",
		"alone/src/lib.rs":   "",
	} {
		file := filepath.Join(ws, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// a package alone is its own workspace
	for dir, want := range map[string]string{"": "", "a": "a", "tools/b": "tools/b", "tools": "tools", "alone": ""} {
		if got, err := belowWorkspace(filepath.Join(ws, filepath.FromSlash(dir))); got != want || err != nil {
			t.Errorf("%q is %q below its workspace, err %v, want %q", dir, got, err, want)
		}
	}
	// where Cargo cannot say, nothing is read: taken for the root, a package below it would have the mutants of
	// another for its own
	for _, dir := range []string{filepath.Join(ws, "nowhere at all"), t.TempDir()} {
		got, err := Lang.ReadMutants(outcomesOf(t, "outcomes.below.json"), dir, facts.Scan{})
		if err == nil || !strings.Contains(err.Error(), "cargo did not say where the workspace starts") || len(got.Mutants) != 0 {
			t.Errorf("read from %s, which Cargo knows no workspace of: %+v, err %v", dir, got, err)
		}
	}
	// the settings cargo-mutants reads are the ones at the root, from any folder of the workspace
	if err := os.MkdirAll(filepath.Join(ws, ".cargo"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".cargo", "mutants.toml"), []byte("examine_re = [\"double\"]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for dir, kept := range map[string]bool{"": true, "a": true, "tools/b": true, "alone": false} {
		if err := named(filepath.Join(ws, filepath.FromSlash(dir))); (err != nil) != kept {
			t.Errorf("from %q, with examine_re at the root: %v", dir, err)
		}
	}
	// a folder reached through a link is where it really is
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(ws, "tools", "b"), link); err == nil {
		if got, err := belowWorkspace(link); got != "tools/b" || err != nil {
			t.Errorf("through a link: %q, err %v", got, err)
		}
	}
	// a package can be of a workspace that starts beside it. cargo-mutants cannot run such a workspace, for it
	// copies the workspace's folder alone; outcomes put there by hand name no file in the package's folder
	far := t.TempDir()
	for name, text := range map[string]string{
		"ws/Cargo.toml":      "[workspace]\nmembers = [\"a\", \"../beside\"]\nresolver = \"2\"\n",
		"ws/a/Cargo.toml":    strings.ReplaceAll(pkg, "%q", `"a"`),
		"ws/a/src/lib.rs":    "",
		"beside/Cargo.toml":  strings.ReplaceAll(pkg, "%q", `"beside"`) + "workspace = \"../ws\"\n",
		"beside/src/lib.rs":  "",
		"beside/a/src/no.rs": "",
	} {
		file := filepath.Join(far, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := belowWorkspace(filepath.Join(far, "beside")); got != "../beside" || err != nil {
		t.Errorf("a package beside its workspace is %q below it, err %v", got, err)
	}
	if got, err := Lang.ReadMutants(outcomesOf(t, "outcomes.below.json"), filepath.Join(far, "beside"), facts.Scan{}); err != nil || len(got.Mutants) != 0 {
		t.Errorf("read from a package beside its workspace: %+v, err %v", got, err)
	}
	// and the report of a package is read by it
	got, err := Lang.ReadMutants(outcomesOf(t, "outcomes.below.json"), filepath.Join(ws, "a"), facts.Scan{})
	if err != nil || len(got.Mutants) != 4 || got.Mutants[0].File != "src/lib.rs" {
		t.Fatalf("read from the package: %+v, err %v", got, err)
	}
	if got, err = Lang.ReadMutants(outcomesOf(t, "outcomes.below.json"), ws, facts.Scan{}); err != nil || len(got.Mutants) != 9 || got.Mutants[0].File != "a/src/lib.rs" {
		t.Fatalf("read from the workspace's root: %+v, err %v", got, err)
	}
}
