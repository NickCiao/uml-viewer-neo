package page

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

var update = flag.Bool("update", false, "rewrite web/testdata/shop.page.json and shop.mutants.page.json")

const golden = "../../web/testdata/shop.page.json"

// The same shop with a mutation report read: a page with second lamps.
const goldenMutants = "../../web/testdata/shop.mutants.page.json"

func project(id string) facts.Import { return facts.Import{To: id, Project: true} }

func shopScan() facts.Scan {
	scan := facts.Scan{Lang: "typescript", Notes: []string{"Left out 1 file."}, Modules: []facts.Module{
		{ID: "src/index.ts", Path: "", Name: "shop", File: "src/index.ts", Imports: []facts.Import{project("src/checkout.ts")}},
		{ID: "src/checkout.ts", Path: "checkout", Name: "checkout", File: "src/checkout.ts",
			Imports: []facts.Import{project("src/cart/basket.ts"), {To: "src/pricing.ts", Project: true, Kind: facts.Inherits},
				{To: "zod", Module: "zod"}, {To: "node:fs", Std: true, Module: "node:fs"}, {To: "left-pad", Module: "left-pad"}},
			Functions: []facts.Function{
				{Name: "run", File: "src/checkout.ts", Start: 9, End: 17, CC: 5, Exported: true},
				{Name: "neverCalled", File: "src/checkout.ts", Start: 19, End: 19, CC: 1}}},
		{ID: "src/pricing.ts", Path: "pricing", Name: "pricing", File: "src/pricing.ts",
			Imports:   []facts.Import{{To: "src/cart/basket.ts", Project: true, Kind: facts.Implements}},
			Functions: []facts.Function{{Name: "total", File: "src/pricing.ts", Start: 3, End: 5, CC: 1, Exported: true}}},
		{ID: "src/cart/index.ts", Path: "cart", Name: "cart", File: "src/cart/index.ts",
			Imports: []facts.Import{project("src/cart/basket.ts")}},
		{ID: "src/cart/basket.ts", Path: "cart/basket", Name: "basket", File: "src/cart/basket.ts",
			Functions: []facts.Function{
				{Name: "Basket.add", File: "src/cart/basket.ts", Start: 4, End: 6, CC: 3, Exported: true},
				{Name: "Basket.full", File: "src/cart/basket.ts", Start: 8, End: 8, CC: 9, Exported: true}}},
	}}
	for i := range scan.Modules {
		scan.Modules[i].Lang = "typescript"
	}
	return scan
}

func shopScores() facts.Scores {
	return facts.Scores{
		"src/checkout.ts": {Grade: facts.Red, Stats: &facts.Stats{Mu: 16, Sigma: 14, Max: 30},
			Functions: map[string]facts.FunctionScore{"run": {Coverage: 0, CRAP: 30}, "neverCalled": {Coverage: 0, CRAP: 2}}},
		"src/pricing.ts": {Grade: facts.Green, Stats: &facts.Stats{Mu: 1, Sigma: 0, Max: 1},
			Functions: map[string]facts.FunctionScore{"total": {Coverage: 1, CRAP: 1}}},
		"src/cart/basket.ts": {Grade: facts.Amber, Stats: &facts.Stats{Mu: 6.5625, Sigma: 2.4375, Max: 9},
			Functions: map[string]facts.FunctionScore{"Basket.add": {Coverage: 0.5, CRAP: 4.125}, "Basket.full": {Coverage: 1, CRAP: 9}}},
	}
}

func shopOptions() Options {
	return Options{Repo: "shop", ScannedAt: "2026-09-30T20:00:00Z", CoverageAt: "2026-09-30T19:59:00Z",
		EditorPrefix: "vscode://file/repo/", Libraries: []string{"zod"},
		Bands: map[string]string{"green": "8 or less", "amber": "over 8, up to 12", "red": "over 12"},
		// shop and checkout outermost, then cart, then pricing: pricing's import of basket points back out
		Levels: 3, Ranks: map[string]int{"src/index.ts": 1, "src/checkout.ts": 1, "src/cart/index.ts": 2, "src/cart/basket.ts": 2, "src/pricing.ts": 3},
		// one proposal: the cart and pricing together under sales/, and the shop's own module left out
		Proposals: []facts.Regrouping{{ID: "sales-as-one", Name: "Sales as one", Omit: map[string]bool{"src/index.ts": true},
			Places: map[string]string{"src/cart/index.ts": "sales/cart", "src/cart/basket.ts": "sales/cart/basket", "src/pricing.ts": "sales/pricing"}}}}
}

func find(p facts.Page, id string) facts.PageModule {
	for _, m := range p.Modules {
		if m.ID == id {
			return m
		}
	}
	return facts.PageModule{}
}

func TestBuildResolvesUsesToModulesAndListedLibrariesOnly(t *testing.T) {
	p := Build(shopScan(), shopScores(), shopOptions())
	if got := find(p, "src/checkout.ts").Uses; !reflect.DeepEqual(got, []string{"lib:zod", "src/cart/basket.ts", "src/pricing.ts"}) {
		t.Fatalf("uses = %v", got)
	}
	if !reflect.DeepEqual(p.Libraries, []facts.Library{{ID: "lib:zod", Name: "zod"}}) {
		t.Fatalf("libraries = %v", p.Libraries)
	}
}

func TestBuildPlacesModulesInTheFolderTree(t *testing.T) {
	p := Build(shopScan(), shopScores(), shopOptions())
	if !sort.SliceIsSorted(p.Modules, func(i, j int) bool { return p.Modules[i].ID < p.Modules[j].ID }) {
		t.Fatal("modules are not sorted by ID")
	}
	if got := find(p, "src/index.ts").Tree; !reflect.DeepEqual(got, []string{"shop"}) {
		t.Fatalf("root module tree = %v", got)
	}
	if got := find(p, "src/cart/basket.ts").Tree; !reflect.DeepEqual(got, []string{"cart", "basket"}) {
		t.Fatalf("basket tree = %v", got)
	}
}

func TestBuildCarriesScoresAndLeavesUnmeasuredModulesUnlit(t *testing.T) {
	p := Build(shopScan(), shopScores(), shopOptions())
	checkout := find(p, "src/checkout.ts")
	if checkout.Grade != facts.Red || checkout.Stats.Mu != 16 {
		t.Fatalf("checkout = %+v", checkout)
	}
	run := checkout.Functions[0]
	if run.Name != "run" || run.Line != 9 || !run.Exported || run.CRAP == nil || *run.CRAP != 30 || run.Coverage == nil || *run.Coverage != 0 {
		t.Fatalf("run = %+v", run)
	}
	if checkout.Functions[1].Exported {
		t.Fatalf("neverCalled = %+v", checkout.Functions[1])
	}
	cart := find(p, "src/cart/index.ts")
	if cart.Grade != facts.Unlit || cart.Stats != nil {
		t.Fatalf("cart = %+v", cart)
	}
}

func TestBuildGradesNothingThatHasAFileThatCouldNotBeRead(t *testing.T) {
	// A Go package of two files, of which extra.go does not parse: its functions are not in the scan
	// at all. Till may have methods there, and so may any other type. A Python file that does not
	// parse is a module with nothing in it, which a report would call green for having nothing to score.
	fn := func(name string) facts.Function { return facts.Function{Name: name, File: "shop/till/till.go", CC: 1} }
	half := []facts.Unread{{File: "shop/till/extra.go", Line: 9, Why: "expected '}', found 'EOF'"}}
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "m/shop/till", Path: "shop/till", Name: "till", Dir: "shop/till", Unread: half,
			Types:     []facts.Type{{Name: "Till", File: "shop/till/till.go"}, {Name: "Coin", File: "shop/till/till.go"}},
			Functions: []facts.Function{fn("Till.Add"), fn("Coin.Value"), fn("Open")}},
		{ID: "m/shop/cart", Path: "shop/cart", Name: "cart", Dir: "shop/cart",
			Functions: []facts.Function{{Name: "Count", File: "shop/cart/cart.go", CC: 1}}},
		{ID: "tools/old.py", Path: "tools/old", Name: "old", File: "tools/old.py", Unread: []facts.Unread{{File: "tools/old.py", Line: 1}}},
		{ID: "tools/new.py", Path: "tools/new", Name: "new", File: "tools/new.py",
			Functions: []facts.Function{{Name: "run", File: "tools/new.py", CC: 1}}},
		{ID: "docs/build.py", Path: "docs/build", Name: "build", File: "docs/build.py",
			Functions: []facts.Function{{Name: "build", File: "docs/build.py", CC: 1}}},
	}}
	one := facts.FunctionScore{Coverage: 1, CRAP: 1}
	green := func(names ...string) facts.ModuleScore {
		s := facts.ModuleScore{Grade: facts.Green, Functions: map[string]facts.FunctionScore{}}
		for _, name := range names {
			s.Functions[name], s.Stats = one, &facts.Stats{Mu: 1, Max: 1}
		}
		return s
	}
	scores := facts.Scores{
		"m/shop/till": green("Till.Add", "Coin.Value", "Open"), "m/shop/cart": green("Count"),
		"tools/old.py": green(), "tools/new.py": green("run"), "docs/build.py": green("build"),
	}
	p := Build(scan, scores, Options{StaleKnown: true})

	// The three functions that were read are all green. A lamp lit by them alone would say the
	// package is, and a red one could turn green for a file saved with a mistake in it.
	till := find(p, "m/shop/till")
	got := map[string]facts.Grade{"till": till.Grade, "(functions)": till.Funcs.Grade, "cart": find(p, "m/shop/cart").Grade,
		"old": find(p, "tools/old.py").Grade, "new": find(p, "tools/new.py").Grade}
	for _, pt := range till.Types {
		got[pt.Name] = pt.Grade
	}
	want := map[string]facts.Grade{"till": facts.Unlit, "Till": facts.Unlit, "Coin": facts.Unlit, "(functions)": facts.Unlit,
		"cart": facts.Green, "old": facts.Unlit, "new": facts.Green}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("grades = %v, want %v", got, want)
	}
	// no stats where there is no grade, and each function that was read as it was scored
	if till.Stats != nil || till.Types[0].Stats != nil || till.Funcs.Stats != nil || till.Functions[0].CRAP == nil {
		t.Fatalf("till = %+v", till)
	}
	// nor is a folder graded that has one of them anywhere under it; a folder with none is
	if _, graded := p.Folders["shop"]; graded || len(p.Folders) != 1 || p.Folders["docs"].Grade != facts.Green {
		t.Fatalf("folders = %+v", p.Folders)
	}
	// the page is told which file, where its scanner stopped and why; nothing has changed since the tests for that
	data, _ := json.Marshal(p)
	if !strings.Contains(string(data), `"unread":[{"file":"shop/till/extra.go","line":9,"why":"expected '}', found 'EOF'"}]`) ||
		!strings.Contains(string(data), `"unread":[{"file":"tools/old.py","line":1}]`) || strings.Contains(string(data), `"stale"`) {
		t.Fatalf("the page data does not name the unread files: %s", data)
	}
	if find(p, "m/shop/cart").Unread != nil || strings.Count(string(data), `"unread"`) != 2 {
		t.Fatalf("a module that was read whole says it has a file unread: %s", data)
	}

	// A proposal's folders are graded the same way.
	p = Build(scan, scores, Options{Proposals: []facts.Regrouping{{ID: "flat", Name: "Flat", Places: map[string]string{
		"m/shop/cart": "sales/cart", "tools/new.py": "sales/new", "tools/old.py": "kept/old", "docs/build.py": "kept/build"}}}})
	if folders := p.Proposals[0].Folders; len(folders) != 1 || folders["sales"].Grade != facts.Green {
		t.Fatalf("proposal folders = %+v", folders)
	}
}

func TestBuildGradesNothingThatHasAFunctionChangedSinceTheTests(t *testing.T) {
	// A Go package of two files, of which extra.go has changed since the tests ran: its functions
	// have no score. Till has a method in each file, Log its one in extra.go, Coin its one in till.go.
	fn := func(name, file string) facts.Function {
		return facts.Function{Name: name, File: "shop/till/" + file, CC: 1}
	}
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "m/shop/till", Path: "shop/till", Name: "till", Dir: "shop/till",
			Types:     []facts.Type{{Name: "Till", File: "shop/till/till.go"}, {Name: "Log", File: "shop/till/extra.go"}, {Name: "Coin", File: "shop/till/till.go"}},
			Functions: []facts.Function{fn("Till.Add", "till.go"), fn("Till.Sum", "extra.go"), fn("Log.Write", "extra.go"), fn("Coin.Value", "till.go"), fn("Open", "till.go")}},
		{ID: "m/shop/cart", Path: "shop/cart", Name: "cart", Dir: "shop/cart",
			Functions: []facts.Function{{Name: "Count", File: "shop/cart/cart.go", CC: 1}}},
	}}
	one := facts.FunctionScore{Coverage: 1, CRAP: 1}
	scores := facts.Scores{
		"m/shop/till": {Grade: facts.Green, Stats: &facts.Stats{Mu: 1, Max: 1}, Functions: map[string]facts.FunctionScore{"Till.Add": one, "Coin.Value": one, "Open": one}},
		"m/shop/cart": {Grade: facts.Green, Stats: &facts.Stats{Mu: 1, Max: 1}, Functions: map[string]facts.FunctionScore{"Count": one}},
	}
	grades := func(p facts.Page) map[string]facts.Grade {
		till := find(p, "m/shop/till")
		out := map[string]facts.Grade{"till": till.Grade, "(functions)": till.Funcs.Grade, "cart": find(p, "m/shop/cart").Grade}
		for _, pt := range till.Types {
			out[pt.Name] = pt.Grade
		}
		return out
	}

	// The three functions left are all green. A lamp lit by them alone would say the package is,
	// and a red one could turn green for a file being saved.
	p := Build(scan, scores, Options{Stale: []string{"shop/till/extra.go"}, StaleKnown: true})
	want := map[string]facts.Grade{"till": facts.Unlit, "Till": facts.Unlit, "Log": facts.Unlit, "Coin": facts.Green, "(functions)": facts.Green, "cart": facts.Green}
	if got := grades(p); !reflect.DeepEqual(got, want) {
		t.Fatalf("grades = %v, want %v", got, want)
	}
	till := find(p, "m/shop/till")
	if till.Stats != nil || till.Types[0].Stats != nil || till.Functions[0].CRAP == nil || till.Functions[1].CRAP != nil {
		t.Fatalf("till = %+v: no stats where there is no grade, and each function as it was scored", till)
	}
	// nor is the folder graded: the cart's one function would pass for all that is in it
	if shop, graded := p.Folders["shop"]; graded {
		t.Fatalf("folder shop = %+v, though a file under it has changed", shop)
	}
	// the page is told which files, and that they are all of them, under the names the page reads
	if data, _ := json.Marshal(p); !strings.Contains(string(data), `"stale":["shop/till/extra.go"]`) || !strings.Contains(string(data), `"staleKnown":true`) {
		t.Fatalf("the page data does not name the changed file, or does not say it is the only one: %s", data)
	}

	// A function of no type is as a method is: with till.go the file that changed, Open takes the
	// lamp of the functions with it, and Coin's goes with its one method.
	p = Build(scan, scores, Options{Stale: []string{"shop/till/till.go"}})
	want = map[string]facts.Grade{"till": facts.Unlit, "Till": facts.Unlit, "Log": facts.Unlit, "Coin": facts.Unlit, "(functions)": facts.Unlit, "cart": facts.Green}
	if got := grades(p); !reflect.DeepEqual(got, want) || find(p, "m/shop/till").Funcs.Stats != nil {
		t.Fatalf("with till.go changed: grades = %v, want %v", got, want)
	}
	// and a page that was not told its changed files are all of them does not say so
	if data, _ := json.Marshal(p); strings.Contains(string(data), "staleKnown") {
		t.Fatalf("the page data says the changed files are known when it was not told so: %s", data)
	}

	// A proposal's folders are graded the same way: one that leaves the package out has nothing
	// changed in the folder, and one that moves the cart away takes its grade along.
	p = Build(scan, scores, Options{Stale: []string{"shop/till/extra.go"}, Proposals: []facts.Regrouping{
		{ID: "without", Name: "without", Omit: map[string]bool{"m/shop/till": true}},
		{ID: "apart", Name: "apart", Places: map[string]string{"m/shop/cart": "sold/cart"}},
	}})
	without, apart := p.Proposals[0].Folders, p.Proposals[1].Folders
	if without["shop"].Functions != 1 || len(apart) != 1 || apart["sold"].Functions != 1 {
		t.Fatalf("folders of the proposals: without the package %v, with the cart apart %v", without, apart)
	}

	// With nothing changed, a function that has no score is only one the report left out: the rest
	// grade the package, as they always have.
	p = Build(scan, scores, Options{})
	want = map[string]facts.Grade{"till": facts.Green, "Till": facts.Green, "Log": facts.Unlit, "Coin": facts.Green, "(functions)": facts.Green, "cart": facts.Green}
	if got := grades(p); !reflect.DeepEqual(got, want) || p.Stale != nil || p.Folders["shop"].Functions != 4 {
		t.Fatalf("with nothing changed: grades = %v, want %v; stale %v; folder %+v", got, want, p.Stale, p.Folders["shop"])
	}
	if data, _ := json.Marshal(p); strings.Contains(string(data), "stale") {
		t.Fatalf("the page data speaks of changed files when none has: %s", data)
	}
}

func TestBuildMarksImportsThatPointToAnOuterLevel(t *testing.T) {
	p := Build(shopScan(), shopScores(), shopOptions())
	if p.Levels != 3 {
		t.Fatalf("levels = %d", p.Levels)
	}
	pricing := find(p, "src/pricing.ts")
	if pricing.Level != 3 || !reflect.DeepEqual(pricing.Breaks, []string{"src/cart/basket.ts"}) {
		t.Fatalf("pricing = %+v", pricing)
	}
	// inward and to a library are allowed
	if checkout := find(p, "src/checkout.ts"); checkout.Level != 1 || checkout.Breaks != nil {
		t.Fatalf("checkout = %+v", checkout)
	}
	// so is staying in a level: the shop imports checkout, both in the first
	if shop := find(p, "src/index.ts"); shop.Level != 1 || !reflect.DeepEqual(shop.Uses, []string{"src/checkout.ts"}) || shop.Breaks != nil {
		t.Fatalf("shop = %+v", shop)
	}
	// an end the policy does not rank is not judged
	o := shopOptions()
	delete(o.Ranks, "src/cart/basket.ts")
	if got := find(Build(shopScan(), shopScores(), o), "src/pricing.ts").Breaks; got != nil {
		t.Fatalf("unranked target: breaks = %v", got)
	}
	o = shopOptions()
	delete(o.Ranks, "src/pricing.ts")
	if got := find(Build(shopScan(), shopScores(), o), "src/pricing.ts"); got.Breaks != nil || got.Level != 0 {
		t.Fatalf("unranked importer: %+v", got)
	}
}

// typed is a Go repo of two packages: store declares types, with methods
// and other functions, and names a type of money.
func typed() (facts.Scan, facts.Scores) {
	fn := func(name string) facts.Function {
		return facts.Function{Name: name, File: "store/store.go", Start: 1, End: 2, CC: 1}
	}
	scan := facts.Scan{Lang: "go", Modules: []facts.Module{
		{ID: "zoo/money", Path: "money", Name: "money", Dir: "money", Lang: "go",
			Types: []facts.Type{{Name: "Amount", File: "money/money.go", Line: 3}}},
		{ID: "zoo/store", Path: "store", Name: "store", Dir: "store", Lang: "go", Imports: []facts.Import{project("zoo/money")},
			Functions: []facts.Function{fn("Item.Total"), fn("Item.price"), fn("Open"), fn("lost.Method"), fn("Shelf.Add")},
			Types: []facts.Type{
				{Name: "Item", File: "store/store.go", Line: 9, Uses: []facts.TypeRef{{Module: "zoo/money", Type: "Amount"}, {Module: "zoo/gone", Type: "Old"},
					{Module: "zoo/money", Type: "Missing"}, {Module: "zoo/store", Type: "Reader", Kind: facts.Implements}}},
				{Name: "Reader", Interface: true, File: "store/read.go", Line: 4},
				{Name: "Shelf", File: "store/store.go", Line: 20},
				{Name: "Tag", File: "store/store.go", Line: 30}},
			FuncUses: []facts.TypeRef{{Module: "zoo/store", Type: "Item"}, {Module: "zoo/gone", Type: "Old"}}},
		{ID: "zoo/plain", Path: "plain", Name: "plain", Dir: "plain", Lang: "go", Functions: []facts.Function{fn("Run")}},
		{ID: "zoo/asm", Path: "asm", Name: "asm", Dir: "asm", Lang: "go", Types: []facts.Type{{Name: "Reg", File: "asm/asm.go", Line: 3}},
			FuncUses: []facts.TypeRef{{Module: "zoo/asm", Type: "Reg"}, {Module: "zoo/gone", Type: "Old"}}},
		{ID: "zoo/tools", Path: "tools", Name: "tools", Dir: "tools", Lang: "go", Functions: []facts.Function{fn("Run")},
			Types: []facts.Type{{Name: "Kit", File: "tools/tools.go", Line: 3}}},
	}}
	scores := facts.Scores{
		"zoo/money": {Grade: facts.Green},
		"zoo/store": {Grade: facts.Amber, Stats: &facts.Stats{Mu: 6, Sigma: 5, Max: 14}, Functions: map[string]facts.FunctionScore{
			"Item.Total": {Coverage: 1, CRAP: 2}, "Item.price": {Coverage: 1, CRAP: 4}, "Open": {Coverage: 0, CRAP: 14}, "lost.Method": {Coverage: 1, CRAP: 2}}},
	}
	return scan, scores
}

func TestBuildGradesEachTypeOnItsMethodsAndTheOtherFunctionsTogether(t *testing.T) {
	scan, scores := typed()
	store := find(Build(scan, scores, Options{}), "zoo/store")
	want := []facts.PageType{
		// its uses keep only the types that are on the page
		{Name: "Item", File: "store/store.go", Line: 9, Grade: facts.Green, Stats: &facts.Stats{Mu: 3, Sigma: 1, Max: 4},
			Uses: []facts.TypeRef{{Module: "zoo/money", Type: "Amount"}, {Module: "zoo/store", Type: "Reader", Kind: facts.Implements}}},
		// no methods to measure: green, as a module with no functions is
		{Name: "Reader", Interface: true, File: "store/read.go", Line: 4, Grade: facts.Green},
		// methods, but none in the coverage report: unlit
		{Name: "Shelf", File: "store/store.go", Line: 20, Grade: facts.Unlit},
		{Name: "Tag", File: "store/store.go", Line: 30, Grade: facts.Green},
	}
	if !reflect.DeepEqual(store.Types, want) {
		t.Fatalf("types = %+v", store.Types)
	}
	// a function, and a method on a type the module does not declare, are graded together
	funcs := &facts.PageFuncs{Grade: facts.Red, Stats: &facts.Stats{Mu: 8, Sigma: 6, Max: 14}, Uses: []facts.TypeRef{{Module: "zoo/store", Type: "Item"}}}
	if !reflect.DeepEqual(store.Funcs, funcs) {
		t.Fatalf("funcs = %+v, stats %+v", store.Funcs, store.Funcs.Stats)
	}
	// the module's own grade is what it was
	if store.Grade != facts.Amber || len(store.Functions) != 5 {
		t.Fatalf("store = %+v", store)
	}
}

func TestBuildLeavesTypesUnlitUntilTheModuleIsMeasuredAndGivesNoneToAModuleWithout(t *testing.T) {
	scan, scores := typed()
	p := Build(scan, scores, Options{})
	// nothing but types: no box for other functions; and no types: nothing below the module at all
	if money := find(p, "zoo/money"); len(money.Types) != 1 || money.Types[0].Grade != facts.Green || money.Funcs != nil {
		t.Fatalf("money = %+v", money)
	}
	if plain := find(p, "zoo/plain"); plain.Types != nil || plain.Funcs != nil {
		t.Fatalf("plain = %+v", plain)
	}
	// functions that name no type are a box all the same
	if tools := find(p, "zoo/tools"); tools.Funcs == nil || tools.Funcs.Uses != nil {
		t.Fatalf("tools funcs = %+v", tools.Funcs)
	}
	// functions written elsewhere (in assembly, say) have nothing to measure, but what they name still shows
	asm := find(p, "zoo/asm")
	if want := (&facts.PageFuncs{Grade: facts.Unlit, Uses: []facts.TypeRef{{Module: "zoo/asm", Type: "Reg"}}}); !reflect.DeepEqual(asm.Funcs, want) {
		t.Fatalf("asm funcs = %+v", asm.Funcs)
	}
	store := find(Build(scan, facts.Scores{}, Options{}), "zoo/store")
	for _, ty := range store.Types {
		if ty.Grade != facts.Unlit || ty.Stats != nil {
			t.Fatalf("unmeasured: %+v", ty)
		}
	}
	if store.Funcs.Grade != facts.Unlit || store.Funcs.Stats != nil {
		t.Fatalf("unmeasured funcs = %+v", store.Funcs)
	}
	// a page without Go has no types in its data
	out, _ := json.Marshal(find(Build(shopScan(), shopScores(), shopOptions()), "src/pricing.ts"))
	if bytes.Contains(out, []byte(`"types":`)) || bytes.Contains(out, []byte(`"funcs":`)) {
		t.Fatalf("pricing = %s", out)
	}
}

func TestBuildSaysWhichUsesAreMoreThanAnImport(t *testing.T) {
	p := Build(shopScan(), shopScores(), shopOptions())
	if got := find(p, "src/checkout.ts").Kinds; !reflect.DeepEqual(got, map[string]string{"src/pricing.ts": "inherits"}) {
		t.Fatalf("checkout kinds = %v", got)
	}
	if got := find(p, "src/pricing.ts").Kinds; !reflect.DeepEqual(got, map[string]string{"src/cart/basket.ts": "implements"}) {
		t.Fatalf("pricing kinds = %v", got)
	}
	if got := find(p, "src/index.ts").Kinds; got != nil {
		t.Fatalf("a plain import has no kind: %v", got)
	}
	// a kind on an import of a module that is not on the page goes with it
	scan := shopScan()
	scan.Modules = scan.Modules[:4] // without basket
	if got := find(Build(scan, shopScores(), shopOptions()), "src/pricing.ts").Kinds; got != nil {
		t.Fatalf("kinds = %v", got)
	}
	// two imports that reach one module, as joined sources can give: inheriting wins either way round,
	// and a kind on a library import is nothing to draw
	for _, order := range [][2]string{{"inherits", "implements"}, {"implements", "inherits"}} {
		scan = shopScan()
		for i := range scan.Modules {
			if scan.Modules[i].ID == "src/index.ts" {
				scan.Modules[i].Imports = []facts.Import{{To: "src/pricing.ts", Project: true, Kind: order[0]},
					{To: "src/pricing.ts", Project: true, Kind: order[1]}, {To: "react", Module: "react", Kind: "inherits"}}
			}
		}
		if got := find(Build(scan, shopScores(), shopOptions()), "src/index.ts").Kinds; !reflect.DeepEqual(got, map[string]string{"src/pricing.ts": "inherits"}) {
			t.Fatalf("%v: kinds = %v", order, got)
		}
	}
}

func TestBuildGradesEveryFolder(t *testing.T) {
	p := Build(shopScan(), shopScores(), shopOptions())
	cart, ok := p.Folders["cart"]
	if !ok || cart.Grade != facts.Amber || cart.Functions != 2 || cart.Stats.Max != 9 {
		t.Fatalf("folders = %+v", p.Folders)
	}
	if len(p.Folders) != 1 {
		t.Fatalf("only cart/ is a folder, got %v", p.Folders)
	}
}

func TestBuildGivesEachProposalItsTreesAndGradesItsFolders(t *testing.T) {
	o := shopOptions()
	o.Proposals = append(o.Proposals, facts.Regrouping{ID: "as-built", Name: "As built"})
	p := Build(shopScan(), shopScores(), o)
	if len(p.Proposals) != 2 {
		t.Fatalf("proposals = %+v", p.Proposals)
	}
	sales := p.Proposals[0]
	trees := map[string][]string{"src/cart/index.ts": {"sales", "cart"}, "src/cart/basket.ts": {"sales", "cart", "basket"}, "src/pricing.ts": {"sales", "pricing"}}
	if sales.ID != "sales-as-one" || sales.Name != "Sales as one" || !reflect.DeepEqual(sales.Trees, trees) || !reflect.DeepEqual(sales.Omit, []string{"src/index.ts"}) {
		t.Fatalf("proposal = %+v", sales)
	}
	// sales/ pools the basket's two functions and pricing's one; sales/cart/ the basket's two, as cart/ does on the page as built
	if got := sales.Folders["sales"]; got.Functions != 3 || got.Stats.Max != 9 || got.Grade != facts.Amber {
		t.Fatalf("sales/ = %+v", got)
	}
	if !reflect.DeepEqual(sales.Folders["sales/cart"], p.Folders["cart"]) || len(sales.Folders) != 2 {
		t.Fatalf("folders = %+v", sales.Folders)
	}
	// a module left out is not pooled: without the basket, nothing under cart/ is measured
	o.Proposals = []facts.Regrouping{{ID: "no-basket", Name: "No basket", Omit: map[string]bool{"src/cart/basket.ts": true}}}
	if got := Build(shopScan(), shopScores(), o).Proposals[0].Folders; reflect.DeepEqual(got["cart"], p.Folders["cart"]) || got["cart"].Functions != 0 {
		t.Fatalf("folders without the basket = %+v", got)
	}
	// the page as built is not changed by what a proposal moves
	if got := find(p, "src/pricing.ts").Tree; !reflect.DeepEqual(got, []string{"pricing"}) {
		t.Fatalf("pricing's own tree = %v", got)
	}
	// a proposal that moves nothing has the page's own folders, and says so in full for the page to read
	same := p.Proposals[1]
	if same.Trees == nil || len(same.Trees) != 0 || same.Omit != nil || !reflect.DeepEqual(same.Folders, p.Folders) {
		t.Fatalf("a proposal that moves nothing = %+v", same)
	}
	if none := Build(shopScan(), shopScores(), Options{}); none.Proposals != nil {
		t.Fatalf("no proposals: %+v", none.Proposals)
	}
}

func TestLibraryCoversSubPackages(t *testing.T) {
	cases := []struct {
		imp  facts.Import
		libs []string
		want string
	}{
		{facts.Import{To: "ai/test", Module: "ai/test"}, []string{"ai"}, "ai"},
		{facts.Import{To: "aim", Module: "aim"}, []string{"ai"}, ""},
		{facts.Import{To: "google.cloud.storage", Module: "google.cloud.storage"}, []string{"google"}, "google"},
		{facts.Import{To: "github.com/spf13/pflag"}, []string{"github.com/spf13/pflag"}, "github.com/spf13/pflag"},
	}
	for _, c := range cases {
		if got, _ := library(c.imp, c.libs); got != c.want {
			t.Errorf("library(%v, %v) = %q, want %q", c.imp, c.libs, got, c.want)
		}
	}
}

func TestBuildMatchesTheGoldenFile(t *testing.T) {
	matchesGolden(t, golden, Build(shopScan(), shopScores(), shopOptions()))
}

// What a mutation tool found in the shop: the checkout's tests run its code
// and check little of it, pricing's kill all they meet, and of the basket's
// two methods one has a mutant no test runs. The shop's own module and the
// cart's have no functions.
func shopMutants() facts.Mutated {
	return facts.Mutated{
		"src/index.ts":       {},
		"src/checkout.ts":    {"run": {Killed: 2, Survived: 5, Uncovered: 1}},
		"src/pricing.ts":     {"total": {Killed: 4}},
		"src/cart/index.ts":  {},
		"src/cart/basket.ts": {"Basket.add": {Killed: 5, Survived: 1}, "Basket.full": {Killed: 2, Uncovered: 1}},
	}
}

func withMutants(o Options) Options {
	o.Mutation = &facts.PageMutation{At: "2026-09-30T19:40:00Z", StaleKnown: true,
		Bands: map[string]string{"green": "80% or more", "amber": "60% or more, under 80%", "red": "under 60%"}}
	o.Mutants = shopMutants()
	return o
}

func TestBuildMatchesTheGoldenFileOfAPageWithMutants(t *testing.T) {
	matchesGolden(t, goldenMutants, Build(shopScan(), shopScores(), withMutants(shopOptions())))
}

func matchesGolden(t *testing.T, file string, p facts.Page) {
	t.Helper()
	got, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, '\n')
	if *update {
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, got, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("%v (run: go test ./internal/page -run Golden -update)", err)
	}
	if !bytes.Equal(got, want) {
		t.Fatal("page data changed. If intended: go test ./internal/page -run Golden -update, then node --test web/*.test.js")
	}
}

func TestBuildLightsTheSecondLampsFromTheMutants(t *testing.T) {
	p := Build(shopScan(), shopScores(), withMutants(shopOptions()))
	if p.Mutation == nil || p.Mutation.At != "2026-09-30T19:40:00Z" || p.Mutation.Bands["red"] != "under 60%" {
		t.Fatalf("mutation = %+v", p.Mutation)
	}
	lamp := func(grade facts.Grade, killed, survived, uncovered int) *facts.Mutation {
		return &facts.Mutation{Grade: grade, Mutants: facts.Mutants{Killed: killed, Survived: survived, Uncovered: uncovered}}
	}
	want := map[string]*facts.Mutation{
		"src/checkout.ts":    lamp(facts.Red, 2, 5, 1),
		"src/pricing.ts":     lamp(facts.Green, 4, 0, 0),
		"src/cart/basket.ts": lamp(facts.Amber, 7, 1, 1), // its two functions' mutants, taken together
		// no functions to make a mutant of: green, as on the first lamp
		"src/index.ts":      {Grade: facts.Green},
		"src/cart/index.ts": {Grade: facts.Green},
	}
	for id, lamp := range want {
		if got := find(p, id).Mutation; !reflect.DeepEqual(got, lamp) {
			t.Errorf("%s: second lamp %+v, want %+v", id, got, lamp)
		}
	}
	// each function has the mutants that were judged in it
	basket := find(p, "src/cart/basket.ts")
	if add := basket.Functions[0]; add.Name != "Basket.add" || add.Mutants == nil || *add.Mutants != (facts.Mutants{Killed: 5, Survived: 1}) {
		t.Fatalf("Basket.add = %+v", add)
	}
	if never := find(p, "src/checkout.ts").Functions[1]; never.Name != "neverCalled" || never.Mutants != nil {
		t.Fatalf("a function no mutant was judged in: %+v", never.Mutants)
	}
	// the first lamps are what they were
	if basket.Grade != facts.Amber || find(p, "src/checkout.ts").Grade != facts.Red {
		t.Fatalf("first lamps: basket %s, checkout %s", basket.Grade, find(p, "src/checkout.ts").Grade)
	}
	// a folder's second lamp pools the mutants under it, its own module's included
	if got := p.Folders["cart"].Mutation; !reflect.DeepEqual(got, lamp(facts.Amber, 7, 1, 1)) {
		t.Fatalf("cart/ = %+v", got)
	}
	// and a proposal's folders have theirs: the cart and pricing together
	if got := p.Proposals[0].Folders["sales"].Mutation; !reflect.DeepEqual(got, lamp(facts.Green, 11, 1, 1)) {
		t.Fatalf("sales/ as proposed = %+v", got)
	}
}

func TestBuildHasNoSecondLampsWithoutAMutationReport(t *testing.T) {
	// the mutants alone light nothing: the page says no report was read
	o := shopOptions()
	o.Mutants = shopMutants()
	p := Build(shopScan(), shopScores(), o)
	if p.Mutation != nil {
		t.Fatalf("mutation = %+v", p.Mutation)
	}
	for _, m := range p.Modules {
		if m.Mutation != nil {
			t.Errorf("%s has a second lamp: %+v", m.ID, m.Mutation)
		}
	}
	for folder, score := range p.Folders {
		if score.Mutation != nil {
			t.Errorf("%s/ has a second lamp: %+v", folder, score.Mutation)
		}
	}
}

func TestBuildLeavesTheSecondLampUnlitWhereTheMutantsDoNotSpeakForTheCode(t *testing.T) {
	scan := shopScan()
	// a second file of the basket's, which could not be read as code: its functions are not in the scan
	for i := range scan.Modules {
		if scan.Modules[i].ID == "src/pricing.ts" {
			scan.Modules[i].Unread = []facts.Unread{{File: "src/pricing/extra.ts", Line: 3}}
		}
	}
	o := withMutants(shopOptions())
	o.Mutation.Stale = []string{"src/checkout.ts"}               // changed since the mutation tool ran
	delete(o.Mutants, "src/index.ts")                            // a module of a source with no mutation report
	o.Mutants["src/cart/basket.ts"] = map[string]facts.Mutants{} // and one with functions, and no mutant judged in any
	p := Build(scan, shopScores(), o)
	for id, why := range map[string]string{
		"src/checkout.ts":    "a file of it has changed since the mutation tool ran",
		"src/pricing.ts":     "a file of it could not be read as code",
		"src/index.ts":       "its source has no mutation report",
		"src/cart/basket.ts": "no mutant was judged in its functions",
	} {
		if got := find(p, id).Mutation; got != nil {
			t.Errorf("%s has a second lamp, %+v, though %s", id, got, why)
		}
	}
	// the cart's own module, with no functions, is green all the same
	if got := find(p, "src/cart/index.ts").Mutation; got == nil || got.Grade != facts.Green {
		t.Fatalf("cart = %+v", got)
	}
	// the first lamps go by the tests, which ran since: checkout keeps its grade
	if got := find(p, "src/checkout.ts"); got.Grade != facts.Red || got.Stats == nil {
		t.Fatalf("checkout's first lamp: %+v", got)
	}
	// and a file changed since the tests ran leaves the second lamp as it is
	late := withMutants(shopOptions())
	late.Stale = []string{"src/checkout.ts"}
	if got := find(Build(shopScan(), shopScores(), late), "src/checkout.ts"); got.Grade != facts.Unlit || got.Mutation == nil || got.Mutation.Grade != facts.Red {
		t.Fatalf("checkout, changed since the tests: %+v, %+v", got.Grade, got.Mutation)
	}
}

func TestBuildLightsEachTypesSecondLampFromItsMethodsMutants(t *testing.T) {
	scan, scores := typed()
	o := Options{Mutation: &facts.PageMutation{At: "2026-09-30T19:40:00Z"}, Mutants: facts.Mutated{
		"zoo/money": {},
		"zoo/store": {"Item.Total": {Killed: 3}, "Item.price": {Killed: 1, Survived: 1}, "Open": {Uncovered: 2}, "lost.Method": {Killed: 1}},
	}}
	store := find(Build(scan, scores, o), "zoo/store")
	lamps := map[string]*facts.Mutation{}
	for _, pt := range store.Types {
		lamps[pt.Name] = pt.Mutation
	}
	want := map[string]*facts.Mutation{
		"Item":   {Grade: facts.Green, Mutants: facts.Mutants{Killed: 4, Survived: 1}},
		"Reader": {Grade: facts.Green}, // no methods to make a mutant of
		"Shelf":  nil,                  // a method, and no mutant judged in it
		"Tag":    {Grade: facts.Green},
	}
	if !reflect.DeepEqual(lamps, want) {
		t.Fatalf("types = %+v, Item %+v", lamps, lamps["Item"])
	}
	// a function, and a method on a type the module does not declare, are taken together
	if got := store.Funcs.Mutation; !reflect.DeepEqual(got, &facts.Mutation{Grade: facts.Red, Mutants: facts.Mutants{Killed: 1, Uncovered: 2}}) {
		t.Fatalf("funcs = %+v", got)
	}
	if got := store.Mutation; !reflect.DeepEqual(got, &facts.Mutation{Grade: facts.Amber, Mutants: facts.Mutants{Killed: 5, Survived: 1, Uncovered: 2}}) {
		t.Fatalf("store = %+v", got)
	}
	// a module of a source with no mutation report has no second lamp, and nor have its types
	if tools := find(Build(scan, scores, o), "zoo/tools"); tools.Mutation != nil || tools.Types[0].Mutation != nil || tools.Funcs.Mutation != nil {
		t.Fatalf("tools = %+v, %+v, %+v", tools.Mutation, tools.Types[0].Mutation, tools.Funcs.Mutation)
	}
	// with a method's file changed since the mutation tool ran, neither the type nor the module has one
	o.Mutation.Stale = []string{"store/store.go"}
	if store := find(Build(scan, scores, o), "zoo/store"); store.Mutation != nil || store.Types[0].Mutation != nil || store.Funcs.Mutation != nil {
		t.Fatalf("store, changed: %+v, %+v, %+v", store.Mutation, store.Types[0].Mutation, store.Funcs.Mutation)
	}
}

func TestBuildTakesFromAFolderOnlyTheLampWhoseRunItsFileHasChangedSince(t *testing.T) {
	amber := &facts.Mutation{Grade: facts.Amber, Mutants: facts.Mutants{Killed: 7, Survived: 1, Uncovered: 1}}
	// the basket changed since the mutation tool ran, and not since the tests
	o := withMutants(shopOptions())
	o.Mutation.Stale = []string{"src/cart/basket.ts"}
	p := Build(shopScan(), shopScores(), o)
	for where, f := range map[string]facts.FolderScore{
		"cart/":                     p.Folders["cart"],
		"the proposal's sales/":     p.Proposals[0].Folders["sales"],
		"the proposal's sales/cart": p.Proposals[0].Folders["sales/cart"],
	} {
		if f.Mutation != nil || f.Grade != facts.Amber || f.Stats == nil {
			t.Errorf("changed since the mutation tool ran, %s has grade %s, stats %v, mutants %+v: want the first lamp alone", where, f.Grade, f.Stats, f.Mutation)
		}
	}
	// and the other way about: changed since the tests, and not since the mutation tool
	o = withMutants(shopOptions())
	o.Stale = []string{"src/cart/basket.ts"}
	p = Build(shopScan(), shopScores(), o)
	for where, f := range map[string]facts.FolderScore{"cart/": p.Folders["cart"], "the proposal's sales/cart": p.Proposals[0].Folders["sales/cart"]} {
		if !reflect.DeepEqual(f.Mutation, amber) || f.Grade != facts.Unlit || f.Stats != nil {
			t.Errorf("changed since the tests ran, %s has grade %s, stats %v, mutants %+v: want the second lamp alone", where, f.Grade, f.Stats, f.Mutation)
		}
	}
	// a folder beside the changed file's keeps both: pricing alone changed, and cart/ does not hold it
	o = withMutants(shopOptions())
	o.Mutation.Stale = []string{"src/pricing.ts"}
	p = Build(shopScan(), shopScores(), o)
	if f := p.Folders["cart"]; !reflect.DeepEqual(f.Mutation, amber) || f.Stats == nil {
		t.Errorf("cart/, with pricing changed: %+v, mutants %+v", f, f.Mutation)
	}
	if f := p.Proposals[0].Folders["sales"]; f.Mutation != nil || f.Stats == nil {
		t.Errorf("the proposal's sales/, which holds pricing: %+v, mutants %+v", f, f.Mutation)
	}
}
