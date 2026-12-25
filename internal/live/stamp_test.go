package live

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"uml-viewer-neo/internal/lang"
)

// write puts text in a file under dir, making its folders, at a time of
// writing a second after the last one, so that no two look alike.
func write(t *testing.T, dir, name, text string) {
	t.Helper()
	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	clock = clock.Add(time.Second)
	if err := os.Chtimes(path, clock, clock); err != nil {
		t.Fatal(err)
	}
}

var clock = time.Date(2026, 9, 30, 20, 0, 0, 0, time.UTC)

// whole is the mark of every file under dir, whatever its name.
func whole(dir string) string {
	return Tree(dir, func(string) bool { return true })
}

func TestTheTreesMarkChangesWhenAFileIsWrittenAddedOrRemoved(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "shop/orders.go", "package shop")
	first := whole(dir)
	if again := whole(dir); again != first {
		t.Fatalf("the mark of an unchanged tree changed: %s then %s", first, again)
	}

	write(t, dir, "shop/orders.go", "package shop") // the same text, written anew
	written := whole(dir)
	write(t, dir, "shop/menu.go", "package shop")
	added := whole(dir)
	os.Remove(filepath.Join(dir, "shop/menu.go"))
	removed := whole(dir)

	if written == first || added == written || removed == added {
		t.Errorf("marks: first %s, written %s, added %s, removed %s; each should differ from the one before", first, written, added, removed)
	}
	if removed != written {
		t.Errorf("with the added file gone the mark is %s, want %s again", removed, written)
	}
}

func TestTheTreesMarkTellsFilesApartByNameSizeAndTime(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "shop/orders.go", "package shop")
	first := whole(dir)

	// A file moved keeps its size and its time of writing.
	os.Rename(filepath.Join(dir, "shop/orders.go"), filepath.Join(dir, "shop/sales.go"))
	moved := whole(dir)
	if moved == first {
		t.Error("renaming a file did not change the mark")
	}

	// A file written twice within one tick of the disk's clock keeps its time.
	path := filepath.Join(dir, "shop/sales.go")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(path, []byte("package shop // longer"), 0o644)
	os.Chtimes(path, st.ModTime(), st.ModTime())
	if whole(dir) == moved {
		t.Error("a file of another size, written at the same time, did not change the mark")
	}
}

func TestAFolderWhereAFileIsLookedForCountsAsNoFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "elsewhere/a.go", "package elsewhere")
	write(t, dir, "repo/main.go", "package main")
	repo, elsewhere := filepath.Join(dir, "repo"), filepath.Join(dir, "elsewhere")
	if err := os.Symlink(elsewhere, filepath.Join(repo, "linked")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	tree, named := whole(repo), Files([]string{elsewhere})
	write(t, dir, "elsewhere/b.go", "package elsewhere") // which changes the folder's own time
	if whole(repo) != tree {
		t.Error("a file added behind a link to a folder, where no scanner looks, changed the tree's mark")
	}
	if Files([]string{elsewhere}) != named {
		t.Error("a file added to a folder named as a file changed the mark")
	}
}

func TestTheTreesMarkLeavesOutTheFoldersNobodyEditsByHand(t *testing.T) {
	for _, quiet := range []string{
		".git/HEAD", ".umlv/index.html", "web/node_modules/left-pad/index.js", "app/__pycache__/app.pyc",
		"lib/site-packages/six.py", "crate/target/debug/build.rs", "tools/py/lib/six.py",
	} {
		dir := t.TempDir()
		write(t, dir, "crate/Cargo.toml", "[package]")
		write(t, dir, "tools/py/pyvenv.cfg", "home = /usr/bin")
		before := whole(dir)
		write(t, dir, quiet, "x")
		if after := whole(dir); after != before {
			t.Errorf("writing %s changed the mark", quiet)
		}
	}
	// The copies of the code mutmut keeps, and rewrites as it runs, are told by what it writes beside them: its
	// stats, wherever the repo has it keep them, or after a first run whose tests failed only its results; and
	// in a project below the repo's root as at the root.
	for _, mutmuts := range [][2]string{
		{"mutants/mutmut-stats.json", "mutants/src/shop/cart.py"},
		{"mutants/src/shop/pricing.py.meta", "mutants/src/shop/cart.py"},
		{"work/mutmut-stats.json", "work/shop/cart.py"},
		{"svc/py/mutants/mutmut-stats.json", "svc/py/mutants/app.py"},
	} {
		dir := t.TempDir()
		write(t, dir, mutmuts[0], "{}")
		before := whole(dir)
		write(t, dir, mutmuts[1], "def x_mutated(): pass")
		if whole(dir) != before {
			t.Errorf("writing %s in mutmut's folder changed the mark", mutmuts[1])
		}
	}
	dir := t.TempDir()
	write(t, dir, "game/mutants/ooze.py", "def ooze(): pass")
	write(t, dir, "svc/py/mutants/mutmut-stats.json", "{}")
	before := whole(dir)
	write(t, dir, "game/mutants/slime.py", "def slime(): pass")
	if whole(dir) == before {
		t.Error("a file added to a Python package called mutants did not change the mark")
	}
	before = whole(dir)
	write(t, dir, "svc/py/app.py", "def serve(): pass")
	if whole(dir) == before {
		t.Error("a file added beside mutmut's folder did not change the mark")
	}
	// A folder called target is cargo's only beside a Cargo.toml.
	dir = t.TempDir()
	write(t, dir, "internal/target/target.go", "package target")
	before = whole(dir)
	write(t, dir, "internal/target/aim.go", "package target")
	if whole(dir) == before {
		t.Error("a file added to a Go package called target did not change the mark")
	}
}

func TestTheTreesMarkTakesInOnlyTheFilesAScanReads(t *testing.T) {
	dir := t.TempDir()
	code := func(name string) bool { return strings.HasSuffix(name, ".go") || name == "go.mod" }
	write(t, dir, "shop/orders.go", "package shop")
	before := Tree(dir, code)
	for _, other := range []string{"logs/dev.log", "shop/orders.db", "nohup.out", "shop/notes.go.txt"} {
		write(t, dir, other, "x")
		if Tree(dir, code) != before {
			t.Errorf("writing %s changed the mark", other)
		}
	}
	for _, read := range []string{"go.mod", "shop/.generated.go"} {
		write(t, dir, read, "x")
		after := Tree(dir, code)
		if after == before {
			t.Errorf("writing %s did not change the mark", read)
		}
		before = after
	}
}

func TestAVirtualEnvironmentMadeOfTheRepoItselfIsStillWatched(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "pyvenv.cfg", "home = /usr/bin")
	write(t, dir, "src/shop/checkout.py", "x = 1")
	before := whole(dir)
	write(t, dir, "src/shop/checkout.py", "x = 2")
	if whole(dir) == before {
		t.Error("with pyvenv.cfg at the top of the repo, a change to its code did not change the mark")
	}
}

func TestTheTreesMarkSeesAChangeBehindALinkToAFile(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	write(t, elsewhere, "shared.go", "package shared")
	if err := os.Symlink(filepath.Join(elsewhere, "shared.go"), filepath.Join(dir, "shared.go")); err != nil {
		t.Skip("no links here:", err)
	}
	before := whole(dir)
	write(t, elsewhere, "shared.go", "package shared // edited")
	if whole(dir) == before {
		t.Error("a change to the file a link leads to did not change the mark")
	}
}

func TestTheTreesMarkTellsTimesWithinOneSecondApart(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "shop/orders.go", "package shop")
	path := filepath.Join(dir, "shop/orders.go")
	before := whole(dir)
	later := clock.Add(time.Millisecond)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || !st.ModTime().Equal(later) {
		t.Skip("this disk does not keep times to the millisecond")
	}
	if whole(dir) == before {
		t.Error("a file written a millisecond later, at the same size, did not change the mark")
	}
}

func TestTheTreesMarkOfAFolderThatIsNotThereIsSteady(t *testing.T) {
	gone := filepath.Join(t.TempDir(), "gone")
	if a, b := whole(gone), whole(gone); a != b || a == "" {
		t.Errorf("marks %q and %q, want one steady mark", a, b)
	}
}

func TestNamedFilesAreMarkedWhereverTheyAreAndWhenMissing(t *testing.T) {
	dir := t.TempDir()
	policy, report := filepath.Join(dir, ".umlv/policy.toml"), filepath.Join(dir, ".umlv/raw/cover.out")
	write(t, dir, ".umlv/policy.toml", "omit = []")
	missing := Files([]string{policy, report})
	if again := Files([]string{policy, report}); again != missing {
		t.Fatalf("the mark of unchanged files changed: %s then %s", missing, again)
	}
	write(t, dir, ".umlv/raw/cover.out", "mode: set")
	there := Files([]string{policy, report})
	write(t, dir, ".umlv/policy.toml", "omit = ['x']")
	edited := Files([]string{policy, report})
	if there == missing || edited == there {
		t.Errorf("marks: report missing %s, there %s, policy edited %s; each should differ", missing, there, edited)
	}
	if Files([]string{policy}) == edited {
		t.Error("one file's mark is the same as two files'")
	}
}

// stamps hands out the stamps given, one a tick, then the last one for ever,
// and says when it has given them all out and a few more.
type stamps struct {
	left []string
	more int
	done chan struct{}
}

func (s *stamps) next() string {
	if len(s.left) > 1 {
		s.left = s.left[1:]
		return s.left[0]
	}
	if s.more--; s.more == 0 {
		close(s.done)
	}
	return s.left[0]
}

// watch runs Watch over the stamps after the first, which is the one
// scanned, and returns the stamp at each call of changed.
func watch(t *testing.T, seen ...string) []string {
	t.Helper()
	s := &stamps{left: seen, more: 3, done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	var calls []string
	stopped := make(chan struct{})
	go func() {
		Watch(ctx, time.Millisecond, seen[0], s.next, func() { calls = append(calls, s.left[0]) })
		close(stopped)
	}()
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch stopped asking for stamps")
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch did not return when its context was done")
	}
	return calls
}

func TestWatchCallsOnceAChangeHasHeldStillForATick(t *testing.T) {
	for _, c := range []struct {
		name  string
		seen  []string
		calls int
	}{
		{"nothing changes", []string{"a", "a", "a"}, 0},
		{"one change", []string{"a", "b", "b"}, 1},
		{"files saved one after another are scanned together", []string{"a", "b", "c", "d", "d"}, 1},
		{"two changes with a pause between", []string{"a", "b", "b", "b", "c", "c"}, 2},
		{"a change undone before it held still", []string{"a", "b", "a", "a"}, 0},
		{"a change undone after it was scanned is another change", []string{"a", "b", "b", "a", "a"}, 2},
		{"changes undone one after another are not files that will not hold still", []string{"a", "b", "a", "c", "a", "d", "a", "e", "a", "f", "a", "g", "a", "h", "a", "a"}, 0},
		{"files that will not hold still are scanned as they are, in the end", []string{"a", "b", "c", "d", "e", "f", "g", "h"}, 1},
		{"and again, for as long as they will not", []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "k", "l", "m", "n", "o"}, 2},
	} {
		if calls := watch(t, c.seen...); len(calls) != c.calls {
			t.Errorf("%s: changed was called at %v, want %d calls", c.name, calls, c.calls)
		}
	}
}

func TestWatchSeesWhatChangedWhileTheLastChangeWasHandled(t *testing.T) {
	// The stamp moves on to "c" while "b" is being handled: that is news too.
	s := &stamps{left: []string{"a", "b", "b"}, more: 3, done: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var calls []string
	go Watch(ctx, time.Millisecond, "a", s.next, func() {
		calls = append(calls, s.left[0])
		if len(calls) == 1 {
			s.left = []string{"b", "c", "c"}
			s.more = 3
		}
	})
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Watch stopped asking for stamps")
	}
	if len(calls) != 2 || calls[0] != "b" || calls[1] != "c" {
		t.Errorf("changed was called at %v, want at b and then at c", calls)
	}
}

func TestWatchLooksLessOftenWhenALookTakesLong(t *testing.T) {
	// Each look takes 10 ms, so the next waits ten times that: some four
	// looks fit in half a second, where one a millisecond would be dozens.
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	looks := 0
	Watch(ctx, time.Millisecond, "a", func() string {
		looks++
		time.Sleep(10 * time.Millisecond)
		return "a"
	}, func() {})
	if looks < 2 || looks > 8 {
		t.Errorf("%d looks in half a second, want about four", looks)
	}
}

func TestWatchLooksNoMoreOftenThanAskedHoweverFastALookIs(t *testing.T) {
	// A look that takes no time at all still waits the 50 ms asked for, so
	// at most six fit in 300 ms.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	looks := 0
	Watch(ctx, 50*time.Millisecond, "a", func() string {
		looks++
		return "a"
	}, func() {})
	if looks < 2 || looks > 6 {
		t.Errorf("%d looks in 300 ms, want about five", looks)
	}
}

func TestTheWatchersRuleForMutmutsFolderIsTheScans(t *testing.T) {
	// The rule is written out twice, here and in lang, so that this
	// package needs no other. They are to agree on every kind of folder.
	for _, c := range []struct {
		files []string
		dir   string
		want  bool
	}{
		{[]string{"mutants/mutmut-stats.json", "mutants/src/shop/cart.py.meta"}, "mutants", true},
		{[]string{"mutants/src/shop/cart.py.meta"}, "mutants", true},
		{[]string{"work/mutmut-stats.json", "work/shop/cart.py"}, "work", true},
		{[]string{"mutants/__init__.py", "mutants/ooze.py"}, "mutants", false},
		{[]string{"work/shop/cart.py.meta"}, "work", false},
		{[]string{"svc/mutants/mutmut-stats.json", "svc/mutants/app.py.meta"}, "svc", false},
		{[]string{"mutants/mutmut-stats.json", "mutants/src/shop/cart.py"}, "mutants/src", false},
		{[]string{"work/mutmut-stats.json/x"}, "work", false},
		{nil, "mutants", false},
	} {
		root := t.TempDir()
		for _, f := range c.files {
			write(t, root, f, "{}")
		}
		dir := filepath.Join(root, filepath.FromSlash(c.dir))
		if got, scans := mutmutWork(dir), lang.MutmutWork(dir); got != c.want || scans != c.want {
			t.Errorf("%v, %s: the watcher says %v and the scan %v; want %v", c.files, c.dir, got, scans, c.want)
		}
	}
}
