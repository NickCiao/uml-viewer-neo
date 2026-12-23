//go:build unix

package metrics

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestTestsThatAreStoppedAreLeftToClearUpAfterThemselves(t *testing.T) {
	// A Ctrl-C at a terminal reaches the tests as it reaches umlv. They are
	// not killed for it: a database to drop, a container to stop.
	within(t, 10*time.Second)
	root := t.TempDir()
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	heard := &tells{word: "begun", tell: func() {
		var pid int
		fmt.Sscanf(out.String(), "pid %d", &pid)
		syscall.Kill(pid, syscall.SIGINT) // as the terminal does
		cancel()
	}}
	a, _ := begin(t, root, Command{Args: []string{"sh", "-c", clearingUp}, Report: "r.txt"})
	began := time.Now()
	err := a.Run(ctx, io.MultiWriter(&out, heard))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 3 || time.Since(began) > 5*time.Second {
		t.Errorf("returned %v after %v; want the tests' own exit, soon", err, time.Since(began))
	}
	// and umlv did not tell them a second time: many tests take that to mean now, tidy or not
	if got := under(t, root); got["tidy"] != "tidy\n" || got["told"] != "told\n" {
		t.Errorf("the tests left %q; want them told once, and tidy", got)
	}
}
