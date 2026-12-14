package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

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
	report := filepath.Join(dir, "cover.out")
	stat := func() os.FileInfo {
		t.Helper()
		st, err := os.Stat(report)
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	files(t, dir, map[string]string{"cover.out": "mode: set\n"})
	at := time.Date(2026, 3, 1, 10, 0, 0, 123456789, time.UTC)
	os.Chtimes(report, at, at)

	// nothing kept yet: the report is one umlv knows nothing of
	if got := ran(dir, src, stat(), nil); got != nil {
		t.Fatalf("with nothing kept: %v", got)
	}
	// a run umlv made: what its files held is given back, and kept under .umlv/raw, by source
	before := held{"services/api/main.go": "abc"}
	if got := ran(dir, src, stat(), before); !reflect.DeepEqual(got, before) {
		t.Fatalf("the run's own: %v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, ".umlv/raw/services/api/go.sums")); err != nil {
		t.Fatal(err)
	}
	if got := ran(dir, src, stat(), nil); !reflect.DeepEqual(got, before) {
		t.Fatalf("read again: %v", got)
	}
	// another source, or another language in the same folder, has its own
	for _, other := range []lang.Source{{Lang: src.Lang, Root: ""}, {Lang: lang.Language{Name: "python"}, Root: src.Root}} {
		if got := ran(dir, other, stat(), nil); got != nil {
			t.Fatalf("for %s: %v", other.Label(), got)
		}
	}
	// a run that saw no file with functions is known all the same
	if got := ran(dir, lang.Source{Lang: src.Lang}, stat(), held{}); got == nil || len(got) != 0 {
		t.Fatalf("a run with no files: %v", got)
	}
	if got := ran(dir, lang.Source{Lang: src.Lang}, stat(), nil); got == nil || len(got) != 0 {
		t.Fatalf("a run with no files, read again: %v", got)
	}

	// The report written again, at another time or with other content, is not that run's.
	later := at.Add(time.Nanosecond)
	os.Chtimes(report, later, later)
	if got := ran(dir, src, stat(), nil); got != nil {
		t.Fatalf("for a report written a moment later: %v", got)
	}
	files(t, dir, map[string]string{"cover.out": "mode: set\nmore\n"})
	os.Chtimes(report, at, at)
	if got := ran(dir, src, stat(), nil); got != nil {
		t.Fatalf("for a longer report: %v", got)
	}
	// and what cannot be read tells nothing
	files(t, dir, map[string]string{"cover.out": "mode: set\n", ".umlv/raw/services/api/go.sums": "{not json"})
	os.Chtimes(report, at, at)
	if got := ran(dir, src, stat(), nil); got != nil {
		t.Fatalf("with what was kept spoiled: %v", got)
	}
}

func TestARunWhoseFilesCannotBeKeptIsStillCheckedByThem(t *testing.T) {
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	// something else is where what the files held would be kept
	files(t, dir, map[string]string{"cover.out": "mode: set\n", ".umlv/raw/go.sums/taken": ""})
	report, err := os.Stat(filepath.Join(dir, "cover.out"))
	if err != nil {
		t.Fatal(err)
	}
	before := held{"main.go": "abc"}
	if got := ran(dir, src, report, before); !reflect.DeepEqual(got, before) {
		t.Fatalf("the run's own: %v", got)
	}
	// the runs after know nothing of the report, and take it as it is
	if got := ran(dir, src, report, nil); got != nil {
		t.Fatalf("read again: %v", got)
	}
}

func TestChangedSinceTakesOutTheFilesThatHoldSomethingElse(t *testing.T) {
	dir := t.TempDir()
	files(t, dir, map[string]string{"same.go": "package a\n", "edited.go": "package a\n// new\n", "new.go": "package a\n", "unreported.go": "package a\n// new\n"})
	scan := facts.Scan{Modules: []facts.Module{in("a", "same.go", "edited.go", "new.go", "unreported.go", "gone.go")}}
	all := func(string) bool { return true }
	then := holds(dir, scan, all)
	then["edited.go"], then["unreported.go"] = then["same.go"], then["same.go"] // what they held before the edit
	delete(then, "new.go")                                                      // not there, or with no functions, when the tests ran
	report := func() metrics.Coverage {
		return metrics.Coverage{Files: map[string]bool{"same.go": true, "edited.go": true, "new.go": true, "gone.go": true, "elsewhere.go": true}}
	}

	cov, changed := report(), map[string]bool{"before.go": true}
	changedSince(then, dir, scan, &cov, changed)
	// the report's word on a file is kept where the file is as it was, where it cannot be read,
	// and where the scan has no function in it; a file the report does not have is not looked at
	if want := map[string]bool{"same.go": true, "gone.go": true, "elsewhere.go": true}; !reflect.DeepEqual(cov.Files, want) {
		t.Errorf("files left in the report: %v, want %v", cov.Files, want)
	}
	if want := map[string]bool{"before.go": true, "edited.go": true, "new.go": true}; !reflect.DeepEqual(changed, want) {
		t.Errorf("changed = %v, want %v", changed, want)
	}

	// with nothing known of the report's run, it is taken as it is
	cov, changed = report(), map[string]bool{}
	if changedSince(nil, dir, scan, &cov, changed); len(cov.Files) != 5 || len(changed) != 0 {
		t.Errorf("with nothing known: files %v, changed %v", cov.Files, changed)
	}
	// and a run that saw no files has every file of its report changed
	cov, changed = report(), map[string]bool{}
	if changedSince(held{}, dir, scan, &cov, changed); len(changed) != 3 {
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
	name := languages[0].Name + ".sums"
	want := []string{
		languages[0].Coverage(root).ReportIn(root), filepath.Join(root, ".umlv/raw", name),
		filepath.Join(root, "tools/out/cover.txt"), filepath.Join(root, ".umlv/raw/tools", name),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reports = %v, want %v", got, want)
	}
}
