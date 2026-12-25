//go:build unix

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
		how      string
		by       syscall.Signal
		terminal bool // umlv runs at the front of one, where a Ctrl-C is typed
	}{
		{"a Ctrl-C at the terminal, which the tests hear as well", syscall.SIGINT, true},
		{"the signal of a Ctrl-C sent to umlv alone, which umlv passes on", syscall.SIGINT, false},
		{"a kill of umlv alone, which umlv passes on", syscall.SIGTERM, true},
	} {
		at(t, c.terminal)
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
		if c.terminal && c.by == syscall.SIGINT { // as the terminal sends it: to all at its front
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

func TestUmlvIsStoppedByACtrlCAndByAKillAndKnowsWhichItIsToPassOn(t *testing.T) {
	unstopped(t)
	for _, c := range []struct {
		by       syscall.Signal
		terminal bool
		cause    error
	}{
		{syscall.SIGINT, true, context.Canceled}, // typed at the terminal: the tests have had it
		{syscall.SIGINT, false, metrics.PassOn{Signal: syscall.SIGINT}},
		{syscall.SIGTERM, true, metrics.PassOn{Signal: syscall.SIGTERM}},
		{syscall.SIGTERM, false, metrics.PassOn{Signal: syscall.SIGTERM}},
	} {
		at(t, c.terminal)
		ctx, stop := stoppable()
		if err := syscall.Kill(os.Getpid(), c.by); err != nil {
			t.Fatal(err)
		}
		select {
		case <-ctx.Done():
		case <-time.After(10 * time.Second):
			t.Fatalf("%v did not stop umlv", c.by)
		}
		if got := context.Cause(ctx); got != c.cause {
			t.Errorf("stopped by %v, at a terminal %v, the cause is %v; want %v", c.by, c.terminal, got, c.cause)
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

func TestAMutationToolStoppedHalfWayLeavesTheReportBeforeItAsItWas(t *testing.T) {
	// A mutation tool runs for far longer than tests do, so a stop is the likelier for it.
	unstopped(t)
	patiently(t)
	for _, c := range []struct {
		how string
		by  syscall.Signal
	}{
		{"the signal of a Ctrl-C", syscall.SIGINT},
		{"a kill", syscall.SIGTERM},
	} {
		at(t, false) // umlv alone is told, and passes it on
		dir := copyShop(t)
		gremlins(t, writes(t))
		scan(t, dir, "--mutate")
		kept := func() (texts [2]string) {
			for i, name := range []string{".umlv/raw/go.mutants.json", ".umlv/raw/go.mutated.json"} {
				text, err := os.ReadFile(filepath.Join(dir, name))
				if err != nil {
					t.Fatal(err)
				}
				texts[i] = string(text)
			}
			return texts
		}
		was := kept()
		// a tool that has written the start of its report when it is told to end
		notes := t.TempDir()
		gremlins(t, fmt.Sprintf(`cd %q; trap 'echo told >> told; kill $worker; exit 3' INT TERM; sleep 5 & worker=$!; echo half > "$3"; wait`, notes))
		type said struct {
			code        int
			out, errOut string
		}
		ended := make(chan said, 1)
		go func() {
			code, out, errOut, _ := umlv(t, "--mutate", "--no-open", dir)
			ended <- said{code, out, errOut}
		}()
		eventually(t, "the mutation tool writes the start of its report", func() bool {
			half, _ := filepath.Glob(filepath.Join(dir, ".umlv/running/run-*/go.mutants.json"))
			return len(half) == 1
		})
		if err := syscall.Kill(os.Getpid(), c.by); err != nil {
			t.Fatal(err)
		}
		run := <-ended
		// umlv ends as a program does that was stopped, having said no more than that it ran the tool
		if run.code != 130 || run.out != "" || run.errOut != runsGremlins {
			t.Errorf("stopped by %s: exit %d, said %q and %q", c.how, run.code, run.out, run.errOut)
		}
		if told, _ := os.ReadFile(filepath.Join(notes, "told")); string(told) != "told\n" {
			t.Errorf("stopped by %s: the mutation tool was told %q", c.how, told)
		}
		// nothing is left of the run, and nothing is lost of the one before
		if !cleared(dir) {
			t.Errorf("stopped by %s: the folder the mutation tool wrote in is still there", c.how)
		}
		if got := kept(); got != was {
			t.Errorf("stopped by %s: the report and what is kept of its run have changed: %q, was %q", c.how, got, was)
		}
		if out, errOut, p := scan(t, dir); !strings.Contains(out, "mutants: 1 red, 0 amber, 1 green, 0 unlit") || errOut != "" || !p.Mutation.StaleKnown || p.Mutation.Stale != nil {
			t.Errorf("the run after: summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
		}
	}
}

// at says whether umlv runs at the front of a terminal, for the length of a
// test: the tests themselves may run at one or at none.
func at(t *testing.T, terminal bool) {
	t.Helper()
	was := atFront
	atFront = func() bool { return terminal }
	t.Cleanup(func() { atFront = was })
}

func TestToldToStopASecondTimeUmlvEndsAtOnce(t *testing.T) {
	// Tests that will not end keep umlv for ten seconds. Whoever cannot wait
	// says so again, and umlv ends of it as any program does. This umlv is a
	// program of its own, for it is to die.
	dir := copyShop(t)
	slowly(t, dir, `trap '' INT TERM; echo half > "$0"; sleep 30`)
	itself := exec.Command(os.Args[0], "--metrics", "--no-open", dir)
	itself.Env = append(os.Environ(), asItself+"=1")
	itself.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // with its tests, and apart from these
	if err := itself.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Kill(-itself.Process.Pid, syscall.SIGKILL) }) // its tests too, which heed nothing else
	ended := make(chan error, 1)
	go func() { ended <- itself.Wait() }()
	eventually(t, "the tests write the start of their report", func() bool { return staged(dir) != "" })

	itself.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-ended:
		t.Fatalf("told to stop once, umlv did not wait for its tests: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	itself.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-ended:
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.Exited() {
			t.Errorf("told to stop a second time, umlv ended with %v; want it ended by the signal", err)
		}
	case <-time.After(5 * time.Second):
		t.Error("told to stop a second time, umlv went on waiting for its tests")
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
