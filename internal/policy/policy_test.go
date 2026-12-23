package policy

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func lib(name string) facts.Import { return facts.Import{To: name, Module: name} }

func TestTopLibrariesCountsModulesNotImports(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "a", Imports: []facts.Import{lib("zod"), lib("zod"), lib("katex"), {To: "fmt", Std: true}, {To: "b", Project: true}}},
		{ID: "b", Imports: []facts.Import{lib("katex")}},
		{ID: "c", Imports: []facts.Import{lib("marked")}},
	}}
	if got := TopLibraries(scan, 2); !reflect.DeepEqual(got, []string{"katex", "marked"}) {
		t.Fatalf("got %v", got)
	}
}

func TestWriteThenLoadRoundTrips(t *testing.T) {
	root := t.TempDir()
	if _, ok, err := Load(root); ok || err != nil {
		t.Fatalf("missing policy: ok=%v err=%v", ok, err)
	}
	want := Policy{Libraries: []string{"zod", "@scope/pkg"}, Omit: []string{"src/generated"}, Editor: "cursor"}
	if err := Write(root, want); err != nil {
		t.Fatal(err)
	}
	got, ok, err := Load(root)
	if err != nil || !ok || !reflect.DeepEqual(got.Libraries, want.Libraries) || !reflect.DeepEqual(got.Omit, want.Omit) || got.Editor != "cursor" {
		t.Fatalf("got %+v ok=%v err=%v", got, ok, err)
	}
	text, _ := os.ReadFile(filepath.Join(root, File))
	if !strings.Contains(string(text), "# [coverage]") {
		t.Fatalf("written policy has no commented coverage example:\n%s", text)
	}
}

func TestLoadGivesTheLineOfASyntaxError(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(root, File), []byte("editor = \"vscode\"\nlibraries = [\n"), 0o644)
	_, _, err := Load(root)
	if err == nil || !regexp.MustCompile(`policy\.toml:\d+:`).MatchString(err.Error()) {
		t.Fatalf("err = %v", err)
	}
}

func TestLoadRejectsAnUnknownEditor(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(root, File), []byte("editor = \"emacs\"\n"), 0o644)
	if _, _, err := Load(root); err == nil || !strings.Contains(err.Error(), "emacs") {
		t.Fatalf("err = %v", err)
	}
}

func TestEditorPrefixEscapesSpaces(t *testing.T) {
	got := Policy{Editor: "vscode"}.EditorPrefix("/Users/nick/My Repo")
	if got != "vscode://file/Users/nick/My%20Repo/" {
		t.Fatalf("got %q", got)
	}
}

func writePolicy(t *testing.T, text string) string {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".umlv"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, File), []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestLoadReadsACustomCoverageCommand(t *testing.T) {
	root := writePolicy(t, "editor = \"cursor\"\n[coverage]\ncommand = [\"make\", \"cover\"]\nreport = \"build/cover.out\"\n")
	p, ok, err := Load(root)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if !reflect.DeepEqual(p.Coverage.Command, []string{"make", "cover"}) || p.Coverage.Report != "build/cover.out" {
		t.Fatalf("coverage = %+v", p.Coverage)
	}
}

func TestLoadDefaultsALeftOutOrEmptyEditorToVscode(t *testing.T) {
	for _, text := range []string{"libraries = []\n", "editor = \"\"\n"} {
		p, _, err := Load(writePolicy(t, text))
		if err != nil || p.Editor != "vscode" {
			t.Fatalf("%q: editor = %q, err = %v", text, p.Editor, err)
		}
	}
}

func TestLoadNamesTheFileWhenAValueHasTheWrongType(t *testing.T) {
	_, ok, err := Load(writePolicy(t, "editor = 5\n"))
	if !ok || err == nil || !strings.Contains(err.Error(), "policy.toml") {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestTopLibrariesNamesAnImportByItsPathWhenItHasNoModule(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "a", Imports: []facts.Import{{To: "left-pad"}}},
		{ID: "b", Imports: []facts.Import{{To: "left-pad"}}},
	}}
	if got := TopLibraries(scan, 8); !reflect.DeepEqual(got, []string{"left-pad"}) {
		t.Fatalf("got %v", got)
	}
}

func TestDefaultPicksTheTopLibrariesAndVscode(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{{ID: "a", Imports: []facts.Import{lib("zod")}}}}
	p := Default(scan)
	if p.Editor != "vscode" || !reflect.DeepEqual(p.Libraries, []string{"zod"}) {
		t.Fatalf("got %+v", p)
	}
}

func TestWriteFailsWhenUmlvIsNotAFolder(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, ".umlv"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Write(root, Policy{Editor: "vscode"}); err == nil {
		t.Fatal("writing under a file must fail")
	}
}

func TestTheDefaultPolicyOmitsNothingButShowsHow(t *testing.T) {
	root := t.TempDir()
	if err := Write(root, Policy{Editor: "vscode"}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(root, File))
	if !strings.Contains(string(text), "\nomit = []\n") || !strings.Contains(string(text), "\"orders/legacy\"") {
		t.Fatalf("written policy:\n%s", text)
	}
}

func TestOmitFromLeavesOutWhatItNamesAndWhatIsInsideIt(t *testing.T) {
	scan := facts.Scan{Notes: []string{"from the scanner"}, Modules: []facts.Module{
		{ID: "src/index.ts", Name: "shop", File: "src/index.ts"},
		{ID: "src/orders/legacy.ts", Path: "orders/legacy", Name: "legacy", File: "src/orders/legacy.ts"},
		{ID: "src/orders/legacy/old.ts", Path: "orders/legacy/old", Name: "old", File: "src/orders/legacy/old.ts"},
		{ID: "src/orders/legacyish.ts", Path: "orders/legacyish", Name: "legacyish", File: "src/orders/legacyish.ts"},
		{ID: "src/gen/api.ts", Path: "gen/api", Name: "api", File: "src/gen/api.ts"},
	}}
	before := facts.Scan{Notes: append([]string{}, scan.Notes...), Modules: append([]facts.Module{}, scan.Modules...)}
	// by place in the tree, by path in the repo, a typo, and an entry that would cover everything
	got := Policy{Omit: []string{"orders/legacy/", "./src/gen", "./ordres/", "/"}}.OmitFrom(scan)
	var ids []string
	for _, m := range got.Modules {
		ids = append(ids, m.ID)
	}
	if !reflect.DeepEqual(ids, []string{"src/index.ts", "src/orders/legacyish.ts"}) {
		t.Fatalf("kept %v", ids)
	}
	want := []string{"from the scanner", "Left out 3 modules named under omit in .umlv/policy.toml.",
		`Nothing matches "./ordres/" under omit in .umlv/policy.toml.`}
	if !reflect.DeepEqual(got.Notes, want) {
		t.Fatalf("notes = %q", got.Notes)
	}
	if !reflect.DeepEqual(scan, before) {
		t.Fatal("OmitFrom changed the scan it was given")
	}
}

func TestOmitEntriesThatOverlapAllCountAsMatched(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "src/gen/api.ts", Path: "gen/api", File: "src/gen/api.ts"},
		{ID: "src/internal/lang/go.ts", Path: "internal/lang/go", File: "src/internal/lang/go.ts"},
	}}
	got := Policy{Omit: []string{"internal", "internal/lang", "src/gen", "gen"}}.OmitFrom(scan)
	if len(got.Modules) != 0 || !reflect.DeepEqual(got.Notes, []string{"Left out 2 modules named under omit in .umlv/policy.toml."}) {
		t.Fatalf("got %+v", got)
	}
}

// A flat Python package: its __init__.py is the box "shop", and every file sits under shop/.
func TestOmitReadsAnEntryAsABoxNameBeforeARepoPath(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "shop/__init__.py", Name: "shop", File: "shop/__init__.py"},
		{ID: "shop/checkout.py", Path: "checkout", Name: "checkout", File: "shop/checkout.py"},
		{ID: "shop/cart/basket.py", Path: "cart/basket", Name: "basket", File: "shop/cart/basket.py"},
	}}
	ids := func(s facts.Scan) (out []string) {
		for _, m := range s.Modules {
			out = append(out, m.ID)
		}
		return out
	}
	if got := ids(Policy{Omit: []string{"shop"}}.OmitFrom(scan)); !reflect.DeepEqual(got, []string{"shop/checkout.py", "shop/cart/basket.py"}) {
		t.Fatalf("omit shop kept %v", got)
	}
	if got := ids(Policy{Omit: []string{"shop/cart"}}.OmitFrom(scan)); !reflect.DeepEqual(got, []string{"shop/__init__.py", "shop/checkout.py"}) {
		t.Fatalf("omit shop/cart kept %v", got)
	}
}

func TestOmitFromWithNothingToOmitKeepsEverything(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{{ID: "a", Path: "a"}, {ID: "b", Path: "b"}}}
	if got := (Policy{}).OmitFrom(scan); !reflect.DeepEqual(got, scan) {
		t.Fatalf("got %+v", got)
	}
	got := Policy{Omit: []string{"a"}}.OmitFrom(scan)
	if len(got.Modules) != 1 || got.Notes[0] != "Left out 1 module named under omit in .umlv/policy.toml." {
		t.Fatalf("got %+v", got)
	}
}

func rankScan() facts.Scan {
	return facts.Scan{Notes: []string{"from the scanner"}, Modules: []facts.Module{
		{ID: "cmd/app", Path: "cmd/app", Dir: "cmd/app"},
		{ID: "internal/lang", Path: "internal/lang", Dir: "internal/lang"},
		{ID: "internal/lang/golang", Path: "internal/lang/golang", Dir: "internal/lang/golang"},
		{ID: "internal/policy", Path: "internal/policy", Dir: "internal/policy"},
		{ID: "internal/facts", Path: "internal/facts", Dir: "internal/facts"},
		{ID: "web", Path: "web", Dir: "web"},
	}}
}

func ranked(t *testing.T, scan facts.Scan, levels ...Level) (facts.Scan, map[string]int) {
	t.Helper()
	out, ranks, err := Policy{Levels: levels}.Ranked(scan)
	if err != nil {
		t.Fatal(err)
	}
	return out, ranks
}

func TestRankedGivesEachModuleTheLevelOfTheNameThatCoversFewest(t *testing.T) {
	scan, ranks := ranked(t, rankScan(), Level{"cmd"}, Level{"internal/", "./internal/lang/golang"}, Level{"internal/facts"})
	want := map[string]int{"cmd/app": 1, "internal/lang": 2, "internal/lang/golang": 2, "internal/policy": 2, "internal/facts": 3}
	if !reflect.DeepEqual(ranks, want) {
		t.Fatalf("ranks = %v", ranks)
	}
	notes := []string{"from the scanner", "Levels in .umlv/policy.toml cover 5 of 6 modules; imports to or from the rest are not checked: web."}
	if !reflect.DeepEqual(scan.Notes, notes) {
		t.Fatalf("notes = %q", scan.Notes)
	}
	// a narrower name in an earlier level still wins over a wider one in a later level
	_, ranks = ranked(t, rankScan(), Level{"internal/lang"}, Level{"internal"})
	if ranks["internal/lang/golang"] != 1 || ranks["internal/policy"] != 2 || ranks["web"] != 0 {
		t.Fatalf("ranks = %v", ranks)
	}
	// a folder holding one module covers no more than the module does, but the deeper name is still the closer
	one := facts.Scan{Modules: []facts.Module{{ID: "m/internal/cart", Path: "internal/cart", Dir: "internal/cart"}, {ID: "m", Name: "shop"}}}
	if _, ranks = ranked(t, one, Level{"internal"}, Level{"internal/cart"}); ranks["m/internal/cart"] != 2 {
		t.Fatalf("deeper name second: ranks = %v", ranks)
	}
	if _, ranks = ranked(t, one, Level{"internal/cart"}, Level{"internal"}); ranks["m/internal/cart"] != 1 {
		t.Fatalf("deeper name first: ranks = %v", ranks)
	}
}

// A TypeScript repo: the page drops src/, so a folder has two spellings.
func tsScan() facts.Scan {
	module := func(file, place string) facts.Module { return facts.Module{ID: file, Path: place, File: file} }
	return facts.Scan{Modules: []facts.Module{
		module("src/app/main.ts", "app/main"), module("src/db/q.ts", "db/q"), module("src/core/x.ts", "core/x"),
		module("src/orders/a.ts", "orders/a"), module("src/orders/x/a.ts", "orders/x/a"), module("src/gen/api.ts", "gen/api"),
	}}
}

func TestRankedComparesNamesByWhatTheyCoverNotHowTheyAreSpelt(t *testing.T) {
	// "src" is a path in the repo and "db" a name on the page; "db" is the narrower, though no longer
	_, ranks := ranked(t, tsScan(), Level{"src"}, Level{"db"})
	if ranks["src/db/q.ts"] != 2 || ranks["src/app/main.ts"] != 1 || ranks["src/core/x.ts"] != 1 {
		t.Fatalf("ranks = %v", ranks)
	}
	// the longer spelling "src/orders" covers more than "orders/x"
	_, ranks = ranked(t, tsScan(), Level{"src/orders"}, Level{"app"}, Level{"orders/x"})
	if ranks["src/orders/x/a.ts"] != 3 || ranks["src/orders/a.ts"] != 1 || ranks["src/app/main.ts"] != 2 {
		t.Fatalf("ranks = %v", ranks)
	}
}

func TestRankedRejectsOneFolderInTwoLevelsUnderTwoSpellings(t *testing.T) {
	for _, levels := range [][]Level{{{"gen"}, {"src/gen"}}, {{"src/gen"}, {"gen"}}, {{"src/gen"}, {"app"}, {"gen/api"}}} {
		_, _, err := Policy{Levels: levels}.Ranked(tsScan())
		if err == nil || !strings.Contains(err.Error(), "cover gen/api equally closely but are in different levels") {
			t.Fatalf("%v: err = %v", levels, err)
		}
	}
	// in one level the two spellings agree, and a narrower third name settles a tie between wider ones
	if _, ranks := ranked(t, tsScan(), Level{"gen", "src/gen"}); ranks["src/gen/api.ts"] != 1 {
		t.Fatalf("ranks = %v", ranks)
	}
	if _, ranks := ranked(t, tsScan(), Level{"src/orders"}, Level{"orders"}, Level{"orders/x"}, Level{"orders/a"}); ranks["src/orders/x/a.ts"] != 3 || ranks["src/orders/a.ts"] != 4 {
		t.Fatalf("ranks = %v", ranks)
	}
}

func TestRankedNotesNamesThatMatchNothingAndModulesNoLevelCovers(t *testing.T) {
	in := rankScan()
	scan, ranks := ranked(t, in, Level{"cmd", "./cdm/"}, Level{""})
	want := []string{"from the scanner", `Nothing matches "./cdm/" under levels in .umlv/policy.toml.`,
		"Levels in .umlv/policy.toml cover 1 of 6 modules; imports to or from the rest are not checked: internal/lang, internal/lang/golang, internal/policy and 2 more."}
	if !reflect.DeepEqual(scan.Notes, want) || len(ranks) != 1 {
		t.Fatalf("notes = %q, ranks = %v", scan.Notes, ranks)
	}
	if len(in.Notes) != 1 {
		t.Fatal("Ranked changed the scan it was given")
	}
	// every module ranked: nothing to add; no levels: nothing at all
	if scan, _ := ranked(t, in, Level{"cmd", "internal", "web"}); !reflect.DeepEqual(scan, in) {
		t.Fatalf("all covered: %+v", scan)
	}
	if scan, ranks := ranked(t, in); len(ranks) != 0 || !reflect.DeepEqual(scan, in) {
		t.Fatalf("no levels: %v, %+v", ranks, scan)
	}
	// names that all match nothing rank nothing, and say only that
	scan, ranks = ranked(t, in, Level{"nope"})
	if len(ranks) != 0 || len(scan.Notes) != 2 {
		t.Fatalf("notes = %q, ranks = %v", scan.Notes, ranks)
	}
}

// The modules no level covers are named as the page names them, not by their files.
func TestRankedNamesUncoveredModulesByTheirPlace(t *testing.T) {
	scan, _ := ranked(t, tsScan(), Level{"app"})
	want := "Levels in .umlv/policy.toml cover 1 of 6 modules; imports to or from the rest are not checked: db/q, core/x, orders/a and 2 more."
	if len(scan.Notes) != 1 || scan.Notes[0] != want {
		t.Fatalf("notes = %q", scan.Notes)
	}
}

// A scan's notes may sit in a slice with room to spare; what OmitFrom and
// Ranked add goes into a copy, never into that room.
func TestOmitFromAndRankedLeaveTheNotesTheyWereGivenAlone(t *testing.T) {
	notes := append(make([]string, 0, 8), "from the scanner")
	in := rankScan()
	in.Notes = notes
	Policy{Omit: []string{"web", "nope"}}.OmitFrom(in)
	ranked(t, in, Level{"cmd", "nope"})
	if spare := notes[:cap(notes)]; spare[1] != "" || spare[2] != "" {
		t.Fatalf("written into the caller's notes: %q", spare)
	}
	// and a scan that cannot be ranked comes back as it was, with no ranks
	in = tsScan()
	in.Notes = notes
	out, ranks, err := Policy{Levels: []Level{{"gen", "nope"}, {"src/gen"}}}.Ranked(in)
	if err == nil || ranks != nil || !reflect.DeepEqual(out, in) {
		t.Fatalf("out = %+v, ranks = %v, err = %v", out, ranks, err)
	}
}

func TestRankedReadsAnEntryAsABoxNameBeforeARepoPath(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "src/cart/basket.ts", Path: "cart/basket", File: "src/cart/basket.ts"},
		{ID: "src/gen/api.ts", Path: "gen/api", File: "src/gen/api.ts"},
	}}
	_, ranks := ranked(t, scan, Level{"cart"}, Level{"src/gen"})
	if ranks["src/cart/basket.ts"] != 1 || ranks["src/gen/api.ts"] != 2 {
		t.Fatalf("ranks = %v", ranks)
	}
}

func loadText(t *testing.T, text string) (Policy, error) {
	t.Helper()
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(root, File), []byte(text), 0o644)
	p, _, err := Load(root)
	return p, err
}

func TestLoadRejectsANameInTwoLevelsButNotTwiceInOne(t *testing.T) {
	if _, err := loadText(t, "levels = [[\"cmd\"], [\"app\", \"./cmd/\"]]\n"); err == nil || !strings.Contains(err.Error(), `levels names "./cmd/" in two levels`) {
		t.Fatalf("err = %v", err)
	}
	p, err := loadText(t, "levels = [[\"cmd\", \"cmd/\"], [\"app\"]]\n")
	if err != nil || !reflect.DeepEqual(p.Levels, []Level{{"cmd", "cmd/"}, {"app"}}) {
		t.Fatalf("levels = %v, err = %v", p.Levels, err)
	}
}

func TestLoadDropsEmptyLevelsSoTheyDoNotShiftTheCount(t *testing.T) {
	p, err := loadText(t, "levels = [[], [\"cmd\"], [\"\", \"./\"], [\"money\"]]\n")
	if err != nil || !reflect.DeepEqual(p.Levels, []Level{{"cmd"}, {"money"}}) {
		t.Fatalf("levels = %v, err = %v", p.Levels, err)
	}
	if p, err := loadText(t, "levels = [[]]\n"); err != nil || len(p.Levels) != 0 {
		t.Fatalf("levels = %v, err = %v", p.Levels, err)
	}
}

func TestLoadSaysWhatShapeLevelsMustHave(t *testing.T) {
	for _, text := range []string{"levels = [\"cmd\", \"money\"]\n", "levels = [[\"cmd\"], [1]]\n", "levels = [[[\"cmd\"]]]\n"} {
		if _, err := loadText(t, text); err == nil || !strings.Contains(err.Error(), "levels must be a list of lists of names") {
			t.Fatalf("%q: err = %v", text, err)
		}
	}
}

func TestLoadRejectsAKeyItDoesNotKnow(t *testing.T) {
	if _, err := loadText(t, "level = [[\"cmd\"]]\n"); err == nil || !strings.Contains(err.Error(), `unknown key "level"`) {
		t.Fatalf("a typo: err = %v", err)
	}
	// below a table header, a key belongs to that table
	_, err := loadText(t, "[coverage]\ncommand = [\"true\"]\nlevels = [[\"cmd\"]]\n")
	if err == nil || !strings.Contains(err.Error(), `unknown key "coverage.levels"`) || !strings.Contains(err.Error(), "belongs to that table") {
		t.Fatalf("a misplaced key: err = %v", err)
	}
	if _, err := loadText(t, "libraries = [\"zod\"]\nomit = []\nlevels = [[\"cmd\"]]\neditor = \"cursor\"\n[coverage]\ncommand = [\"true\"]\nreport = \"r\"\n"); err != nil {
		t.Fatalf("every known key: %v", err)
	}
}

func TestTheDefaultPolicyShowsHowToSetLevelsButSetsNone(t *testing.T) {
	root := t.TempDir()
	if err := Write(root, Policy{Editor: "vscode"}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(root, File))
	if !strings.Contains(string(text), "\n# levels = [[\"cmd\"], [\"app\", \"web\"], [\"domain\"]]\n") {
		t.Fatalf("written policy:\n%s", text)
	}
	if p, _, err := Load(root); err != nil || p.Levels != nil {
		t.Fatalf("levels = %v, err = %v", p.Levels, err)
	}
}

func TestLoadReadsSourcesAndTidiesTheirRoots(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".umlv"), 0o755)
	write := func(text string) { os.WriteFile(filepath.Join(root, File), []byte(text), 0o644) }
	write("[[sources]]\nlang = \"go\"\nroot = \".\"\n" +
		"[[sources]]\nlang = \"typescript\"\nroot = \"./web/\"\ncommand = [\"npm\", \"run\", \"cover\"]\nreport = \"cov/final.json\"\n")
	p, _, err := Load(root)
	want := []Source{{Lang: "go"}, {Lang: "typescript", Root: "web", Command: []string{"npm", "run", "cover"}, Report: "cov/final.json"}}
	if err != nil || !reflect.DeepEqual(p.Sources, want) {
		t.Fatalf("sources = %+v, err = %v", p.Sources, err)
	}
	for _, bad := range []string{
		"[[sources]]\nroot = \"web\"\n",                         // no language
		"[[sources]]\nlang = \"go\"\nroot = \"../elsewhere\"\n", // outside the repo
		"[[sources]]\nlang = \"go\"\nroot = \"web/../..\"\n",
		"[[sources]]\nlang = \"go\"\nroot = \"/etc\"\n",
	} {
		write(bad)
		if _, _, err := Load(root); err == nil || !strings.Contains(err.Error(), "each of sources needs a lang, and a root inside the repo") {
			t.Fatalf("%q: err = %v", bad, err)
		}
	}
}

func TestTheDefaultPolicyShowsHowToListSourcesButListsNone(t *testing.T) {
	root := t.TempDir()
	if err := Write(root, Policy{Editor: "vscode"}); err != nil {
		t.Fatal(err)
	}
	text, _ := os.ReadFile(filepath.Join(root, File))
	if !strings.Contains(string(text), "# [[sources]]\n# lang = \"go\"\n") {
		t.Fatalf("written policy:\n%s", text)
	}
	if p, _, err := Load(root); err != nil || p.Sources != nil {
		t.Fatalf("sources = %v, err = %v", p.Sources, err)
	}
}

func TestLoadRejectsASourceListedTwiceOrWithNothingSaid(t *testing.T) {
	for text, want := range map[string]string{
		"[[sources]]\nlang = \"go\"\n[[sources]]\nlang = \"go\"\nroot = \"./\"\n":                   `sources lists go at "" twice`,
		"[[sources]]\nlang = \"go\"\nroot = \"web\"\n[[sources]]\nlang = \"go\"\nroot = \"web/\"\n": `sources lists go at "web" twice`,
		"[[sources]]\n": "each of sources needs a lang",
	} {
		if _, err := loadText(t, text); err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("%q: err = %v", text, err)
		}
	}
	// the same folder for two languages is two sources, and so is one language in two folders
	if p, err := loadText(t, "[[sources]]\nlang = \"go\"\n[[sources]]\nlang = \"typescript\"\n"); err != nil || len(p.Sources) != 2 {
		t.Fatalf("sources = %v, err = %v", p.Sources, err)
	}
	if p, err := loadText(t, "[[sources]]\nlang = \"go\"\nroot = \"api\"\n[[sources]]\nlang = \"go\"\nroot = \"tools\"\n"); err != nil || len(p.Sources) != 2 {
		t.Fatalf("sources = %v, err = %v", p.Sources, err)
	}
}

// A file with several faults names the first, in the order the README lists
// the keys: the editor, each source in turn, the coverage report, the levels.
func TestLoadNamesTheFirstFaultOfSeveral(t *testing.T) {
	const (
		editor  = "editor = \"emacs\"\n"
		levels  = "levels = [[\"cmd\"], [\"cmd\"]]\n"
		report  = "[coverage]\nreport = \"../out.txt\"\n"
		noLang  = "[[sources]]\nroot = \"web\"\n"
		twice   = "[[sources]]\nlang = \"go\"\n[[sources]]\nlang = \"go\"\nreport = \"../out.txt\"\n"
		outside = "[[sources]]\nlang = \"go\"\nroot = \"web\"\nreport = \"../out.txt\"\n"
	)
	for _, c := range []struct{ text, want string }{
		{editor + levels + report + noLang, "editor must be"},
		{levels + report + noLang, "each of sources needs a lang"},
		{levels + report + outside, "a coverage report must be a file inside"}, // the source's report
		{levels + report, "a coverage report must be a file inside"},
		{levels + report + twice, `sources lists go at "" twice`}, // before the second one's report is looked at
		{levels + outside + noLang, "a coverage report must be a file inside"},
		{levels, "in two levels"},
	} {
		if _, err := loadText(t, c.text); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%q: err = %v, want %q", c.text, err, c.want)
		}
	}
}

// umlv removes the old report before a test run, so the path must not reach outside.
func TestLoadRejectsAReportPathThatLeavesItsFolder(t *testing.T) {
	for _, text := range []string{
		"[coverage]\nreport = \"../outside.txt\"\n",
		"[coverage]\nreport = \"/etc/passwd\"\n",
		"[coverage]\nreport = \"build/../../outside.txt\"\n",
		"[[sources]]\nlang = \"go\"\nreport = \"../../outside.txt\"\n",
		"[coverage]\nreport = \".\"\n", // the folder itself is no file
		"[coverage]\nreport = \"./\"\n",
		"[[sources]]\nlang = \"go\"\nreport = \"internal/..\"\n",
	} {
		if _, err := loadText(t, text); err == nil || !strings.Contains(err.Error(), "a coverage report must be a file inside the folder its tests run in") {
			t.Fatalf("%q: err = %v", text, err)
		}
	}
	if _, err := loadText(t, "[coverage]\nreport = \"build/../cover.out\"\n[[sources]]\nlang = \"go\"\nreport = \"cov/final.json\"\n"); err != nil {
		t.Fatalf("paths that stay inside: %v", err)
	}
}
