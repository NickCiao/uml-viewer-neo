package typescript

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

func TestReadIstanbulKeepsColumnsAndDropsFilesOutsideTheRepo(t *testing.T) {
	data, _ := os.ReadFile("testdata/coverage-final.json")
	cov, err := ReadIstanbul(data, "/ROOT")
	if err != nil {
		t.Fatal(err)
	}
	if len(cov.Files) != 1 || !cov.Files["src/pricing.ts"] || len(cov.Units) != 4 {
		t.Fatalf("files = %v, %d units", cov.Files, len(cov.Units))
	}
	if u := cov.Units[3]; u.Line != 11 || u.Col != 35 || !u.Hit {
		t.Fatalf("last unit = %+v", u)
	}
}

func TestScoresObjectLiteralMethods(t *testing.T) {
	scan, _ := Scan("testdata/shop")
	data, _ := os.ReadFile("testdata/coverage-final.json")
	cov, _ := ReadIstanbul(data, "/ROOT")
	fns := metrics.Score(scan, &cov)["src/pricing.ts"].Functions
	if fns["total"].Coverage != 1 || fns["discounts.half"].Coverage != 0 || fns["discounts.none"].Coverage != 1 {
		t.Fatalf("functions = %+v", fns)
	}
}

func TestTheCoverageCommandFollowsTheTestRunner(t *testing.T) {
	for runner, want := range map[string]string{"vitest": "vitest", "jest": "jest", "": ""} {
		root := t.TempDir()
		deps := `{}`
		if runner != "" {
			deps = `{"devDependencies": {"` + runner + `": "1"}}`
		}
		os.WriteFile(filepath.Join(root, "package.json"), []byte(deps), 0o644)
		c := Lang.Coverage(root)
		if (want == "" && c.Args != nil) || (want != "" && !slices.Contains(c.Args, want)) {
			t.Errorf("%q: args = %v", runner, c.Args)
		}
		if c.Report != ".umlv/raw/ts-coverage/coverage-final.json" {
			t.Errorf("%q: report = %q", runner, c.Report)
		}
		// the report's folder is filled in when the command runs, so it can be moved
		if dir := map[string]string{"vitest": "--coverage.reportsDirectory={reportdir}", "jest": "--coverageDirectory={reportdir}"}[runner]; dir != "" && !slices.Contains(c.Args, dir) {
			t.Errorf("%q: args = %v", runner, c.Args)
		}
	}
	// a runner the code depends on counts as one the tests do; and of the two, vitest is the one run
	for deps, want := range map[string]string{
		`{"dependencies": {"jest": "1"}}`:                                       "jest",
		`{"dependencies": {"jest": "1"}, "devDependencies": {"vitest": "1"}}`:   "vitest",
		`{"dependencies": {"vitest": "1"}, "devDependencies": {"jest": "1"}}`:   "vitest",
		`{"devDependencies": {"jest": "1", "vitest": "1"}, "name": "has both"}`: "vitest",
	} {
		if c := Lang.Coverage(project(t, map[string]string{"package.json": deps})); len(c.Args) < 2 || c.Args[1] != want {
			t.Errorf("%s: args = %v", deps, c.Args)
		}
	}
}

// project writes the files under a new folder and returns it.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const nodesCommand = "node --test --experimental-test-coverage --test-reporter=lcov --test-reporter-destination={report} --test-reporter=dot --test-reporter-destination=stdout"

func TestAProjectTestedWithNodesOwnRunnerIsRunWithIt(t *testing.T) {
	const nodes, mochas = "import test from 'node:test';\n", "// a test for mocha, not for node:test\ndescribe('x', () => {});\n"
	const jest = `{"devDependencies": {"jest": "1"}}`
	for name, c := range map[string]struct {
		files map[string]string
		tests string
	}{
		"a test beside the code":           {map[string]string{"package.json": "{}", "src/a.test.js": nodes}, "src/a.test.js"},
		"a script in a test folder":        {map[string]string{"package.json": "{}", "pkg/test/unit/a.mjs": nodes}, "pkg/test/unit/a.mjs"},
		"no package.json at all":           {map[string]string{"tsconfig.json": "{}", "test.cjs": "require('node:test')"}, "test.cjs"},
		"a package.json that is not JSON":  {map[string]string{"package.json": "{", "a_test.js": nodes}, "a_test.js"},
		"tests written for another runner": {map[string]string{"package.json": "{}", "src/a.test.js": mochas}, ""},
		"only a dependency's tests":        {map[string]string{"package.json": "{}", "node_modules/dep/a.test.js": nodes, "vendor/b.test.js": nodes}, ""},
		"only build output and hidden ones": {map[string]string{"package.json": "{}", "dist/a.test.js": nodes, ".cache/b.test.js": nodes,
			"build/c.test.js": nodes, "out/d.test.js": nodes, "coverage/e.test.js": nodes}, ""},
		"only test data": {map[string]string{"package.json": "{}", "testdata/sample/a.test.js": nodes, "test/fixtures/b.test.js": nodes,
			"e2e/c.test.js": nodes, "src/__fixtures__/d.test.js": nodes}, ""},
		"code that names it, but no test": {map[string]string{"package.json": "{}", "src/runner.js": nodes, "src/contest.js": nodes,
			"contest/a.js": nodes, "latest/b.js": nodes}, ""},
		// only the tests written for it are run: not another runner's, and not a script that sits beside them
		"tests for two runners": {map[string]string{"package.json": "{}", "src/a.test.js": nodes, "src/b.test.js": mochas,
			"test/c.js": nodes, "test/helper.js": "export const port = 80;\n", "test/server.js": "setInterval(() => {}, 1000);\n"}, "src/a.test.js test/c.js"},
		"a package inside tested with jest": {map[string]string{"package.json": "{}", "packages/a/package.json": jest,
			"packages/a/a.test.js": "test('a', () => {});\n", "packages/b/b.test.js": nodes}, "packages/b/b.test.js"},
		// a name Node would read as a pattern cannot be handed to it: it finds the tests itself
		"a test in a folder named as a pattern": {map[string]string{"package.json": "{}", "app/[id]/a.test.js": nodes, "b.test.js": nodes}, "-"},
	} {
		got := Lang.Coverage(project(t, c.files))
		want := nodesCommand
		switch c.tests {
		case "":
			if got.Args != nil || got.Report != ".umlv/raw/ts-coverage/coverage-final.json" {
				t.Errorf("%s: command = %+v", name, got)
			}
			continue
		case "-":
		default:
			want += " " + c.tests
		}
		if strings.Join(got.Args, " ") != want || got.Report != ".umlv/raw/ts-coverage/lcov.info" {
			t.Errorf("%s: command = %+v", name, got)
		}
	}
	// a runner package.json names is the one run, whatever the tests take in
	named := project(t, map[string]string{"package.json": `{"devDependencies": {"vitest": "1"}}`, "src/a.test.js": nodes})
	if got := Lang.Coverage(named); len(got.Args) < 2 || got.Args[1] != "vitest" || slices.Contains(got.Args, "src/a.test.js") {
		t.Errorf("vitest in package.json: command = %+v", got)
	}
	for file, want := range map[string]bool{
		"a.test.js": true, "a-test.mjs": true, "a_test.cjs": true, "test-a.js": true, "test.js": true, "deep/in/a.test.js": true,
		"test/a.js": true, "pkg/test/deep/a.mjs": true,
		"a.test.ts": true, "a_test.mts": true, "test-a.cts": true, "test/a.ts": true, // on a Node that runs TypeScript
		"a.js": false, "contest.js": false, "latest.js": false, "a.test.json": false, "tests/a.js": false,
		"test/data.json": false, "testing/a.js": false, "a.test.jsx": false, "contest/a.js": false, "pkg/latest/a.js": false,
		"a.test.tsx": false, "test/types.d.ts": false, "a.test.d.ts": false, "test/a.md": false,
	} {
		if got := nodeRuns(file); got != want {
			t.Errorf("nodeRuns(%q) = %v", file, got)
		}
	}
}

func TestATestIsNodesWhenItTakesInItsModule(t *testing.T) {
	for text, want := range map[string]bool{
		"import test from 'node:test';":                     true,
		`import { describe, it } from "node:test";`:         true,
		"import {\n  describe,\n  it,\n} from 'node:test';": true,
		"import 'node:test';":                               true,
		"const test = require('node:test');":                true,
		"const { test } = require( \"node:test\" );":        true,
		"const { test } = await import('node:test');":       true,
		"const t = await import(`node:test`);":              true,
		"// run with node:test":                             false,
		"const runner = 'node:test';":                       false,
		"import test from 'node:test/reporters';":           false,
		"import test from 'test';":                          false,
		"import { test } from 'vitest'; // not node:test":   false,
		"reimport('node:test')":                             false,
	} {
		root := project(t, map[string]string{"a.test.js": text + "\n"})
		tests, others := nodeTests(root)
		if got := len(tests) == 1; got != want || len(tests)+len(others) != 1 {
			t.Errorf("%q: Node's = %v, with %v left out", text, got, others)
		}
	}
}

func TestNodesTestsAreFoundInAProjectWhoseOwnFolderIsOneLeftOut(t *testing.T) {
	for _, name := range []string{"build", ".hidden", "testdata"} {
		root := filepath.Join(t.TempDir(), name)
		os.MkdirAll(root, 0o755)
		os.WriteFile(filepath.Join(root, "a.test.js"), []byte("import test from 'node:test';\n"), 0o644)
		if got, _ := nodeTests(root); !reflect.DeepEqual(got, []string{"a.test.js"}) {
			t.Errorf("%s: tests = %v", name, got)
		}
		// and in one reached by a link, which a walk does not follow by itself
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(root, link); err != nil {
			continue // no links to be had here
		}
		if got := Lang.Coverage(link); !slices.Contains(got.Args, "a.test.js") {
			t.Errorf("%s, by a link: command = %+v", name, got)
		}
	}
}

// The scanner's own list is in its script; the two are kept alike by hand.
func TestTestsAreLookedForWhereTheScannerLooksAndWhereTestsAreKept(t *testing.T) {
	list := regexp.MustCompile(`(?s)SKIP_DIRS = new Set\(\[(.*?)\]\)`).FindSubmatch(scanner)
	if list == nil {
		t.Fatal("the scanner's script no longer has its SKIP_DIRS list")
	}
	want := map[string]bool{}
	names := regexp.MustCompile(`//.*`).ReplaceAll(list[1], nil) // a comment may hold a quote of its own
	for _, name := range regexp.MustCompile(`'([^']+)'`).FindAllSubmatch(names, -1) {
		want[string(name[1])] = true
	}
	for _, kept := range []string{"test", "tests", "__tests__"} {
		if !want[kept] {
			t.Errorf("the scanner no longer leaves out %s", kept)
		}
		delete(want, kept)
	}
	if !reflect.DeepEqual(notTheProjects, want) {
		t.Errorf("tests are not looked for in %v\nwant the folders the scanner leaves out, but for those tests are kept in: %v", notTheProjects, want)
	}
}

func TestFilesNodeWouldAlsoRunAreSaidWhenTheyAreLeftOut(t *testing.T) {
	const nodes = "import test from 'node:test';\n"
	said := "that node --test would also run by name (TypeScript, or not importing node:test): "
	advice := ". Code tested only there reads as not covered; to choose what runs, set [coverage] in .umlv/policy.toml"
	for name, c := range map[string]struct {
		files map[string]string
		tests string
		note  string
	}{
		"every test is Node's": {map[string]string{"src/a.test.js": nodes, "test/b.js": nodes, "test/data.json": "{}", "test/types.d.ts": ""},
			"src/a.test.js test/b.js", ""},
		"a test in TypeScript": {map[string]string{"src/a.test.js": nodes, "src/price.test.ts": nodes},
			"src/a.test.js", "left out 1 file " + said + "src/price.test.ts" + advice},
		// a script that asserts as it runs is a test to Node; and so is one that reaches node:test through another file
		"a plain script and a test that takes in a helper": {map[string]string{"src/a.test.js": nodes, "test/label.js": "require('node:assert').ok(1);\n",
			"test/helpers/harness.js": "export * from 'node:test';\n", "test/d.test.js": "import { test } from './helpers/harness.js';\n"},
			"src/a.test.js test/helpers/harness.js", "left out 2 files " + said + "test/d.test.js, test/label.js" + advice},
		"as many as can be named": {map[string]string{"a.test.js": nodes, "b.test.ts": "", "c.test.ts": "", "d.test.ts": ""},
			"a.test.js", "left out 3 files " + said + "b.test.ts, c.test.ts, d.test.ts" + advice},
		"more than can be named": {map[string]string{"a.test.js": nodes, "b.test.ts": "", "c.test.ts": "", "d.test.ts": "", "e.test.ts": "", "f.test.ts": ""},
			"a.test.js", "left out 5 files " + said + "b.test.ts, c.test.ts, d.test.ts and 2 more" + advice},
		// when Node finds the tests itself, none is left out
		"a name Node cannot be handed": {map[string]string{"app/[id]/a.test.js": nodes, "b.test.ts": nodes}, "-", ""},
		// with no test of Node's own there is no run to leave anything out of
		"no test of Node's": {map[string]string{"a.test.ts": nodes, "test/label.js": ""}, "", ""},
	} {
		c.files["package.json"] = "{}"
		got := Lang.Coverage(project(t, c.files))
		want := nodesCommand + " " + c.tests
		switch c.tests {
		case "":
			want = ""
		case "-":
			want = nodesCommand
		}
		if strings.Join(got.Args, " ") != want || got.Note != c.note {
			t.Errorf("%s:\n ran  %s\n want %s\n said %q\n want %q", name, strings.Join(got.Args, " "), want, got.Note, c.note)
		}
	}
	// another runner's command has nothing of Node's to say
	vitest := project(t, map[string]string{"package.json": `{"devDependencies": {"vitest": "1"}}`, "a.test.js": nodes, "b.test.ts": nodes})
	if got := Lang.Coverage(vitest); got.Note != "" {
		t.Errorf("vitest in package.json: said %q", got.Note)
	}
}

func TestTestsAreNamedToNodeUnlessItCouldNotTakeThem(t *testing.T) {
	plain := []string{"a.test.js", "dir with space/b (1).test.js", "c!.test.js", "src/-d.test.js"}
	if got := named(plain); !reflect.DeepEqual(got, plain) {
		t.Errorf("named(%v) = %v", plain, got)
	}
	// a name that starts with a dash would be read as a flag
	if got := named([]string{"-dash.test.js", "a.test.js"}); !reflect.DeepEqual(got, []string{"./-dash.test.js", "a.test.js"}) {
		t.Errorf("a name that starts with a dash: named = %v", got)
	}
	for _, odd := range []string{"a*.test.js", "what?.test.js", "app/[id]/a.test.js", "{a}.test.js"} {
		if got := named([]string{"a.test.js", odd}); got != nil {
			t.Errorf("named(%q) = %v", odd, got)
		}
	}
	// 24,000 characters of names are handed over, spaces between them counted; one more is not
	long := strings.Repeat("x", 11996) + ".js"
	if got := named([]string{long, long + "x"}); len(got) != 2 {
		t.Errorf("a list of %d characters was not named", 2*len(long)+2)
	}
	if got := named([]string{long + "x", long + "x"}); got != nil {
		t.Errorf("a list of %d characters was named", 2*len(long)+3)
	}
}

// scores reads a report of the nodetest project and scores the functions
// of each of its two modules.
func scores(t *testing.T, root string, report []byte) map[string]map[string]float64 {
	t.Helper()
	scan, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	cov, err := Lang.Read(report, root, scan)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]float64{}
	for id, m := range metrics.Score(scan, &cov) {
		out[id] = map[string]float64{}
		for name, f := range m.Functions {
			out[id][name] = f.Coverage
		}
	}
	return out
}

// What the nodetest project's tests run. In m.js, a function on one line
// counts by whether it ran, not by its line, which runs when the file is
// loaded; functions that share a line share what ran of them. In shapes.js,
// no function but outer is ever called, though Node counts the line each
// closes on as run, and the lines of an arrow function's parameters, and of
// a body that is one expression: none is covered at all. In notes.js, two
// functions alike but for their comments and empty lines, which Node counts
// as it counts the code around them, read alike.
var nodetestCoverage = map[string]map[string]float64{
	// The report says nothing of the line unseenHead starts on, so its lines say how much of it ran.
	"lib/heads.js": {"unseenHead": 0.6, "pair.first": 0, "pair.second": 1},
	"lib/m.js": {
		"used": 1, "unused": 0, "multi": 0.75, "never": 0, "twice": 0.5,
		"obj.hit": 1.0 / 3, "obj.miss": 1.0 / 3, "obj.both": 1.0 / 3, "K.a": 0.5, "K.b": 0.5,
	},
	"lib/notes.js": {"plain": 2.0 / 3, "noted": 2.0 / 3},
	"lib/shapes.js": {
		"braces": 0, "nextLine": 0, "spread": 0, "table.method": 0, "table.prop": 0, "table.404": 0, "expr": 0, "Fields.held": 0,
		"outer": 0.6,
	},
}

func TestReadsTheReportNodesOwnRunnerWrites(t *testing.T) {
	report, _ := os.ReadFile("testdata/node-lcov.info")
	if got := scores(t, "testdata/nodetest", report); !reflect.DeepEqual(got, nodetestCoverage) {
		t.Fatalf("coverage = %v", got)
	}
	// a report that is JSON is still istanbul's
	data, _ := os.ReadFile("testdata/coverage-final.json")
	cov, err := Lang.Read(append([]byte("\n  "), data...), "/ROOT", facts.Scan{})
	if err != nil || len(cov.Units) != 4 || cov.Units[3].Col != 35 {
		t.Fatalf("cov = %+v, err = %v", cov, err)
	}
	if !strings.Contains(Lang.CoverageHint, "Node 20.11") {
		t.Fatalf("hint = %q", Lang.CoverageHint)
	}
}

// The numbers above are those of one version of Node. Run for real, with
// whichever Node is here, the same functions are covered and the same are
// not: how much of a line counts is Node's to change.
func TestRunningNodesOwnRunnerCoversTheSameFunctions(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata/nodetest")); err != nil {
		t.Fatal(err)
	}
	c := Lang.Coverage(root)
	if want := nodesCommand + " lib/heads.test.js lib/m.test.js lib/notes.test.js lib/shapes.test.js"; strings.Join(c.Args, " ") != want {
		t.Fatalf("args = %v", c.Args)
	}
	run, err := c.Begin(root, filepath.Join(t.TempDir(), "running"))
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Run(context.Background(), io.Discard); err != nil {
		t.Fatalf("%v: %v", c.Args, err)
	}
	if left, err := run.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	report, err := os.ReadFile(c.ReportIn(root))
	if err != nil {
		t.Fatal(err)
	}
	got := scores(t, root, report)
	for id, functions := range nodetestCoverage {
		for name, want := range functions {
			if cov, measured := got[id][name]; !measured || (cov > 0) != (want > 0) {
				t.Errorf("%s %s: coverage = %v, measured %v; the stored report has %v", id, name, cov, measured, want)
			}
		}
	}
	// whatever this Node makes of a line, comments and empty lines change nothing
	if notes := got["lib/notes.js"]; notes["plain"] != notes["noted"] || notes["plain"] == 1 {
		t.Errorf("lib/notes.js: plain = %v, noted = %v", notes["plain"], notes["noted"])
	}
}
