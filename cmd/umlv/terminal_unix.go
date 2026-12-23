//go:build unix

package main

import (
	"os"

	"golang.org/x/sys/unix"
)

// atTerminal is whether umlv runs at the front of a terminal: where a
// Ctrl-C typed there goes to umlv and to all that umlv started alike.
func atTerminal() bool {
	tty, err := os.Open("/dev/tty")
	if err != nil {
		return false // no terminal is umlv's
	}
	defer tty.Close()
	front, err := unix.IoctlGetInt(int(tty.Fd()), unix.TIOCGPGRP)
	return err == nil && front == unix.Getpgrp()
}
