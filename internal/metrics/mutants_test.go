package metrics

import (
	"reflect"
	"sort"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func TestTheSecondLampIsReadFromTheShareOfMutantsKilled(t *testing.T) {
	cases := []struct {
		mutants facts.Mutants
		want    facts.Grade
	}{
		{facts.Mutants{}, facts.Unlit}, // none judged: nothing to read
		{facts.Mutants{Killed: 5}, facts.Green},
		{facts.Mutants{Killed: 4, Survived: 1}, facts.Green}, // 80% is green
		{facts.Mutants{Killed: 79, Survived: 21}, facts.Amber},
		{facts.Mutants{Killed: 3, Survived: 2}, facts.Amber}, // 60% is amber
		{facts.Mutants{Killed: 59, Survived: 41}, facts.Red},
		{facts.Mutants{Survived: 3}, facts.Red},
		// a mutant no test runs was not killed either
		{facts.Mutants{Killed: 4, Uncovered: 1}, facts.Green},
		{facts.Mutants{Killed: 8, Uncovered: 3}, facts.Amber},
		{facts.Mutants{Killed: 3, Survived: 1, Uncovered: 2}, facts.Red},
		{facts.Mutants{Uncovered: 4}, facts.Red},
	}
	for _, c := range cases {
		if got := KilledGrade(c.mutants); got != c.want {
			t.Errorf("KilledGrade(%+v) = %s, want %s", c.mutants, got, c.want)
		}
		lamp := KilledOf(c.mutants)
		if c.want == facts.Unlit && lamp != nil {
			t.Errorf("KilledOf(%+v) = %+v: with none judged the lamp is unlit", c.mutants, lamp)
		}
		if c.want != facts.Unlit && (lamp == nil || lamp.Grade != c.want || lamp.Mutants != c.mutants) {
			t.Errorf("KilledOf(%+v) = %+v", c.mutants, lamp)
		}
	}
}

func TestKilledBandsDescribeTheCutoffs(t *testing.T) {
	want := map[string]string{"green": "80% or more", "amber": "60% or more, under 80%", "red": "under 60%"}
	if !reflect.DeepEqual(KilledBands, want) {
		t.Fatalf("bands = %v", KilledBands)
	}
}

func TestAMutantBelongsToTheFunctionWrittenOnItsLine(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{
		{ID: "shop/cart", Functions: []facts.Function{
			{Name: "Cart.Add", File: "cart/cart.go", Start: 10, End: 16},
			{Name: "Cart.Total", File: "cart/cart.go", Start: 19, End: 28},
			{Name: "each", File: "cart/each.ts", Start: 3, End: 30},
			{Name: "each/visit", File: "cart/each.ts", Start: 8, End: 12}, // written inside each
			{Name: "each/visit/now", File: "cart/each.ts", Start: 8, End: 8},
			{Name: "idle", File: "cart/cart.go", Start: 40, End: 41},
		}},
		{ID: "shop", Functions: []facts.Function{{Name: "Sell", File: "shop.go", Start: 10, End: 16}}},
		{ID: "shop/kinds"},
	}}
	report := &Mutations{Unjudged: 7, Mutants: []Mutant{
		{File: "cart/cart.go", Line: 10, Fate: Killed},   // a function's first line is its own
		{File: "cart/cart.go", Line: 16, Fate: Survived}, // and its last
		{File: "cart/cart.go", Line: 12, Fate: Uncovered},
		{File: "cart/cart.go", Line: 12, Fate: Killed},
		{File: "cart/cart.go", Line: 19, Fate: Killed},
		{File: "cart/cart.go", Line: 4, Fate: Killed},    // above every function: a constant, say
		{File: "cart/cart.go", Line: 17, Fate: Survived}, // between two
		{File: "cart/cart.go", Line: 50, Fate: Survived}, // below them all
		{File: "shop.go", Line: 12, Fate: Survived},      // the same lines of another file are another function's
		{File: "gone.go", Line: 12, Fate: Killed},        // a file the scan has no function of
		{File: "cart/each.ts", Line: 5, Fate: Killed},
		{File: "cart/each.ts", Line: 8, Fate: Survived}, // of the three that hold line 8, the innermost
		{File: "cart/each.ts", Line: 9, Fate: Uncovered},
		{File: "cart/each.ts", Line: 13, Fate: Killed},
	}}
	want := facts.Mutated{
		"shop/cart": {
			"Cart.Add":       {Killed: 2, Survived: 1, Uncovered: 1},
			"Cart.Total":     {Killed: 1},
			"each":           {Killed: 2},
			"each/visit":     {Uncovered: 1},
			"each/visit/now": {Survived: 1},
		},
		"shop": {"Sell": {Survived: 1}},
		// every module of the scan is there, for the report is of its source: with no function, it has no mutants
		"shop/kinds": {},
	}
	if got := Mutated(scan, report); !reflect.DeepEqual(got, want) {
		t.Fatalf("mutated = %+v", got)
	}
	// whichever of two functions that start on one line the scan lists first
	twice := facts.Scan{Modules: []facts.Module{{ID: "m", Functions: []facts.Function{
		{Name: "inner", File: "f.ts", Start: 2, End: 2}, {Name: "outer", File: "f.ts", Start: 2, End: 9}}}}}
	if got := Mutated(twice, &Mutations{Mutants: []Mutant{{File: "f.ts", Line: 2}}}); !reflect.DeepEqual(got, facts.Mutated{"m": {"inner": {Killed: 1}}}) {
		t.Fatalf("the inner of two on one line, listed first: %+v", got)
	}
}

func TestMutantsOfAddsUpWhatEachFunctionHas(t *testing.T) {
	fns := []facts.PageFunction{
		{Name: "a", Mutants: &facts.Mutants{Killed: 2, Survived: 1}},
		{Name: "none judged"},
		{Name: "b", Mutants: &facts.Mutants{Killed: 1, Uncovered: 3}},
	}
	if got := MutantsOf(fns); got != (facts.Mutants{Killed: 3, Survived: 1, Uncovered: 3}) {
		t.Fatalf("mutants = %+v", got)
	}
	if got := MutantsOf(nil); got != (facts.Mutants{}) {
		t.Fatalf("of no functions: %+v", got)
	}
}

func made(file string, killed, survived int) []facts.PageFunction {
	return []facts.PageFunction{{Name: "f", File: file, Mutants: &facts.Mutants{Killed: killed, Survived: survived}}}
}

// One module that lets every mutant live sits among well-tested ones: on its
// own it is red, and the folder, taken together, is green.
func TestFoldersPoolTheMutantsUnderThem(t *testing.T) {
	crap := 2.0
	modules := []facts.PageModule{
		{Tree: []string{"a"}, Functions: made("a/a.go", 9, 0)}, // the folder's own module joins its pool
		{Tree: []string{"a", "x"}, Functions: made("a/x/x.go", 30, 1)},
		{Tree: []string{"a", "y"}, Functions: made("a/y/y.go", 0, 4)},
		{Tree: []string{"a", "b", "z"}, Functions: []facts.PageFunction{{Name: "none judged", File: "a/b/z/z.go"}}},
		{Tree: []string{"top"}, Functions: made("top.go", 1, 1)},
		// measured by the tests, and by no mutation tool
		{Tree: []string{"c", "w"}, Functions: []facts.PageFunction{{Name: "f", File: "c/w/w.go", CRAP: &crap}}},
	}
	got := Folders(modules, nil, nil)
	want := facts.Folders{
		// lit by its mutants alone: the first lamp is unlit, with nothing to read it from
		"a": {Grade: facts.Unlit, Mutation: &facts.Mutation{Grade: facts.Green, Mutants: facts.Mutants{Killed: 39, Survived: 5}}},
		// and by the tests alone
		"c": {Grade: facts.Green, Stats: &facts.Stats{Mu: 2, Sigma: 0, Max: 2}, Functions: 1},
	}
	// a/b has nothing judged under it, and a module that holds no other is no folder
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("folders = %+v, of a %+v", got, got["a"].Mutation)
	}
}

func TestAFolderThatHoldsAFileChangedSinceTheMutationToolRanHasNoSecondLamp(t *testing.T) {
	crap := 1.0
	both := func(file string) []facts.PageFunction {
		return []facts.PageFunction{{Name: "f", File: file, CRAP: &crap, Mutants: &facts.Mutants{Killed: 1}}}
	}
	modules := []facts.PageModule{
		{Tree: []string{"a", "x", "p"}, Functions: both("a/x/p/p.go")},
		{Tree: []string{"a", "x", "q"}, Functions: append(both("a/x/q/q.go"), facts.PageFunction{Name: "new", File: "a/x/q/new.go"})},
		{Tree: []string{"a", "y", "r"}, Functions: both("a/y/r/r.go")},
		{Tree: []string{"b"}, Functions: both("b/b.go")}, // a module that is a folder too
		{Tree: []string{"b", "s"}, Functions: both("b/s/s.go")},
		{Tree: []string{"c", "t"}, Functions: both("c/t/t.go"), Unread: []facts.Unread{{File: "c/t/bad.go"}}},
	}
	lit := func(tests, mutants []string) (first, second []string) {
		set := func(files []string) map[string]bool {
			out := map[string]bool{}
			for _, file := range files {
				out[file] = true
			}
			return out
		}
		for folder, score := range Folders(modules, set(tests), set(mutants)) {
			if score.Stats != nil {
				first = append(first, folder)
			}
			if score.Mutation != nil {
				second = append(second, folder)
			}
		}
		sort.Strings(first)
		sort.Strings(second)
		return first, second
	}
	all := []string{"a", "a/x", "a/y", "b"} // c holds a file that could not be read: neither of its lamps is lit
	// The mutants left under a/x were all killed: lit by them the folder would say all of its were,
	// and so would the folder it is in. Its first lamp is as it was: the tests ran since.
	if first, second := lit(nil, []string{"a/x/q/new.go"}); !reflect.DeepEqual(first, all) || !reflect.DeepEqual(second, []string{"a/y", "b"}) {
		t.Fatalf("with a file of a/x/q changed since the mutation tool ran: %v, %v", first, second)
	}
	// and the other way about
	if first, second := lit([]string{"b/b.go"}, nil); !reflect.DeepEqual(first, []string{"a", "a/x", "a/y"}) || !reflect.DeepEqual(second, all) {
		t.Fatalf("with a file of b changed since the tests ran: %v, %v", first, second)
	}
	if first, second := lit([]string{"b/s/s.go"}, []string{"a/y/r/r.go"}); !reflect.DeepEqual(first, []string{"a", "a/x", "a/y"}) || !reflect.DeepEqual(second, []string{"a/x", "b"}) {
		t.Fatalf("with one changed since each: %v, %v", first, second)
	}
}
