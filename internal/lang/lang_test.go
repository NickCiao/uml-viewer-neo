package lang

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

var goLang = Language{Name: "go", Markers: []string{"go.mod"}}
var tsLang = Language{Name: "typescript", Markers: []string{"tsconfig.json", "package.json"}}

func touch(t *testing.T, dir, name string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

var pyLang = Language{Name: "python", Markers: []string{"pyproject.toml"}}

// mark makes an empty marker file at root/rel, with its folders.
func mark(t *testing.T, root, rel string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, filepath.Dir(rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	touch(t, root, rel)
}

func labels(t *testing.T, root string) []string {
	t.Helper()
	found, err := Sources(root, []Language{goLang, pyLang, tsLang})
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range found {
		out = append(out, s.Label())
	}
	return out
}

func TestSourcesFindsEveryLanguageAtTheRootInTheOrderGiven(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "package.json")
	touch(t, dir, "tsconfig.json")
	touch(t, dir, "go.mod")
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"go", "typescript"}) {
		t.Fatalf("got %v", got)
	}
	os.Remove(filepath.Join(dir, "go.mod"))
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"typescript"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSourcesFindsInSubFoldersOnlyLanguagesNoFolderAboveHas(t *testing.T) {
	dir := t.TempDir()
	for _, rel := range []string{
		"go.mod",
		"web/package.json",                             // a new language: a source
		"web/widgets/package.json",                     // typescript already covers web
		"examples/bakery/go.mod",                       // go already covers the repo
		"internal/x/testdata/package.json",             // test data
		"node_modules/dep/pyproject.toml",              // other people's code
		".cache/pyproject.toml", "_old/pyproject.toml", // hidden and set aside
		"a/b/c/pyproject.toml",   // three folders down: found
		"z/b/c/d/pyproject.toml", // four: too deep to look
	} {
		mark(t, dir, rel)
	}
	os.MkdirAll(filepath.Join(dir, "docs/package.json"), 0o755) // a folder is no marker
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"go", "python (a/b/c)", "typescript (web)"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSourcesWithNothingAtTheRootTakesTheSubFolders(t *testing.T) {
	dir := t.TempDir()
	mark(t, dir, "frontend/package.json")
	mark(t, dir, "backend/go.mod")
	mark(t, dir, "backend/tools/go.mod")
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"go (backend)", "typescript (frontend)"}) {
		t.Fatalf("got %v", got)
	}
}

func TestSourcesNamesTheMarkersItLookedFor(t *testing.T) {
	_, err := Sources(t.TempDir(), []Language{goLang, tsLang})
	if !errors.Is(err, ErrNoLanguage) {
		t.Fatalf("err = %v", err)
	}
	for _, want := range []string{"go.mod", "tsconfig.json", "package.json"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("%q does not mention %s", err, want)
		}
	}
}

// found is what a scanner reports from inside the folder it was given.
func found() facts.Scan {
	return facts.Scan{Lang: "x", Prefix: "example.com/m", Notes: []string{"a note"}, Modules: []facts.Module{
		{ID: "index.js", Path: "", Name: "web", File: "index.js"},
		{ID: "ui/app.js", Path: "ui/app", Name: "app", File: "ui/app.js",
			Imports:   []facts.Import{{To: "index.js", Project: true}, {To: "zod", Module: "zod"}},
			Functions: []facts.Function{{Name: "start", File: "ui/app.js", Start: 3}}},
		{ID: "example.com/m", Path: "", Name: "m", Dir: ""},
		{ID: "example.com/m/cart", Path: "cart", Name: "cart", Dir: "cart",
			Imports:   []facts.Import{{To: "example.com/m", Project: true}},
			Functions: []facts.Function{{Name: "Add", File: "cart/cart.go", Start: 9}}},
	}}
}

func TestScanPlacesASubFolderSourceInTheRepo(t *testing.T) {
	var scanned string
	files := Language{Name: "typescript", FileIDs: true, Scan: func(root string) (facts.Scan, error) { scanned = root; return found(), nil }}
	got, err := Source{Lang: files, Root: "web"}.Scan("/repo")
	if err != nil || scanned != filepath.Join("/repo", "web") {
		t.Fatalf("scanned %q, err %v", scanned, err)
	}
	index, app := got.Modules[0], got.Modules[1]
	if index.ID != "web/index.js" || index.File != "web/index.js" || index.Place() != "web" || index.Lang != "typescript" || index.Dir != "" {
		t.Fatalf("index = %+v", index)
	}
	if app.ID != "web/ui/app.js" || app.Path != "web/ui/app" || app.Functions[0].File != "web/ui/app.js" ||
		app.Imports[0].To != "web/index.js" || app.Imports[1].To != "zod" {
		t.Fatalf("app = %+v", app)
	}
	if got.Prefix != "example.com/m" || len(got.Notes) != 1 {
		t.Fatalf("scan = %+v", got)
	}

	// Import paths need no placing, but the folders and files do.
	paths := Language{Name: "go", Scan: func(string) (facts.Scan, error) { return found(), nil }}
	got, _ = Source{Lang: paths, Root: "backend"}.Scan("/repo")
	root, cart := got.Modules[2], got.Modules[3]
	if root.ID != "example.com/m" || root.Dir != "backend" || root.Place() != "backend" || root.Source() != "backend" {
		t.Fatalf("root = %+v", root)
	}
	if cart.ID != "example.com/m/cart" || cart.Dir != "backend/cart" || cart.Path != "backend/cart" ||
		cart.Imports[0].To != "example.com/m" || cart.Functions[0].File != "backend/cart/cart.go" || cart.Lang != "go" {
		t.Fatalf("cart = %+v", cart)
	}
}

func TestScanAtTheRepoItselfOnlyNamesTheLanguage(t *testing.T) {
	l := Language{Name: "typescript", FileIDs: true, Scan: func(string) (facts.Scan, error) { return found(), nil }}
	got, _ := Source{Lang: l}.Scan("/repo")
	want := found()
	for i := range want.Modules {
		want.Modules[i].Lang = "typescript"
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	failing := Language{Name: "go", Scan: func(string) (facts.Scan, error) { return facts.Scan{}, errors.New("boom") }}
	if _, err := (Source{Lang: failing, Root: "x"}).Scan("/repo"); err == nil || err.Error() != "boom" {
		t.Fatalf("err = %v", err)
	}
}

func TestPlacedPutsACoverageReportInTheRepo(t *testing.T) {
	cov := metrics.Coverage{Files: map[string]bool{"app.js": true},
		Units: []metrics.Unit{{File: "app.js", Line: 3, Weight: 1, Hit: true}}}
	got := Source{Lang: tsLang, Root: "web"}.Placed(cov)
	if !got.Files["web/app.js"] || len(got.Files) != 1 || got.Units[0].File != "web/app.js" || !got.Units[0].Hit || got.Units[0].Line != 3 {
		t.Fatalf("got %+v", got)
	}
	if cov.Units[0].File != "app.js" {
		t.Fatal("Placed changed the report it was given")
	}
	if got := (Source{Lang: tsLang}).Placed(cov); !reflect.DeepEqual(got, cov) {
		t.Fatalf("at the repo itself: %+v", got)
	}
}

func TestMergeKeepsEachModuleOnceAndRenamesAPlaceTakenTwice(t *testing.T) {
	goScan := facts.Scan{Lang: "go", Notes: []string{"from go"}, Modules: []facts.Module{
		{ID: "m/internal/page", Path: "internal/page", Name: "page", Dir: "internal/page"}}}
	tsScan := facts.Scan{Lang: "typescript", Notes: []string{"from ts"}, Modules: []facts.Module{
		{ID: "internal/page.ts", Path: "internal/page", Name: "page", File: "internal/page.ts"},
		{ID: "web/app.js", Path: "web/app", Name: "app", File: "web/app.js"}}}
	again := facts.Scan{Lang: "typescript", Modules: []facts.Module{{ID: "web/app.js", Path: "web/app", File: "web/app.js"}}}
	for _, order := range [][]facts.Scan{{goScan, tsScan, again}, {tsScan, goScan, again}} {
		got := Merge(order)
		places := map[string]string{}
		for _, m := range got.Modules {
			places[m.ID] = m.Place()
		}
		want := map[string]string{"m/internal/page": "internal/page", "internal/page.ts": "internal/page.ts", "web/app.js": "web/app"}
		if !reflect.DeepEqual(places, want) || len(got.Modules) != 3 {
			t.Fatalf("places = %v", places)
		}
		if len(got.Notes) != 2 || !strings.Contains(got.Lang, "+") {
			t.Fatalf("notes %q, lang %q", got.Notes, got.Lang)
		}
	}
	if got := Merge([]facts.Scan{goScan}); !reflect.DeepEqual(got, goScan) {
		t.Fatalf("one scan: %+v", got)
	}
}

func TestByName(t *testing.T) {
	l, err := ByName("typescript", []Language{goLang, tsLang})
	if err != nil || l.Name != "typescript" {
		t.Fatalf("got %q, %v", l.Name, err)
	}
	_, err = ByName("cobol", []Language{goLang, tsLang})
	if err == nil || !strings.Contains(err.Error(), "go, typescript") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunScriptPipesTheScriptAndPassesTheRootAsOneArgument(t *testing.T) {
	root := filepath.Join(t.TempDir(), "my repo")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	script := `import json, sys; print(json.dumps({"lang": "x", "prefix": sys.argv[1], "modules": []}))`
	s, err := RunScript("python3", strings.NewReader(script), root)
	if err != nil {
		t.Fatal(err)
	}
	if s.Lang != "x" || s.Prefix != root {
		t.Fatalf("scan = %+v", s)
	}
}

func TestRunScriptPassesAnAbsoluteRootEvenWhenGivenARelativeOne(t *testing.T) {
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, "my repo"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(parent)
	script := `import json, sys; print(json.dumps({"lang": "x", "prefix": sys.argv[1], "modules": []}))`
	s, err := RunScript("python3", strings.NewReader(script), "my repo")
	if err != nil || !filepath.IsAbs(s.Prefix) || filepath.Base(s.Prefix) != "my repo" {
		t.Fatalf("prefix = %q, err = %v", s.Prefix, err)
	}
}

func TestRunScriptReportsTheScriptsErrorOutput(t *testing.T) {
	script := `import sys; sys.stderr.write("boom"); sys.exit(3)`
	_, err := RunScript("python3", strings.NewReader(script), t.TempDir())
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunScriptNamesAMissingInterpreter(t *testing.T) {
	_, err := RunScript("umlv-no-such-tool", strings.NewReader(""), t.TempDir())
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "umlv-no-such-tool" {
		t.Fatalf("err = %v", err)
	}
}
