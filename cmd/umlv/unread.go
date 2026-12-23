package main

import (
	"fmt"
	"io"
	"slices"

	"uml-viewer-neo/internal/facts"
)

// A scanner cannot read every file as code: one may have a mistake in it,
// half typed or left from a merge. None of its functions is on the page
// then, and the ones that are would pass for all its module has. So the
// module is not graded, nor any folder it is in, and umlv says which file
// it was.

// unread is the files on the page that could not be read as code, each
// with why, in the order of their names.
func unread(scan facts.Scan) []string {
	var files []string
	for _, m := range scan.Modules {
		for _, u := range m.Unread {
			files = append(files, u.File+because(u))
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// because is why a file could not be read, in brackets: the line its
// scanner stopped on, when it gives one, and what it says is wrong there.
func because(u facts.Unread) string {
	switch {
	case u.Line > 0 && u.Why != "":
		return fmt.Sprintf(" (line %d: %s)", u.Line, u.Why)
	case u.Line > 0:
		return fmt.Sprintf(" (line %d)", u.Line)
	case u.Why != "":
		return " (" + u.Why + ")"
	}
	return ""
}

// sayUnread warns of the files that could not be read as code, and of what
// that leaves out.
func sayUnread(files []string, stderr io.Writer) {
	if len(files) == 0 {
		return
	}
	what, their, them := "files", "their", "them"
	if len(files) == 1 {
		what, their, them = "file", "its", "it"
	}
	fmt.Fprintf(stderr, "umlv: %d %s could not be read as code, so %s functions are not on the page and what holds %s has no grade: %s.\n",
		len(files), what, their, them, aFew(files))
}
