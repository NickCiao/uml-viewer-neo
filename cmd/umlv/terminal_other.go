//go:build !unix

package main

// atTerminal is whether a Ctrl-C reaches what umlv started when it reaches
// umlv. It does where a console gives it to every program in it, which is
// also the one way a program there is told to stop.
func atTerminal() bool { return true }
