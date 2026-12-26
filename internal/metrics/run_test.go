package metrics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"uml-viewer-neo/internal/facts"
)

// write puts the files in root, by their paths in it.
func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// under is the files under root and what each holds, by their paths in it.
func under(t *testing.T, root string) map[string]string {
	t.Helper()
	got := map[string]string{}
	err := filepath.WalkDir(root, func(file string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(root, file)
		text, err := os.ReadFile(file)
		got[filepath.ToSlash(rel)] = string(text)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// begin gets a run of c in root ready, with a scratch folder of its own
// that is no part of root.
func begin(t *testing.T, root string, c Command) (*Attempt, string) {
	t.Helper()
	scratch := filepath.Join(t.TempDir(), "raw")
	a, err := c.Begin(root, scratch)
	if err != nil {
		t.Fatal(err)
	}
	return a, scratch
}

// through runs c in root from start to end, as umlv does when the tests
// are not stopped: it begins, runs, and places what was written. It
// returns how the command ended and what Place said.
func through(t *testing.T, ctx context.Context, root string, c Command, out *bytes.Buffer) (ran, left, err error) {
	t.Helper()
	a, err := c.Begin(root, filepath.Join(t.TempDir(), "raw"))
	if err != nil {
		return nil, nil, err
	}
	ran = a.Run(ctx, out)
	left, err = a.Place()
	return ran, left, err
}

func TestARunWritesInAFolderOfItsOwnAndPlaceMovesItsReport(t *testing.T) {
	// Tests take minutes and can write their report in steps. Whoever reads
	// the report meanwhile, as a served page does, is to find the one
	// before it, whole, until the run has ended.
	root := t.TempDir()
	write(t, root, map[string]string{".umlv/raw/out.txt": "the run before\n", ".umlv/raw/other.txt": "another source's\n"})
	c := Command{Args: []string{"sh", "-c", "echo hi > {report}"}, Report: ".umlv/raw/out.txt"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{".umlv/raw/out.txt": "the run before\n", ".umlv/raw/other.txt": "another source's\n"}
	if got := under(t, root); !reflect.DeepEqual(got, before) {
		t.Fatalf("after the run: %q", got)
	}
	// the run's report is in a folder umlv made for this run alone
	fresh, _ := filepath.Rel(scratch, a.Fresh())
	if dir, name := filepath.Split(fresh); !strings.HasPrefix(dir, "run-") || name != "out.txt" || strings.Count(fresh, string(filepath.Separator)) != 1 {
		t.Fatalf("the run wrote to %q", a.Fresh())
	}
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	// the new report over the old, and nothing left of the run's own folder
	want := map[string]string{".umlv/raw/out.txt": "hi\n", ".umlv/raw/other.txt": "another source's\n"}
	if got := under(t, root); !reflect.DeepEqual(got, want) || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q, and in the scratch folder %q", got, under(t, scratch))
	}
	if entries, _ := os.ReadDir(scratch); len(entries) != 0 {
		t.Fatalf("the run's own folder is still there: %v", entries)
	}
}

func TestTwoRunsAtOnceHaveAFolderEachAndLeaveEachOthersAlone(t *testing.T) {
	// two terminals, or a served page's first scan and a run by hand
	root, scratch := t.TempDir(), filepath.Join(t.TempDir(), "raw")
	write(t, root, map[string]string{"cov/out.txt": "the run before\n"})
	first := Command{Args: []string{"sh", "-c", "echo first > {report}"}, Report: "cov/out.txt"}
	second := Command{Args: []string{"sh", "-c", "echo second > {report}"}, Report: "cov/out.txt"}
	a, err := first.Begin(root, scratch)
	if err != nil {
		t.Fatal(err)
	}
	b, err := second.Begin(root, scratch)
	if err != nil || a.own == b.own {
		t.Fatalf("the second run began with %v, in %q beside %q", err, b.own, a.own)
	}
	for _, run := range []*Attempt{a, b} {
		if err := run.Run(context.Background(), &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
	}
	// the first to end places its own report, and the other's is still where that one wrote it
	if _, err := a.Place(); err != nil || under(t, root)["cov/out.txt"] != "first\n" {
		t.Fatalf("after the first: %v, %q", err, under(t, root))
	}
	if got, _ := os.ReadFile(b.Fresh()); string(got) != "second\n" {
		t.Fatalf("the second run's report is %q at %q", got, b.Fresh())
	}
	if _, err := b.Place(); err != nil || under(t, root)["cov/out.txt"] != "second\n" || len(under(t, scratch)) != 0 {
		t.Fatalf("after the second: %v, %q, scratch %q", err, under(t, root), under(t, scratch))
	}
}

func TestBeginClearsAwayTheFoldersOfRunsLongDeadAndNoOthers(t *testing.T) {
	// a run that was killed cannot clear its own folder away; one that is a minute old may be running yet
	root, scratch := t.TempDir(), filepath.Join(t.TempDir(), "raw")
	write(t, scratch, map[string]string{
		"run-dead/out.txt": "half\n", "run-young/out.txt": "half\n", "cover.out": "a report\n", "web/run-dead/kept.txt": "not a run's\n",
		"runs-of-theirs/kept.txt": "not a run's\n", "run-file": "not a folder\n",
	})
	age := func(name string, d time.Duration) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(scratch, name), time.Now().Add(-d), time.Now().Add(-d)); err != nil {
			t.Fatal(err)
		}
	}
	for _, old := range []string{"run-dead", "runs-of-theirs", "run-file", "cover.out"} {
		age(old, 25*time.Hour)
	}
	age("run-young", 23*time.Hour) // a day is what a run is given
	a, err := Command{Args: []string{"sh", "-c", ": {report}"}, Report: "cov/out.txt"}.Begin(root, scratch)
	if err != nil {
		t.Fatal(err)
	}
	a.Drop()
	want := map[string]string{"run-young/out.txt": "half\n", "cover.out": "a report\n", "web/run-dead/kept.txt": "not a run's\n",
		"runs-of-theirs/kept.txt": "not a run's\n", "run-file": "not a folder\n"}
	if got := under(t, scratch); !reflect.DeepEqual(got, want) {
		t.Fatalf("in the scratch folder: %q", got)
	}
}

func TestPlaceRemovesTheReportBeforeWhenTheRunWroteNone(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt": "the run before\n"})
	c := Command{Args: []string{"sh", "-c", ": {report}"}, Report: "cov/out.txt"}
	a, _ := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"cov/out.txt": "the run before\n"}) || a.Fresh() != "" {
		t.Fatalf("after the run: %q, fresh %q", got, a.Fresh())
	}
	// a stale report would pass for a fresh one
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	if got := under(t, root); len(got) != 0 {
		t.Fatalf("after placing: %q", got)
	}
	// and with none before either, there is nothing to do
	if _, left, err := through(t, context.Background(), root, c, &bytes.Buffer{}); left != nil || err != nil || len(under(t, root)) != 0 {
		t.Fatalf("with no report at all: %v, %v, %q", left, err, under(t, root))
	}
}

func TestACommandToldWhereThatWritesToTheReportsPlaceKeepsWhatItWrote(t *testing.T) {
	// a makefile that takes the folder for its pages and writes the report where it always did
	root := t.TempDir()
	write(t, root, map[string]string{"build/cover.out": "the run before\n"})
	hourAgo := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(root, "build/cover.out"), hourAgo, hourAgo); err != nil {
		t.Fatal(err)
	}
	c := Command{Args: []string{"sh", "-c", "echo page > {reportdir}/page.html; echo new > build/cover.out"}, Report: "build/cover.out"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if a.Fresh() != filepath.Join(root, "build/cover.out") {
		t.Fatalf("fresh = %q", a.Fresh())
	}
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	want := map[string]string{"build/cover.out": "new\n", "build/page.html": "page\n"}
	if got := under(t, root); !reflect.DeepEqual(got, want) || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q", got)
	}
}

func TestACommandMayClearTheFolderItsReportGoesIn(t *testing.T) {
	// a clean before the build, as a makefile has; and a file of the person's that only looks like umlv's is theirs
	root := t.TempDir()
	write(t, root, map[string]string{"build/cover.out": "the run before\n", "cover.out.new/theirs.txt": "theirs\n"})
	c := Command{Args: []string{"sh", "-c", "rm -rf build && mkdir -p build && echo new > {report}"}, Report: "build/cover.out"}
	if ran, left, err := through(t, context.Background(), root, c, &bytes.Buffer{}); ran != nil || left != nil || err != nil {
		t.Fatal(ran, left, err)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"build/cover.out": "new\n", "cover.out.new/theirs.txt": "theirs\n"}) {
		t.Fatalf("after placing: %q", got)
	}
	// nor is a folder beside the report that has the name umlv once gave its own
	write(t, root, map[string]string{"build/cover.out.new/theirs.txt": "theirs\n"})
	c.Args = []string{"sh", "-c", "echo newer > {report}"}
	if ran, left, err := through(t, context.Background(), root, c, &bytes.Buffer{}); ran != nil || left != nil || err != nil {
		t.Fatal(ran, left, err)
	}
	if got := under(t, root); got["build/cover.out"] != "newer\n" || got["build/cover.out.new/theirs.txt"] != "theirs\n" {
		t.Fatalf("after placing: %q", got)
	}
}

func TestTestsThatClearAwayTheFolderOfTheirRunWroteNoReport(t *testing.T) {
	// a clean of all that is not checked in, which takes umlv's folders with it
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt": "the run before\n"})
	c := Command{Args: []string{"sh", "-c", `echo new > "$0"; rm -r "$1"`, "{report}", "{reportdir}"}, Report: "cov/out.txt"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if left, err := a.Place(); left != nil || err != nil || a.Fresh() != "" {
		t.Fatal(left, err, a.Fresh())
	}
	if got := under(t, root); len(got) != 0 || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q", got)
	}
}

func TestPlaceMovesWhatElseTheToolWroteAndLeavesTheFoldersThereAsTheyAre(t *testing.T) {
	// A tool that is told a folder writes more than the report in it: pages
	// to read, say. They go where they would have been written, over the
	// ones there. What else those folders hold is the person's, and stays.
	root := t.TempDir()
	write(t, root, map[string]string{
		"coverage/final.json": "old\n", "coverage/index.html": "old page\n", "coverage/html/kept.css": "theirs\n", "coverage/notes.txt": "theirs\n",
	})
	script := "echo new > {reportdir}/final.json; echo page > {reportdir}/index.html; mkdir -p {reportdir}/html/deep; echo a > {reportdir}/html/a.html; echo b > {reportdir}/html/deep/b.html"
	c := Command{Args: []string{"sh", "-c", script}, Report: "coverage/final.json"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root)["coverage/final.json"]; got != "old\n" {
		t.Fatalf("the report during the run: %q", got)
	}
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	want := map[string]string{
		"coverage/final.json": "new\n", "coverage/index.html": "page\n", "coverage/html/a.html": "a\n", "coverage/html/deep/b.html": "b\n",
		"coverage/html/kept.css": "theirs\n", "coverage/notes.txt": "theirs\n",
	}
	if got := under(t, root); !reflect.DeepEqual(got, want) || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q, scratch %q", got, under(t, scratch))
	}
}

func TestAFileThatCannotBeMovedBesideTheReportDoesNotKeepTheReportBack(t *testing.T) {
	// the report is what umlv reads; a page that has a folder in its way is said, and the rest is moved
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt": "old\n", "cov/page/inside": "theirs\n"})
	c := Command{Args: []string{"sh", "-c", "echo new > {report}; echo page > {reportdir}/page; echo more > {reportdir}/more"}, Report: "cov/out.txt"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	left, err := a.Place()
	// said by where the file was to go, on one line
	if err != nil || left == nil || !strings.HasPrefix(left.Error(), filepath.Join(root, "cov/page")+" (") || strings.Contains(left.Error(), scratch) {
		t.Fatalf("left = %v, err = %v", left, err)
	}
	want := map[string]string{"cov/out.txt": "new\n", "cov/more": "more\n", "cov/page/inside": "theirs\n"}
	if got := under(t, root); !reflect.DeepEqual(got, want) || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q, scratch %q", got, under(t, scratch))
	}
}

func TestOfManyFilesThatCannotBeMovedAFewAreNamedAndTheRestCounted(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		write(t, from, map[string]string{name: "new\n"})
		write(t, to, map[string]string{name + "/inside": "a folder in its way\n"})
	}
	write(t, from, map[string]string{"f": "new\n"})
	left := moveInto(from, to)
	if left == nil || strings.Count(left.Error(), "(") != mostLeft || !strings.HasSuffix(left.Error(), ", and 2 more") || strings.Contains(left.Error(), "\n") {
		t.Fatalf("left = %v", left)
	}
	if got := under(t, to)["f"]; got != "new\n" {
		t.Fatalf("the file with nothing in its way: %q", got)
	}
	// a folder that is not there has nothing in it to move
	if left := moveInto(filepath.Join(from, "none"), to); left != nil {
		t.Fatalf("from a folder that is not there: %v", left)
	}
	if got := reason(errors.New("plain")); got.Error() != "plain" {
		t.Fatalf("reason = %v", got)
	}
}

func TestPlaceSaysWhenTheReportCannotBeMovedAndLeavesTheOneBefore(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt/inside": "a folder where the report goes\n"})
	c := Command{Args: []string{"sh", "-c", "echo new > {report}; echo page > {reportdir}/page"}, Report: "cov/out.txt"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if left, err := a.Place(); err == nil || left != nil {
		t.Fatalf("left = %v, err = %v", left, err)
	}
	// nothing of the run is put anywhere, and its folder is cleared away all the same
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"cov/out.txt/inside": "a folder where the report goes\n"}) || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q, scratch %q", got, under(t, scratch))
	}
	if entries, _ := os.ReadDir(scratch); len(entries) != 0 {
		t.Fatalf("the run's own folder is still there: %v", entries)
	}
}

// failing stands in for rename: it fails when fail says so, as a move from
// one disk to another does, and moves the file otherwise.
func failing(t *testing.T, fail func(from, to string) bool) {
	t.Helper()
	rename = func(from, to string) error {
		if fail(from, to) {
			return errors.New("invalid cross-device link")
		}
		return os.Rename(from, to)
	}
	t.Cleanup(func() { rename = os.Rename })
}

func TestAReportThatCannotBeMovedIsCopiedBesideItsPlaceAndMovedFromThere(t *testing.T) {
	// .umlv on one disk and build on another, as a container may have them
	root := t.TempDir()
	write(t, root, map[string]string{"build/cover.out": "old\n"})
	c := Command{Args: []string{"sh", "-c", "echo new > {report}; chmod 640 {report}; echo page > {reportdir}/page.html"}, Report: "build/cover.out"}
	a, scratch := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	var moved []string
	failing(t, func(from, to string) bool {
		moved = append(moved, filepath.Base(filepath.Dir(from))+" -> "+filepath.Base(to))
		return strings.HasPrefix(from, scratch)
	})
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	// each file took its place in one move from beside it, so it was never there half written
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"build/cover.out": "new\n", "build/page.html": "page\n"}) || len(under(t, scratch)) != 0 {
		t.Fatalf("after placing: %q, scratch %q", got, under(t, scratch))
	}
	if len(moved) != 4 || moved[1] != "build -> cover.out" || moved[3] != "build -> page.html" {
		t.Fatalf("moves: %q", moved)
	}
	// and is whose its tool made it, as one that was moved would be
	if info, err := os.Stat(filepath.Join(root, "build/cover.out")); err != nil || info.Mode().Perm() != 0o640 {
		t.Fatalf("the report is %v, %v; want it kept from others as its tool kept it", info.Mode(), err)
	}
}

func TestAReportThatCanBeNeitherMovedNorCopiedIsSaidWithNothingLeftBeside(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"build/cover.out": "old\n"})
	c := Command{Args: []string{"sh", "-c", "echo new > {report}"}, Report: "build/cover.out"}
	a, _ := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	failing(t, func(from, to string) bool { return true })
	if _, err := a.Place(); err == nil || !strings.Contains(err.Error(), "cross-device") {
		t.Fatalf("err = %v", err)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"build/cover.out": "old\n"}) {
		t.Fatalf("after placing: %q", got)
	}
	// nor when there is nowhere to copy it to
	if err := moveTo(filepath.Join(root, "build/cover.out"), filepath.Join(root, "build/cover.out/under")); err == nil {
		t.Fatal("moved a file to under itself")
	}
	if _, err := copyBeside(filepath.Join(root, "none"), filepath.Join(root, "build/x")); err == nil {
		t.Fatal("copied a file that is not there")
	}
}

func TestDropClearsAwayWhatAStoppedRunWroteAndKeepsTheReportBefore(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt": "the run before\n"})
	c := Command{Args: []string{"sh", "-c", "echo half > {report}; exit 1"}, Report: "cov/out.txt"}
	a, scratch := begin(t, root, c)
	a.Run(context.Background(), &bytes.Buffer{})
	a.Drop()
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"cov/out.txt": "the run before\n"}) {
		t.Fatalf("after dropping: %q", got)
	}
	if entries, _ := os.ReadDir(scratch); len(entries) != 0 {
		t.Fatalf("the run's own folder is still there: %v", entries)
	}
	// a run that never began has nothing to drop
	var none *Attempt
	none.Drop()
}

func TestACommandThatIsNotToldWhereWritesToTheReportsPlace(t *testing.T) {
	// make cover, say, with the report where the makefile puts it: there is no telling it another place
	root := t.TempDir()
	write(t, root, map[string]string{"build/cover.out": "the run before\n", "build/cover.out.new": "theirs\n"})
	c := Command{Args: []string{"sh", "-c", "test ! -e build/cover.out && echo hi > build/cover.out"}, Report: "build/cover.out"}
	a, scratch := begin(t, root, c)
	// the report before is removed first, so that a run that writes nothing cannot pass off a stale one
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"build/cover.out.new": "theirs\n"}) || a.Fresh() != "" {
		t.Fatalf("before the run: %q, fresh %q", got, a.Fresh())
	}
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if a.Fresh() != filepath.Join(root, "build/cover.out") {
		t.Fatalf("fresh = %q", a.Fresh())
	}
	// placing and dropping leave things as the tool left them, and umlv made no folder for the run
	want := map[string]string{"build/cover.out": "hi\n", "build/cover.out.new": "theirs\n"}
	if left, err := a.Place(); left != nil || err != nil || !reflect.DeepEqual(under(t, root), want) {
		t.Fatalf("after placing: %v, %v, %q", left, err, under(t, root))
	}
	if a.Drop(); !reflect.DeepEqual(under(t, root), want) {
		t.Fatalf("after dropping: %q", under(t, root))
	}
	if _, err := os.Stat(scratch); err == nil {
		t.Fatal("a scratch folder was made for a run that has no use for one")
	}
}

func TestRunReturnsTheExitErrorAndKeepsWhatWasWritten(t *testing.T) {
	root := t.TempDir()
	c := Command{Args: []string{"sh", "-c", "echo partial > {report}; exit 3"}, Report: "r.txt"}
	ran, _, err := through(t, context.Background(), root, c, &bytes.Buffer{})
	var exit *exec.ExitError
	if !errors.As(ran, &exit) || exit.ExitCode() != 3 || err != nil {
		t.Fatalf("ran = %v, err = %v", ran, err)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"r.txt": "partial\n"}) {
		t.Fatalf("the partial report is gone: %q", got)
	}
}

func TestRunAddsTheEnvironmentAndStreamsOutput(t *testing.T) {
	var out bytes.Buffer
	c := Command{Args: []string{"sh", "-c", `echo "$UMLV_TEST"`}, Env: []string{"UMLV_TEST=yes"}, Report: "r.txt"}
	if ran, _, err := through(t, context.Background(), t.TempDir(), c, &out); ran != nil || err != nil || !strings.Contains(out.String(), "yes") {
		t.Fatalf("out = %q, ran = %v, err = %v", out.String(), ran, err)
	}
}

func TestBeginNamesAMissingProgram(t *testing.T) {
	_, err := Command{Args: []string{"umlv-no-such-tool"}, Report: "r.txt"}.Begin(t.TempDir(), t.TempDir())
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) {
		t.Fatalf("err = %v", err)
	}
}

func TestBeginNamesAToolTheCommandsLanguageFoundMissing(t *testing.T) {
	// The program is there, and the package it would run is not: npx would offer to fetch one of that name.
	root := t.TempDir()
	write(t, root, map[string]string{"r.txt": "the run before\n"})
	_, err := Command{Args: []string{"sh", "-c", "echo ran > {report}"}, Report: "r.txt", Missing: "stryker"}.Begin(root, filepath.Join(t.TempDir(), "raw"))
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "stryker" {
		t.Fatalf("err = %v", err)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"r.txt": "the run before\n"}) {
		t.Fatalf("the report before is %q", got)
	}
}

func TestRunHandlesRelativeProgramPaths(t *testing.T) {
	root := t.TempDir()
	script := filepath.Join(root, "x.sh")
	if err := os.WriteFile(script, []byte("#!/bin/sh\necho ran > \"$1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	origCwd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	defer os.Chdir(origCwd)
	if err := os.Chdir(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	c := Command{Args: []string{"./x.sh", "{report}"}, Report: "report.txt"}
	if ran, _, err := through(t, context.Background(), root, c, &bytes.Buffer{}); ran != nil || err != nil {
		t.Fatalf("ran = %v, err = %v", ran, err)
	}
	if got := under(t, root)["report.txt"]; !strings.Contains(got, "ran") {
		t.Fatalf("report = %q", got)
	}
}

func TestBeginRefusesAnEmptyCommand(t *testing.T) {
	_, err := Command{Report: "r.txt"}.Begin(t.TempDir(), t.TempDir())
	if err == nil || err.Error() != "no coverage command" {
		t.Fatalf("err = %v", err)
	}
}

func TestBeginNamesAMissingScriptInTheRepo(t *testing.T) {
	_, err := Command{Args: []string{"./scripts/cov.sh"}, Report: "r.txt"}.Begin(t.TempDir(), t.TempDir())
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "./scripts/cov.sh" {
		t.Fatalf("err = %v", err)
	}
}

func TestBeginFailsWhenThereIsNowhereForTheRunToWrite(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// the folder the report goes in cannot be made: whether the command writes there itself or is told where
	for _, script := range []string{"echo ran", "echo ran > {report}"} {
		if _, err := (Command{Args: []string{"sh", "-c", script}, Report: "file/r.txt"}).Begin(root, t.TempDir()); err == nil {
			t.Fatalf("%s: began with no place for the report", script)
		}
	}
	// and umlv's own folder cannot be made, for a command that is told where
	told := Command{Args: []string{"sh", "-c", "echo ran > {report}"}, Report: "r.txt"}
	if _, err := told.Begin(root, filepath.Join(root, "file", "raw")); err == nil {
		t.Fatal("began with no folder for the run")
	}
	if _, err := told.Begin(root, filepath.Join(root, "file")); err == nil {
		t.Fatal("began with a file for a scratch folder")
	}
}

func TestBeginFailsWhenTheStaleReportCannotBeRemoved(t *testing.T) {
	root := t.TempDir()
	stuck := filepath.Join(root, "r.txt") // a folder with something in it
	if err := os.MkdirAll(filepath.Join(stuck, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (Command{Args: []string{"sh", "-c", "echo ran"}, Report: "r.txt"}).Begin(root, t.TempDir()); err == nil {
		t.Fatal("a stale report left in place must stop the run")
	}
}

func TestRunFillsInTheReportsFolderAndTakesAnAbsoluteReport(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	c := Command{Args: []string{"sh", "-c", "pwd > {reportdir}/where.txt; echo hi > {report}"}, Report: "cov/out.txt"}
	if ran, left, err := through(t, context.Background(), root, c, &bytes.Buffer{}); ran != nil || left != nil || err != nil {
		t.Fatal(ran, left, err)
	}
	if got := c.ReportIn(root); got != filepath.Join(root, "cov/out.txt") {
		t.Fatalf("report = %q", got)
	}
	for _, name := range []string{"cov/out.txt", "cov/where.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// an absolute report is used as it stands, though the command still runs in root
	c.Report = filepath.Join(elsewhere, "raw", "out.txt")
	if ran, left, err := through(t, context.Background(), root, c, &bytes.Buffer{}); ran != nil || left != nil || err != nil {
		t.Fatal(ran, left, err)
	}
	where, err := os.ReadFile(filepath.Join(elsewhere, "raw", "where.txt"))
	if got, _ := filepath.EvalSymlinks(strings.TrimSpace(string(where))); err != nil || got != mustEval(t, root) {
		t.Fatalf("ran in %q, err %v", where, err)
	}
	if c.ReportIn(root) != c.Report {
		t.Fatalf("report = %q", c.ReportIn(root))
	}
}

func mustEval(t *testing.T, path string) string {
	t.Helper()
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		t.Fatal(err)
	}
	return real
}

// within gives tests that are stopped d to end in, for the length of a test.
func within(t *testing.T, d time.Duration) {
	t.Helper()
	was := Teardown
	Teardown = d
	t.Cleanup(func() { Teardown = was })
}

// tells calls tell when the word is written to it.
type tells struct {
	word string
	tell func()
}

func (w *tells) Write(p []byte) (int, error) {
	if strings.Contains(string(p), w.word) {
		w.tell()
	}
	return len(p), nil
}

// clearingUp is tests that take a moment to clear up when they are told to
// end, by either signal, and leave tidy to show that they did. They say
// their process id and then the word begun, and told in the file of that
// name says how often they were told.
const clearingUp = `trap 'echo told >> told; sleep 0.2; echo tidy > tidy; kill $worker; exit 3' INT TERM; sleep 5 & worker=$!; echo "pid $$"; echo "beg""un"; wait`

func TestAStopTheTestsHaveNotHeardOfIsPassedOnToThem(t *testing.T) {
	// a kill of umlv alone: the tests would run on, or be killed with nothing cleared up
	within(t, 10*time.Second)
	root := t.TempDir()
	ctx, cancel := context.WithCancelCause(context.Background())
	heard := &tells{word: "begun", tell: func() { cancel(PassOn{syscall.SIGTERM}) }}
	a, _ := begin(t, root, Command{Args: []string{"sh", "-c", clearingUp}, Report: "r.txt"})
	began := time.Now()
	err := a.Run(ctx, heard)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || time.Since(began) > 5*time.Second {
		t.Errorf("returned %v after %v; want the tests' own exit, soon", err, time.Since(began))
	}
	if got := under(t, root); got["tidy"] != "tidy\n" || got["told"] != "told\n" {
		t.Errorf("the tests left %q; want them told once, and tidy", got)
	}
	if said := (PassOn{syscall.SIGTERM}).Error(); said != "stopped by terminated" {
		t.Errorf("the cause says %q", said)
	}
}

func TestTestsThatDoNotEndWhenStoppedAreKilledInTheEnd(t *testing.T) {
	within(t, 200*time.Millisecond)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	began := time.Now()
	a, _ := begin(t, t.TempDir(), Command{Args: []string{"sleep", "30"}, Report: "r.txt"})
	var exit *exec.ExitError
	err := a.Run(ctx, &bytes.Buffer{})
	if took := time.Since(began); !errors.As(err, &exit) || exit.Exited() || took < 200*time.Millisecond || took > 10*time.Second {
		t.Errorf("tests that do not end returned %v after %v; want them killed, and not before they had their time", err, took)
	}
	// nor is a stop that came before the tests began any reason to run them
	if err := a.Run(ctx, &bytes.Buffer{}); !errors.Is(err, context.Canceled) {
		t.Errorf("run after the stop: %v", err)
	}
}

func TestARunDoesNotWaitLongForWhatItsCommandLeftRunning(t *testing.T) {
	// tests start workers, and a worker that outlives them holds their output open
	within(t, 200*time.Millisecond)
	root := t.TempDir()
	a, _ := begin(t, root, Command{Args: []string{"sh", "-c", `sleep 8 & echo new > "$0"`, "{report}"}, Report: "r.txt"})
	began := time.Now()
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil || time.Since(began) > 6*time.Second {
		t.Errorf("tests that ended well with a worker left running: %v after %v; want them to have ended well, soon", err, time.Since(began))
	}
	if left, err := a.Place(); left != nil || err != nil || under(t, root)["r.txt"] != "new\n" {
		t.Errorf("their report: %v, %v, %q", left, err, under(t, root))
	}
	// and stopped, the same
	ctx, cancel := context.WithCancel(context.Background())
	a, _ = begin(t, root, Command{Args: []string{"sh", "-c", `sleep 8 & echo "beg""un"; wait`}, Report: "r.txt"})
	began = time.Now()
	if err := a.Run(ctx, &tells{word: "begun", tell: cancel}); err == nil || time.Since(began) > 6*time.Second {
		t.Errorf("stopped with a worker left running: %v after %v; want an error soon after the stop", err, time.Since(began))
	}
}

// gathers is a command that leaves its results in a file of its own, and
// has its report gathered of that when it wrote the file anew: the file's
// words, and how the tool ended. called counts the gatherings.
func gathers(script string, called *int) Command {
	return Command{Args: []string{"sh", "-c", script}, Report: ".umlv/raw/r.txt", Gather: func(dir string) func(string, bool) error {
		before, _ := os.ReadFile(filepath.Join(dir, "left.txt"))
		return func(report string, failed bool) error {
			*called++
			left, err := os.ReadFile(filepath.Join(dir, "left.txt"))
			switch {
			case err != nil:
				return errors.New("the tool left nothing")
			case string(left) == string(before):
				return nil // what is there is of an earlier run
			}
			return os.WriteFile(report, fmt.Appendf(nil, "gathered (failed %v): %s", failed, left), 0o644)
		}
	}}
}

func TestAToolThatWritesNoOneReportHasItGatheredWhenItEndedWell(t *testing.T) {
	root, called := t.TempDir(), 0
	write(t, root, map[string]string{".umlv/raw/r.txt": "the run before\n"})
	a, scratch := begin(t, root, gathers("echo found > left.txt", &called))
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil || called != 1 {
		t.Fatalf("err = %v, gathered %d times", err, called)
	}
	// it is gathered in the run's own folder: the report before it is whole until the run is placed
	if got := under(t, root)[".umlv/raw/r.txt"]; got != "the run before\n" || !strings.HasPrefix(a.Fresh(), scratch) {
		t.Fatalf("before placing: the report is %q, and the fresh one at %q", got, a.Fresh())
	}
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	want := map[string]string{".umlv/raw/r.txt": "gathered (failed false): found\n", "left.txt": "found\n"}
	if got := under(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("after placing: %q", got)
	}
}

func TestAToolThatEndedBadlyIsGatheredOfOnlyWhatItLeftOfThisRun(t *testing.T) {
	// What gathers is told how the tool ended, and sees what was there
	// before: a tool that fails before it has written anything has left
	// what an earlier run did, and a report of that would pass for one of
	// this run.
	root, called := t.TempDir(), 0
	write(t, root, map[string]string{".umlv/raw/r.txt": "the run before\n", "left.txt": "of an earlier run\n"})
	ran, _, err := through(t, context.Background(), root, gathers("exit 1", &called), &bytes.Buffer{})
	var exit *exec.ExitError
	if !errors.As(ran, &exit) || err != nil || called != 1 {
		t.Fatalf("ran = %v, err = %v, gathered %d times", ran, err, called)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"left.txt": "of an earlier run\n"}) {
		t.Fatalf("a run that failed left %q", got)
	}
	// one that wrote its results and then ended badly, as a tool does whose own threshold the run is under, has them gathered
	ran, _, err = through(t, context.Background(), root, gathers("echo fresh > left.txt; exit 1", &called), &bytes.Buffer{})
	want := map[string]string{".umlv/raw/r.txt": "gathered (failed true): fresh\n", "left.txt": "fresh\n"}
	if got := under(t, root); !errors.As(ran, &exit) || err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("ran = %v, err = %v, and it left %q", ran, err, got)
	}
	called = 0

	// a tool that ended as it was being stopped ended of the stop, with a clean exit or a bad one: what it
	// had written by then is of half a run
	for _, exit := range []string{"exit 0", "exit 3"} {
		ctx, stop := context.WithCancel(context.Background())
		root = t.TempDir()
		a, _ := begin(t, root, gathers("echo half > left.txt; while [ ! -e go ]; do sleep 0.01; done; "+exit, &called))
		ended := make(chan error, 1)
		go func() { ended <- a.Run(ctx, &bytes.Buffer{}) }()
		for deadline := time.Now().Add(10 * time.Second); under(t, root)["left.txt"] == ""; {
			if time.Now().After(deadline) {
				t.Fatal("the tool did not start")
			}
			time.Sleep(5 * time.Millisecond)
		}
		stop()
		write(t, root, map[string]string{"go": "now\n"})
		if err := <-ended; err == nil || called != 0 || a.Fresh() != "" {
			t.Fatalf("a stopped run that ended with %s: err = %v, gathered %d times, a report at %q", exit, err, called, a.Fresh())
		}
	}
}

func TestWhatCannotBeGatheredIsSaidAndLeavesNoReport(t *testing.T) {
	root, called := t.TempDir(), 0
	write(t, root, map[string]string{".umlv/raw/r.txt": "the run before\n"})
	c := gathers("true", &called)
	whole := c.Gather
	c.Gather = func(dir string) func(string, bool) error {
		gather := whole(dir)
		return func(report string, failed bool) error {
			os.WriteFile(report, []byte("half"), 0o644)
			return gather(report, failed)
		}
	}
	a, _ := begin(t, root, c)
	err := a.Run(context.Background(), &bytes.Buffer{})
	var lost *GatherError
	if !errors.As(err, &lost) || err.Error() != "the tool left nothing" || called != 1 || !a.Lost() {
		t.Fatalf("err = %v, gathered %d times, lost %v", err, called, a.Lost())
	}
	// the tool ran to its end, so the run is placed: and it wrote no report, so the one before goes
	if a.Fresh() != "" {
		t.Fatalf("half a report was kept at %q", a.Fresh())
	}
	if left, err := a.Place(); left != nil || err != nil {
		t.Fatal(left, err)
	}
	if got := under(t, root); len(got) != 0 {
		t.Fatalf("after placing: %q", got)
	}
}

func TestAToolThatLeftSomethingRunningHasItsReportGatheredAllTheSame(t *testing.T) {
	// a worker that outlives the tool holds its output open; the tool ended well, and so is gathered of
	within(t, 200*time.Millisecond)
	root, called := t.TempDir(), 0
	a, _ := begin(t, root, gathers("sleep 8 & echo found > left.txt", &called))
	began := time.Now()
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil || called != 1 || time.Since(began) > 6*time.Second {
		t.Fatalf("err = %v, gathered %d times, after %v", err, called, time.Since(began))
	}
	if a.Lost() {
		t.Fatal("a run that was gathered counts as one that could not be")
	}
	if left, err := a.Place(); left != nil || err != nil || under(t, root)[".umlv/raw/r.txt"] != "gathered (failed false): found\n" {
		t.Fatalf("the report: %v, %v, %q", left, err, under(t, root))
	}
}

func TestOneWritingOfAFileIsToldFromAnotherByItsTimeAndLength(t *testing.T) {
	file := filepath.Join(t.TempDir(), "stats.json")
	none := WritingOf(file)
	if !none.Is(Writing{}) || !none.Is(WritingOf(file+".other")) {
		t.Fatal("a file that is not there is not the zero writing")
	}
	at := time.Date(2026, 9, 30, 20, 0, 0, 0, time.UTC)
	set := func(text string, at time.Time) Writing {
		t.Helper()
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
		return WritingOf(file)
	}
	first := set("one", at)
	if first.Is(none) || !first.Is(WritingOf(file)) || !first.Is(set("one", at.In(time.FixedZone("east", 3600)))) {
		t.Fatal("the same writing is not told as the same")
	}
	if first.Is(set("two", at.Add(time.Second))) {
		t.Fatal("a later writing of the same length is told as the same")
	}
	if first.Is(set("three", at)) {
		t.Fatal("a writing of another length at the same time is told as the same")
	}
	// written since: there, and another writing than the one before
	if now := WritingOf(file); !now.Since(first) || !now.Since(none) || now.Since(now) {
		t.Fatal("a file written anew is not told as written since")
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if WritingOf(file).Since(first) || none.Since(none) {
		t.Fatal("a file that is gone is told as written since")
	}
}

func TestAToolThatCouldNotBeStartedHasNothingGatheredOfIt(t *testing.T) {
	// what is in its folder is of an earlier run, and the report of that one stays
	root, called := t.TempDir(), 0
	write(t, root, map[string]string{"tool.sh": "#!/bin/sh\necho found > left.txt\n", "left.txt": "of the run before\n"})
	c := gathers("", &called)
	c.Args = []string{"./tool.sh"} // there, and not a program: it has no leave to run
	a, _ := begin(t, root, c)
	err := a.Run(context.Background(), &bytes.Buffer{})
	var exit *exec.ExitError
	var lost *GatherError
	if err == nil || errors.As(err, &exit) || errors.As(err, &lost) || called != 0 || a.Lost() {
		t.Fatalf("err = %v, gathered %d times", err, called)
	}
}

func TestAToolThatEndsWithItsVerdictEndedWell(t *testing.T) {
	// cargo-mutants ends with 2 when a mutant was missed: that is what it found, and no failure of the run
	root, called := t.TempDir(), 0
	c := gathers("echo found > left.txt; exit 2", &called)
	c.Verdict = []int{2, 3}
	a, _ := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil || called != 1 {
		t.Fatalf("err = %v, gathered %d times", err, called)
	}
	if _, err := a.Place(); err != nil {
		t.Fatal(err)
	}
	// what gathers the report is told the code as it is, a failure, and is to gather all the same
	if got := under(t, root)[".umlv/raw/r.txt"]; got != "gathered (failed true): found\n" {
		t.Fatalf("report = %q", got)
	}
	// with nothing gathered the tool found nothing, and its code is of a failure: a usage error can have the same one
	called = 0
	c = gathers("exit 2", &called)
	c.Verdict = []int{2, 3}
	a, _ = begin(t, root, c)
	var code *exec.ExitError
	if err := a.Run(context.Background(), &bytes.Buffer{}); !errors.As(err, &code) || code.ExitCode() != 2 || called != 1 {
		t.Fatalf("with no report: err = %v, gathered %d times", err, called)
	}
	a.Drop()
	// any other code is a failure still, and one that is told where to write is no different
	c = Command{Args: []string{"sh", "-c", "echo report > {report}; exit $CODE"}, Report: ".umlv/raw/r.txt", Verdict: []int{2, 3}}
	for code, fine := range map[string]bool{"0": true, "2": true, "3": true, "1": false, "4": false, "23": false} {
		c.Env = []string{"CODE=" + code}
		a, _ := begin(t, root, c)
		err := a.Run(context.Background(), &bytes.Buffer{})
		var exit *exec.ExitError
		if failed := errors.As(err, &exit); failed == fine || (err != nil) == fine {
			t.Errorf("exit %s: err = %v, want it to have ended well: %v", code, err, fine)
		}
		a.Drop()
	}
	// and one that writes no report has not ended well, whatever its code
	c = Command{Args: []string{"sh", "-c", "exit 3"}, Report: ".umlv/raw/r.txt", Verdict: []int{2, 3}}
	a, _ = begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); !errors.As(err, &code) || code.ExitCode() != 3 {
		t.Fatalf("with no report written: err = %v", err)
	}
	a.Drop()
}

func TestACommandIsAskedWhetherItCanBeRunBeforeItIs(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{".umlv/raw/r.txt": "of the run before\n"})
	asked, unfit := "", errors.New("the tool is too old")
	c := Command{Args: []string{"sh", "-c", "echo ran > ran.txt; echo new > {report}"}, Report: ".umlv/raw/r.txt", Ready: func(dir string) error {
		asked = dir
		return unfit
	}}
	// what is against the run is why it does not begin: nothing is run, and the report before it stays
	if a, err := c.Begin(root, filepath.Join(t.TempDir(), "raw")); a != nil || err != unfit || asked != root {
		t.Fatalf("begin = %v, %v, asked of %q", a, err, asked)
	}
	if got := under(t, root); len(got) != 1 || got[".umlv/raw/r.txt"] != "of the run before\n" {
		t.Fatalf("left = %v", got)
	}
	// a program that is not there is said first, and the command is not asked of it
	asked = ""
	c.Args[0] = "no-such-program-at-all"
	var missing *facts.MissingToolError
	if _, err := c.Begin(root, filepath.Join(t.TempDir(), "raw")); !errors.As(err, &missing) || asked != "" {
		t.Fatalf("with no program: %v, asked of %q", err, asked)
	}
	// with nothing against it, it runs as any other
	c.Args[0] = "sh"
	c.Ready = func(string) error { return nil }
	a, _ := begin(t, root, c)
	if err := a.Run(context.Background(), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Place(); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root); got[".umlv/raw/r.txt"] != "new\n" || got["ran.txt"] != "ran\n" {
		t.Fatalf("after the run: %v", got)
	}
}
