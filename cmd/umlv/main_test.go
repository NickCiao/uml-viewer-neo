package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"uml-viewer-neo/internal/facts"
)

func copyShop(t *testing.T) string { return copySample(t, "golang") }

// copySample copies a language's sample repo to a temp dir whose name has a space.
func copySample(t *testing.T, language string) string {
	return copyTree(t, filepath.Join("../../internal/lang", language, "testdata/shop"), "my shop")
}

// copyTree copies src, minus any .umlv output, to a temp dir called name.
func copyTree(t *testing.T, src, name string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if d.IsDir() && d.Name() == ".umlv" {
			return filepath.SkipDir
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

var fixed = func() time.Time { return time.Date(2026, 9, 30, 20, 0, 0, 0, time.UTC) }

func umlv(t *testing.T, args ...string) (code int, stdout, stderr string, opened []string) {
	t.Helper()
	var out, errOut bytes.Buffer
	open := func(p string) error { opened = append(opened, p); return nil }
	code = run(args, &out, &errOut, open, fixed)
	return code, out.String(), errOut.String(), opened
}

func TestScansARepoAndWritesThePageAndData(t *testing.T) {
	dir := copyShop(t)
	code, out, errOut, opened := umlv(t, "--no-open", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	for _, f := range []string{".umlv/index.html", ".umlv/data.json", ".umlv/policy.toml"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Fatalf("%s missing", f)
		}
	}
	var p facts.Page
	b, _ := os.ReadFile(filepath.Join(dir, ".umlv/data.json"))
	if err := json.Unmarshal(b, &p); err != nil || len(p.Modules) != 2 || p.Repo != "my shop" || p.ScannedAt != "2026-09-30T20:00:00Z" {
		t.Fatalf("data = %+v, err = %v", p, err)
	}
	if !strings.Contains(out, "2 modules, none measured") || !strings.Contains(out, ".umlv/index.html") {
		t.Fatalf("summary = %q", out)
	}
	if len(opened) != 0 {
		t.Fatal("opened a browser despite --no-open")
	}
}

func TestScansEverySampleRepoEndToEnd(t *testing.T) {
	for language, modules := range map[string]int{"golang": 2, "python": 5, "typescript": 5} {
		dir := copySample(t, language)
		if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 0 {
			t.Fatalf("%s: exit %d: %s", language, code, errOut)
		}
		var p facts.Page
		b, _ := os.ReadFile(filepath.Join(dir, ".umlv/data.json"))
		if err := json.Unmarshal(b, &p); err != nil || len(p.Modules) != modules {
			t.Fatalf("%s: %d modules, err %v", language, len(p.Modules), err)
		}
		html, _ := os.ReadFile(filepath.Join(dir, ".umlv/index.html"))
		if !strings.Contains(string(html), `<script type="application/json" id="data">`) || !strings.Contains(string(html), p.Modules[0].ID) {
			t.Fatalf("%s: the page does not carry its data", language)
		}
	}
}

func TestExplainNamesTheToolAndHowToInstallIt(t *testing.T) {
	if got := explain(&facts.MissingToolError{Tool: "node"}); !strings.Contains(got, "node is not installed") || !strings.Contains(got, "nodejs.org") {
		t.Fatalf("got %q", got)
	}
}

func TestOpensThePageByDefault(t *testing.T) {
	dir := copyShop(t)
	if code, _, errOut, opened := umlv(t, dir); code != 0 || len(opened) != 1 || !strings.HasSuffix(opened[0], "index.html") {
		t.Fatalf("exit %d, opened %v: %s", code, opened, errOut)
	}
}

func TestKeepsAnEditedPolicy(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("editor = \"cursor\"\n"), 0o644)
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	b, _ := os.ReadFile(filepath.Join(dir, ".umlv/policy.toml"))
	if string(b) != "editor = \"cursor\"\n" {
		t.Fatal("umlv overwrote the policy")
	}
}

func TestOmitLeavesModulesOffThePageAndSaysSo(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("omit = [\"internal\"]\n"), 0o644)
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, "umlv: note: Left out 1 module named under omit") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	// a note, and modules left: the usual summary, in the singular
	if !strings.HasPrefix(out, "umlv: 1 module, none measured (run with --metrics) → ") {
		t.Fatalf("summary = %q", out)
	}
	p := readPage(t, dir)
	if len(p.Modules) != 1 || p.Modules[0].ID != "github.com/acme/shop" || len(p.Modules[0].Uses) != 0 {
		t.Fatalf("modules = %+v", p.Modules)
	}
}

func TestSummarySaysOneModuleInTheSingular(t *testing.T) {
	one := result{out: "out", page: facts.Page{Modules: []facts.PageModule{{ID: "a", Grade: facts.Unlit}}}}
	if got := summary(one, false); got != "umlv: 1 module, none measured (run with --metrics) → out" {
		t.Fatalf("unmeasured: %q", got)
	}
	one.page.Modules[0].Grade = facts.Green
	if got := summary(one, true); got != "umlv: 1 module: 0 red, 0 amber, 1 green, 0 unlit → out" {
		t.Fatalf("measured: %q", got)
	}
}

func TestSummaryWithNoModulesNamesTheCauseNotMetrics(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("omit = [\"shop\", \"internal\"]\n"), 0o644)
	for _, flag := range []string{"--no-open", "--metrics"} {
		code, out, errOut, _ := umlv(t, flag, "--no-open", dir)
		if code != 0 || !strings.Contains(errOut, "Left out 2 modules") {
			t.Fatalf("%s: exit %d: %s", flag, code, errOut)
		}
		if !strings.HasPrefix(out, "umlv: no modules to show: omit in .umlv/policy.toml leaves out all 2 → ") {
			t.Fatalf("%s: summary = %q", flag, out)
		}
	}
	// a scan that finds nothing says so, whatever notes there are and with or without --metrics
	empty := result{out: "out", page: facts.Page{Notes: []string{"Nothing matches \"x\" under omit."}}}
	for _, ranMetrics := range []bool{false, true} {
		if got := summary(empty, ranMetrics); got != "umlv: no modules found → out" {
			t.Fatalf("found nothing: %q", got)
		}
	}
}

func TestLevelsMarkTheImportsThatBreakTheDependencyRule(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	policy := func(text string) { os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte(text), 0o644) }
	// the cart is listed outside the shop that imports it, with a level between them that is only a typo
	policy("levels = [[\"internal\"], [\"shpo\"], [\"shop\"]]\n")
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, "umlv: 1 import breaks the dependency rule\n") ||
		!strings.Contains(errOut, `umlv: note: Nothing matches "shpo" under levels`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.HasPrefix(out, "umlv: 2 modules, none measured") {
		t.Fatalf("summary = %q", out)
	}
	p := readPage(t, dir)
	shop := p.Modules[0]
	if p.Levels != 3 || shop.ID != "github.com/acme/shop" || shop.Level != 3 ||
		!reflect.DeepEqual(shop.Breaks, []string{"github.com/acme/shop/internal/cart"}) || p.Modules[1].Level != 1 {
		t.Fatalf("levels = %d, modules = %+v", p.Levels, p.Modules)
	}
	// the right way round, nothing is said
	policy("levels = [[\"shop\"], [\"internal\"]]\n")
	if _, _, errOut, _ := umlv(t, "--no-open", dir); strings.Contains(errOut, "dependency rule") || strings.Contains(errOut, "note:") {
		t.Fatalf("stderr = %s", errOut)
	}
}

func TestLevelsAreReadAfterOmitAndCountOnlyWhenTheyRankSomething(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	policy := func(text string) { os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte(text), 0o644) }
	// an omitted module is no longer there for a level to name
	policy("omit = [\"internal\"]\nlevels = [[\"internal\"], [\"shop\"]]\n")
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, `Nothing matches "internal" under levels`) || strings.Contains(errOut, "dependency rule") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if p := readPage(t, dir); p.Levels != 2 || p.Modules[0].Level != 2 {
		t.Fatalf("levels = %d, modules = %+v", p.Levels, p.Modules)
	}
	// names that rank nothing leave no rule on the page, and a note says no module is covered
	policy("levels = [[\"cdm\"], [\"intrenal\"]]\n")
	_, _, errOut, _ = umlv(t, "--no-open", dir)
	if p := readPage(t, dir); p.Levels != 0 || !strings.Contains(errOut, `Nothing matches "cdm" under levels`) {
		t.Fatalf("levels = %d: %s", p.Levels, errOut)
	}
	// part of the repo ranked: a note says how much is not
	policy("levels = [[\"shop\"]]\n")
	if _, _, errOut, _ = umlv(t, "--no-open", dir); !strings.Contains(errOut, "umlv: note: Levels in .umlv/policy.toml cover 1 of 2 modules; imports to or from the rest are not checked: internal/cart.") {
		t.Fatalf("stderr = %s", errOut)
	}
	// two names for one module in two levels stop the run
	policy("levels = [[\"internal/cart\"], [\"shop\"], [\"./internal/cart/\"]]\n")
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, `policy.toml: levels names "./internal/cart/" in two levels`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestRuleBreaksCountsEveryBreakingImport(t *testing.T) {
	p := facts.Page{Modules: []facts.PageModule{{Breaks: []string{"a", "b"}}, {Breaks: []string{"c"}}, {}}}
	if got := ruleBreaks(p); got != "umlv: 3 imports break the dependency rule" {
		t.Fatalf("got %q", got)
	}
	if got := ruleBreaks(facts.Page{}); got != "" {
		t.Fatalf("got %q", got)
	}
}

func TestStopsWhenNoLanguageIsRecognised(t *testing.T) {
	code, _, errOut, _ := umlv(t, "--no-open", t.TempDir())
	if code != 1 || !strings.Contains(errOut, "--lang") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestRejectsAnUnknownLanguage(t *testing.T) {
	if code, _, errOut, _ := umlv(t, "--lang", "cobol", t.TempDir()); code != 2 || !strings.Contains(errOut, "cobol") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestStopsOnABrokenPolicyWithItsLine(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("editor = \"vscode\"\nlibraries = [\n"), 0o644)
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !regexp.MustCompile(`policy\.toml:\d+:`).MatchString(errOut) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func readPage(t *testing.T, dir string) facts.Page {
	t.Helper()
	var p facts.Page
	b, _ := os.ReadFile(filepath.Join(dir, ".umlv/data.json"))
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestMetricsRunsTheTestsAndLightsTheLamps(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "2 modules: 0 red, 0 amber, 2 green, 0 unlit") {
		t.Fatalf("summary = %q", out)
	}
	p := readPage(t, dir)
	if p.CoverageAt == "" || p.Bands["red"] != "over 12" {
		t.Fatalf("coverageAt = %q, bands = %v", p.CoverageAt, p.Bands)
	}
}

func TestAPlainRunReusesTheLastReport(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	umlv(t, "--metrics", "--no-open", dir)
	if _, out, _, _ := umlv(t, "--no-open", dir); !strings.Contains(out, "2 green") {
		t.Fatalf("summary = %q", out)
	}
}

func TestFailingTestsWarnButStillWriteThePage(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	os.WriteFile(filepath.Join(dir, "bad_test.go"), []byte("package shop\n\nimport \"testing\"\n\nfunc TestBad(t *testing.T) { t.Fatal(\"no\") }\n"), 0o644)
	code, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, "tests exited with code") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestNoReportWarnsWithTheLanguagesHint(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[coverage]\ncommand = [\"true\"]\n"), 0o644)
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, "no coverage report") || !strings.Contains(errOut, "Go needs nothing extra") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.Contains(out, "none measured") {
		t.Fatalf("summary = %q", out)
	}
}

func TestMissingProgramLeavesLampsUnlitEvenWithAnOldReport(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	if code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir); code != 0 || !strings.Contains(out, "2 green") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[coverage]\ncommand = [\"no-such-tool-xyz\"]\n"), 0o644)
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.Contains(out, "none measured") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	if !strings.Contains(errOut, "no-such-tool-xyz is not installed") || !strings.Contains(errOut, "Go needs nothing extra") {
		t.Fatalf("stderr = %q", errOut)
	}
	if p := readPage(t, dir); p.CoverageAt != "" {
		t.Fatalf("coverageAt = %q, want none", p.CoverageAt)
	}
}

func TestSummaryPointsToTheWarningRatherThanAskingForMetricsAfterMetricsRan(t *testing.T) {
	dir := copyShop(t)
	if _, out, _, _ := umlv(t, "--no-open", dir); !strings.Contains(out, "none measured (run with --metrics)") {
		t.Fatalf("plain run summary = %q", out)
	}
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[coverage]\ncommand = [\"true\"]\n"), 0o644)
	_, out, _, _ := umlv(t, "--metrics", "--no-open", dir)
	if !strings.Contains(out, "none measured (see the warning above)") || strings.Contains(out, "run with --metrics") {
		t.Fatalf("--metrics summary = %q", out)
	}
}

// The tutorial gives a levels line for examples/bakery and says nothing
// breaks it; this reads that very line, so the two cannot drift apart.
func TestTheTutorialsLevelsRankTheWholeExampleAndNothingBreaksThem(t *testing.T) {
	text, err := os.ReadFile("../../docs/tutorial.md")
	if err != nil {
		t.Fatal(err)
	}
	line := regexp.MustCompile(`(?m)^    (levels = .*)$`).FindSubmatch(text)
	if line == nil {
		t.Fatal("docs/tutorial.md has no levels line")
	}
	dir := copyTree(t, "../../examples/bakery", "bakery")
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), append(line[1], '\n'), 0o644)
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || strings.Contains(errOut, "note:") || strings.Contains(errOut, "dependency rule") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	p := readPage(t, dir)
	levels := map[string]int{}
	for _, m := range p.Modules {
		levels[m.ID] = m.Level
	}
	want := map[string]int{"bakery/cmd/bakery": 1, "bakery/report": 2, "bakery/orders/cart": 3, "bakery/orders/checkout": 3, "bakery/menu": 4, "bakery/money": 5}
	if p.Levels != 5 || !reflect.DeepEqual(levels, want) {
		t.Fatalf("levels = %d, modules = %v", p.Levels, levels)
	}
}

// docs/tutorial.md describes these lamps on examples/bakery, so a change in
// scoring has to fail here before it quietly makes the tutorial wrong.
func TestTheTutorialExampleLightsTheLampsTheTutorialDescribes(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the example's own go test")
	}
	dir := copyTree(t, "../../examples/bakery", "bakery")
	if code, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir); code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	p := readPage(t, dir)
	got := map[string]facts.Grade{}
	for _, m := range p.Modules {
		got[m.ID] = m.Grade
	}
	want := map[string]facts.Grade{
		"bakery/cmd/bakery": facts.Green, "bakery/menu": facts.Green, "bakery/money": facts.Green,
		"bakery/orders/cart": facts.Green, "bakery/orders/checkout": facts.Amber, "bakery/report": facts.Red,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("grades = %v, want %v", got, want)
	}
	// orders/ is green although checkout inside it is amber: its four
	// functions, taken together, score 7.6.
	folders := map[string]facts.Grade{}
	for k, f := range p.Folders {
		folders[k] = f.Grade
	}
	if want := map[string]facts.Grade{"cmd": facts.Green, "orders": facts.Green}; !reflect.DeepEqual(folders, want) {
		t.Fatalf("folder grades = %v, want %v", folders, want)
	}
	if len(p.Libraries) != 1 || p.Libraries[0].Name != "github.com/BurntSushi/toml" {
		t.Fatalf("libraries = %v", p.Libraries)
	}
}
