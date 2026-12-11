package metrics

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"uml-viewer-neo/internal/facts"
)

func TestRunWritesTheReportWhereTheCommandIsTold(t *testing.T) {
	root := t.TempDir()
	c := Command{Args: []string{"sh", "-c", "echo hi > {report}"}, Report: ".umlv/raw/out.txt"}
	if err := Run(context.Background(), root, c, &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(root, ".umlv/raw/out.txt")); string(b) != "hi\n" {
		t.Fatalf("report = %q", b)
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
	b, err := os.ReadFile(filepath.Join(root, "report.txt"))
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
