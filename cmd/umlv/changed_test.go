package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/lang/python"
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
	if got := covering.ran(dir, src, "one report", nil); got != nil {
		t.Fatalf("with nothing kept: %v", got)
	}
	// a run umlv made: what its files held is the run's own, and is kept under .umlv/raw, by source
	before := held{"services/api/main.go": "abc"}
	if got := covering.ran(dir, src, "one report", before); !reflect.DeepEqual(got, before) {
		t.Fatalf("the run's own: %v", got)
	}
	covering.remember(dir, src, "one report", before, "", &said)
	kept := filepath.Join(dir, ".umlv/raw/services/api/go.tested.json")
	if _, err := os.Stat(kept); err != nil {
		t.Fatal(err)
	}
	if got := covering.ran(dir, src, "one report", nil); !reflect.DeepEqual(got, before) {
		t.Fatalf("read again: %v", got)
	}
	// another source, or another language in the same folder, has its own
	for _, other := range []lang.Source{{Lang: src.Lang, Root: ""}, {Lang: lang.Language{Name: "python"}, Root: src.Root}} {
		if got := covering.ran(dir, other, "one report", nil); got != nil {
			t.Fatalf("for %s: %v", other.Label(), got)
		}
	}
	// a run that saw no file with functions is known all the same
	covering.remember(dir, lang.Source{Lang: src.Lang}, "one report", held{}, "", &said)
	if got := covering.ran(dir, lang.Source{Lang: src.Lang}, "one report", nil); got == nil || len(got) != 0 {
		t.Fatalf("a run with no files, read again: %v", got)
	}

	// A report that holds something else is not that run's.
	if got := covering.ran(dir, src, "another report", nil); got != nil {
		t.Fatalf("for another report: %v", got)
	}
	// and what cannot be read tells nothing
	os.WriteFile(kept, []byte("{not json"), 0o644)
	if got := covering.ran(dir, src, "one report", nil); got != nil {
		t.Fatalf("with what was kept spoiled: %v", got)
	}
	// nor is it in the way of the next run's being kept
	covering.remember(dir, src, "one report", before, "", &said)
	if got := covering.ran(dir, src, "one report", nil); !reflect.DeepEqual(got, before) {
		t.Fatalf("kept over what was spoiled: %v", got)
	}
	if said.Len() != 0 {
		t.Fatalf("said %q, with nothing amiss", said.String())
	}
}

func TestTheRunWhoseReportIsInPlaceIsKeptWithTheNewOneUntilTheNextAfterIt(t *testing.T) {
	// The new run's files are kept before its report is moved over the one
	// in place. Whoever reads the report in that moment reads the old one,
	// and is to find it known still: taken for a report from elsewhere, it
	// would score a file changed since by lines that have moved.
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	var said strings.Builder
	first, second, third := held{"a.go": "1"}, held{"a.go": "2"}, held{"a.go": "3"}
	covering.remember(dir, src, "first report", first, "", &said)
	covering.remember(dir, src, "second report", second, "first report", &said)
	for report, want := range map[string]held{"first report": first, "second report": second, "third report": nil} {
		if got := covering.ran(dir, src, report, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("after two runs, %s: %v, want %v", report, got, want)
		}
	}
	// only the one run besides: the file does not grow with every run
	covering.remember(dir, src, "third report", third, "second report", &said)
	for report, want := range map[string]held{"first report": nil, "second report": second, "third report": third} {
		if got := covering.ran(dir, src, report, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("after three runs, %s: %v, want %v", report, got, want)
		}
	}
	var onDisk map[string]any
	data, err := os.ReadFile(filepath.Join(dir, ".umlv/raw/go.tested.json"))
	if err := cmp.Or(err, json.Unmarshal(data, &onDisk)); err != nil {
		t.Fatal(err)
	}
	if was, _ := onDisk["was"].(map[string]any); was["report"] != "second report" || len(was) != 2 {
		t.Errorf("kept of the run before, as written: %v, want its report and files and no more", onDisk["was"])
	}
	// a run that wrote the same report again is that report's: the files are as its tests found them
	covering.remember(dir, src, "third report", first, "third report", &said)
	if got := covering.ran(dir, src, "third report", nil); !reflect.DeepEqual(got, first) || covering.ran(dir, src, "second report", nil) != nil {
		t.Errorf("the same report from another run: %v, and of the second %v", got, covering.ran(dir, src, "second report", nil))
	}
	if said.Len() != 0 {
		t.Fatalf("said %q, with nothing amiss", said.String())
	}
}

func TestTheRunKeptBesideTheNewOneIsTheOneWhoseReportIsInPlace(t *testing.T) {
	// A report that could not be put in its place leaves the one before it
	// there, and so may a second. What is kept is to know the report that
	// is read, not the run that came last.
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	var said strings.Builder
	first, second, third, fourth := held{"a.go": "1"}, held{"a.go": "2"}, held{"a.go": "3"}, held{"a.go": "4"}
	covering.remember(dir, src, "first report", first, "", &said)
	covering.remember(dir, src, "second report", second, "first report", &said) // and its report was not placed
	covering.remember(dir, src, "third report", third, "first report", &said)   // nor this one's
	for report, want := range map[string]held{"first report": first, "second report": nil, "third report": third} {
		if got := covering.ran(dir, src, report, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("with the first report still in place, %s: %v, want %v", report, got, want)
		}
	}
	// a report from elsewhere in place, or none, is nothing to keep
	covering.remember(dir, src, "fourth report", fourth, "someone's own report", &said)
	for report, want := range map[string]held{"first report": nil, "third report": nil, "fourth report": fourth, "someone's own report": nil} {
		if got := covering.ran(dir, src, report, nil); !reflect.DeepEqual(got, want) {
			t.Errorf("over a report from elsewhere, %s: %v, want %v", report, got, want)
		}
	}
	if said.Len() != 0 {
		t.Fatalf("said %q, with nothing amiss", said.String())
	}
}

// wrote stands in for a test run that ended with its report at fresh; the
// putting of it in place is place's to do.
type wrote struct {
	fresh string
	place func() (left, err error)
}

func (w wrote) Fresh() string            { return w.fresh }
func (w wrote) Place() (left, err error) { return w.place() }

func TestWhatIsKeptOfARunIsWrittenBeforeItsReportIsPutInPlace(t *testing.T) {
	// The other way about, there would be a moment with the new report in
	// place and nothing known of it: a page drawn then would score a file
	// saved while the tests ran by lines that have moved.
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	files(t, dir, map[string]string{"cover.out": "the report before\n", "running/cover.out": "the new report\n"})
	place, fresh := filepath.Join(dir, "cover.out"), filepath.Join(dir, "running/cover.out")
	old, now := held{"a.go": "1"}, held{"a.go": "2"}
	var said strings.Builder
	covering.remember(dir, src, sumOf(place), old, "", &said)
	placing := 0
	run := wrote{fresh, func() (error, error) {
		placing++
		// as the report is moved, the one in place and the one that takes it are both known
		if got := covering.ran(dir, src, sumOf(place), nil); !reflect.DeepEqual(got, old) {
			t.Errorf("as the report is placed, the one before it: %v, want %v", got, old)
		}
		if got := covering.ran(dir, src, sumOf(fresh), nil); !reflect.DeepEqual(got, now) {
			t.Errorf("as the report is placed, the new one: %v, want %v", got, now)
		}
		return nil, os.Rename(fresh, place)
	}}
	if !covering.placed(dir, place, part{src: src, before: now}, run, &said) || placing != 1 || said.Len() != 0 {
		t.Fatalf("placed %d times, said %q", placing, said.String())
	}
	if got := covering.ran(dir, src, sumOf(place), nil); !reflect.DeepEqual(got, now) {
		t.Fatalf("after: %v", got)
	}
}

func TestPlacedSaysWhatCouldNotBePutInPlaceAndKeepsWhatIsKnownOfTheReportThere(t *testing.T) {
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	files(t, dir, map[string]string{"cover.out": "the report before\n", "running/cover.out": "the new report\n"})
	place, fresh := filepath.Join(dir, "cover.out"), filepath.Join(dir, "running/cover.out")
	old, now := held{"a.go": "1"}, held{"a.go": "2"}
	var said strings.Builder
	covering.remember(dir, src, sumOf(place), old, "", &said)

	// the report itself: there is none of this run's to read, and the one in place is known still
	stuck := wrote{fresh, func() (error, error) { return nil, errors.New("disk full") }}
	if covering.placed(dir, place, part{src: src, before: now}, stuck, &said) || said.String() != "umlv: could not put the coverage report in its place: disk full\n" {
		t.Fatalf("with the report stuck: said %q", said.String())
	}
	if got := covering.ran(dir, src, sumOf(place), nil); !reflect.DeepEqual(got, old) {
		t.Fatalf("the report in place after a run whose report was stuck: %v, want %v", got, old)
	}
	// a page beside it: the report is there to read, and umlv says what is not
	said.Reset()
	beside := wrote{fresh, func() (error, error) { return errors.New("index.html: is a directory"), os.Rename(fresh, place) }}
	want := "umlv: the coverage report is in its place, but not all that the tests wrote beside it: index.html: is a directory\n"
	if !covering.placed(dir, place, part{src: src, before: now}, beside, &said) || said.String() != want {
		t.Fatalf("with a page stuck: said %q", said.String())
	}
	if got := covering.ran(dir, src, sumOf(place), nil); !reflect.DeepEqual(got, now) {
		t.Fatalf("the report in place: %v, want %v", got, now)
	}
	// a run that wrote no report has nothing to keep, and what is kept stays as it was; the report
	// before it goes, which umlv says, for it is the person's last measurement that is gone
	said.Reset()
	keptBefore, _ := os.ReadFile(covering.memoryFile(dir, src))
	none := wrote{"", func() (error, error) { return nil, os.Remove(place) }}
	if !covering.placed(dir, place, part{src: src, before: held{"a.go": "3"}}, none, &said) || said.String() != "umlv: the tests wrote no coverage report, so the one before it is removed\n" {
		t.Fatalf("with no report: said %q", said.String())
	}
	// and with none before it there is nothing to say
	said.Reset()
	if !covering.placed(dir, place, part{src: src, before: held{"a.go": "3"}}, wrote{"", func() (error, error) { return nil, nil }}, &said) || said.Len() != 0 {
		t.Fatalf("with no report, and none before: said %q", said.String())
	}
	if keptAfter, _ := os.ReadFile(covering.memoryFile(dir, src)); string(keptAfter) != string(keptBefore) || len(keptAfter) == 0 {
		t.Fatalf("kept after a run with no report: %s, was %s", keptAfter, keptBefore)
	}
}

func TestARunWhoseFilesCannotBeKeptIsStillCheckedByThemAndSaysSo(t *testing.T) {
	dir := t.TempDir()
	src := lang.Source{Lang: lang.Language{Name: "go"}}
	// something else is where what the files held would be kept
	files(t, dir, map[string]string{".umlv/raw/go.tested.json/taken": ""})
	var said strings.Builder
	before := held{"main.go": "abc"}
	covering.remember(dir, src, "one report", before, "", &said)
	if got := covering.ran(dir, src, "one report", before); !reflect.DeepEqual(got, before) {
		t.Fatalf("the run's own: %v", got)
	}
	if !strings.HasPrefix(said.String(), "umlv: could not keep what the files held when the tests ran, so later runs will not tell a file that has changed since: ") || !strings.HasSuffix(said.String(), "\n") {
		t.Fatalf("said %q", said.String())
	}
	// the runs after know nothing of the report, and take it as it is
	if got := covering.ran(dir, src, "one report", nil); got != nil {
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

func TestTheWatchedReportsIncludeWhatIsKeptOfEachSourcesRuns(t *testing.T) {
	root := filepath.Join(t.TempDir(), "repo")
	parts := []part{
		{src: lang.Source{Lang: languages[0]}},
		{src: lang.Source{Lang: languages[0], Root: "tools"}, report: "out/cover.txt"},
		{src: lang.Source{Lang: python.Lang, Root: "py"}},
		{src: lang.Source{Lang: lang.Language{Name: "cobol", Coverage: python.Lang.Coverage}, Root: "old"}}, // a language with no mutation tool has no mutation report
	}
	got := reports(root, parts)
	raw := func(names ...string) string { return filepath.Join(append([]string{root, ".umlv/raw"}, names...)...) }
	want := []string{
		languages[0].Coverage(root).ReportIn(root), raw("go.tested.json"), raw("go.mutants.json"), raw("go.mutated.json"),
		filepath.Join(root, "tools/out/cover.txt"), raw("tools", "go.tested.json"), raw("tools", "go.mutants.json"), raw("tools", "go.mutated.json"),
		raw("py", "coverage.json"), raw("py", "python.tested.json"), raw("py", "python.mutants.json"), raw("py", "python.mutated.json"),
		raw("old", "coverage.json"), raw("old", "cobol.tested.json"),
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reports = %v, want %v", got, want)
	}
}
