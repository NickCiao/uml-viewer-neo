package metrics

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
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

func TestRunWritesTheReportBesideItsPlaceAndPlaceMovesItThere(t *testing.T) {
	// Tests take minutes and can write their report in steps. Whoever reads
	// the report meanwhile, as a served page does, is to find the one
	// before it, whole, until the run has ended.
	root := t.TempDir()
	write(t, root, map[string]string{".umlv/raw/out.txt": "the run before\n", ".umlv/raw/other.txt": "another source's\n"})
	c := Command{Args: []string{"sh", "-c", "echo hi > {report}"}, Report: ".umlv/raw/out.txt"}
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := c.FreshIn(root); got != filepath.Join(root, ".umlv/raw/out.txt.new/out.txt") {
		t.Fatalf("the run wrote to %q", got)
	}
	want := map[string]string{".umlv/raw/out.txt": "the run before\n", ".umlv/raw/other.txt": "another source's\n", ".umlv/raw/out.txt.new/out.txt": "hi\n"}
	if got := under(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("after the run: %q", got)
	}
	if err := c.Place(root); err != nil {
		t.Fatal(err)
	}
	// the new report over the old, and nothing left of the run's own folder
	want = map[string]string{".umlv/raw/out.txt": "hi\n", ".umlv/raw/other.txt": "another source's\n"}
	if got := under(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("after placing: %q", got)
	}
	if _, err := os.Stat(filepath.Join(root, ".umlv/raw/out.txt.new")); err == nil {
		t.Fatal("the run's own folder is still there")
	}
}

func TestARunFindsNothingOfTheRunBeforeInItsOwnFolder(t *testing.T) {
	// a run that was killed leaves its folder; the next is not to pass its report off as its own
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt.new/out.txt": "half a report\n", "cov/out.txt.new/more/left.txt": "left\n"})
	c := Command{Args: []string{"sh", "-c", ": {report}"}, Report: "cov/out.txt"}
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root); len(got) != 0 {
		t.Fatalf("after a run that wrote nothing: %q", got)
	}
}

func TestPlaceRemovesTheReportBeforeWhenTheRunWroteNone(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt": "the run before\n"})
	c := Command{Args: []string{"sh", "-c", ": {report}"}, Report: "cov/out.txt"}
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"cov/out.txt": "the run before\n"}) {
		t.Fatalf("after the run: %q", got)
	}
	// a stale report would pass for a fresh one
	if err := c.Place(root); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root); len(got) != 0 {
		t.Fatalf("after placing: %q", got)
	}
	// and with none before either, there is nothing to do
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := c.Place(root); err != nil || len(under(t, root)) != 0 {
		t.Fatalf("with no report at all: %v, %q", err, under(t, root))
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
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if got := under(t, root)["coverage/final.json"]; got != "old\n" {
		t.Fatalf("the report during the run: %q", got)
	}
	if err := c.Place(root); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"coverage/final.json": "new\n", "coverage/index.html": "page\n", "coverage/html/a.html": "a\n", "coverage/html/deep/b.html": "b\n",
		"coverage/html/kept.css": "theirs\n", "coverage/notes.txt": "theirs\n",
	}
	if got := under(t, root); !reflect.DeepEqual(got, want) {
		t.Fatalf("after placing: %q", got)
	}
}

func TestPlaceSaysWhenTheReportCannotBeMoved(t *testing.T) {
	root := t.TempDir()
	c := Command{Args: []string{"sh", "-c", "echo new > {report}; echo page > {reportdir}/page"}, Report: "cov/out.txt"}
	for _, inTheWay := range []string{"cov/out.txt/inside", "cov/page/inside"} { // a folder where a file is to go
		write(t, root, map[string]string{inTheWay: ""})
		if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
			t.Fatal(err)
		}
		if err := c.Place(root); err == nil {
			t.Errorf("with %s in the way, Place said nothing", inTheWay)
		}
		// the folder of the run is cleared away all the same
		if _, err := os.Stat(filepath.Join(root, "cov/out.txt.new")); err == nil {
			t.Errorf("with %s in the way, the run's own folder is still there", inTheWay)
		}
		os.RemoveAll(filepath.Join(root, "cov"))
	}
}

func TestDropClearsAwayWhatAStoppedRunWroteAndKeepsTheReportBefore(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{"cov/out.txt": "the run before\n"})
	c := Command{Args: []string{"sh", "-c", "echo half > {report}; exit 1"}, Report: "cov/out.txt"}
	Run(context.Background(), root, c, &bytes.Buffer{})
	c.Drop(root)
	if got := under(t, root); !reflect.DeepEqual(got, map[string]string{"cov/out.txt": "the run before\n"}) {
		t.Fatalf("after dropping: %q", got)
	}
}

func TestACommandThatIsNotToldWhereWritesToTheReportsPlace(t *testing.T) {
	// make cover, say, with the report where the makefile puts it: there is no telling it another place
	root := t.TempDir()
	write(t, root, map[string]string{"build/cover.out": "the run before\n", "build/cover.out.new": "theirs\n"})
	c := Command{Args: []string{"sh", "-c", "echo hi > build/cover.out"}, Report: "build/cover.out"}
	if got := c.FreshIn(root); got != c.ReportIn(root) {
		t.Fatalf("the run is to write to %q", got)
	}
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	// placing and dropping leave things as the tool left them, a file that only looks like a run's folder included
	want := map[string]string{"build/cover.out": "hi\n", "build/cover.out.new": "theirs\n"}
	if err := c.Place(root); err != nil || !reflect.DeepEqual(under(t, root), want) {
		t.Fatalf("after placing: %v, %q", err, under(t, root))
	}
	if c.Drop(root); !reflect.DeepEqual(under(t, root), want) {
		t.Fatalf("after dropping: %q", under(t, root))
	}
}

func TestRunRemovesAStaleReportFirst(t *testing.T) {
	root := t.TempDir()
	report := filepath.Join(root, ".umlv/raw/out.txt")
	if err := os.MkdirAll(filepath.Dir(report), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(report, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), root, Command{Args: []string{"true"}, Report: ".umlv/raw/out.txt"}, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(report); err == nil {
		t.Fatal("a stale report would pass for a fresh one")
	}
}

func TestRunReturnsTheExitErrorAndKeepsWhatWasWritten(t *testing.T) {
	root := t.TempDir()
	c := Command{Args: []string{"sh", "-c", "echo partial > {report}; exit 3"}, Report: "r.txt"}
	err := Run(context.Background(), root, c, &bytes.Buffer{})
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Fatalf("err = %v", err)
	}
	if err := c.Place(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "r.txt")); err != nil {
		t.Fatal("the partial report is gone")
	}
}

func TestRunAddsTheEnvironmentAndStreamsOutput(t *testing.T) {
	var out bytes.Buffer
	c := Command{Args: []string{"sh", "-c", `echo "$UMLV_TEST"`}, Env: []string{"UMLV_TEST=yes"}, Report: "r.txt"}
	if err := Run(context.Background(), t.TempDir(), c, &out); err != nil || !strings.Contains(out.String(), "yes") {
		t.Fatalf("out = %q, err = %v", out.String(), err)
	}
}

func TestRunNamesAMissingProgram(t *testing.T) {
	err := Run(context.Background(), t.TempDir(), Command{Args: []string{"umlv-no-such-tool"}, Report: "r.txt"}, &bytes.Buffer{})
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) {
		t.Fatalf("err = %v", err)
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
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatalf("err = %v", err)
	}
	b, err := os.ReadFile(c.FreshIn(root))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "ran") {
		t.Fatalf("report = %q", b)
	}
}

func TestRunRefusesAnEmptyCommand(t *testing.T) {
	err := Run(context.Background(), t.TempDir(), Command{Report: "r.txt"}, &bytes.Buffer{})
	if err == nil || err.Error() != "no coverage command" {
		t.Fatalf("err = %v", err)
	}
}

func TestRunNamesAMissingScriptInTheRepo(t *testing.T) {
	err := Run(context.Background(), t.TempDir(), Command{Args: []string{"./scripts/cov.sh"}, Report: "r.txt"}, &bytes.Buffer{})
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "./scripts/cov.sh" {
		t.Fatalf("err = %v", err)
	}
}

func TestRunFailsWhenTheReportFolderCannotBeMade(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "file"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Run(context.Background(), root, Command{Args: []string{"sh", "-c", "echo ran"}, Report: "file/r.txt"}, &out)
	if err == nil || out.Len() != 0 {
		t.Fatalf("err = %v, out = %q: the command must not run without a place for its report", err, out.String())
	}
}

func TestRunFailsWhenTheStaleReportCannotBeRemoved(t *testing.T) {
	root := t.TempDir()
	stuck := filepath.Join(root, "r.txt") // a folder with something in it
	if err := os.MkdirAll(filepath.Join(stuck, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	err := Run(context.Background(), root, Command{Args: []string{"sh", "-c", "echo ran"}, Report: "r.txt"}, &out)
	if err == nil || out.Len() != 0 {
		t.Fatalf("err = %v, out = %q: a stale report left in place must stop the run", err, out.String())
	}
}

func TestRunFillsInTheReportsFolderAndTakesAnAbsoluteReport(t *testing.T) {
	root, elsewhere := t.TempDir(), t.TempDir()
	c := Command{Args: []string{"sh", "-c", "pwd > {reportdir}/where.txt; echo hi > {report}"}, Report: "cov/out.txt"}
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := c.Place(root); err != nil {
		t.Fatal(err)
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
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if err := c.Place(root); err != nil {
		t.Fatal(err)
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

func TestRunStopsTheToolWhenItIsToldTo(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	began := time.Now()
	err := Run(ctx, t.TempDir(), Command{Args: []string{"sleep", "30"}, Report: "r.txt"}, &bytes.Buffer{})
	if err == nil || time.Since(began) > 10*time.Second {
		t.Errorf("a tool told to stop after 50 ms returned %v after %v; want an error at once", err, time.Since(began))
	}
}
