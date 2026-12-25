package metrics

import (
	"math"
	"reflect"
	"sort"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func near(a, b float64) bool { return math.Abs(a-b) < 1e-3 }

func TestCRAP(t *testing.T) {
	if CRAP(3, 1) != 3 || CRAP(3, 0) != 12 || !near(CRAP(16, 3.0/7), 63.767) {
		t.Fatalf("CRAP: %v %v %v", CRAP(3, 1), CRAP(3, 0), CRAP(16, 3.0/7))
	}
}

func TestCoverageCountsOnlyTheBody(t *testing.T) {
	// export function total(…): number {  ← the declaration runs at import
	total := facts.Function{File: "src/pricing.ts", Start: 3, End: 5, CoverStart: 3, CoverCol: 46, CC: 1}
	units := []Unit{
		{File: "src/pricing.ts", Line: 3, Col: 0, Weight: 1, Hit: true},   // the declaration: not the body
		{File: "src/pricing.ts", Line: 3, Col: 46, Weight: 1, Hit: false}, // the body's first statement
		{File: "src/pricing.ts", Line: 4, Col: 2, Weight: 1, Hit: true},
		{File: "src/pricing.ts", Line: 6, Col: 0, Weight: 1, Hit: false}, // after the function
		{File: "src/other.ts", Line: 4, Col: 2, Weight: 1, Hit: false},   // another file
	}
	if got := FunctionCoverage(total, units); got != 0.5 {
		t.Fatalf("coverage = %v", got)
	}
}

func TestCoverageExcludesUnitsBelowCoverStart(t *testing.T) {
	// def run(…):  ← line 2, the def line runs at import
	//   pass      ← line 3, the body
	run := facts.Function{File: "a.py", Start: 2, End: 4, CoverStart: 3, CC: 1}
	units := []Unit{
		{File: "a.py", Line: 1, Col: NoCol, Weight: 1, Hit: true},  // earlier function
		{File: "a.py", Line: 2, Col: NoCol, Weight: 1, Hit: true},  // def line: not the body
		{File: "a.py", Line: 3, Col: NoCol, Weight: 1, Hit: false}, // body
	}
	if got := FunctionCoverage(run, units); got != 0 {
		t.Fatalf("coverage = %v, want 0 (only body counts, which is missed)", got)
	}
}

func TestCoverageLeavesOutTheLinesThatHoldNoCode(t *testing.T) {
	// a report that goes by line counts a comment as it counts the code around it
	noted := facts.Function{File: "m.js", Start: 1, End: 6, CC: 2, Blank: []int{2, 5}}
	units := []Unit{
		{File: "m.js", Line: 1, Col: NoCol, Weight: 1, Hit: true},
		{File: "m.js", Line: 2, Col: NoCol, Weight: 1, Hit: false}, // a comment
		{File: "m.js", Line: 3, Col: NoCol, Weight: 1, Hit: true},
		{File: "m.js", Line: 4, Col: NoCol, Weight: 1, Hit: false},
		{File: "m.js", Line: 5, Col: 0, Weight: 1, Hit: false}, // and another, in a report that names columns
		{File: "m.js", Line: 6, Col: NoCol, Weight: 1, Hit: true},
	}
	if got := FunctionCoverage(noted, units); got != 0.75 {
		t.Fatalf("coverage = %v", got)
	}
	// they are the function's own lines to leave out, and no other's
	plain := noted
	plain.Blank = nil
	if got := FunctionCoverage(plain, units); got != 0.5 {
		t.Fatalf("with every line: coverage = %v", got)
	}
}

func TestCoverageWeighsUnitsAndAcceptsUnitsWithoutColumns(t *testing.T) {
	run := facts.Function{File: "shop.go", Start: 10, End: 18, CC: 3}
	units := []Unit{
		{File: "shop.go", Line: 11, Col: NoCol, Weight: 2, Hit: true},
		{File: "shop.go", Line: 13, Col: NoCol, Weight: 1, Hit: false},
	}
	if got := FunctionCoverage(run, units); !near(got, 2.0/3) {
		t.Fatalf("coverage = %v", got)
	}
}

func TestAFunctionTheReportSaysWasNeverCalledIsNotCoveredAtAll(t *testing.T) {
	line := func(n int, hit bool) Unit { return Unit{File: "a.js", Line: n, Col: NoCol, Weight: 1, Hit: hit} }
	call := func(n int, hit bool) Unit {
		return Unit{File: "a.js", Line: n, Col: NoCol, Weight: 1, Hit: hit, Call: true}
	}
	// export const f = (   ← 1: where the function starts
	//   a,
	// ) => {               ← 3: where its body starts
	//   return a;          ← 4: did not run
	// };                   ← 5: "ran", as the report has it, for the statement ends here
	f := facts.Function{File: "a.js", Start: 1, End: 5, CoverStart: 3, CC: 1}
	units := []Unit{call(1, false), line(2, true), line(3, true), line(4, false), line(5, true)}
	if got := FunctionCoverage(f, units); got != 0 {
		t.Fatalf("never called: coverage = %v", got)
	}
	// called, it is covered as its lines say
	units[0] = call(1, true)
	if got := FunctionCoverage(f, units); !near(got, 2.0/3) {
		t.Fatalf("called: coverage = %v", got)
	}
	// a function inside it that was never called does not make it one
	units = []Unit{call(1, true), line(3, true), call(4, false), line(5, true)}
	if got := FunctionCoverage(f, units); !near(got, 2.0/3) {
		t.Fatalf("an inner function never called: coverage = %v", got)
	}
	// nor when the report has no word of the function itself, as when the line it starts on is left out of it
	units = []Unit{line(3, true), call(4, false), line(5, true)}
	if got := FunctionCoverage(f, units); !near(got, 2.0/3) {
		t.Fatalf("an inner function never called, and nothing said of the function: coverage = %v", got)
	}
	// what the report says of the function itself decides, whatever it says of one inside
	units = []Unit{call(1, false), line(3, true), call(4, true), line(5, true)}
	if got := FunctionCoverage(f, units); got != 0 {
		t.Fatalf("never called, an inner function called: coverage = %v", got)
	}
	// the function is named on one of the lines from where it starts to where its body does
	for n, want := range map[int]float64{1: 0, 2: 0, 3: 0, 4: 0.5} {
		if got := FunctionCoverage(f, []Unit{call(n, false), line(5, true)}); !near(got, want) {
			t.Fatalf("a function never called that starts on line %d: coverage = %v, want %v", n, got, want)
		}
	}
	// with no body start of its own, on the line it starts on: the next function, never called
	// or called, may start on the line it ends on
	g := facts.Function{File: "a.js", Start: 2, End: 4, CC: 1}
	if got := FunctionCoverage(g, []Unit{call(2, false), line(3, true), call(4, true)}); got != 0 {
		t.Fatalf("never called, the next function called: coverage = %v", got)
	}
	if got := FunctionCoverage(g, []Unit{call(2, true), line(3, true), call(4, false)}); !near(got, 2.0/3) {
		t.Fatalf("called, the next function never called: coverage = %v", got)
	}
	// nor does what is said of functions before it, or in another file
	other := Unit{File: "b.js", Line: 2, Col: NoCol, Weight: 1, Call: true}
	if got := FunctionCoverage(g, []Unit{call(1, false), line(2, true), line(3, true), line(4, true), other}); got != 1 {
		t.Fatalf("functions elsewhere never called: coverage = %v", got)
	}
}

func TestAFunctionWithNothingToCoverCountsAsCovered(t *testing.T) {
	if got := FunctionCoverage(facts.Function{File: "a.go", Start: 1, End: 1, CC: 1}, nil); got != 1 {
		t.Fatalf("coverage = %v", got)
	}
}

func TestStatsAndGrades(t *testing.T) {
	cases := []struct {
		crap  []float64
		mu, s float64
		grade facts.Grade
	}{
		{[]float64{8}, 8, 0, facts.Green},
		{[]float64{12, 2}, 7, 5, facts.Amber}, // μ + σ = 12 exactly is still amber
		{[]float64{30, 2}, 16, 14, facts.Red},
	}
	for _, c := range cases {
		st := StatsOf(c.crap)
		if !near(st.Mu, c.mu) || !near(st.Sigma, c.s) || GradeOf(st) != c.grade {
			t.Errorf("%v: stats %+v grade %s", c.crap, st, GradeOf(st))
		}
	}
	if StatsOf(nil) != nil || GradeOf(nil) != facts.Unlit {
		t.Fatal("no scores should mean no stats and an unlit lamp")
	}
}

func TestScoreLeavesFilesOutsideTheReportUnmeasured(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "a", Functions: []facts.Function{{Name: "A", File: "a.go", Start: 1, End: 3, CC: 2}}},
		{ID: "b", Functions: []facts.Function{{Name: "B", File: "b.go", Start: 1, End: 3, CC: 2}}},
		{ID: "c", Functions: []facts.Function{{Name: "C", File: "c.go", Start: 1, End: 3, CC: 5}}},
	}}
	cov := &Coverage{
		Files: map[string]bool{"a.go": true, "c.go": true},
		Units: []Unit{{File: "a.go", Line: 2, Col: NoCol, Weight: 1, Hit: true}},
	}
	scores := Score(scan, cov)
	if _, measured := scores["b"]; measured {
		t.Fatal("b.go is not in the report, so b must be unmeasured")
	}
	if a := scores["a"]; a.Grade != facts.Green || a.Functions["A"].Coverage != 1 {
		t.Fatalf("a = %+v", a)
	}
	// c.go is in the report but has no units: nothing to cover counts as covered, so CRAP = CC.
	if c := scores["c"]; c.Functions["C"].CRAP != 5 {
		t.Fatalf("c = %+v", c)
	}
	if len(Score(scan, nil)) != 0 {
		t.Fatal("no coverage means no scores")
	}
}

// A package of only types has nothing to cover, as a function with no
// statements has nothing to cover: once coverage has run it is green, with no
// stats, rather than unlit and counted as a gap in the tests.
func TestScoreGradesAModuleWithNoFunctionsGreen(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{{ID: "types"}}}
	got, ok := Score(scan, &Coverage{Files: map[string]bool{}})["types"]
	if !ok || got.Grade != facts.Green || got.Stats != nil {
		t.Fatalf("types = %+v, %v", got, ok)
	}
	if len(Score(scan, nil)) != 0 {
		t.Fatal("before any coverage it stays unlit like everything else")
	}
}

func TestBandsDescribeTheCutoffs(t *testing.T) {
	if !strings.Contains(Bands["green"], "8") || !strings.Contains(Bands["amber"], "12") || !strings.Contains(Bands["red"], "12") {
		t.Fatalf("bands = %v", Bands)
	}
	if Bands["amber"] != "over 8, up to 12" {
		t.Fatalf("Bands[amber] = %q, want %q", Bands["amber"], "over 8, up to 12")
	}
}

func fns(craps ...float64) []facts.PageFunction {
	out := []facts.PageFunction{}
	for _, c := range craps {
		c := c
		out = append(out, facts.PageFunction{CRAP: &c})
	}
	return out
}

// One red module of one function sits among twenty tested ones: on its own it
// is red, but the folder, taken together, is green.
func TestFoldersPoolEveryMeasuredFunctionUnderThem(t *testing.T) {
	ones := make([]float64, 19)
	for i := range ones {
		ones[i] = 1
	}
	modules := []facts.PageModule{
		{Tree: []string{"a"}, Functions: fns(1)}, // the folder's own module joins its pool
		{Tree: []string{"a", "x"}, Functions: fns(ones...)},
		{Tree: []string{"a", "y"}, Functions: fns(20)},
		{Tree: []string{"a", "b", "z"}, Functions: []facts.PageFunction{{Name: "unmeasured"}}},
		{Tree: []string{"top"}, Functions: fns(5)},
	}
	got := Folders(modules, nil, nil)
	a, ok := got["a"]
	if !ok || a.Grade != facts.Green || a.Functions != 21 || a.Stats.Max != 20 || !near(a.Stats.Mu, 40.0/21) {
		t.Fatalf("a = %+v %+v", a, a.Stats)
	}
	if _, ok := got["a/b"]; ok {
		t.Fatal("a folder with nothing measured under it must be absent, so it stays unlit")
	}
	if len(got) != 1 {
		t.Fatalf("only folders get a score, got %v", got)
	}
}

func TestAFolderThatHoldsAFileChangedSinceTheTestsHasNoGrade(t *testing.T) {
	in := func(file string, craps ...float64) []facts.PageFunction {
		out := fns(craps...)
		for i := range out {
			out[i].File = file
		}
		return out
	}
	modules := []facts.PageModule{
		{Tree: []string{"a", "x", "p"}, Functions: in("a/x/p/p.go", 1)},
		{Tree: []string{"a", "x", "q"}, Functions: append(in("a/x/q/q.go", 1), facts.PageFunction{Name: "new", File: "a/x/q/new.go"})},
		{Tree: []string{"a", "y", "r"}, Functions: in("a/y/r/r.go", 2)},
		{Tree: []string{"b"}, Functions: in("b/b.go", 3)}, // a module that is a folder too
		{Tree: []string{"b", "s"}, Functions: in("b/s/s.go", 3)},
	}
	graded := func(changed ...string) []string {
		files := map[string]bool{}
		for _, file := range changed {
			files[file] = true
		}
		var out []string
		for folder := range Folders(modules, files, nil) {
			out = append(out, folder)
		}
		sort.Strings(out)
		return out
	}
	// The functions left under a/x are all green: lit by them the folder would say all of it is,
	// and so would the folder it is in. The folder beside it holds nothing changed.
	if got := graded("a/x/q/new.go"); !reflect.DeepEqual(got, []string{"a/y", "b"}) {
		t.Fatalf("with a file of a/x/q changed, graded = %v", got)
	}
	// a module's own file changes the folder the module is
	if got := graded("b/b.go"); !reflect.DeepEqual(got, []string{"a", "a/x", "a/y"}) {
		t.Fatalf("with the file of b changed, graded = %v", got)
	}
	// a file with no function on the page changes no folder
	if got := graded("a/x/notes.go"); !reflect.DeepEqual(got, []string{"a", "a/x", "a/y", "b"}) {
		t.Fatalf("with nothing of theirs changed, graded = %v", got)
	}

	// A file that could not be read as code has none of its functions on the page, so no file of the
	// page is changed: its module says it has one, and the folders it is in are no more graded than
	// with a file changed. The module may have nothing else, as a Python file that does not parse.
	modules[2].Unread = []facts.Unread{{File: "a/y/r/half.go"}}
	modules = append(modules, facts.PageModule{Tree: []string{"b", "t"}, Unread: []facts.Unread{{File: "b/t.py"}}})
	if got := graded(); !reflect.DeepEqual(got, []string{"a/x"}) {
		t.Fatalf("with a file of a/y/r and the file of b/t unread, graded = %v", got)
	}
}
