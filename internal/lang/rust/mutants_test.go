package rust

import (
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

// onPath makes PATH the one folder, with the programs named in it, and
// Cargo's home a folder with nothing in it.
func onPath(t *testing.T, programs ...string) (bin, home string) {
	t.Helper()
	bin, home = t.TempDir(), t.TempDir()
	for _, name := range programs {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("CARGO_HOME", home)
	return bin, home
}

func TestTheMutationCommandRunsCargoMutantsOverTheWorkspaceIntoTheRunsOwnFolder(t *testing.T) {
	onPath(t, "cargo-mutants")
	c := Lang.Mutate("")
	if got := strings.Join(c.Args, " "); got != "cargo mutants --workspace --output {reportdir}" || c.Report != ".umlv/raw/rust.mutants.json" {
		t.Fatalf("command = %+v", c)
	}
	// a mutant that was missed, and one that timed out, are what it found; anything else it ends with is a failure
	if !reflect.DeepEqual(c.Verdict, []int{2, 3}) || c.Gather == nil || c.Missing != "" || c.Note != "" || len(c.Env) != 0 {
		t.Fatalf("command = %+v", c)
	}
	if !strings.Contains(Lang.MutateHint, "cargo-mutants (26 or later)") || !strings.Contains(Lang.MutateHint, "tests to pass") {
		t.Fatalf("hint = %q", Lang.MutateHint)
	}
}

func TestCargoMutantsIsMissingWhereCargoWouldNotFindIt(t *testing.T) {
	// Cargo looks among the programs it installed, and then on PATH
	_, home := onPath(t)
	if c := Lang.Mutate(""); c.Missing != "cargo-mutants" {
		t.Fatalf("with it nowhere: %+v", c)
	}
	if err := os.MkdirAll(filepath.Join(home, "bin", "cargo-mutants"), 0o755); err != nil {
		t.Fatal(err)
	}
	if c := Lang.Mutate(""); c.Missing != "cargo-mutants" {
		t.Fatalf("with a folder of its name: %+v", c)
	}
	for _, name := range []string{"cargo-mutants", "cargo-mutants.exe"} {
		_, home = onPath(t)
		if err := os.MkdirAll(filepath.Join(home, "bin"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "bin", name), nil, 0o755); err != nil {
			t.Fatal(err)
		}
		if c := Lang.Mutate(""); c.Missing != "" {
			t.Fatalf("with %s among Cargo's programs: %+v", name, c)
		}
	}
	// Cargo's home is .cargo in the person's own, unless they say otherwise
	onPath(t)
	user := t.TempDir()
	t.Setenv("CARGO_HOME", "")
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	if c := Lang.Mutate(""); c.Missing != "cargo-mutants" {
		t.Fatalf("with nothing in the person's home: %+v", c)
	}
	if err := os.MkdirAll(filepath.Join(user, ".cargo", "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(user, ".cargo", "bin", "cargo-mutants"), nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if c := Lang.Mutate(""); c.Missing != "" {
		t.Fatalf("with it in the person's .cargo: %+v", c)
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
	// a path as Windows writes it is the same file
	got, err := ReadMutants([]byte(run(ended, mutantAt(`src\cart\mod.rs`, 3, "CaughtMutant"))), "")
	if err != nil || len(got.Mutants) != 1 || got.Mutants[0].File != "src/cart/mod.rs" {
		t.Fatalf("a Windows path: %+v, err %v", got, err)
	}
	if got, err = ReadMutants([]byte(run(ended, mutantAt(`pkg\src\lib.rs`, 3, "CaughtMutant"))), "pkg"); err != nil || len(got.Mutants) != 1 || got.Mutants[0].File != "src/lib.rs" {
		t.Fatalf("a Windows path below the workspace: %+v, err %v", got, err)
	}
	// a run with no mutant that built has none, and that is no error
	if got, err = ReadMutants([]byte(run(ended)), ""); err != nil || !reflect.DeepEqual(got, metrics.Mutations{}) {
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
			"it is of a run in which the tests failed or hung with no mutant in the code, so no mutant was tried"},
		{"the tests hang as they are", `{"cargo_mutants_version": "27.1.0", ` + ended + `, "outcomes": [{"scenario": "Baseline", "summary": "Timeout"}]}`,
			"it is of a run in which the tests failed or hung with no mutant in the code, so no mutant was tried"},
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
	// a package alone is its own workspace; and where Cargo cannot say, the folder is taken for the root
	for dir, want := range map[string]string{"": "", "a": "a", "tools/b": "tools/b", "tools": "tools", "alone": "", "nowhere at all": ""} {
		if got := belowWorkspace(filepath.Join(ws, filepath.FromSlash(dir))); got != want {
			t.Errorf("%q is %q below its workspace, want %q", dir, got, want)
		}
	}
	// a folder reached through a link is where it really is
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(filepath.Join(ws, "tools", "b"), link); err == nil {
		if got := belowWorkspace(link); got != "tools/b" {
			t.Errorf("through a link: %q", got)
		}
	}
	// a package can name a workspace that starts beside it: cargo-mutants mutates none such, so no file
	// of the outcomes is in its folder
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
	if got := belowWorkspace(filepath.Join(far, "beside")); got != "../beside" {
		t.Errorf("a package beside its workspace is %q below it", got)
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
