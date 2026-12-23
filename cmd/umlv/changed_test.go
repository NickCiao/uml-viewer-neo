package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/metrics"
)

// in is a scan of one module with a function in each of the files.
func in(id string, names ...string) facts.Module {
	m := facts.Module{ID: id}
	for _, file := range names {
		m.Functions = append(m.Functions, facts.Function{Name: "f in " + file, File: file})
	}
	return m
}

func TestHoldsReadsEachWantedFileWithFunctionsOnce(t *testing.T) {
	dir := t.TempDir()
	files(t, dir, map[string]string{"a.go": "package a\n", "sub/b.go": "package b\n", "c.go": "package a\n", "none.go": "package a\n"})
	scan := facts.Scan{Modules: []facts.Module{in("a", "a.go", "a.go", "c.go", "gone.go"), in("b", "sub/b.go")}}
	got := holds(dir, scan, func(file string) bool { return file != "c.go" })
	// a file is told by what it holds: a.go and b.go differ, and a file that cannot be read has nothing to tell
	if len(got) != 2 || got["a.go"] == "" || got["sub/b.go"] == "" || got["a.go"] == got["sub/b.go"] {
		t.Fatalf("holds = %v", got)
	}
	files(t, dir, map[string]string{"a.go": "package a\n\n"})
	if again := holds(dir, scan, func(string) bool { return true }); again["a.go"] == got["a.go"] || again["sub/b.go"] != got["sub/b.go"] || again["c.go"] != got["a.go"] {
		t.Fatalf("after a.go changed: %v, was %v", again, got)
	}
}

func TestWhatATestRunSawIsKeptForTheReportItWroteAlone(t *testing.T) {
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}, Root: "services/api"}
	var said strings.Builder

	// nothing kept yet: the report is one umlv knows nothing of
	if got := ran(dir, src, "one report", nil); got != nil {
		t.Fatalf("with nothing kept: %v", got)
	}
	// a run umlv made: what its files held is the run's own, and is kept under .umlv/raw, by source
	before := held{"services/api/main.go": "abc"}
	if got := ran(dir, src, "one report", before); !reflect.DeepEqual(got, before) {
		t.Fatalf("the run's own: %v", got)
	}
	remember(dir, src, "one report", before, &said)
	kept := filepath.Join(dir, ".umlv/raw/services/api/go.tested.json")
	if _, err := os.Stat(kept); err != nil {
		t.Fatal(err)
	}
	if got := ran(dir, src, "one report", nil); !reflect.DeepEqual(got, before) {
		t.Fatalf("read again: %v", got)
	}
	// another source, or another language in the same folder, has its own
	for _, other := range []lang.Source{{Lang: src.Lang, Root: ""}, {Lang: lang.Language{Name: "python"}, Root: src.Root}} {
		if got := ran(dir, other, "one report", nil); got != nil {
			t.Fatalf("for %s: %v", other.Label(), got)
		}
	}
	// a run that saw no file with functions is known all the same
	remember(dir, lang.Source{Lang: src.Lang}, "one report", held{}, &said)
	if got := ran(dir, lang.Source{Lang: src.Lang}, "one report", nil); got == nil || len(got) != 0 {
		t.Fatalf("a run with no files, read again: %v", got)
	}

	// A report that holds something else is not that run's.
	if got := ran(dir, src, "another report", nil); got != nil {
		t.Fatalf("for another report: %v", got)
	}
	// and what cannot be read tells nothing
	os.WriteFile(kept, []byte("{not json"), 0o644)
	if got := ran(dir, src, "one report", nil); got != nil {
		t.Fatalf("with what was kept spoiled: %v", got)
	}
	// nor is it in the way of the next run's being kept
	remember(dir, src, "one report", before, &said)
	if got := ran(dir, src, "one report", nil); !reflect.DeepEqual(got, before) {
		t.Fatalf("kept over what was spoiled: %v", got)
	}
	if said.Len() != 0 {
		t.Fatalf("said %q, with nothing amiss", said.String())
	}
}

func TestTheRunBeforeIsKeptWithTheNewOneUntilTheNextAfterIt(t *testing.T) {
	// The new run's files are kept before its report is moved over the old
	// one. Whoever reads the report in that moment reads the old one, and
	// is to find it known still: taken for a report from elsewhere, it
	// would score a file changed since by lines that have moved.
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	var said strings.Builder
	first, second, third := held{"a.go": "1"}, held{"a.go": "2"}, held{"a.go": "3"}
	remember(dir, src, "first report", first, &said)
	remember(dir, src, "second report", second, &said)
	for report, want := range map[string]held{"first report": first, "second report": second, "third report": nil} {
		if got := ran(dir, src, report, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("after two runs, %s: %v, want %v", report, got, want)
		}
	}
	// only the one run before: the file does not grow with every run
	remember(dir, src, "third report", third, &said)
	for report, want := range map[string]held{"first report": nil, "second report": second, "third report": third} {
		if got := ran(dir, src, report, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("after three runs, %s: %v, want %v", report, got, want)
		}
	}
	// a run that wrote the same report again is that report's: the files are as its tests found them
	remember(dir, src, "third report", first, &said)
	if got := ran(dir, src, "third report", nil); !reflect.DeepEqual(got, first) {
		t.Errorf("the same report from another run: %v", got)
	}
	if said.Len() != 0 {
		t.Fatalf("said %q, with nothing amiss", said.String())
	}
}

func TestARunWhoseFilesCannotBeKeptIsStillCheckedByThemAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	// something else is where what the files held would be kept
	files(t, dir, map[string]string{".umlv/raw/go.tested.json/taken": ""})
	var said strings.Builder
	before := held{"main.go": "abc"}
	remember(dir, src, "one report", before, &said)
	if got := ran(dir, src, "one report", before); !reflect.DeepEqual(got, before) {
		t.Fatalf("the run's own: %v", got)
	}
	if !strings.HasPrefix(said.String(), "umlv: could not keep what the files held when the tests ran, so later runs will not tell a file that has changed since: ") || !strings.HasSuffix(said.String(), "\n") {
		t.Fatalf("said %q", said.String())
	}
	// the runs after know nothing of the report, and take it as it is
	if got := ran(dir, src, "one report", nil); got != nil {
		t.Fatalf("read again: %v", got)
	}
}

func TestWhatFilesHoldIsTakenAtTheScanOnlyWhenTheTestsAreToRun(t *testing.T) {
	dir := t.TempDir()
	files(t, dir, map[string]string{"a.go": "package a\n"})
	scan := facts.Scan{Modules: []facts.Module{in("a", "a.go")}}
	if got := before(dir, scan, false); got != nil {
		t.Fatalf("with no tests to run: %v", got)
	}
	if got := before(dir, scan, true); len(got) != 1 || got["a.go"] != sum([]byte("package a\n")) {
		t.Fatalf("with tests to run: %v", got)
	}
	// a scan with nothing to hold is still one whose run is to be kept
	if got := before(dir, facts.Scan{}, true); got == nil {
		t.Fatal("nil for a scan with no functions")
	}
}

func TestChangedSinceTakesOutTheFilesThatHoldSomethingElse(t *testing.T) {
	dir := t.TempDir()
	files(t, dir, map[string]string{
		"same.go": "package a\n", "edited.go": "package a\n// new\n", "new.go": "package a\n",
		"unreported.go": "package a\n// new\n", "renamed.go": "package a\n",
	})
	scan := facts.Scan{Modules: []facts.Module{in("a", "same.go", "edited.go", "new.go", "unreported.go", "renamed.go", "gone.go")}}
	all := func(string) bool { return true }
	then := holds(dir, scan, all)
	then["edited.go"], then["unreported.go"] = then["same.go"], then["same.go"] // what they held before the edit
	delete(then, "new.go")                                                      // not there, or with no functions, when the tests began
	delete(then, "renamed.go")                                                  // nor this one, which the report could not name
	then["gone.go"] = then["same.go"]                                           // there then, and not now
	report := func() metrics.Coverage {
		return metrics.Coverage{Files: map[string]bool{"same.go": true, "edited.go": true, "new.go": true, "gone.go": true, "elsewhere.go": true}}
	}

	cov, changed := report(), map[string]bool{"before.go": true}
	changedSince(then, dir, scan, &cov, changed)
	// the report's word on a file is kept where the file is as it was, where it cannot be read,
	// and where the scan has no function in it
	if want := map[string]bool{"same.go": true, "gone.go": true, "elsewhere.go": true}; !reflect.DeepEqual(cov.Files, want) {
		t.Errorf("files left in the report: %v, want %v", cov.Files, want)
	}
	// A file with functions that was not there when the tests began has changed, in the report or
	// not: under a new name it is in neither. One that was there, and that the report says nothing
	// of, is not asked: no line of it is scored.
	if want := map[string]bool{"before.go": true, "edited.go": true, "new.go": true, "renamed.go": true}; !reflect.DeepEqual(changed, want) {
		t.Errorf("changed = %v, want %v", changed, want)
	}

	// with nothing known of the report's run, it is taken as it is
	cov, changed = report(), map[string]bool{}
	if changedSince(nil, dir, scan, &cov, changed); len(cov.Files) != 5 || len(changed) != 0 {
		t.Errorf("with nothing known: files %v, changed %v", cov.Files, changed)
	}
	// and after a run that saw no files, every file with functions is new
	cov, changed = report(), map[string]bool{}
	if changedSince(held{}, dir, scan, &cov, changed); len(changed) != 5 || changed["gone.go"] {
		t.Errorf("after a run that saw no files: changed %v", changed)
	}
}

func TestUnscoredIsTheChangedFilesOnThePageThatNoSourceScored(t *testing.T) {
	scan := facts.Scan{Modules: []facts.Module{in("z", "z.go", "shared.go"), in("a", "b.go", "a.go", "a.go"), in("both", "twice.go")}}
	changed := map[string]bool{"z.go": true, "a.go": true, "twice.go": true, "off-the-page.go": true}
	scores := facts.Scores{
		// another source's tests ran twice.go as it is now, and scored it
		"both": {Functions: map[string]facts.FunctionScore{"f in twice.go": {}}},
		"a":    {Functions: map[string]facts.FunctionScore{"f in b.go": {}}},
	}
	if got, want := unscored(scan, scores, changed), []string{"a.go", "z.go"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("unscored = %v, want %v", got, want)
	}
	if got := unscored(scan, scores, map[string]bool{}); got != nil {
		t.Fatalf("with nothing changed: %v", got)
	}
}

func TestTheWatchedReportsIncludeWhatIsKeptOfEachSourcesTestRun(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	parts := []part{{src: lang.Source{Lang: languages[0]}}, {src: lang.Source{Lang: languages[0], Root: "tools"}, report: "out/cover.txt"}}
	got := reports(root, parts)
	name := languages[0].Name + ".tested.json"
	want := []string{
		languages[0].Coverage(root).ReportIn(root), filepath.Join(root, ".umlv/raw", name),
		filepath.Join(root, "tools/out/cover.txt"), filepath.Join(root, ".umlv/raw/tools", name),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reports = %v, want %v", got, want)
	}
}
