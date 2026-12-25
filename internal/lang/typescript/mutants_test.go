package typescript

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"uml-viewer-neo/internal/metrics"
)

// put writes files under dir, by their slash paths.
func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

const strykerIn = "node_modules/@stryker-mutator/core/package.json"

// testdata/mutation.json is what Stryker 10.2 wrote of the sample shop,
// run as umlv runs it, with its vitest runner; only the folder it names as
// the project's root is another.
func TestReadMutantsReadsAStrykerReport(t *testing.T) {
	data, err := os.ReadFile("testdata/mutation.json")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ReadMutants(data)
	if err != nil || got.Unjudged != 0 || got.Skipped != 0 {
		t.Fatalf("mutants = %+v, err = %v", got, err)
	}
	said := map[metrics.Fate]string{metrics.Killed: "killed", metrics.Survived: "survived", metrics.Uncovered: "not covered"}
	count := map[string]int{}
	for _, m := range got.Mutants {
		count[fmt.Sprintf("%s:%d %s", m.File, m.Line, said[m.Fate])]++
	}
	want := map[string]int{
		"src/cart/basket.ts:2 killed": 1, "src/cart/basket.ts:4 killed": 1, "src/cart/basket.ts:5 survived": 1,
		"src/cart/basket.ts:8 killed": 5, "src/cart/basket.ts:10 survived": 1,
		"src/checkout.ts:9 survived": 1, "src/checkout.ts:11 survived": 1, "src/checkout.ts:12 survived": 3, "src/checkout.ts:13 survived": 1,
		"src/checkout.ts:19 survived": 1, "src/checkout.ts:19 not covered": 2,
		"src/index.ts:5 not covered": 1, "src/index.ts:6 not covered": 1, "src/index.ts:7 not covered": 1,
		"src/pricing.ts:3 survived": 1, "src/pricing.ts:7 survived": 1, "src/pricing.ts:8 not covered": 1,
		"src/pricing.ts:9 not covered": 1, "src/pricing.ts:11 survived": 1,
	}
	if !reflect.DeepEqual(count, want) {
		t.Fatalf("mutants = %v", count)
	}
}

// reportOf is a Stryker report of one file's mutants, each said as
// "<line> <Status>", with the settings given as the JSON of its config.
func reportOf(config, file string, mutants ...string) []byte {
	var list []string
	for _, m := range mutants {
		line, status, _ := strings.Cut(m, " ")
		list = append(list, fmt.Sprintf(`{"status": %q, "location": {"start": {"line": %s, "column": 1}}}`, status, line))
	}
	return []byte(fmt.Sprintf(`{"schemaVersion": "1.0", "config": %s, "files": {%q: {"mutants": [%s]}}}`, config, file, strings.Join(list, ", ")))
}

func TestReadMutantsCountsEachMutantAsStrykerJudgedIt(t *testing.T) {
	got, err := ReadMutants(reportOf("{}", "src/a.ts",
		"1 Killed", "3 Survived", "4 NoCoverage",
		"2 Timeout", "5 RuntimeError", "6 SomethingNew", // could not be judged
		"7 Ignored", "8 Pending", // left untried
		"9 CompileError", // no mutant
	))
	want := metrics.Mutations{Unjudged: 3, Skipped: 2, Mutants: []metrics.Mutant{
		{File: "src/a.ts", Line: 1, Fate: metrics.Killed},
		{File: "src/a.ts", Line: 3, Fate: metrics.Survived}, {File: "src/a.ts", Line: 4, Fate: metrics.Uncovered},
	}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("mutants = %+v, err = %v", got, err)
	}
}

func TestReadMutantsTellsAFileFromTheProjectsRoot(t *testing.T) {
	for _, c := range []struct{ root, file string }{
		{"", "src/a.ts"}, {"/work/shop", "src/a.ts"}, {"/work/shop", "/work/shop/src/a.ts"}, {"/work/shop/", "/work/shop/src/a.ts"},
		{`C:\work\shop`, `src\a.ts`},
	} {
		report := fmt.Sprintf(`{"schemaVersion": "2.0", "projectRoot": %q, "files": {%q: {"mutants": [{"status": "Killed", "location": {"start": {"line": 3}}}]}}}`, c.root, c.file)
		got, err := ReadMutants([]byte(report))
		if err != nil || !reflect.DeepEqual(got.Mutants, []metrics.Mutant{{File: "src/a.ts", Line: 3, Fate: metrics.Killed}}) {
			t.Errorf("root %q, file %q: mutants = %+v, err = %v", c.root, c.file, got, err)
		}
	}
}

func TestReadMutantsRefusesAReportThatIsOfNoWholeRun(t *testing.T) {
	for _, c := range []struct{ name, report, want string }{
		{"no JSON", "{", "unexpected end of JSON input"},
		{"no version", `{"files": {}}`, `it says schemaVersion "", and umlv reads versions 1 and 2`},
		{"a version to come", `{"schemaVersion": "10.0"}`, `it says schemaVersion "10.0", and umlv reads versions 1 and 2`},
		{"some lines of a file, among whole files", string(reportOf(`{"mutate": ["lib/**/*.ts", "src/a.ts:10-20"]}`, "src/a.ts", "12 Killed")),
			"it is of a run whose mutate setting names some lines of a file (src/a.ts:10-20), and a lamp is read from all of a file's mutants"},
		{"some lines and columns", string(reportOf(`{"mutate": ["src/a.ts:10:4-20:8"]}`, "src/a.ts", "12 Killed")),
			"it is of a run whose mutate setting names some lines of a file (src/a.ts:10:4-20:8), and a lamp is read from all of a file's mutants"},
		// Stryker mutates the whole of a file that another pattern takes in, and the report does not say that it did
		{"some lines of a file that a pattern takes whole", string(reportOf(`{"mutate": ["src/**/*.ts", "src/a.ts:10-20"]}`, "src/a.ts", "12 Killed")),
			"it is of a run whose mutate setting names some lines of a file (src/a.ts:10-20), and a lamp is read from all of a file's mutants"},
	} {
		if _, err := ReadMutants([]byte(c.report)); err == nil || err.Error() != c.want {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	// whole files, however few, are whole: a file that is left out has no mutants and its module no lamp
	for _, config := range []string{`{"mutate": ["src/a.ts", "!src/b.ts"]}`, `{"mutate": ["lib/v1.2-3/*.js"]}`, `{"mutate": [7]}`, `{"incremental": true}`, `{"dryRunOnly": true}`} {
		if got, err := ReadMutants(reportOf(config, "src/a.ts", "12 Killed")); err != nil || len(got.Mutants) != 1 {
			t.Errorf("%s: mutants = %+v, err = %v", config, got, err)
		}
	}
}

func TestTheMutationCommandRunsStrykersOwnProgramWhereItIsInstalled(t *testing.T) {
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real // on macOS a temp dir is reached by a link
	}
	web := filepath.Join(root, "web")
	program := func(at string) string { return filepath.Join(filepath.FromSlash(at), "bin", "stryker.js") }
	put(t, root, map[string]string{"web/package.json": "{}"})
	// its JSON report, and its copies of the code cleared away however the run ends
	args := func(program string) []string {
		return []string{"node", program, "run", "--reporters", "json,progress", "--cleanTempDir", "always"}
	}
	c := mutateCommand(web)
	if c.Missing != "stryker" || c.Note != "" || !reflect.DeepEqual(c.Args, args(program("node_modules/@stryker-mutator/core"))) {
		t.Fatalf("with no Stryker: %+v", c)
	}
	if c.Report != ".umlv/raw/typescript.mutants.json" || c.Gather == nil {
		t.Fatalf("command = %+v", c)
	}
	// a workspace keeps its packages in a folder above
	put(t, root, map[string]string{strykerIn: `{"bin": {"stryker": "./bin/stryker.js"}}`})
	if c := mutateCommand(web); c.Missing != "" || c.Note != "" || !reflect.DeepEqual(c.Args, args(program("../node_modules/@stryker-mutator/core"))) {
		t.Fatalf("with Stryker above: %+v", c)
	}
	// the project's own comes first, and its program is the one its package.json names
	for bin, want := range map[string]string{
		`{}`:                                   "bin/stryker.js",
		`{"bin": "./dist/cli.js"}`:             "dist/cli.js",
		`{"bin": {"stryker": "bin/stryker"}}`:  "bin/stryker",
		`{"bin": {"other": "bin/other.js"}}`:   "bin/stryker.js",
		`{"bin": 7, "name": "@stryker/core"}`:  "bin/stryker.js",
		`not JSON`:                             "bin/stryker.js",
		`{"bin": {"stryker": "./bin/s.js"}}  `: "bin/s.js",
	} {
		put(t, root, map[string]string{"web/" + strykerIn: bin})
		want = filepath.Join(filepath.FromSlash("node_modules/@stryker-mutator/core"), filepath.FromSlash(want))
		if c := mutateCommand(web); c.Missing != "" || !reflect.DeepEqual(c.Args, args(want)) {
			t.Errorf("with package.json %s: %+v", bin, c)
		}
	}
	// node looks for a project's packages from where its folder really is: one reached by a link has those above it there
	linked := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(filepath.Join(root, "web", "src"), linked); err == nil {
		put(t, root, map[string]string{"web/src/a.ts": "", "web/" + strykerIn: "{}"})
		if c := mutateCommand(linked); c.Missing != "" || !reflect.DeepEqual(c.Args, args(program("../node_modules/@stryker-mutator/core"))) {
			t.Errorf("by a link: %+v", c)
		}
	}
	if Lang.Mutate == nil || Lang.ReadMutants == nil || !strings.Contains(Lang.MutateHint, "Stryker") {
		t.Fatal("TypeScript has no mutation tool")
	}
}

func TestStrykerRunsWithTheProgramsOfTheReposPackagesOnItsPath(t *testing.T) {
	// as npx has them: Stryker runs the repo's build and test commands, which name such programs
	root := t.TempDir()
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real
	}
	put(t, root, map[string]string{"web/app/package.json": "{}"})
	t.Setenv("PATH", "/usr/local/bin"+string(os.PathListSeparator)+"/usr/bin")
	env := mutateCommand(filepath.Join(root, "web", "app")).Env
	if len(env) != 1 || !strings.HasPrefix(env[0], "PATH=") {
		t.Fatalf("env = %v", env)
	}
	dirs := filepath.SplitList(strings.TrimPrefix(env[0], "PATH="))
	nearest := []string{filepath.Join(root, "web", "app", "node_modules", ".bin"), filepath.Join(root, "web", "node_modules", ".bin"), filepath.Join(root, "node_modules", ".bin")}
	if len(dirs) < 5 || !reflect.DeepEqual(dirs[:3], nearest) || !reflect.DeepEqual(dirs[len(dirs)-2:], []string{"/usr/local/bin", "/usr/bin"}) {
		t.Fatalf("PATH = %v", dirs)
	}
	for _, dir := range dirs[3 : len(dirs)-2] {
		if filepath.Base(dir) != ".bin" || !strings.HasPrefix(root, filepath.Dir(filepath.Dir(dir))) {
			t.Errorf("%s is on PATH", dir)
		}
	}
}

func TestStrykersReportIsTakenOnlyWhenTheRunWroteIt(t *testing.T) {
	dir := t.TempDir()
	report := filepath.Join(t.TempDir(), "report.json")
	taken := func() string {
		data, _ := os.ReadFile(report)
		os.Remove(report)
		return string(data)
	}
	old := time.Date(2026, 9, 30, 20, 0, 0, 0, time.UTC)
	theirs := func(text string, at time.Time) {
		put(t, dir, map[string]string{theirReport: text})
		if err := os.Chtimes(filepath.Join(dir, theirReport), at, at); err != nil {
			t.Fatal(err)
		}
	}

	// none before, none after: a run that failed left none, and one that ended well wrote it elsewhere
	after := afterStryker(dir)
	if err := after(report, true); err != nil || taken() != "" {
		t.Fatalf("failed, and no report: %v", err)
	}
	const elsewhere = "Stryker wrote no reports/mutation/mutation.json in this run, and umlv reads its report only there: its jsonReporter.fileName setting puts the report elsewhere, " +
		"and it writes none of a dry run (dryRunOnly) or of a run that finds no tests (allowEmpty)"
	if err := after(report, false); err == nil || err.Error() != elsewhere || taken() != "" {
		t.Fatalf("ended well, and no report: %v", err)
	}
	// written by the run: taken, however the run ended
	theirs(`{"run": 1}`, old)
	if err := after(report, false); err != nil || taken() != `{"run": 1}` {
		t.Fatalf("a first report: %v", err)
	}
	// the one that was there before the run is of an earlier run
	after = afterStryker(dir)
	if err := after(report, true); err != nil || taken() != "" {
		t.Fatalf("failed, with the report before still there: %v", err)
	}
	if err := after(report, false); err == nil || err.Error() != elsewhere || taken() != "" {
		t.Fatalf("ended well, with the report before still there: %v", err)
	}
	// written again, as Stryker does before it ends badly of a score under the repo's threshold
	theirs(`{"run": 2}`, old.Add(time.Minute))
	if err := after(report, true); err != nil || taken() != `{"run": 2}` {
		t.Fatalf("a report of a run that ended badly: %v", err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, theirReport)); string(data) != `{"run": 2}` {
		t.Fatal("Stryker's own copy of the report was moved or changed")
	}
	// one of the same length, written in the same second on a disk that keeps no finer time, is told by neither
	// its time nor its length; one of another length is
	after = afterStryker(dir)
	theirs(`{"run": 33}`, old.Add(time.Minute))
	if err := after(report, false); err != nil || taken() != `{"run": 33}` {
		t.Fatalf("a report of another length at the same time: %v", err)
	}
	// what cannot be copied is said
	after = afterStryker(dir)
	theirs(`{"run": 4}`, old.Add(time.Hour))
	if err := after(filepath.Join(t.TempDir(), "no such folder", "report.json"), false); err == nil {
		t.Fatal("a report with nowhere to go was taken")
	}
}

func TestTheTestsPassByACopyOfTheRepoThatStrykerLeft(t *testing.T) {
	root := t.TempDir()
	put(t, root, map[string]string{"package.json": `{"devDependencies": {"vitest": "3"}}`, "src/a.test.ts": "", "packages/a/src/b.test.ts": ""})
	plain := coverageCommand(root).Args
	if slices.ContainsFunc(plain, func(arg string) bool { return strings.Contains(arg, "exclude") }) {
		t.Fatalf("with no sandbox: %v", plain)
	}
	passedBy := append(slices.Clone(plain), "--exclude=**/.stryker-tmp/**")
	// one that is not the repo's own, or is no folder, is none to pass by
	put(t, root, map[string]string{"node_modules/dep/.stryker-tmp/sandbox-1/a.test.ts": "", ".cache/.stryker-tmp/x": "", "docs/.stryker-tmp": ""})
	if got := coverageCommand(root).Args; !reflect.DeepEqual(got, plain) {
		t.Fatalf("with a sandbox in a package of another's: %v", got)
	}
	// where a run was stopped, or one of the repo's own failed, in the project or in a package below it
	for _, left := range []string{".stryker-tmp/sandbox-1/src/a.test.ts", "packages/a/.stryker-tmp/sandbox-1/src/b.test.ts"} {
		dir := t.TempDir()
		put(t, dir, map[string]string{"package.json": `{"devDependencies": {"vitest": "3"}}`, left: "test('a', () => {})\n"})
		if got := coverageCommand(dir).Args; !reflect.DeepEqual(got, passedBy) {
			t.Errorf("with %s left: %v", left, got)
		}
	}
	// jest is given nothing to pass it by with: its patterns on the command line would take the place of the repo's own
	jest := t.TempDir()
	put(t, jest, map[string]string{"package.json": `{"devDependencies": {"jest": "29"}}`, ".stryker-tmp/sandbox-1/a.test.js": ""})
	if got := coverageCommand(jest).Args; slices.ContainsFunc(got, func(arg string) bool { return strings.Contains(arg, "stryker") }) {
		t.Fatalf("jest: %v", got)
	}
}
