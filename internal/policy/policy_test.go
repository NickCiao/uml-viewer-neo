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

func TestRankedGivesEachModuleTheLevelOfItsMostSpecificEntry(t *testing.T) {
	pol := Policy{Levels: [][]string{{"cmd"}, {"internal/", "./internal/lang/golang"}, {"internal/facts"}}}
	scan, ranks := pol.Ranked(rankScan())
	want := map[string]int{"cmd/app": 1, "internal/lang": 2, "internal/lang/golang": 2, "internal/policy": 2, "internal/facts": 3}
	if !reflect.DeepEqual(ranks, want) {
		t.Fatalf("ranks = %v", ranks)
	}
	if len(scan.Notes) != 1 {
		t.Fatalf("notes = %q", scan.Notes)
	}
	// a deeper entry in an earlier level still wins over a shallower one in a later level
	_, ranks = Policy{Levels: [][]string{{"internal/lang"}, {"internal"}}}.Ranked(rankScan())
	if ranks["internal/lang/golang"] != 1 || ranks["internal/policy"] != 2 || ranks["web"] != 0 {
		t.Fatalf("ranks = %v", ranks)
	}
}

func TestRankedNotesALevelEntryThatMatchesNothingAndKeepsTheScan(t *testing.T) {
	in := rankScan()
	scan, ranks := Policy{Levels: [][]string{{"cmd", "./cdm/"}, {""}}}.Ranked(in)
	want := []string{"from the scanner", `Nothing matches "./cdm/" under levels in .umlv/policy.toml.`}
	if !reflect.DeepEqual(scan.Notes, want) || len(ranks) != 1 {
		t.Fatalf("notes = %q, ranks = %v", scan.Notes, ranks)
	}
	if len(in.Notes) != 1 {
		t.Fatal("Ranked changed the scan it was given")
	}
	if scan, ranks := (Policy{}).Ranked(in); len(ranks) != 0 || !reflect.DeepEqual(scan, in) {
		t.Fatalf("no levels: %v, %+v", ranks, scan)
	}
}

func TestRankedReadsAnEntryAsABoxNameBeforeARepoPath(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "src/cart/basket.ts", Path: "cart/basket", File: "src/cart/basket.ts"},
		{ID: "src/gen/api.ts", Path: "gen/api", File: "src/gen/api.ts"},
	}}
	_, ranks := Policy{Levels: [][]string{{"cart"}, {"src/gen"}}}.Ranked(scan)
	if ranks["src/cart/basket.ts"] != 1 || ranks["src/gen/api.ts"] != 2 {
		t.Fatalf("ranks = %v", ranks)
	}
}

func TestLoadRejectsAFolderNamedInTwoLevels(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, ".umlv"), 0o755)
	os.WriteFile(filepath.Join(root, File), []byte("levels = [[\"cmd\"], [\"app\", \"./cmd/\"]]\n"), 0o644)
	if _, _, err := Load(root); err == nil || !strings.Contains(err.Error(), `levels names "./cmd/" twice`) {
		t.Fatalf("err = %v", err)
	}
	os.WriteFile(filepath.Join(root, File), []byte("levels = [[\"cmd\"], [\"app\"]]\n"), 0o644)
	p, _, err := Load(root)
	if err != nil || !reflect.DeepEqual(p.Levels, [][]string{{"cmd"}, {"app"}}) {
		t.Fatalf("levels = %v, err = %v", p.Levels, err)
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
