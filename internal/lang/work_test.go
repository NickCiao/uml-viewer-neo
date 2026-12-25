package lang

import (
	"path/filepath"
	"reflect"
	"testing"
)

// mutmutCases are folders under a root, by what is in them, with whether
// each is one mutmut keeps its work in.
var mutmutCases = []struct {
	Name  string
	Files []string
	Dir   string
	Want  bool
}{
	{"mutmut's folder, with its stats and its results", []string{"mutants/mutmut-stats.json", "mutants/src/shop/cart.py", "mutants/src/shop/cart.py.meta"}, "mutants", true},
	{"after a first run whose tests failed: results and no stats", []string{"mutants/src/shop/cart.py", "mutants/src/shop/cart.py.meta"}, "mutants", true},
	{"moved by mutants_dir: its stats tell it under any name", []string{"work/mutmut-stats.json", "work/shop/cart.py"}, "work", true},
	{"moved to a dot folder", []string{".mutmut-cache/mutmut-stats.json"}, ".mutmut-cache", true},
	{"a package of the repo's own called mutants", []string{"mutants/__init__.py", "mutants/ooze.py"}, "mutants", false},
	{"results in a folder of another name, with no stats", []string{"work/shop/cart.py.meta"}, "work", false},
	{"a folder with mutmut's folder in it", []string{"svc/app.py", "svc/mutants/mutmut-stats.json", "svc/mutants/app.py.meta"}, "svc", false},
	{"mutmut's folder in a project below the root", []string{"svc/app.py", "svc/mutants/mutmut-stats.json"}, "svc/mutants", true},
	{"a folder below mutmut's", []string{"mutants/mutmut-stats.json", "mutants/src/shop/cart.py"}, "mutants/src", false},
	{"a folder called as mutmut's stats are", []string{"work/mutmut-stats.json/x"}, "work", false},
	{"no such folder", nil, "mutants", false},
}

func TestMutmutWorkTellsMutmutsFolderByWhatMutmutWritesInIt(t *testing.T) {
	for _, c := range mutmutCases {
		root := t.TempDir()
		for _, f := range c.Files {
			mark(t, root, f)
		}
		if got := MutmutWork(filepath.Join(root, filepath.FromSlash(c.Dir))); got != c.Want {
			t.Errorf("%s: MutmutWork(%s) = %v", c.Name, c.Dir, got)
		}
	}
}

func TestUnderMutmutWorkTakesInEveryFolderBelowMutmuts(t *testing.T) {
	root := t.TempDir()
	mark(t, root, "mutants/mutmut-stats.json")
	mark(t, root, "mutants/src/shop/native/fast.go")
	mark(t, root, "src/shop/native/fast.go")
	mark(t, root, "svc/mutants/app.py.meta")
	for rel, want := range map[string]bool{
		"mutants": true, "mutants/src/shop/native": true, filepath.Join("mutants", "src"): true,
		"src/shop/native": false, "src": false, ".": false, "": false, "svc": false, "svc/mutants": true, "nowhere/at/all": false,
	} {
		if got := UnderMutmutWork(root, rel); got != want {
			t.Errorf("UnderMutmutWork(%q) = %v", rel, got)
		}
	}
}

func TestSourcesDoesNotStartOneInTheCopyMutmutKeepsOfTheRepo(t *testing.T) {
	// mutmut copies all that is under the code it mutates, and the repo's
	// own marker files with it: a page of a Python package, or a Go module
	// beside it, would be a source twice.
	dir := t.TempDir()
	mark(t, dir, "pyproject.toml")
	mark(t, dir, "src/web/package.json")
	want := []string{"python", "typescript (src/web)"}
	if got := labels(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("before mutmut: %v", got)
	}
	mark(t, dir, "mutants/mutmut-stats.json")
	mark(t, dir, "mutants/pyproject.toml")
	mark(t, dir, "mutants/src/web/package.json")
	mark(t, dir, "mutants/go.mod")
	if got := labels(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("after mutmut: %v", got)
	}
	// moved by mutants_dir, it is told all the same
	mark(t, dir, "work/mutmut-stats.json")
	mark(t, dir, "work/src/web/package.json")
	if got := labels(t, dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("with mutmut's folder moved: %v", got)
	}
	// a project of the repo's own in a folder called mutants is a source
	mark(t, dir, "games/mutants/package.json")
	if got := labels(t, dir); !reflect.DeepEqual(got, []string{"python", "typescript (games/mutants)", "typescript (src/web)"}) {
		t.Fatalf("with a project called mutants: %v", got)
	}
}
