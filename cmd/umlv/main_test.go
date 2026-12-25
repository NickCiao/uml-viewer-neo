package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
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

func TestAFileIsWrittenBesideItsPlaceAndMovedIntoIt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a file that is open cannot be replaced there")
	}
	path := filepath.Join(t.TempDir(), ".umlv", "data.json")
	if err := put(path, []byte("the first scan")); err != nil {
		t.Fatal(err)
	}
	reading, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reading.Close()
	if err := put(path, []byte("the second")); err != nil {
		t.Fatal(err)
	}
	// Whoever opened the file before still reads all of what it held then.
	old, _ := io.ReadAll(reading)
	now, _ := os.ReadFile(path)
	if string(old) != "the first scan" || string(now) != "the second" {
		t.Errorf("a reader from before reads %q and one from after %q; want each scan whole", old, now)
	}
	if left, _ := filepath.Glob(path + "*"); len(left) != 1 {
		t.Errorf("files left: %v, want only the one", left)
	}
	// It is written under a name nothing else has. Another umlv may be
	// writing the same file, and what is there by a name already is not
	// umlv's to write to, or through.
	names, was := []string{"taken", "linked", "free"}, newName
	newName = func() string { name := names[0]; names = names[1:]; return name }
	files(t, filepath.Dir(path), map[string]string{"data.json.taken.new": "another's", "theirs": "another's"})
	if err := os.Symlink(filepath.Join(filepath.Dir(path), "theirs"), path+".linked.new"); err != nil {
		t.Fatal(err)
	}
	err = put(path, []byte("the third"))
	if newName = was; err != nil {
		t.Errorf("with the first names it drew taken: %v", err)
	}
	for _, theirs := range []string{path + ".taken.new", filepath.Join(filepath.Dir(path), "theirs")} {
		if text, _ := os.ReadFile(theirs); string(text) != "another's" {
			t.Errorf("%s now holds %q", filepath.Base(theirs), text)
		}
	}
	if st, err := os.Lstat(path); err != nil || !st.Mode().IsRegular() {
		t.Errorf("the file put is %v, %v; want a file of its own", st.Mode(), err)
	}
	if now, _ := os.ReadFile(path); string(now) != "the third" || len(names) != 0 {
		t.Errorf("the file holds %q, with names left to draw: %v", now, names)
	}
	// one that cannot take its place says so, and leaves nothing beside it
	taken := filepath.Join(filepath.Dir(path), "taken")
	files(t, taken, map[string]string{"inside": ""})
	if err := put(taken, []byte("the third")); err == nil {
		t.Error("a file was put where a folder is")
	}
	if left, _ := filepath.Glob(taken + "*"); len(left) != 1 {
		t.Errorf("files left: %v, want only the folder", left)
	}
	if err := put(filepath.Join(path, "under", "a file"), nil); err == nil {
		t.Error("a file was put under a file")
	}
}

func TestScansEverySampleRepoEndToEnd(t *testing.T) {
	for language, modules := range map[string]int{"golang": 2, "python": 5, "typescript": 5, "rust": 8} {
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
	if got := explain(&facts.MissingToolError{Tool: "cargo"}); !strings.Contains(got, "cargo is not installed") || !strings.Contains(got, "rustup.rs") {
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

func TestProposalsGroupTheModulesAnotherWayOnThePage(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	policy := func(text string) { os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte(text), 0o644) }
	// the shop has two modules: shop, at the top, and internal/cart
	policy("[[proposals]]\nname = \"Cart at the top\"\n[proposals.groups]\nparts = [\"internal/cart\", \"crat\"]\n" +
		"[[proposals]]\nname = \"Only the cart\"\nomit = [\"shop\"]\n")
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, `umlv: note: Nothing matches "crat" in proposal "Cart at the top" in .umlv/policy.toml.`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	if !strings.HasPrefix(out, "umlv: 2 modules, none measured") {
		t.Fatalf("summary = %q", out) // a proposal changes nothing about the code as built
	}
	p := readPage(t, dir)
	const cart = "github.com/acme/shop/internal/cart"
	want := []facts.Proposal{
		{ID: "cart-at-the-top", Name: "Cart at the top", Trees: map[string][]string{cart: {"parts", "cart"}}, Folders: facts.Folders{}},
		{ID: "only-the-cart", Name: "Only the cart", Trees: map[string][]string{}, Omit: []string{"github.com/acme/shop"}, Folders: facts.Folders{}},
	}
	if !reflect.DeepEqual(p.Proposals, want) {
		t.Fatalf("proposals = %+v", p.Proposals)
	}
	if got := p.Modules[1]; got.ID != cart || !reflect.DeepEqual(got.Tree, []string{"internal", "cart"}) {
		t.Fatalf("the cart as built = %+v", got)
	}
	html, _ := os.ReadFile(filepath.Join(dir, ".umlv/index.html"))
	if !strings.Contains(string(html), `"id":"cart-at-the-top"`) {
		t.Fatal("the page does not carry the proposal")
	}
	// a proposal reads the scan after omit: what the policy leaves out is not there to move
	policy("omit = [\"internal\"]\n[[proposals]]\nname = \"P\"\n[proposals.groups]\nparts = [\"internal/cart\"]\n")
	if _, _, errOut, _ := umlv(t, "--no-open", dir); !strings.Contains(errOut, `Nothing matches "internal/cart" in proposal "P"`) {
		t.Fatalf("stderr = %s", errOut)
	}
	// one that the code has come to rule out is left off the page, which is made all the same, and
	// said why: here, two packages called cart in one folder
	os.MkdirAll(filepath.Join(dir, "other/cart"), 0o755)
	os.WriteFile(filepath.Join(dir, "other/cart/cart.go"), []byte("package cart\n"), 0o644)
	policy("[[proposals]]\nname = \"Carts\"\n[proposals.groups]\ncarts = [\"internal/cart\", \"other/cart\"]\n" +
		"[[proposals]]\nname = \"Only the cart\"\nomit = [\"shop\"]\n")
	code, out, errOut, _ = umlv(t, "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 3 modules") ||
		!strings.Contains(errOut, `umlv: note: Proposal "Carts" in .umlv/policy.toml is not shown: internal/cart and other/cart would both be at carts/cart; put them in different groups, or leave one out.`) {
		t.Fatalf("exit %d: %s%s", code, out, errOut)
	}
	if p := readPage(t, dir); len(p.Proposals) != 1 || p.Proposals[0].ID != "only-the-cart" || len(p.Notes) != 1 {
		t.Fatalf("proposals = %+v, notes = %q; want the one that can be shown, and a note of the other", p.Proposals, p.Notes)
	}
	// one the policy itself gets wrong stops the run
	policy("[[proposals]]\nname = \"Two\"\n[[proposals]]\nname = \"two!\"\n")
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, `policy.toml: the proposals "Two" and "two!" would share a link, "two"`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	// and so does a key written where a proposal's groups have not ended, which is said, not taken for a group
	policy("[[proposals]]\nname = \"P\"\n[proposals.groups]\nparts = [\"internal/cart\"]\nomit = [\"shop\"]\n")
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, `policy.toml: proposal "P": no group can be called "omit"`) {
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

// files writes each file, named from dir, with its folders.
func files(t *testing.T, dir string, texts map[string]string) {
	t.Helper()
	for name, text := range texts {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func trees(p facts.Page) map[string]string {
	out := map[string]string{}
	for _, m := range p.Modules {
		out[m.ID] = strings.Join(m.Tree, "/")
	}
	return out
}

// withWeb adds a small JavaScript project to dir's web/ folder.
func withWeb(t *testing.T, dir string) {
	t.Helper()
	for name, src := range map[string]string{
		"web/package.json":  `{"type": "module"}`,
		"web/app.js":        "import { helper } from './lib/helper.js';\nexport function start(x) {\n  if (x) {\n    return helper(x);\n  }\n  return 0;\n}\n",
		"web/lib/helper.js": "export const helper = (x) => x + 1;\n",
	} {
		os.MkdirAll(filepath.Join(dir, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func byID(p facts.Page) map[string]facts.PageModule {
	out := map[string]facts.PageModule{}
	for _, m := range p.Modules {
		out[m.ID] = m
	}
	return out
}

func TestScansASecondLanguageItFindsInASubFolder(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 4 modules, none measured") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	m := byID(readPage(t, dir))
	app, cart := m["web/app.js"], m["github.com/acme/shop/internal/cart"]
	if app.Lang != "typescript" || !reflect.DeepEqual(app.Tree, []string{"web", "app"}) || app.Source != "web/app.js" ||
		!reflect.DeepEqual(app.Uses, []string{"web/lib/helper.js"}) || app.Functions[0].File != "web/app.js" {
		t.Fatalf("app = %+v", app)
	}
	if cart.Lang != "go" || !reflect.DeepEqual(cart.Tree, []string{"internal", "cart"}) {
		t.Fatalf("cart = %+v", cart)
	}
	if got := m["web/lib/helper.js"].Tree; !reflect.DeepEqual(got, []string{"web", "lib", "helper"}) {
		t.Fatalf("helper tree = %v", got)
	}
}

func TestLangScansOnlyThatLanguageAtTheTopOfTheRepo(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	if code, out, errOut, _ := umlv(t, "--lang", "go", "--no-open", dir); code != 0 || !strings.HasPrefix(out, "umlv: 2 modules") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
}

func TestThePolicysSourcesChooseWhatToScan(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	policy := func(text string) { os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte(text), 0o644) }
	policy("[[sources]]\nlang = \"typescript\"\nroot = \"./web/\"\n")
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	m := byID(readPage(t, dir))
	if code != 0 || len(m) != 2 || m["web/app.js"].Lang != "typescript" {
		t.Fatalf("exit %d, modules %v: %s", code, m, errOut)
	}
	policy("[[sources]]\nlang = \"cobol\"\n")
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, "policy.toml: sources: unknown language \"cobol\"") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	policy("[[sources]]\nlang = \"go\"\nroot = \"nowhere\"\n")
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, `"nowhere" is not a folder in this repo`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestASubFolderSourceThatCannotBeScannedIsLeftOutWithANote(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	// a PATH with go and nothing else, so node is missing
	goBin, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\nexec \""+goBin+"\" \"$@\"\n"), 0o755)
	t.Setenv("PATH", bin)
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 2 modules") ||
		!strings.Contains(errOut, "umlv: note: Left out typescript (web): node is not installed or not on PATH; install Node.js") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	// a policy written now would lack the libraries of the source left out, for good: none is kept yet
	if _, err := os.Stat(filepath.Join(dir, ".umlv/policy.toml")); err == nil {
		t.Fatal("a policy was written from a scan with a source left out")
	}
	// asked for by name, the same source must scan
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[[sources]]\nlang = \"go\"\n[[sources]]\nlang = \"typescript\"\nroot = \"web\"\n"), 0o644)
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, "node is not installed") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestTheFirstSourceMustScanAndSaysWhichItIs(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	t.Setenv("PATH", t.TempDir()) // neither go nor node
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 1 || !strings.Contains(errOut, "umlv: go: go is not installed or not on PATH; install Go") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestTwoLanguagesAtTheTopEachKeepTheirRealFolders(t *testing.T) {
	dir := copyShop(t)
	files(t, dir, map[string]string{
		"package.json":            `{"name": "shop-tools"}`,
		"web/src/app.ts":          "import { get } from './internal/api';\nexport const run = () => get();\n",
		"web/src/internal/api.ts": "export const get = () => 1;\n",
		"internal/cart.ts":        "export const size = () => 0;\n", // beside the Go package internal/cart
		// none of these is the repo's own code
		"internal/cart/testdata/site/app.js": "export const a = () => 1;\n",
		"venv/lib/site-packages/x/y.js":      "export const b = () => 1;\n",
		"htmlcov/coverage_html.js":           "export const c = () => 1;\n",
	})
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	p := readPage(t, dir)
	want := map[string]string{
		"github.com/acme/shop": "shop", "github.com/acme/shop/internal/cart": "internal/cart",
		// alone, the TypeScript scanner would drop web/ and src/ and put these beside Go's folders
		"web/src/app.ts": "web/src/app", "web/src/internal/api.ts": "web/src/internal/api",
		"internal/cart.ts": "internal/cart.ts",
	}
	if got := trees(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("trees = %v", got)
	}
	if uses := byID(p)["web/src/app.ts"].Uses; !reflect.DeepEqual(uses, []string{"web/src/internal/api.ts"}) {
		t.Fatalf("uses = %v", uses)
	}
	// with real folders a name in the policy means one thing: all of web/
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("omit = [\"web\"]\n"), 0o644)
	if _, _, errOut, _ := umlv(t, "--no-open", dir); !strings.Contains(errOut, "Left out 2 modules") {
		t.Fatalf("stderr = %s", errOut)
	}
}

func TestAnImportOfASiblingSourceIsAnArrowNotALibrary(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "mono")
	files(t, dir, map[string]string{
		"apps/web/package.json":    `{"name": "@acme/web"}`,
		"apps/web/src/main.ts":     "import { Button } from '@acme/ui';\nimport { other } from '../../../packages/ui/src/other';\nimport { z } from 'zod';\nexport const main = () => [Button, other, z];\n",
		"packages/ui/package.json": `{"name": "@acme/ui"}`,
		"packages/ui/src/index.ts": "export const Button = () => 1;\n",
		"packages/ui/src/other.ts": "export const other = () => 2;\n",
	})
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	p := readPage(t, dir)
	if uses := byID(p)["apps/web/src/main.ts"].Uses; !reflect.DeepEqual(uses, []string{"lib:zod", "packages/ui/src/index.ts", "packages/ui/src/other.ts"}) {
		t.Fatalf("uses = %v", uses)
	}
	// the first policy is written from every source, and does not take the repo's own package for a library
	policy, _ := os.ReadFile(filepath.Join(dir, ".umlv/policy.toml"))
	if !strings.Contains(string(policy), `libraries = ["zod"]`) {
		t.Fatalf("policy:\n%s", policy)
	}
}

func TestARootModuleAndWhatSharesItsNameAreBothOnThePage(t *testing.T) {
	const moved = "umlv: note: The repo's top module shares the place \"shop\" with another module, and goes by \"shop (root)\", on the page and in the policy, where \"shop\" no longer means it.\n"
	scan := func(dir string) (facts.Page, string) {
		t.Helper()
		code, _, errOut, _ := umlv(t, "--no-open", dir)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		return readPage(t, dir), errOut
	}

	// Go: the root package has the name of a folder that holds a package. The folder keeps the
	// place, and the root package goes beside it.
	goRepo := filepath.Join(t.TempDir(), "repo")
	files(t, goRepo, map[string]string{
		"go.mod":       "module example.com/shop\n\ngo 1.22\n",
		"shop.go":      "package shop\n\nimport inner \"example.com/shop/shop\"\n\nfunc Open() int { return inner.Count() }\n",
		"shop/shop.go": "package shop\n\nfunc Count() int { return 1 }\n",
	})
	p, errOut := scan(goRepo)
	want := map[string]string{"example.com/shop": "shop (root)", "example.com/shop/shop": "shop"}
	if !reflect.DeepEqual(trees(p), want) || !strings.Contains(errOut, moved) {
		t.Fatalf("go: trees %v, stderr %q", trees(p), errOut)
	}
	// its new name is the one a policy has for it; the old one is the folder's alone
	for omit, left := range map[string]int{"shop (root)": 1, "shop": 1} {
		files(t, goRepo, map[string]string{".umlv/policy.toml": fmt.Sprintf("omit = [%q]\n", omit)})
		if p, _ := scan(goRepo); len(p.Modules) != left || p.Modules[0].Tree[0] == omit {
			t.Errorf("go: with %q left out the page has %v", omit, trees(p))
		}
	}

	// Python: the package's own module and a file of its name in it. The file has its name to go by.
	pyRepo := filepath.Join(t.TempDir(), "repo")
	files(t, pyRepo, map[string]string{
		"pyproject.toml":   "[project]\nname = \"shop\"\nversion = \"0.1\"\n",
		"shop/__init__.py": "from .shop import price\n\n\ndef open_shop(n):\n    return price(n)\n",
		"shop/shop.py":     "def price(n):\n    return n * 2\n",
		"shop/cart.py":     "def count():\n    return 1\n",
	})
	p, errOut = scan(pyRepo)
	want = map[string]string{"shop/__init__.py": "shop", "shop/shop.py": "shop.py", "shop/cart.py": "cart"}
	if !reflect.DeepEqual(trees(p), want) || strings.Contains(errOut, "top module") {
		t.Fatalf("python: trees %v, stderr %q", trees(p), errOut)
	}

	// Two languages: a Go root package beside a plain file of its name keeps its place, so a
	// policy that names both goes on meaning what it did.
	both := filepath.Join(t.TempDir(), "repo")
	files(t, both, map[string]string{
		"go.mod":            "module example.com/tool\n\ngo 1.22\n",
		"main.go":           "package main\n\nfunc main() {}\n",
		"pyproject.toml":    "[project]\nname = \"tool\"\nversion = \"0.1\"\n",
		"main.py":           "import util\n\n\ndef run():\n    return util.f()\n",
		"util.py":           "def f():\n    return 1\n",
		".umlv/policy.toml": "levels = [[\"main\"], [\"main.py\"], [\"util\"]]\n",
	})
	p, errOut = scan(both)
	want = map[string]string{"example.com/tool": "main", "main.py": "main.py", "util.py": "util"}
	if m := byID(p); !reflect.DeepEqual(trees(p), want) || strings.Contains(errOut, "top module") || m["example.com/tool"].Level != 1 || m["main.py"].Level != 2 {
		t.Fatalf("go and python: trees %v, levels %d and %d, stderr %q", trees(p), m["example.com/tool"].Level, m["main.py"].Level, errOut)
	}
}

func TestARootModuleIsNotDrawnAsAFolderItIsNotIn(t *testing.T) {
	const moved = "umlv: note: The repo's top module has the name of the folder \"shop\", and goes by \"shop (root)\", on the page and in the policy, where \"shop\" no longer means it.\n"
	scan := func(dir string) (facts.Page, string) {
		t.Helper()
		code, _, errOut, _ := umlv(t, "--no-open", dir)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		return readPage(t, dir), errOut
	}
	// The folder "shop" has no package of its own, only one in it. The root package, of the same
	// name, is at the top of the repo: on the place "shop" it would be the folder's box.
	dir := filepath.Join(t.TempDir(), "repo")
	files(t, dir, map[string]string{
		"go.mod":            "module example.com/shop\n\ngo 1.22\n",
		"shop.go":           "package shop\n\nimport \"example.com/shop/shop/cart\"\n\nfunc Open() { cart.Add() }\n",
		"shop/cart/cart.go": "package cart\n\nfunc Add() {}\n",
	})
	p, errOut := scan(dir)
	want := map[string]string{"example.com/shop": "shop (root)", "example.com/shop/shop/cart": "shop/cart"}
	if !reflect.DeepEqual(trees(p), want) || !strings.Contains(errOut, moved) {
		t.Fatalf("trees %v, stderr %q", trees(p), errOut)
	}
	// a policy has the two apart: the folder by its name, the root package by its own
	for omit, left := range map[string]string{"shop (root)": "example.com/shop/shop/cart", "shop": "example.com/shop"} {
		files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("omit = [%q]\n", omit)})
		if p, _ := scan(dir); len(p.Modules) != 1 || p.Modules[0].ID != left {
			t.Errorf("with %q left out the page has %v, want only %s", omit, trees(p), left)
		}
	}
	// and a package that comes to the folder later finds the root package where it was
	files(t, dir, map[string]string{".umlv/policy.toml": "", "shop/shop.go": "package shop\n\nfunc Count() int { return 1 }\n"})
	p, errOut = scan(dir)
	want["example.com/shop/shop"] = "shop"
	if !reflect.DeepEqual(trees(p), want) || !strings.Contains(errOut, moved) {
		t.Fatalf("with a package in the folder: trees %v, stderr %q", trees(p), errOut)
	}
}

func TestARootModuleWithAFileGoesByTheFilesNameBesideAFolderOfItsName(t *testing.T) {
	note := func(file string) string {
		return fmt.Sprintf("umlv: note: The repo's top module has the name of the folder \"shop\", and goes by %q, on the page and in the policy, where \"shop\" no longer means it.\n", file)
	}
	scan := func(dir string) (facts.Page, string) {
		t.Helper()
		code, _, errOut, _ := umlv(t, "--no-open", dir)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		return readPage(t, dir), errOut
	}
	// A TypeScript package "shop": its entry point is the top module, and src/shop a folder with
	// one file in it and no index of its own. The two import each other, and still do.
	ts := filepath.Join(t.TempDir(), "shop")
	files(t, ts, map[string]string{
		"package.json":     "{\"name\": \"shop\"}\n",
		"src/index.ts":     "import { add } from './shop/cart';\nexport function open(): number { return add(); }\n",
		"src/shop/cart.ts": "import { open } from '../index';\nexport function add(): number { return 1; }\nexport function again(): number { return open(); }\n",
		"src/till.ts":      "export function ring(): number { return 1; }\n",
	})
	p, errOut := scan(ts)
	want := map[string]string{"src/index.ts": "index.ts", "src/shop/cart.ts": "shop/cart", "src/till.ts": "till"}
	if m := byID(p); !reflect.DeepEqual(trees(p), want) || !strings.Contains(errOut, note("index.ts")) ||
		!reflect.DeepEqual(m["src/index.ts"].Uses, []string{"src/shop/cart.ts"}) || !reflect.DeepEqual(m["src/shop/cart.ts"].Uses, []string{"src/index.ts"}) {
		t.Fatalf("typescript: trees %v, uses %v and %v, stderr %q", trees(p), m["src/index.ts"].Uses, m["src/shop/cart.ts"].Uses, errOut)
	}

	// A Rust package "shop" with a module of its name that has a file below it. mod.rs is the
	// folder's own module and sits on its place, as index.ts does above, and the package's own
	// module, which is not in that folder, goes by lib.rs.
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("no cargo to read the Rust package with")
	}
	rs := filepath.Join(t.TempDir(), "shop")
	files(t, rs, map[string]string{
		"Cargo.toml":       "[package]\nname = \"shop\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"src/lib.rs":       "pub mod shop;\n\npub fn open() -> i32 {\n    shop::cart::add()\n}\n",
		"src/shop/mod.rs":  "pub mod cart;\n",
		"src/shop/cart.rs": "pub fn add() -> i32 {\n    1\n}\n",
	})
	p, errOut = scan(rs)
	want = map[string]string{"src/lib.rs": "lib.rs", "src/shop/mod.rs": "shop", "src/shop/cart.rs": "shop/cart"}
	if !reflect.DeepEqual(trees(p), want) || !strings.Contains(errOut, note("lib.rs")) {
		t.Fatalf("rust: trees %v, stderr %q", trees(p), errOut)
	}
	if m := byID(p)["src/shop/mod.rs"]; m.Name != "shop" {
		t.Fatalf("rust: mod.rs is named %q", m.Name)
	}
	// The same module written the other way, as src/shop.rs beside its folder, has the same place.
	os.Remove(filepath.Join(rs, "src/shop/mod.rs"))
	files(t, rs, map[string]string{"src/shop.rs": "pub mod cart;\n"})
	p, errOut = scan(rs)
	want = map[string]string{"src/lib.rs": "lib.rs", "src/shop.rs": "shop", "src/shop/cart.rs": "shop/cart"}
	if !reflect.DeepEqual(trees(p), want) || !strings.Contains(errOut, note("lib.rs")) {
		t.Fatalf("rust, shop.rs beside its folder: trees %v, stderr %q", trees(p), errOut)
	}
	// With no folder of its name, the package's own module keeps the place, and the plain file
	// goes by its file name. A note is only for the top module, which has not moved.
	os.RemoveAll(filepath.Join(rs, "src/shop"))
	files(t, rs, map[string]string{"src/shop.rs": "pub fn add() -> i32 {\n    1\n}\n", "src/lib.rs": "pub mod shop;\n\npub fn open() -> i32 {\n    shop::add()\n}\n"})
	p, errOut = scan(rs)
	want = map[string]string{"src/lib.rs": "shop", "src/shop.rs": "shop.rs"}
	if !reflect.DeepEqual(trees(p), want) || strings.Contains(errOut, "note:") {
		t.Fatalf("rust, shop.rs alone: trees %v, stderr %q", trees(p), errOut)
	}
}

func TestTwoGoModulesWithOneNameAreToldApartAndScoredApart(t *testing.T) {
	if testing.Short() {
		t.Skip("runs go test in two small modules")
	}
	dir := filepath.Join(t.TempDir(), "services")
	service := func(name, fn, test string) map[string]string {
		return map[string]string{
			name + "/go.mod":        "module app\n\ngo 1.21\n",
			name + "/main.go":       "package main\n\nimport \"app/db\"\n\nfunc main() { db." + fn + "() }\n",
			name + "/db/db.go":      "package db\n\nfunc " + fn + "() int { return 1 }\n",
			name + "/db/db_test.go": test,
		}
	}
	files(t, dir, service("a", "Open", "package db\n\nimport \"testing\"\n\nfunc TestOpen(t *testing.T) { Open() }\n"))
	files(t, dir, service("b", "Connect", "package db\n"))
	code, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, `umlv: note: 2 modules of go (b) share an ID with another source's and have " (b)" added to theirs.`) {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	p := readPage(t, dir)
	want := map[string]string{"app": "a", "app/db": "a/db", "app (b)": "b", "app/db (b)": "b/db"}
	if got := trees(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("trees = %v", got)
	}
	m := byID(p)
	open, connect := m["app/db"].Functions[0], m["app/db (b)"].Functions[0]
	if open.Name != "Open" || open.Coverage == nil || *open.Coverage != 1 || connect.Name != "Connect" || connect.Coverage == nil || *connect.Coverage != 0 {
		t.Fatalf("Open = %+v, Connect = %+v", open, connect)
	}
	if uses := m["app (b)"].Uses; !reflect.DeepEqual(uses, []string{"app/db (b)"}) {
		t.Fatalf("b's main uses %v", uses)
	}
	// each module's report sits in the repo's own .umlv, under the source's folder, and nowhere else
	for _, name := range []string{"a", "b"} {
		if _, err := os.Stat(filepath.Join(dir, ".umlv/raw", name, "cover.out")); err != nil {
			t.Fatalf("no report for %s in the repo's .umlv: %v", name, err)
		}
		if _, err := os.Stat(filepath.Join(dir, name, ".umlv")); err == nil {
			t.Fatalf("%s/.umlv was written", name)
		}
	}
}

func TestAGoSourceBelowItsGoModIsStillMeasured(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[[sources]]\nlang = \"go\"\nroot = \"internal\"\n"), 0o644)
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 1 module: 0 red, 0 amber, 1 green, 0 unlit") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	cart := readPage(t, dir).Modules[0]
	if cart.Source != "internal/cart" || cart.Functions[0].Coverage == nil {
		t.Fatalf("cart = %+v", cart)
	}
}

func TestTheOldestReportDatesTheCoverage(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	files(t, dir, map[string]string{
		".umlv/policy.toml":   "[[sources]]\nlang = \"go\"\n[[sources]]\nlang = \"typescript\"\nroot = \"web\"\nreport = \"cov.json\"\n",
		".umlv/raw/cover.out": "mode: set\n",
		"web/cov.json":        "{}",
	})
	older, newer := time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC), time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	goReport, webReport := filepath.Join(dir, ".umlv/raw/cover.out"), filepath.Join(dir, "web/cov.json")
	for _, c := range []struct{ goAt, webAt time.Time }{{older, newer}, {newer, older}} {
		os.Chtimes(goReport, c.goAt, c.goAt)
		os.Chtimes(webReport, c.webAt, c.webAt)
		if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		if at := readPage(t, dir).CoverageAt; at != "2026-03-01T10:00:00Z" {
			t.Fatalf("coverageAt = %q with go at %v and web at %v", at, c.goAt, c.webAt)
		}
	}
}

func TestLangAndTheFirstSourcesOwnSettingsEachWinWhereTheyShould(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	policy := func(text string) { os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte(text), 0o644) }
	// --lang wins over the policy's sources, but keeps the settings the policy gives that source
	policy("[[sources]]\nlang = \"typescript\"\nroot = \"web\"\n[[sources]]\nlang = \"go\"\ncommand = [\"true\", \"go-source\"]\n")
	code, out, errOut, _ := umlv(t, "--lang", "go", "--metrics", "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 2 modules") || !strings.Contains(errOut, "umlv: running true go-source\n") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	// the first source's own command wins over [coverage], which still gives it a report path
	policy("[coverage]\ncommand = [\"false\"]\nreport = \"r.out\"\n[[sources]]\nlang = \"go\"\ncommand = [\"true\", \"own\"]\n")
	_, _, errOut, _ = umlv(t, "--metrics", "--no-open", dir)
	if !strings.Contains(errOut, "umlv: running true own\n") || !strings.Contains(errOut, filepath.Join("my shop", "r.out")) {
		t.Fatalf("stderr = %s", errOut)
	}
	// and [coverage] gives the command when the first source sets only its report
	policy("[coverage]\ncommand = [\"true\", \"shared\"]\n[[sources]]\nlang = \"go\"\nreport = \"mine.out\"\n")
	_, _, errOut, _ = umlv(t, "--metrics", "--no-open", dir)
	if !strings.Contains(errOut, "umlv: running true shared\n") || !strings.Contains(errOut, filepath.Join("my shop", "mine.out")) {
		t.Fatalf("stderr = %s", errOut)
	}
	// a bad --lang is a mistake on the command line, whatever state the policy is in
	policy("this is not toml [\n")
	if code, _, errOut, _ := umlv(t, "--lang", "cobol", "--no-open", dir); code != 2 || !strings.Contains(errOut, "cobol") {
		t.Fatalf("exit %d: %s", code, errOut)
	}
}

func TestASourcesRootMustBeAFolderInsideTheRepo(t *testing.T) {
	dir := copyShop(t)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "elsewhere")); err != nil {
		t.Skip("cannot make a symlink here")
	}
	for root, want := range map[string]string{"go.mod": "is not a folder in this repo", "elsewhere": "leads out of this repo"} {
		os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[[sources]]\nlang = \"go\"\nroot = \""+root+"\"\n"), 0o644)
		if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 1 || !strings.Contains(errOut, want) {
			t.Fatalf("%s: exit %d: %s", root, code, errOut)
		}
	}
}

func TestEachSourceIsMeasuredByItself(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	withWeb(t, dir)
	files(t, dir, map[string]string{"web/consts.js": "export const LIMIT = 3;\n"}) // a module with no functions
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 5 modules: 0 red, 0 amber, 2 green, 3 unlit") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	// [coverage] is the first source's, so the hint for another says to list the sources
	if !strings.Contains(errOut, "umlv: no known way to run the typescript (web) tests; list the sources in .umlv/policy.toml and give this one a command") {
		t.Fatalf("stderr = %s", errOut)
	}
	p := readPage(t, dir)
	m := byID(p)
	if p.CoverageAt == "" || m["web/lib/helper.js"].Grade != facts.Unlit || m["github.com/acme/shop"].Grade != facts.Green {
		t.Fatalf("coverageAt %q, modules %+v", p.CoverageAt, p.Modules)
	}
	// with nothing to score it would be green, were its own source measured; Go's report says nothing of it
	if m["web/consts.js"].Grade != facts.Unlit {
		t.Fatalf("consts = %+v", m["web/consts.js"])
	}
	// the policy's [coverage] is the first source's alone
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[coverage]\ncommand = [\"true\"]\n"), 0o644)
	_, _, errOut, _ = umlv(t, "--metrics", "--no-open", dir)
	if !strings.Contains(errOut, "umlv: running true\n") || !strings.Contains(errOut, "no known way to run the typescript (web) tests") {
		t.Fatalf("stderr = %s", errOut)
	}
	// a source the policy leaves out altogether is not measured at all
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("omit = [\"web\"]\n"), 0o644)
	if _, _, errOut, _ = umlv(t, "--metrics", "--no-open", dir); strings.Contains(errOut, "typescript") {
		t.Fatalf("stderr = %s", errOut)
	}
}

func TestASourcesOwnCommandAndReportMeasureIt(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	real, _ := filepath.EvalSymlinks(dir)
	file := filepath.Join(real, "web/app.js")
	at := func(line, col int) string {
		return fmt.Sprintf(`{"start": {"line": %d, "column": %d}, "end": {"line": %d, "column": 40}}`, line, col, line)
	}
	report := fmt.Sprintf(`{%q: {"path": %q, "statementMap": {"0": %s, "1": %s, "2": %s}, "s": {"0": 1, "1": 1, "2": 1}}}`,
		file, file, at(3, 2), at(4, 4), at(6, 2))
	os.WriteFile(filepath.Join(dir, "web/saved.json"), []byte(report), 0o644)
	os.MkdirAll(filepath.Join(dir, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte(
		"[coverage]\ncommand = [\"true\"]\n"+ // the first source: runs, writes nothing
			"[[sources]]\nlang = \"go\"\n"+
			"[[sources]]\nlang = \"typescript\"\nroot = \"web\"\ncommand = [\"cp\", \"saved.json\", \"{report}\"]\nreport = \"cov/final.json\"\n"), 0o644)
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.HasPrefix(out, "umlv: 4 modules: 0 red, 0 amber, 1 green, 3 unlit") {
		t.Fatalf("exit %d, summary %q: %s", code, out, errOut)
	}
	if !strings.Contains(errOut, "umlv: running cp saved.json {report} in web\n") || !strings.Contains(errOut, "umlv: running true\n") {
		t.Fatalf("stderr = %s", errOut)
	}
	m := byID(readPage(t, dir))
	app := m["web/app.js"]
	if app.Grade != facts.Green || app.Functions[0].Coverage == nil || *app.Functions[0].Coverage != 1 || *app.Functions[0].CRAP != 2 {
		t.Fatalf("app = %+v", app)
	}
	// helper.js is not in the report, and the Go command wrote none: both stay unlit
	if m["web/lib/helper.js"].Grade != facts.Unlit || m["github.com/acme/shop"].Grade != facts.Unlit {
		t.Fatalf("modules = %+v", m)
	}
	if _, err := os.Stat(filepath.Join(dir, "web/cov/final.json")); err != nil {
		t.Fatal("the report is not where the source's report path says")
	}
}

func TestATestRunSaysWhichFilesNodeWasNotHandedUnlessThePolicyNamesTheCommand(t *testing.T) {
	if testing.Short() {
		t.Skip("runs Node's own test runner")
	}
	dir := t.TempDir()
	const test = "import test from 'node:test';\nimport assert from 'node:assert';\n"
	files(t, dir, map[string]string{
		"package.json":    `{"type": "module"}`,
		"lib/calc.js":     "export const add = (a, b) => a + b;\nexport const sub = (a, b) => a - b;\n",
		"lib/add.test.js": test + "import { add } from './calc.js';\ntest('add', () => { assert.equal(add(1, 2), 3); });\n",
		"lib/sub.test.ts": test + "import { sub } from './calc.js';\ntest('sub', () => { assert.equal(sub(3, 2), 1); });\n",
	})
	code, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	ran := "--test-reporter-destination=stdout lib/add.test.js\n" +
		"umlv: left out 1 file that node --test would also run by name (TypeScript, or not importing node:test): lib/sub.test.ts."
	if code != 0 || !strings.Contains(errOut, ran) {
		t.Fatalf("exit %d; want the one test handed to Node and the other said, in:\n%s", code, errOut)
	}
	calc := byID(readPage(t, dir))["lib/calc.js"]
	if len(calc.Functions) != 2 || *calc.Functions[0].Coverage != 1 || *calc.Functions[1].Coverage != 0 {
		t.Fatalf("calc = %+v; want add covered and sub, which only the test left out calls, not", calc)
	}

	// a command of the policy's own is not Node's list, and nothing is left out of it
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("[coverage]\ncommand = [\"true\"]\n"), 0o644)
	if _, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir); !strings.Contains(errOut, "umlv: running true\n") || strings.Contains(errOut, "left out") {
		t.Fatalf("with the policy's own command umlv said:\n%s", errOut)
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

// goProfile is the Go sample's real coverage profile, by its full path.
func goProfile(t *testing.T) string {
	t.Helper()
	profile, err := filepath.Abs("../../internal/lang/golang/testdata/cover.out")
	if err != nil {
		t.Fatal(err)
	}
	return profile
}

// tested has umlv run the Go sample's tests, which here only put the
// sample's real profile where their report goes. umlv saw them run, and
// knows what each file held when they did.
func tested(t *testing.T, dir string) {
	t.Helper()
	files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("[coverage]\ncommand = [\"cp\", %q, \"{report}\"]\n", goProfile(t))})
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.Contains(out, "2 green, 0 unlit") || strings.Contains(errOut, "changed") {
		t.Fatalf("the tests: exit %d, summary %q, stderr %q", code, out, errOut)
	}
}

// add writes more at the end of a file of the repo: the lines above stay
// where the report has them, and the file is another all the same.
func add(t *testing.T, dir, file, more string) {
	t.Helper()
	was, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		t.Fatal(err)
	}
	files(t, dir, map[string]string{file: string(was) + more})
}

const cartStale = "umlv: 1 file has changed since the tests last ran, so its functions are not measured: internal/cart/cart.go. Run umlv --metrics to measure them again.\n"

func TestAFileChangedSinceTheTestsRanIsNotScoredByTheirReport(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	run := func(args ...string) (string, string, facts.Page) {
		t.Helper()
		code, out, errOut, _ := umlv(t, append(args, "--no-open", dir)...)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		return out, errOut, readPage(t, dir)
	}
	scored := func(when string) {
		t.Helper()
		if out, errOut, p := run(); !strings.Contains(out, "2 green, 0 unlit") || strings.Contains(errOut, "changed") || p.Stale != nil {
			t.Fatalf("%s: summary %q, stderr %q, stale %v", when, out, errOut, p.Stale)
		}
	}
	ranAt := readPage(t, dir).CoverageAt
	cart := filepath.Join(dir, "internal/cart/cart.go")
	was, _ := os.ReadFile(cart)

	scored("with nothing changed since the tests")
	// saved again as it was, an hour from now: it is the file the tests ran, whatever its time says
	later := time.Now().Add(time.Hour)
	os.Chtimes(cart, later, later)
	scored("with cart.go saved again as it was")

	// three lines put on top of cart.go: every line the report names holds something else now
	os.WriteFile(cart, append([]byte("// one\n// two\n// three\n"), was...), 0o644)
	out, errOut, p := run()
	if !strings.Contains(out, "1 green, 1 unlit") || !strings.Contains(errOut, cartStale) {
		t.Fatalf("with cart.go changed since the tests: summary %q, stderr %q", out, errOut)
	}
	m := byID(p)
	c, shop := m["github.com/acme/shop/internal/cart"], m["github.com/acme/shop"]
	if !slices.Equal(p.Stale, []string{"internal/cart/cart.go"}) || c.Grade != facts.Unlit || c.Stats != nil {
		t.Fatalf("stale = %v, cart = %+v", p.Stale, c)
	}
	for _, f := range c.Functions {
		if f.Coverage != nil || f.CRAP != nil {
			t.Errorf("%s of the changed file is scored: %+v", f.Name, f)
		}
	}
	// the rest is scored as before, and the report keeps its date
	if shop.Grade != facts.Green || shop.Functions[0].Coverage == nil || p.CoverageAt != ranAt {
		t.Fatalf("shop = %+v, coverageAt = %q, was %q", shop, p.CoverageAt, ranAt)
	}

	// put back as it was, the file is the one the tests ran again
	os.WriteFile(cart, was, 0o644)
	scored("with cart.go put back")

	// changed once more, and the tests run again: they ran what it holds now
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	if out, errOut, p = run("--metrics"); !strings.Contains(out, "2 green, 0 unlit") || strings.Contains(errOut, "changed") || p.Stale != nil {
		t.Fatalf("with the tests run again: summary %q, stderr %q, stale %v", out, errOut, p.Stale)
	}
	scored("after the tests ran again")
}

func TestAFileChangedWhileTheTestsRanIsNotScoredByThem(t *testing.T) {
	dir := copyShop(t)
	// The tests take their time, and someone goes on working: cart.go is saved before the report
	// is written. Which of the two the tests ran, no one can tell.
	slow := fmt.Sprintf("echo '// saved meanwhile' >> internal/cart/cart.go && cp '%s' '{report}'", goProfile(t))
	files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("[coverage]\ncommand = [\"sh\", \"-c\", %q]\n", slow)})
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	const during = "umlv: 1 file changed while the tests ran, so its functions are not measured: internal/cart/cart.go. Run umlv --metrics again to measure them.\n"
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || !strings.Contains(errOut, during) || !slices.Equal(p.Stale, []string{"internal/cart/cart.go"}) {
		t.Fatalf("exit %d, summary %q, stderr %q, stale %v", code, out, errOut, p.Stale)
	}
	// a plain run after it knows the same of the file
	code, out, errOut, _ = umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || !strings.Contains(errOut, cartStale) || !slices.Equal(p.Stale, []string{"internal/cart/cart.go"}) {
		t.Fatalf("the plain run after: exit %d, summary %q, stderr %q, stale %v", code, out, errOut, p.Stale)
	}
}

func TestAReportUmlvDidNotSeeWrittenIsTakenAsItIs(t *testing.T) {
	plain := func(dir, when string) {
		t.Helper()
		code, out, errOut, _ := umlv(t, "--no-open", dir)
		// and the page says that umlv cannot tell what has changed, which is not that nothing has
		if p := readPage(t, dir); code != 0 || !strings.Contains(out, "2 green, 0 unlit") || strings.Contains(errOut, "changed") || p.Stale != nil || p.StaleKnown {
			t.Fatalf("%s: exit %d, summary %q, stderr %q, stale %v, known %v", when, code, out, errOut, p.Stale, p.StaleKnown)
		}
	}
	profile, _ := os.ReadFile(goProfile(t))

	// A report of a test run of the person's own, or one fetched from CI into a fresh checkout:
	// umlv does not know what the files held when it was made, and the times of files say little.
	dir := copyShop(t)
	files(t, dir, map[string]string{".umlv/raw/cover.out": string(profile)})
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	plain(dir, "with a report of the person's own")

	// The same for another report written over the one of umlv's own run: what umlv kept is of that run.
	dir = copyShop(t)
	tested(t, dir)
	report := filepath.Join(dir, ".umlv/raw/cover.out")
	st, _ := os.Stat(report)
	os.WriteFile(report, append(profile, "github.com/acme/shop/internal/cart/nowhere.go:3.18,3.29 1 1\n"...), 0o644)
	os.Chtimes(report, st.ModTime(), st.ModTime())
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	plain(dir, "with umlv's report written over")
	// A report is known by what it holds, not by its time: the one umlv's run wrote is that run's
	// at any time, as it is in a copy of the repo, or after a touch.
	later := st.ModTime().Add(time.Hour)
	os.WriteFile(report, profile, 0o644)
	os.Chtimes(report, later, later)
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, cartStale) || !readPage(t, dir).StaleKnown {
		t.Fatalf("with the report as umlv's run wrote it, at another time: exit %d, stderr %q", code, errOut)
	}
}

func TestAChangedFileThePolicyLeavesOffThePageIsNotSpokenOf(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	files(t, dir, map[string]string{".umlv/policy.toml": "omit = [\"internal\"]\n"})
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || strings.Contains(errOut, "changed") || p.Stale != nil || !strings.Contains(out, "1 green, 0 unlit") {
		t.Fatalf("exit %d, summary %q, stderr %q, stale %v", code, out, errOut, p.Stale)
	}
}

func TestAChangedFileTwoSourcesBothScanIsCountedOnce(t *testing.T) {
	dir := copyShop(t)
	cp := fmt.Sprintf("command = [\"cp\", %q, \"{report}\"]\n", goProfile(t))
	files(t, dir, map[string]string{".umlv/policy.toml": "[[sources]]\nlang = \"go\"\n" + cp + "[[sources]]\nlang = \"go\"\nroot = \"internal\"\n" + cp})
	if code, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir); code != 0 || strings.Contains(errOut, "changed") {
		t.Fatalf("the tests: exit %d, stderr %q", code, errOut)
	}
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(errOut, cartStale) || !slices.Equal(p.Stale, []string{"internal/cart/cart.go"}) {
		t.Fatalf("exit %d, stderr %q, stale %v", code, errOut, p.Stale)
	}
	// with another, the files are told in the order of their names, whichever source had which
	add(t, dir, "shop.go", "\n// more\n")
	code, _, errOut, _ = umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !slices.Equal(p.Stale, []string{"internal/cart/cart.go", "shop.go"}) || !p.StaleKnown ||
		!strings.Contains(errOut, "umlv: 2 files have changed since the tests last ran, so their functions are not measured: internal/cart/cart.go, shop.go. ") {
		t.Fatalf("exit %d, stderr %q, stale %v", code, errOut, p.Stale)
	}
	// A file one source's tests ran as it is now is scored by them, whatever the other source
	// knows of it: here the second source's report is one umlv knows nothing of.
	os.Remove(filepath.Join(dir, ".umlv/raw/internal/go.tested.json"))
	code, _, errOut, _ = umlv(t, "--no-open", dir)
	p := readPage(t, dir)
	if code != 0 || !slices.Equal(p.Stale, []string{"shop.go"}) || byID(p)["github.com/acme/shop/internal/cart"].Grade == facts.Unlit ||
		!strings.Contains(errOut, "umlv: 1 file has changed since the tests last ran, so its functions are not measured: shop.go. ") {
		t.Fatalf("with cart.go scored by the second source: exit %d, stderr %q, stale %v", code, errOut, p.Stale)
	}
	// with one report it did not see written, umlv cannot tell all that has changed
	if p.StaleKnown {
		t.Fatal("the page says all the changed files are known")
	}
}

func TestAPageWithNothingMeasuredDoesNotSayItKnowsWhatHasChanged(t *testing.T) {
	// No test has run and there is no report: nothing has changed since, and nothing says so.
	dir := copyShop(t)
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "2 modules, none measured") || p.CoverageAt != "" || p.Stale != nil || p.StaleKnown {
		t.Fatalf("exit %d, summary %q, stderr %q, coverage at %q, stale %v, known %v", code, out, errOut, p.CoverageAt, p.Stale, p.StaleKnown)
	}
}

func TestAFileTheReportSaysNothingOfIsNotCalledChanged(t *testing.T) {
	dir := copyShop(t)
	// there when the tests began, though their report does not name it
	files(t, dir, map[string]string{"internal/cart/extra.go": "package cart\n\nfunc Extra() int { return 1 }\n"})
	tested(t, dir)
	// No line of it is scored, before or after: what is graded is as the tests ran it.
	add(t, dir, "internal/cart/extra.go", "\n// more\n")
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	p := readPage(t, dir)
	if code != 0 || strings.Contains(errOut, "changed") || p.Stale != nil || !p.StaleKnown || !strings.Contains(out, "2 green, 0 unlit") {
		t.Fatalf("exit %d, summary %q, stderr %q, stale %v, known %v", code, out, errOut, p.Stale, p.StaleKnown)
	}
	for _, f := range byID(p)["github.com/acme/shop/internal/cart"].Functions {
		if measured := f.Coverage != nil; measured != (f.Name != "Extra") {
			t.Errorf("%s measured: %v", f.Name, measured)
		}
	}
}

func TestAFileThatWasNotThereWhenTheTestsBeganHasChanged(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	stale := func(want string) {
		t.Helper()
		code, out, errOut, _ := umlv(t, "--no-open", dir)
		said := "umlv: 1 file has changed since the tests last ran, so its functions are not measured: " + want + ". Run umlv --metrics to measure them again.\n"
		p := readPage(t, dir)
		if code != 0 || !strings.Contains(out, "1 green, 1 unlit") || !strings.Contains(errOut, said) || !slices.Equal(p.Stale, []string{want}) ||
			byID(p)["github.com/acme/shop/internal/cart"].Grade != facts.Unlit {
			t.Fatalf("exit %d, summary %q, stderr %q, stale %v", code, out, errOut, p.Stale)
		}
	}
	// A new file in the package: the tests never ran its function, and the functions they did run
	// are not all of the package any more.
	files(t, dir, map[string]string{"internal/cart/extra.go": "package cart\n\nfunc Extra() int { return 1 }\n"})
	stale("internal/cart/extra.go")
	os.Remove(filepath.Join(dir, "internal/cart/extra.go"))

	// A file under a new name: the report has it by the old one, so its functions have no score,
	// and the rest of the package would be graded without them.
	if err := os.Rename(filepath.Join(dir, "internal/cart/cart.go"), filepath.Join(dir, "internal/cart/basket.go")); err != nil {
		t.Fatal(err)
	}
	stale("internal/cart/basket.go")

	// the tests run again, and what they find is what there is
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if p := readPage(t, dir); code != 0 || strings.Contains(errOut, "changed") || p.Stale != nil || !strings.Contains(out, "1 green, 1 unlit") {
		t.Fatalf("after the tests ran again: exit %d, summary %q, stderr %q, stale %v", code, out, errOut, p.Stale)
	}
}

func TestAFileSavedWhileAnotherSourcesTestsRanIsNotScored(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	real, _ := filepath.EvalSymlinks(dir)
	file := filepath.Join(real, "web/app.js")
	at := func(line, col int) string {
		return fmt.Sprintf(`{"start": {"line": %d, "column": %d}, "end": {"line": %d, "column": 40}}`, line, col, line)
	}
	report := fmt.Sprintf(`{%q: {"path": %q, "statementMap": {"0": %s, "1": %s, "2": %s}, "s": {"0": 1, "1": 1, "2": 1}}}`,
		file, file, at(3, 2), at(4, 4), at(6, 2))
	os.WriteFile(filepath.Join(dir, "web/saved.json"), []byte(report), 0o644)
	// The Go tests come first and take their time. Meanwhile app.js is saved with two lines on
	// top: its own tests then run it as it is, but the scan has its functions where they were.
	slow := fmt.Sprintf("printf '// saved\\n// meanwhile\\n' | cat - web/app.js > web/app.new && mv web/app.new web/app.js && cp '%s' '{report}'", goProfile(t))
	files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("[[sources]]\nlang = \"go\"\ncommand = [\"sh\", \"-c\", %q]\n", slow) +
		"[[sources]]\nlang = \"typescript\"\nroot = \"web\"\ncommand = [\"cp\", \"saved.json\", \"{report}\"]\n"})
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	const during = "umlv: 1 file changed while the tests ran, so its functions are not measured: web/app.js. Run umlv --metrics again to measure them.\n"
	p := readPage(t, dir)
	if code != 0 || !strings.Contains(errOut, during) || !slices.Equal(p.Stale, []string{"web/app.js"}) || byID(p)["web/app.js"].Grade != facts.Unlit {
		t.Fatalf("exit %d, summary %q, stderr %q, stale %v, app %+v", code, out, errOut, p.Stale, byID(p)["web/app.js"])
	}
	// the Go files are as the Go tests ran them
	if shop := byID(p)["github.com/acme/shop"]; shop.Grade != facts.Green {
		t.Fatalf("shop = %+v", shop)
	}
}

func TestAPackageWithOneFileChangedSinceTheTestsHasNoGrade(t *testing.T) {
	dir := copyShop(t)
	// a second file in the cart package, which the tests ran too
	files(t, dir, map[string]string{"internal/cart/extra.go": "package cart\n\nfunc Extra() int { return 1 }\n"})
	profile, _ := os.ReadFile(goProfile(t))
	withExtra := filepath.Join(t.TempDir(), "cover.out")
	os.WriteFile(withExtra, append(profile, "github.com/acme/shop/internal/cart/extra.go:3.18,3.29 1 1\n"...), 0o644)
	files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("[coverage]\ncommand = [\"cp\", %q, \"{report}\"]\n", withExtra)})
	if code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir); code != 0 || !strings.Contains(out, "2 green, 0 unlit") {
		t.Fatalf("the tests: exit %d, summary %q, stderr %q", code, out, errOut)
	}
	if _, graded := readPage(t, dir).Folders["internal"]; !graded {
		t.Fatalf("the folder of the packages has no grade: %v", readPage(t, dir).Folders)
	}

	// extra.go changes. The functions of cart.go keep their scores, but they are not all of the
	// package any more: a lamp lit by them alone could turn green for a file being saved. So could
	// the lamp of the folder the package is in.
	add(t, dir, "internal/cart/extra.go", "\n// more\n")
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	p := readPage(t, dir)
	cart := byID(p)["github.com/acme/shop/internal/cart"]
	if code != 0 || !strings.Contains(out, "1 green, 1 unlit") || !slices.Equal(p.Stale, []string{"internal/cart/extra.go"}) || cart.Grade != facts.Unlit || cart.Stats != nil {
		t.Fatalf("exit %d, summary %q, stderr %q, stale %v, cart %+v", code, out, errOut, p.Stale, cart)
	}
	if internal, graded := p.Folders["internal"]; graded {
		t.Fatalf("the folder of the changed package is graded: %+v", internal)
	}
	for _, f := range cart.Functions {
		if scored := f.CRAP != nil; scored != (f.File == "internal/cart/cart.go") {
			t.Errorf("%s of %s scored: %v", f.Name, f.File, scored)
		}
	}
}

func TestTheWarningOfChangedFilesNamesAFewAndCountsTheRest(t *testing.T) {
	const since, again = " changed since the tests last ran, so ", " Run umlv --metrics to measure them again.\n"
	for _, c := range []struct {
		stale  []string
		tested bool
		want   string
	}{
		{nil, false, ""},
		{nil, true, ""},
		{[]string{"a.go"}, false, "umlv: 1 file has" + since + "its functions are not measured: a.go." + again},
		{[]string{"a.go", "b.go"}, false, "umlv: 2 files have" + since + "their functions are not measured: a.go, b.go." + again},
		{[]string{"a.go", "b.go", "c.go"}, false, "umlv: 3 files have" + since + "their functions are not measured: a.go, b.go, c.go." + again},
		{[]string{"a.go", "b.go", "c.go", "d.go", "e.go"}, false, "umlv: 5 files have" + since + "their functions are not measured: a.go, b.go, c.go and 2 more." + again},
		// after a test run of this very scan, running the tests is not news: the files changed under them
		{[]string{"a.go"}, true, "umlv: 1 file changed while the tests ran, so its functions are not measured: a.go. Run umlv --metrics again to measure them.\n"},
		{[]string{"a.go", "b.go"}, true, "umlv: 2 files changed while the tests ran, so their functions are not measured: a.go, b.go. Run umlv --metrics again to measure them.\n"},
	} {
		var said strings.Builder
		if covering.sayStale(c.stale, c.tested, &said); said.String() != c.want {
			t.Errorf("of %v umlv said %q, want %q", c.stale, said.String(), c.want)
		}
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
