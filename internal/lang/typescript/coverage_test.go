package typescript

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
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

func TestAProjectTestedWithNodesOwnRunnerIsRunWithIt(t *testing.T) {
	const nodes, mochas = "import test from 'node:test';\n", "describe('x', () => {});\n"
	for name, c := range map[string]struct {
		files map[string]string
		node  bool
	}{
		"a test beside the code":            {map[string]string{"package.json": "{}", "src/a.test.js": nodes}, true},
		"a script in a test folder":         {map[string]string{"package.json": "{}", "pkg/test/unit/a.mjs": nodes}, true},
		"no package.json at all":            {map[string]string{"tsconfig.json": "{}", "test.cjs": "require('node:test')"}, true},
		"a package.json that is not JSON":   {map[string]string{"package.json": "{", "a_test.js": nodes}, true},
		"tests written for another runner":  {map[string]string{"package.json": "{}", "src/a.test.js": mochas}, false},
		"only a dependency's tests":         {map[string]string{"package.json": "{}", "node_modules/dep/a.test.js": nodes, "vendor/b.test.js": nodes}, false},
		"only build output and hidden ones": {map[string]string{"package.json": "{}", "dist/a.test.js": nodes, ".cache/b.test.js": nodes}, false},
		"code that names it, but no test":   {map[string]string{"package.json": "{}", "src/runner.js": nodes, "src/contest.js": nodes}, false},
		"vitest in package.json":            {map[string]string{"package.json": `{"devDependencies": {"vitest": "1"}}`, "src/a.test.js": nodes}, false},
	} {
		got := Lang.Coverage(project(t, c.files))
		if !c.node {
			if slices.Contains(got.Args, "node") {
				t.Errorf("%s: args = %v", name, got.Args)
			}
			continue
		}
		want := "node --test --experimental-test-coverage --test-reporter=lcov --test-reporter-destination={report} --test-reporter=dot --test-reporter-destination=stdout"
		if strings.Join(got.Args, " ") != want || got.Report != ".umlv/raw/ts-coverage/lcov.info" {
			t.Errorf("%s: command = %+v", name, got)
		}
	}
	for file, want := range map[string]bool{
		"a.test.js": true, "a-test.mjs": true, "a_test.cjs": true, "test-a.js": true, "test.js": true, "deep/in/a.test.js": true,
		"test/a.js": true, "pkg/test/deep/a.mjs": true,
		"a.js": false, "contest.js": false, "latest.js": false, "a.test.ts": false, "a.test.json": false, "tests/a.js": false,
		"test/data.json": false, "testing/a.js": false, "a.test.jsx": false,
	} {
		if got := nodeRuns(file); got != want {
			t.Errorf("nodeRuns(%q) = %v", file, got)
		}
	}
}

// scores reads a report of the nodetest project and scores its functions.
func scores(t *testing.T, root string, report []byte) map[string]float64 {
	t.Helper()
	scan, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	cov, err := Lang.Read(report, root, scan)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]float64{}
	for name, f := range metrics.Score(scan, &cov)["lib/m.js"].Functions {
		out[name] = f.Coverage
	}
	return out
}

// What the nodetest project's one test runs: a function on one line counts
// by whether it ran, not by its line, which runs when the file is loaded.
// Functions that share a line share what ran of them.
var nodetestCoverage = map[string]float64{
	"used": 1, "unused": 0, "multi": 0.75, "never": 0, "twice": 0.5,
	"obj.hit": 1.0 / 3, "obj.miss": 1.0 / 3, "obj.both": 1.0 / 3, "K.a": 0.5, "K.b": 0.5,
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

func TestRunningNodesOwnRunnerGivesTheSameCoverage(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("testdata/nodetest")); err != nil {
		t.Fatal(err)
	}
	c := Lang.Coverage(root)
	if err := metrics.Run(root, c, io.Discard); err != nil {
		t.Fatalf("%v: %v", c.Args, err)
	}
	report, err := os.ReadFile(c.ReportIn(root))
	if err != nil {
		t.Fatal(err)
	}
	if got := scores(t, root, report); !reflect.DeepEqual(got, nodetestCoverage) {
		t.Fatalf("coverage = %v", got)
	}
}
