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
		"tools/bakery/go.mod",                          // go already covers the repo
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

func TestSourcesDoesNotStartOneInTestsExamplesOrOtherPeoplesCode(t *testing.T) {
	dir := t.TempDir()
	mark(t, dir, "go.mod")
	for name := range notSources {
		mark(t, dir, name+"/package.json")
		mark(t, dir, "pkg/"+name+"/pyproject.toml")
	}
	for _, name := range []string{"tests", "e2e", "fixtures", "examples", "site-packages", "htmlcov", "testdata", "vendor"} {
		if !notSources[name] {
			t.Errorf("%s may start a source", name)
		}
	}
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"go"}) {
		t.Fatalf("got %v", got)
	}
	// a folder that only starts like one of them is not one of them
	mark(t, dir, "tests2/package.json")
	mark(t, dir, "web/package.json") // nor does "web" cover its sibling "web2"
	mark(t, dir, "web2/pyproject.toml")
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"go", "typescript (tests2)", "typescript (web)", "python (web2)"}) {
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

// found is what a scanner reports from inside the folder it was given. Like
// a real one it has shortened the tree: src/ is gone from the places.
func found() facts.Scan {
	return facts.Scan{Lang: "x", Prefix: "example.com/m", Notes: []string{"a note"}, Packages: map[string]string{"@acme/web": "", "@acme/ui": "packages/ui"},
		Modules: []facts.Module{
			{ID: "src/index.js", Path: "", Name: "web", File: "src/index.js"},
			{ID: "src/ui/app.js", Path: "ui/app", Name: "app", File: "src/ui/app.js",
				Imports:   []facts.Import{{To: "src/index.js", Project: true}, {To: "zod", Module: "zod"}, {To: "../lib/x.js", Project: true}},
				Functions: []facts.Function{{Name: "start", File: "src/ui/app.js", Start: 3}}},
			{ID: "example.com/m", Path: "", Name: "m", Dir: ""},
			{ID: "example.com/m/cart", Path: "cart", Name: "cart", Dir: "cart",
				Imports:   []facts.Import{{To: "example.com/m", Project: true}},
				Functions: []facts.Function{{Name: "Add", File: "cart/cart.go", Start: 9}},
				Types:     []facts.Type{{Name: "Cart", File: "cart/cart.go", Line: 3}},
				Unread:    []facts.Unread{{File: "cart/half.go", Line: 4, Why: "expected '}'"}}},
		}}
}

func TestScanPlacesASubFolderSourceInTheRepo(t *testing.T) {
	var scanned string
	files := Language{Name: "typescript", FileIDs: true, Scan: func(root string) (facts.Scan, error) { scanned = root; return found(), nil }}
	got, err := Source{Lang: files, Root: "apps/web"}.Scan("/repo", true)
	if err != nil || scanned != filepath.Join("/repo", "apps/web") {
		t.Fatalf("scanned %q, err %v", scanned, err)
	}
	index, app := got.Modules[0], got.Modules[1]
	if index.ID != "apps/web/src/index.js" || index.File != "apps/web/src/index.js" || index.Place() != "apps/web" || index.Lang != "typescript" || index.Dir != "" {
		t.Fatalf("index = %+v", index)
	}
	// alone, the scanner's own shortened tree is kept below the folder
	if app.ID != "apps/web/src/ui/app.js" || app.Path != "apps/web/ui/app" || app.Functions[0].File != "apps/web/src/ui/app.js" ||
		app.Imports[0].To != "apps/web/src/index.js" || app.Imports[1].To != "zod" {
		t.Fatalf("app = %+v", app)
	}
	// an import that left the scanned folder lands on the repo path it means
	if app.Imports[2].To != "apps/lib/x.js" {
		t.Fatalf("import = %+v", app.Imports[2])
	}
	if got.Prefix != "example.com/m" || len(got.Notes) != 1 {
		t.Fatalf("scan = %+v", got)
	}
	if want := map[string]string{"@acme/web": "apps/web", "@acme/ui": "apps/web/packages/ui"}; !reflect.DeepEqual(got.Packages, want) {
		t.Fatalf("packages = %v", got.Packages)
	}

	// Import paths need no placing, but the folders and files do.
	paths := Language{Name: "go", Scan: func(string) (facts.Scan, error) { return found(), nil }}
	got, _ = Source{Lang: paths, Root: "backend"}.Scan("/repo", true)
	root, cart := got.Modules[2], got.Modules[3]
	if root.ID != "example.com/m" || root.Dir != "backend" || root.Place() != "backend" || root.Source() != "backend" {
		t.Fatalf("root = %+v", root)
	}
	if cart.ID != "example.com/m/cart" || cart.Dir != "backend/cart" || cart.Path != "backend/cart" ||
		cart.Imports[0].To != "example.com/m" || cart.Functions[0].File != "backend/cart/cart.go" ||
		cart.Types[0].File != "backend/cart/cart.go" || cart.Lang != "go" {
		t.Fatalf("cart = %+v", cart)
	}
	// a file that could not be read is in the repo where its module is, with what was said of it as it was
	if want := (facts.Unread{File: "backend/cart/half.go", Line: 4, Why: "expected '}'"}); len(cart.Unread) != 1 || cart.Unread[0] != want {
		t.Fatalf("unread = %+v", cart.Unread)
	}
}

func TestScanBesideOtherSourcesPutsEachFileWhereItReallyIs(t *testing.T) {
	l := Language{Name: "typescript", FileIDs: true, Scan: func(string) (facts.Scan, error) { return found(), nil }}
	got, _ := Source{Lang: l}.Scan("/repo", false)
	// at the top of the repo, src/ is back: beside Go's folders the short tree would lie
	if index, app := got.Modules[0], got.Modules[1]; index.Path != "src" || app.Path != "src/ui/app" || app.ID != "src/ui/app.js" {
		t.Fatalf("index = %+v, app = %+v", index, app)
	}
	// a package with no file keeps the place its scanner gave it
	if cart := got.Modules[3]; cart.Path != "cart" {
		t.Fatalf("cart = %+v", cart)
	}
	got, _ = Source{Lang: l, Root: "web"}.Scan("/repo", false)
	if index, app := got.Modules[0], got.Modules[1]; index.Path != "web/src" || app.Path != "web/src/ui/app" {
		t.Fatalf("index = %+v, app = %+v", index, app)
	}
	for file, want := range map[string]string{"a/b.py": "a/b", "a/__init__.py": "a", "__init__.py": "", "index.ts": "", "x/index.d.ts": "x/index.d", "noext": "noext",
		"src/db/mod.rs": "src/db", "mod.rs": "", "src/mod.ts": "src/mod", "src/lib.rs": "src/lib", "src/index.rs": "src/index", "__init__.rs": "__init__"} {
		if got := filePlace(file); got != want {
			t.Errorf("filePlace(%q) = %q, want %q", file, got, want)
		}
	}
}

func TestScanTellsApartTheFunctionsOfAModuleThatShareAName(t *testing.T) {
	l := Language{Name: "go", Scan: func(string) (facts.Scan, error) {
		return facts.Scan{Modules: []facts.Module{
			{ID: "m", Dir: "", Functions: []facts.Function{{Name: "init", File: "a.go", Start: 3}, {Name: "Run", File: "a.go", Start: 9},
				{Name: "init", File: "sub/b.go", Start: 3}, {Name: "init", File: "a.go", Start: 20}}},
			{ID: "m/other", Dir: "other", Functions: []facts.Function{{Name: "init", File: "other/a.go", Start: 3}}},
		}}, nil
	}}
	got, _ := Source{Lang: l, Root: "svc"}.Scan("/repo", true)
	var names []string
	for _, m := range got.Modules {
		for _, f := range m.Functions {
			names = append(names, f.Name)
		}
	}
	// only a name its own module has twice is added to, and a module elsewhere has its own names
	if want := []string{"init (a.go:3)", "Run", "init (b.go:3)", "init (a.go:20)", "init"}; !reflect.DeepEqual(names, want) {
		t.Fatalf("names = %q", names)
	}
}

func TestScanAtTheRepoItselfAloneOnlyNamesTheLanguage(t *testing.T) {
	l := Language{Name: "typescript", FileIDs: true, Scan: func(string) (facts.Scan, error) { return found(), nil }}
	got, _ := Source{Lang: l}.Scan("/repo", true)
	want := found()
	for i := range want.Modules {
		want.Modules[i].Lang = "typescript"
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	failing := Language{Name: "go", Scan: func(string) (facts.Scan, error) { return facts.Scan{}, errors.New("boom") }}
	if _, err := (Source{Lang: failing, Root: "x"}).Scan("/repo", true); err == nil || err.Error() != "boom" {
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

func TestPlacedMutantsPutsAMutationReportInTheRepo(t *testing.T) {
	report := metrics.Mutations{Unjudged: 2, Skipped: 4, Mutants: []metrics.Mutant{
		{File: "cart/cart.go", Line: 3, Fate: metrics.Survived}, {File: "shop.go", Line: 9, Fate: metrics.Uncovered}}}
	got := Source{Lang: tsLang, Root: "services/shop"}.PlacedMutants(report)
	want := metrics.Mutations{Unjudged: 2, Skipped: 4, Mutants: []metrics.Mutant{
		{File: "services/shop/cart/cart.go", Line: 3, Fate: metrics.Survived}, {File: "services/shop/shop.go", Line: 9, Fate: metrics.Uncovered}}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
	if report.Mutants[0].File != "cart/cart.go" {
		t.Fatal("PlacedMutants changed the report it was given")
	}
	if got := (Source{Lang: tsLang}).PlacedMutants(report); !reflect.DeepEqual(got, report) {
		t.Fatalf("at the repo itself: %+v", got)
	}
}

func merge(sources []Source, scans ...facts.Scan) facts.Scan {
	var refs []*facts.Scan
	for i := range scans {
		refs = append(refs, &scans[i])
	}
	return Merge(sources, refs)
}

func places(scan facts.Scan) map[string]string {
	out := map[string]string{}
	for _, m := range scan.Modules {
		out[m.ID] = m.Place()
	}
	return out
}

var (
	goSrc = Source{Lang: goLang}
	tsSrc = Source{Lang: tsLang}
)

func TestMergeKeepsAModuleScannedTwiceOnceAndShowsTwoOnOnePlace(t *testing.T) {
	goScan := facts.Scan{Lang: "go", Notes: []string{"from go"}, Modules: []facts.Module{
		{ID: "m/internal/page", Path: "internal/page", Name: "page", Dir: "internal/page"}}}
	tsScan := facts.Scan{Lang: "typescript", Notes: []string{"from ts"}, Modules: []facts.Module{
		{ID: "internal/page.ts", Path: "internal/page", Name: "page", File: "internal/page.ts"},
		{ID: "web/app.js", Path: "web/app", Name: "app", File: "web/app.js"}}}
	again := facts.Scan{Lang: "typescript", Modules: []facts.Module{{ID: "web/app.js", Path: "web/app", File: "web/app.js"}}}
	// the one with a file goes by its place and extension, whichever came first
	want := map[string]string{"m/internal/page": "internal/page", "internal/page.ts": "internal/page.ts", "web/app.js": "web/app"}
	for _, got := range []facts.Scan{merge([]Source{goSrc, tsSrc, tsSrc}, goScan, tsScan, again), merge([]Source{tsSrc, goSrc, tsSrc}, tsScan, goScan, again)} {
		if !reflect.DeepEqual(places(got), want) || len(got.Modules) != 3 {
			t.Fatalf("places = %v", places(got))
		}
		if len(got.Notes) != 2 || !strings.Contains(got.Lang, "+") {
			t.Fatalf("notes %q, lang %q", got.Notes, got.Lang)
		}
	}
	if got := merge([]Source{goSrc}, goScan); !reflect.DeepEqual(got, goScan) {
		t.Fatalf("one scan: %+v", got)
	}
	// a place a file's new name would take is taken already: the file is numbered from there
	taken := facts.Scan{Lang: "typescript", Modules: []facts.Module{
		{ID: "internal/page.ts.js", Path: "internal/page.ts", File: "internal/page.ts.js"},
		{ID: "internal/page.ts", Path: "internal/page", File: "internal/page.ts"}}}
	for _, got := range []map[string]string{places(merge([]Source{goSrc, tsSrc}, goScan, taken)), places(merge([]Source{tsSrc, goSrc}, taken, goScan))} {
		if want := map[string]string{"m/internal/page": "internal/page", "internal/page.ts.js": "internal/page.ts", "internal/page.ts": "internal/page.ts (2)"}; !reflect.DeepEqual(got, want) {
			t.Fatalf("places = %v", got)
		}
	}
	// a shortened place gets the extension, not the whole file path, so it stays beside its siblings
	short := facts.Scan{Lang: "typescript", Modules: []facts.Module{{ID: "web/src/internal/page.ts", Path: "internal/page", File: "web/src/internal/page.ts"}}}
	if got := places(merge([]Source{goSrc, tsSrc}, goScan, short)); got["web/src/internal/page.ts"] != "internal/page.ts" {
		t.Fatalf("places = %v", got)
	}
	// two with no file both show: the later is numbered
	a := facts.Scan{Lang: "go", Modules: []facts.Module{{ID: "one/shop", Path: "shop", Dir: "shop"}}}
	b := facts.Scan{Lang: "go", Modules: []facts.Module{{ID: "two/shop", Path: "shop", Dir: "shop/nested"}, {ID: "three/shop", Path: "shop", Dir: "shop/other"}}}
	if got, want := places(merge([]Source{goSrc, goSrc}, a, b)), map[string]string{"one/shop": "shop", "two/shop": "shop (2)", "three/shop": "shop (3)"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("places = %v", got)
	}
}

func TestMergeGivesTheRootModuleAnotherPlaceWhenItsNameIsAFolders(t *testing.T) {
	// the root module has no path, and goes by its name: here the name of the folder beside it
	root := facts.Module{ID: "m", Name: "shop", Lang: "go"}
	folder := facts.Module{ID: "m/shop", Path: "shop", Name: "shop", Dir: "shop", Lang: "go"}
	below := facts.Module{ID: "m/shop/cart", Path: "shop/cart", Name: "cart", Dir: "shop/cart", Lang: "go"}
	want := map[string]string{"m": "shop (root)", "m/shop": "shop", "m/shop/cart": "shop/cart"}
	// in one scan, whichever of the two comes first, and in two
	for name, got := range map[string]facts.Scan{
		"root first":  merge([]Source{goSrc}, facts.Scan{Lang: "go", Modules: []facts.Module{root, folder, below}}),
		"root last":   merge([]Source{goSrc}, facts.Scan{Lang: "go", Modules: []facts.Module{folder, below, root}}),
		"two sources": merge([]Source{goSrc, goSrc}, facts.Scan{Lang: "go", Modules: []facts.Module{root}}, facts.Scan{Lang: "go", Modules: []facts.Module{folder, below}}),
	} {
		if !reflect.DeepEqual(places(got), want) {
			t.Errorf("%s: places = %v", name, places(got))
		}
	}
	// the scan handed in is the one changed: what is made of it later names the same places
	one := facts.Scan{Lang: "go", Modules: []facts.Module{root, folder}}
	if got := merge([]Source{goSrc}, one); got.Modules[0].Place() != "shop (root)" || got.Prefix != one.Prefix {
		t.Fatalf("one scan: %+v", got)
	}

	// a policy may have named the root module by its old place, so a note says where it went: one note, each time
	moved := `The repo's top module shares the place "shop" with another module, and goes by "shop (root)", on the page and in the policy, where "shop" no longer means it.`
	for name, got := range map[string]facts.Scan{
		"one scan":    merge([]Source{goSrc}, facts.Scan{Lang: "go", Notes: []string{"from go"}, Modules: []facts.Module{folder, root}}),
		"two sources": merge([]Source{goSrc, goSrc}, facts.Scan{Lang: "go", Notes: []string{"from go"}, Modules: []facts.Module{root}}, facts.Scan{Lang: "go", Modules: []facts.Module{folder}}),
	} {
		if !reflect.DeepEqual(got.Notes, []string{"from go", moved}) {
			t.Errorf("%s: notes = %q", name, got.Notes)
		}
	}
	// and no note when it stays, or when the one that makes way is not the root module
	shopTS := facts.Module{ID: "shop.ts", Path: "shop", Name: "shop", File: "shop.ts"}
	if got := merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{root, shopTS}}); got.Notes != nil {
		t.Errorf("notes = %q with a root module that kept its place", got.Notes)
	}

	// a root module with a file goes by the file's own name: its place and the extension would name another file
	initPy := facts.Module{ID: "__init__.py", Name: "shop", File: "__init__.py"}
	shopPy := facts.Module{ID: "shop.py", Path: "shop", Name: "shop", File: "shop.py"}
	pkg := facts.Module{ID: "shop/__init__.py", Path: "shop", Name: "shop", File: "shop/__init__.py"}
	index := facts.Module{ID: "shop/index.ts", Path: "shop", Name: "shop", File: "shop/index.ts"}
	for name, c := range map[string]struct {
		modules []facts.Module
		want    map[string]string
	}{
		// it makes way for a folder only: a plain file of its name has the file's name to go by
		"a file of its name, root first":          {[]facts.Module{initPy, shopPy}, map[string]string{"__init__.py": "shop", "shop.py": "shop.py"}},
		"a file of its name, root last":           {[]facts.Module{shopPy, initPy}, map[string]string{"__init__.py": "shop", "shop.py": "shop.py"}},
		"a file of its name, no file, root first": {[]facts.Module{root, shopPy}, map[string]string{"m": "shop", "shop.py": "shop.py"}},
		"a file of its name, no file, root last":  {[]facts.Module{shopPy, root}, map[string]string{"m": "shop", "shop.py": "shop.py"}},
		"a folder of its name, root first":        {[]facts.Module{initPy, pkg}, map[string]string{"__init__.py": "__init__.py", "shop/__init__.py": "shop"}},
		"a folder of its name, root last":         {[]facts.Module{pkg, initPy}, map[string]string{"__init__.py": "__init__.py", "shop/__init__.py": "shop"}},
		"a folder's file, no file, root first":    {[]facts.Module{root, index}, map[string]string{"m": "shop (root)", "shop/index.ts": "shop"}},
		"a folder's file, no file, root last":     {[]facts.Module{index, root}, map[string]string{"m": "shop (root)", "shop/index.ts": "shop"}},
		// and a plain file makes way for a folder's file as for a folder, whichever came first
		"a file and a folder's file, file first": {[]facts.Module{shopTS, index}, map[string]string{"shop.ts": "shop.ts", "shop/index.ts": "shop"}},
		"a file and a folder's file, file last":  {[]facts.Module{index, shopTS}, map[string]string{"shop.ts": "shop.ts", "shop/index.ts": "shop"}},
		// all three: each has a place, in any order
		"a root, a file and a folder": {[]facts.Module{shopPy, root, folder}, map[string]string{"shop.py": "shop.py", "m": "shop (root)", "m/shop": "shop"}},
		// two root modules, of two languages: neither has a path, and the one with a file gives way
		"two roots, the file last":  {[]facts.Module{root, initPy}, map[string]string{"m": "shop", "__init__.py": "__init__.py"}},
		"two roots, the file first": {[]facts.Module{initPy, root}, map[string]string{"m": "shop", "__init__.py": "__init__.py"}},
		// and of two with none the later does, as any two do
		"two roots, no file": {[]facts.Module{root, {ID: "n", Name: "shop"}}, map[string]string{"m": "shop", "n": "shop (root)"}},
		// the place it would go by is taken as well: it is numbered from there
		"its new place taken": {[]facts.Module{{ID: "odd", Path: "shop (root)", Name: "x", Dir: "odd"}, root, folder},
			map[string]string{"odd": "shop (root)", "m": "shop (root) (2)", "m/shop": "shop"}},
		// one with its file in a folder the tree leaves out goes by the file's name alone
		"its file in a folder": {[]facts.Module{{ID: "src/index.ts", Name: "shop", File: "src/index.ts"}, folder},
			map[string]string{"src/index.ts": "index.ts", "m/shop": "shop"}},
		// of two files on one place the later makes way
		"two files": {[]facts.Module{{ID: "page.ts", Path: "page", File: "page.ts"}, {ID: "page.js", Path: "page", File: "page.js"}},
			map[string]string{"page.ts": "page", "page.js": "page.js"}},
		// who has a place is kept as modules make way: a third comes for the place the second took from the first
		"a third for the place": {[]facts.Module{initPy, shopPy, folder},
			map[string]string{"__init__.py": "__init__.py", "shop.py": "shop.py", "m/shop": "shop"}},
		// and a third for the place the first went to
		"a third for the new place": {[]facts.Module{initPy, folder, {ID: "odd", Path: "__init__.py", Name: "x", Dir: "odd"}},
			map[string]string{"__init__.py": "__init__.py.py", "m/shop": "shop", "odd": "__init__.py"}},
		// a root module whose name nothing else has stays where it is: not a folder that only starts
		// with its name, and not a folder of its name further down
		"nothing in its way": {[]facts.Module{root, {ID: "m/shopping/cart", Path: "shopping/cart", Dir: "shopping/cart"}, {ID: "m/all/shop/cart", Path: "all/shop/cart", Dir: "all/shop/cart"}},
			map[string]string{"m": "shop", "m/shopping/cart": "shopping/cart", "m/all/shop/cart": "all/shop/cart"}},
	} {
		if got := places(merge([]Source{goSrc}, facts.Scan{Modules: c.modules})); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: places = %v, want %v", name, got, c.want)
		}
	}
}

func TestMergeGivesTheRootModuleAnotherPlaceWhenAFolderOfItsNameOnlyHoldsOthers(t *testing.T) {
	// the folder "shop" has no module of its own, only one in it. The root module is not in that
	// folder, and on the folder's place it would be drawn as the folder's own.
	root := facts.Module{ID: "m", Name: "shop", Lang: "go"}
	below := facts.Module{ID: "m/shop/cart", Path: "shop/cart", Name: "cart", Dir: "shop/cart", Lang: "go"}
	folder := facts.Module{ID: "m/shop", Path: "shop", Name: "shop", Dir: "shop", Lang: "go"}
	shopTS := facts.Module{ID: "shop.ts", Path: "shop", Name: "shop", File: "shop.ts"}
	initPy := facts.Module{ID: "__init__.py", Name: "shop", File: "__init__.py"}
	named := `The repo's top module has the name of the folder "shop", and goes by "shop (root)", on the page and in the policy, where "shop" no longer means it.`
	for name, c := range map[string]struct {
		got  facts.Scan
		want map[string]string
		note string
	}{
		"root first": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{root, below}}), map[string]string{"m": "shop (root)", "m/shop/cart": "shop/cart"}, named},
		"root last":  {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{below, root}}), map[string]string{"m": "shop (root)", "m/shop/cart": "shop/cart"}, named},
		// the folder is one a later source brings
		"two sources": {merge([]Source{goSrc, tsSrc}, facts.Scan{Modules: []facts.Module{root}}, facts.Scan{Modules: []facts.Module{below}}),
			map[string]string{"m": "shop (root)", "m/shop/cart": "shop/cart"}, named},
		// or one an earlier source brought
		"two sources, the folder first": {merge([]Source{goSrc, tsSrc}, facts.Scan{Modules: []facts.Module{below}}, facts.Scan{Modules: []facts.Module{root}}),
			map[string]string{"m": "shop (root)", "m/shop/cart": "shop/cart"}, named},
		// the name it would go by is another's: it is numbered, as any module is that finds its place taken
		"with its other name taken": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{{ID: "x", Path: "shop (root)", Dir: "x"}, root, below}}),
			map[string]string{"x": "shop (root)", "m": "shop (root) (2)", "m/shop/cart": "shop/cart"},
			`The repo's top module has the name of the folder "shop", and goes by "shop (root) (2)", on the page and in the policy, where "shop" no longer means it.`},
		// a folder that has a module of its own as well: the one note says it is a folder's name
		"a module of the folder's too": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{root, folder, below}}),
			map[string]string{"m": "shop (root)", "m/shop": "shop", "m/shop/cart": "shop/cart"}, named},
		// the folder holds only folders: what is below it is further down
		"only folders in it": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{root, {ID: "m/shop/cart/item", Path: "shop/cart/item", Dir: "shop/cart/item"}}}),
			map[string]string{"m": "shop (root)", "m/shop/cart/item": "shop/cart/item"}, named},
		// a plain file of its name then has the place to itself, wherever it comes
		"a file of its name, root first": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{root, shopTS, below}}),
			map[string]string{"m": "shop (root)", "shop.ts": "shop", "m/shop/cart": "shop/cart"}, named},
		"a file of its name, root last": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{shopTS, below, root}}),
			map[string]string{"m": "shop (root)", "shop.ts": "shop", "m/shop/cart": "shop/cart"}, named},
		// a root module with a file goes by the file's name, as it does beside a folder's own module
		"with a file": {merge([]Source{goSrc}, facts.Scan{Modules: []facts.Module{initPy, below}}), map[string]string{"__init__.py": "__init__.py", "m/shop/cart": "shop/cart"},
			`The repo's top module has the name of the folder "shop", and goes by "__init__.py", on the page and in the policy, where "shop" no longer means it.`},
	} {
		if !reflect.DeepEqual(places(c.got), c.want) || !reflect.DeepEqual(c.got.Notes, []string{c.note}) {
			t.Errorf("%s: places = %v, notes = %q", name, places(c.got), c.got.Notes)
		}
	}
}

func TestMergeSettlesTheRustFilesThatShareAPlace(t *testing.T) {
	// The Rust scanner gives each file the place it has and settles nothing. A package "shop" has
	// lib.rs at the top, going by the package's name, and may have a module of that name as well:
	// src/shop/mod.rs, or src/shop.rs, with or without files in a folder below it.
	rust := Source{Lang: Language{Name: "rust"}}
	lib := facts.Module{ID: "src/lib.rs", Name: "shop", File: "src/lib.rs"}
	mod := facts.Module{ID: "src/shop/mod.rs", Path: "shop", Name: "shop", File: "src/shop/mod.rs"}
	file := facts.Module{ID: "src/shop.rs", Path: "shop", Name: "shop", File: "src/shop.rs"}
	cart := facts.Module{ID: "src/shop/cart.rs", Path: "shop/cart", Name: "cart", File: "src/shop/cart.rs"}
	member := facts.Module{ID: "shop/src/lib.rs", Path: "shop", Name: "shop", File: "shop/src/lib.rs"}
	plainLib := facts.Module{ID: "src/kinds/lib.rs", Path: "kinds/lib", Name: "lib", File: "src/kinds/lib.rs"}
	libFolder := facts.Module{ID: "src/kinds/lib/mod.rs", Path: "kinds/lib", Name: "lib", File: "src/kinds/lib/mod.rs"}
	const where = `, and goes by "lib.rs", on the page and in the policy, where "shop" no longer means it.`
	folder, shared := `The repo's top module has the name of the folder "shop"`+where, `The repo's top module shares the place "shop" with another module`+where
	for name, c := range map[string]struct {
		modules []facts.Module
		want    map[string]string
		notes   []string
	}{
		// the folder's own module is in the folder, and the package's own goes by its file
		"mod.rs with a file below it": {[]facts.Module{lib, cart, mod},
			map[string]string{"src/lib.rs": "lib.rs", "src/shop/mod.rs": "shop", "src/shop/cart.rs": "shop/cart"}, []string{folder}},
		"a file with a folder of its name": {[]facts.Module{lib, file, cart},
			map[string]string{"src/lib.rs": "lib.rs", "src/shop.rs": "shop", "src/shop/cart.rs": "shop/cart"}, []string{folder}},
		// mod.rs stands for a folder though nothing else is in it
		"mod.rs alone": {[]facts.Module{lib, mod}, map[string]string{"src/lib.rs": "lib.rs", "src/shop/mod.rs": "shop"}, []string{shared}},
		// a plain file of the package's name makes way for the package, as one does in any language
		"a file alone":                 {[]facts.Module{lib, file}, map[string]string{"src/lib.rs": "shop", "src/shop.rs": "shop.rs"}, nil},
		"a file alone, the file first": {[]facts.Module{file, lib}, map[string]string{"src/lib.rs": "shop", "src/shop.rs": "shop.rs"}, nil},
		// another package of the workspace, in a folder of the top one's name, is that folder though
		// nothing else is in it: its lib.rs is in the folder, as no plain file on the place is
		"a package in the folder":        {[]facts.Module{lib, member}, map[string]string{"src/lib.rs": "lib.rs", "shop/src/lib.rs": "shop"}, []string{shared}},
		"a package in the folder, first": {[]facts.Module{member, lib}, map[string]string{"src/lib.rs": "lib.rs", "shop/src/lib.rs": "shop"}, []string{shared}},
		// a lib.rs that is no package's own is a plain file, and makes way for a folder as one does
		"a lib.rs deeper down": {[]facts.Module{plainLib, libFolder}, map[string]string{"src/kinds/lib.rs": "kinds/lib.rs", "src/kinds/lib/mod.rs": "kinds/lib"}, nil},
		// and for the file that stands for its folder, whichever the scan has first
		"a file and mod.rs": {[]facts.Module{lib, file, mod, cart},
			map[string]string{"src/lib.rs": "lib.rs", "src/shop.rs": "shop.rs", "src/shop/mod.rs": "shop", "src/shop/cart.rs": "shop/cart"}, []string{folder}},
		"mod.rs and a file": {[]facts.Module{mod, cart, file, lib},
			map[string]string{"src/lib.rs": "lib.rs", "src/shop.rs": "shop.rs", "src/shop/mod.rs": "shop", "src/shop/cart.rs": "shop/cart"}, []string{folder}},
	} {
		got := merge([]Source{rust}, facts.Scan{Lang: "rust", Modules: c.modules})
		if !reflect.DeepEqual(places(got), c.want) || !reflect.DeepEqual(got.Notes, c.notes) {
			t.Errorf("%s: places = %v, notes = %q", name, places(got), got.Notes)
		}
	}
}

func TestMergeTellsApartTwoModulesWithOneIDAndKeepsTheirImports(t *testing.T) {
	a := facts.Scan{Lang: "go", Modules: []facts.Module{
		{ID: "app", Path: "services/a", Dir: "services/a", Imports: []facts.Import{{To: "app/db", Project: true}}},
		{ID: "app/db", Path: "services/a/db", Dir: "services/a/db"}}}
	b := facts.Scan{Lang: "go", Modules: []facts.Module{
		{ID: "app", Path: "services/b", Dir: "services/b", Imports: []facts.Import{{To: "app/db", Project: true}, {To: "app/queue", Project: true}},
			Types:    []facts.Type{{Name: "Server", Uses: []facts.TypeRef{{Module: "app/db", Type: "Conn"}, {Module: "app/queue", Type: "Job"}}}},
			FuncUses: []facts.TypeRef{{Module: "app", Type: "Server"}}},
		{ID: "app/db", Path: "services/b/db", Dir: "services/b/db"},
		{ID: "app/queue", Path: "services/b/queue", Dir: "services/b/queue"}}}
	srcA, srcB := Source{Lang: goLang, Root: "services/a"}, Source{Lang: goLang, Root: "services/b"}
	got := Merge([]Source{srcA, srcB}, []*facts.Scan{&a, &b})
	want := map[string]string{"app": "services/a", "app/db": "services/a/db",
		"app (services/b)": "services/b", "app/db (services/b)": "services/b/db", "app/queue": "services/b/queue"}
	if !reflect.DeepEqual(places(got), want) {
		t.Fatalf("places = %v", places(got))
	}
	// service b's main still imports its own db, under its new ID, and the module only it has
	if imps := got.Modules[2].Imports; imps[0].To != "app/db (services/b)" || imps[1].To != "app/queue" {
		t.Fatalf("imports = %+v", imps)
	}
	// and so do its types and functions name the types of their own source
	if uses := got.Modules[2].Types[0].Uses; uses[0].Module != "app/db (services/b)" || uses[1].Module != "app/queue" {
		t.Fatalf("type uses = %+v", uses)
	}
	if uses := got.Modules[2].FuncUses; uses[0].Module != "app (services/b)" {
		t.Fatalf("function uses = %+v", uses)
	}
	// the scan it came from is renamed too, so each is scored under its own ID
	if b.Modules[0].ID != "app (services/b)" || b.Modules[1].ID != "app/db (services/b)" || a.Modules[0].ID != "app" {
		t.Fatalf("a = %+v, b = %+v", a.Modules, b.Modules)
	}
	if len(got.Notes) != 1 || got.Notes[0] != `2 modules of go (services/b) share an ID with another source's and have " (services/b)" added to theirs.` {
		t.Fatalf("notes = %q", got.Notes)
	}
}

func TestMergePointsALibraryImportAtTheModuleAnotherSourceHas(t *testing.T) {
	api := facts.Scan{Lang: "go", Modules: []facts.Module{{ID: "acme/api", Path: "services/api", Dir: "services/api",
		Imports: []facts.Import{{To: "acme/util", Module: "acme/util"}, {To: "fmt", Std: true, Module: "fmt"}, {To: "acme/gone", Module: "acme/gone"}}}}}
	util := facts.Scan{Lang: "go", Modules: []facts.Module{{ID: "acme/util", Path: "libs/util", Dir: "libs/util"}}}
	web := facts.Scan{Lang: "typescript", Modules: []facts.Module{{ID: "apps/web/src/main.ts", Path: "apps/web/src/main", File: "apps/web/src/main.ts",
		Imports: []facts.Import{{To: "@acme/ui", Module: "@acme/ui", Kind: facts.Implements}, {To: "@acme/icons", Module: "@acme/icons"}, {To: "zod", Module: "zod"}}}}}
	ui := facts.Scan{Lang: "typescript", Packages: map[string]string{"@acme/ui": "packages/ui", "@acme/icons": "packages/icons"},
		Modules: []facts.Module{
			{ID: "packages/ui/src/index.ts", Path: "packages/ui/src", File: "packages/ui/src/index.ts",
				Imports: []facts.Import{{To: "@acme/ui", Module: "@acme/ui"}}}, // itself, by name: not an import of itself
			{ID: "packages/icons/index.js", Path: "packages/icons", File: "packages/icons/index.js"}}}
	got := merge([]Source{goSrc, goSrc, tsSrc, tsSrc}, api, util, web, ui)
	imports := map[string][]facts.Import{}
	for _, m := range got.Modules {
		imports[m.ID] = m.Imports
	}
	if imps := imports["acme/api"]; !reflect.DeepEqual(imps[0], facts.Import{To: "acme/util", Project: true}) || imps[1].Project || imps[2].Project {
		t.Fatalf("api imports = %+v", imps)
	}
	// what a class is built on comes along with the import
	wantWeb := []facts.Import{{To: "packages/ui/src/index.ts", Project: true, Kind: facts.Implements}, {To: "packages/icons/index.js", Project: true}, {To: "zod", Module: "zod"}}
	if !reflect.DeepEqual(imports["apps/web/src/main.ts"], wantWeb) {
		t.Fatalf("web imports = %+v", imports["apps/web/src/main.ts"])
	}
	if imps := imports["packages/ui/src/index.ts"]; imps[0].Project {
		t.Fatalf("ui imports = %+v", imps)
	}
	if api.Modules[0].Imports[0].Project {
		t.Fatal("Merge changed the imports of the scan it was given")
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

// Go's parser quotes the code it stopped at, which may be a text of many
// lines with anything in it. What is shown is one plain line.
func TestWhatIsWrongWithAFileIsShownAsOnePlainLine(t *testing.T) {
	for why, want := range map[string]string{
		"expected '}'": "expected '}'",
		"  raw string literal not terminated\n\x1b[31mred\x1b[0m\n": "raw string literal not terminated",
		"found \x1b[31m\"a\tb\"\r":                                  "found [31m\"ab\"",
		strings.Repeat("é", 400):                                    strings.Repeat("é", longestWhy-1) + "…",
		strings.Repeat("a", longestWhy):                             strings.Repeat("a", longestWhy),
		"":                                                          "",
	} {
		if got := plainly(why); got != want {
			t.Errorf("plainly(%q) = %q, want %q", why, got, want)
		}
	}
}
