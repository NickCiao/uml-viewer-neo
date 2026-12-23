//go:build unix

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"uml-viewer-neo/internal/metrics"
)

// The tests here send signals as a terminal and a kill do, and set what
// new files are kept from: none of which a Windows has.

func TestTestsStoppedHalfWayLeaveTheReportBeforeThemAsItWas(t *testing.T) {
	// The signals are real ones, sent to this process as they are to umlv.
	unstopped(t)
	patiently(t)
	for _, c := range []struct {
		how       string
		by        syscall.Signal
		testsHear bool
	}{
		{"a Ctrl-C at a terminal, which the tests hear as well", syscall.SIGINT, true},
		{"a kill of umlv alone, which umlv passes on", syscall.SIGTERM, false},
	} {
		dir := copyShop(t)
		tested(t, dir)
		was := kept(t, dir)
		// tests that take a moment to clear up after themselves when they are told to end
		notes := t.TempDir()
		slowly(t, dir, fmt.Sprintf(`cd %q; trap 'echo told >> told; sleep 0.2; echo tidy > tidy; kill $worker; exit 3' INT TERM; sleep 5 & worker=$!; echo $$ > pid; echo half > "$0"; wait`, notes))
		type said struct {
			code        int
			out, errOut string
		}
		ended := make(chan said, 1)
		go func() {
			code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
			ended <- said{code, out, errOut}
		}()
		eventually(t, "the tests write the start of their report", func() bool { return staged(dir) != "" })
		if c.testsHear {
			pid, _ := os.ReadFile(filepath.Join(notes, "pid"))
			var tests int
			fmt.Sscan(string(pid), &tests)
			syscall.Kill(tests, c.by)
		}
		if err := syscall.Kill(os.Getpid(), c.by); err != nil {
			t.Fatal(err)
		}
		run := <-ended
		// umlv ends as a program does that a Ctrl-C stopped, having said no more than that it ran the tests
		if run.code != 130 || run.out != "" || strings.Count(run.errOut, "umlv:") != 1 {
			t.Errorf("stopped by %s: exit %d, said %q and %q", c.how, run.code, run.out, run.errOut)
		}
		// the tests were told once, and had the time to clear up
		told, _ := os.ReadFile(filepath.Join(notes, "told"))
		if _, err := os.Stat(filepath.Join(notes, "tidy")); err != nil || string(told) != "told\n" {
			t.Errorf("stopped by %s: the tests were told %q, and tidy: %v", c.how, told, err)
		}
		// nothing is left of the run, and nothing is lost of the one before
		if !cleared(dir) {
			t.Errorf("stopped by %s: the folder the tests wrote in is still there", c.how)
		}
		if got := kept(t, dir); got != was {
			t.Errorf("stopped by %s: the report and what is kept of its run have changed: %q, was %q", c.how, got, was)
		}
		files(t, dir, map[string]string{".umlv/policy.toml": ""})
		code, out, errOut, _ := umlv(t, "--no-open", dir)
		if p := readPage(t, dir); code != 0 || !strings.Contains(out, "2 green, 0 unlit") || errOut != "" || !p.StaleKnown || p.Stale != nil {
			t.Errorf("the run after: exit %d, summary %q, stderr %q, stale %v known %v", code, out, errOut, p.Stale, p.StaleKnown)
		}
	}
}

func TestUmlvIsStoppedByACtrlCAndByAKillWhichItIsToPassOn(t *testing.T) {
	unstopped(t)
	for by, cause := range map[syscall.Signal]error{syscall.SIGINT: context.Canceled, syscall.SIGTERM: metrics.PassOn{Signal: syscall.SIGTERM}} {
		ctx, stop := stoppable()
		if err := syscall.Kill(os.Getpid(), by); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
			t.Fatalf("%v did not stop umlv", by)
		}
		if got := context.Cause(ctx); got != cause {
			t.Errorf("stopped by %v, the cause is %v; want %v", by, got, cause)
		}
		stop()
	}
	// and it is done with when umlv is, having heard nothing
	ctx, stop := stoppable()
	stop()
	if <-ctx.Done(); context.Cause(ctx) != context.Canceled {
		t.Errorf("ended by umlv itself, the cause is %v", context.Cause(ctx))
	}
}

func TestAFileIsKeptFromOthersWhereThePersonKeepsNewFilesFromThem(t *testing.T) {
	path := filepath.Join(t.TempDir(), "data.json")
	was := syscall.Umask(0o027)
	err := put(path, []byte("{}"))
	syscall.Umask(was)
	if st, statErr := os.Stat(path); err != nil || statErr != nil || st.Mode().Perm() != 0o640 {
		t.Errorf("written where new files are kept from others: %v, %v, %v; want it kept from them too", err, statErr, st.Mode())
	}
}
