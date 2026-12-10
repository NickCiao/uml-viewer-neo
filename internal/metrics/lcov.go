package metrics

import (
	"bufio"
	"bytes"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
)

// ReadLCOV reads an lcov report: one unit per line, without columns. Files
// are named by their path from root, the folder the tests ran in; those
// outside it, a dependency's sources, are left out.
//
// Some reports count a line as run unless code that never ran covers the
// whole of it: Node's do. The line a function is declared on, and the one
// it closes on, then read as run once the file is loaded. byFunction says
// this is such a report. A line where functions start then counts once
// for each of them, called or not, in place of the line itself; those
// units are marked as calls, which tells FunctionCoverage of a function
// that never ran.
func ReadLCOV(data []byte, root string, byFunction bool) (Coverage, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Coverage{}, err
	}
	r := &lcov{root: resolved(root), byFunction: byFunction, cov: Coverage{Files: map[string]bool{}}}
	r.endFile()
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		tag, value, _ := strings.Cut(strings.TrimSpace(lines.Text()), ":")
		r.record(tag, value)
	}
	r.endFile()
	if r.files == 0 {
		return Coverage{}, errors.New("lcov report: no SF: records in it")
	}
	return r.cov, lines.Err()
}

// lcov is a report being read. file is the one its records are now about,
// "" for one that is left out; lines are that file's, named the lines the
// functions by each name start on that are still to be told whether they
// ran, and ran what was told of those that start on each line.
type lcov struct {
	root       string
	byFunction bool
	cov        Coverage
	files      int
	file       string
	lines      []Unit
	named      map[string][]int
	ran        map[int][]bool
}

func (r *lcov) record(tag, value string) {
	switch tag {
	case "SF":
		r.endFile()
		r.files++
		if rel, inside := r.reported(value); inside {
			r.file, r.cov.Files[rel] = rel, true
		}
	case "FN":
		if line, name, ok := numbered(lastName(value)); ok {
			r.named[name] = append(r.named[name], line)
		}
	case "FNDA":
		r.told(value)
	case "DA":
		if u, ok := r.lineUnit(value); ok {
			r.lines = append(r.lines, u)
		}
	}
}

// lineUnit reads the "<line>,<times run>" of a DA record. A checksum may
// follow the count.
func (r *lcov) lineUnit(value string) (Unit, bool) {
	line, rest, ok := numbered(value)
	count, _, _ := strings.Cut(rest, ",")
	runs, err := strconv.ParseFloat(count, 64)
	if r.file == "" || !ok || err != nil {
		return Unit{}, false
	}
	return Unit{File: r.file, Line: line, Col: NoCol, Weight: 1, Hit: runs > 0}, true
}

// numbered splits "<number>,<rest>".
func numbered(value string) (n int, rest string, ok bool) {
	head, rest, _ := strings.Cut(value, ",")
	n, err := strconv.Atoi(head)
	return n, rest, err == nil
}

// lastName is an FN record without the line its function ends on, which
// newer reports put between the line it starts on and its name. A number
// with nothing after it is a name: a function can be called 404.
func lastName(value string) string {
	start, rest, _ := strings.Cut(value, ",")
	if _, name, ok := numbered(rest); ok && name != "" {
		return start + "," + name
	}
	return value
}

// told reads an FNDA record, "<times run>,<name>": it is about the first
// function by that name not yet told of, since two can share a name.
func (r *lcov) told(value string) {
	count, name, _ := strings.Cut(value, ",")
	waiting := r.named[name]
	runs, err := strconv.ParseFloat(count, 64)
	if len(waiting) == 0 || err != nil {
		return
	}
	line := waiting[0]
	r.named[name], r.ran[line] = waiting[1:], append(r.ran[line], runs > 0)
}

// endFile turns what was read of one file into units.
func (r *lcov) endFile() {
	for _, u := range r.lines {
		ran := r.ran[u.Line]
		if !r.byFunction || len(ran) == 0 {
			r.cov.Units = append(r.cov.Units, u)
			continue
		}
		for _, hit := range ran {
			u.Hit, u.Call = hit, true
			r.cov.Units = append(r.cov.Units, u)
		}
	}
	r.file, r.lines, r.named, r.ran = "", nil, map[string][]int{}, map[int][]bool{}
}

// reported is a file the report names, as a scan names it: by its path
// from root. A path that is not absolute is taken to start there already.
func (r *lcov) reported(file string) (string, bool) {
	if filepath.IsAbs(file) {
		rel, err := filepath.Rel(r.root, resolved(file))
		if err != nil {
			return "", false
		}
		file = rel
	}
	file = filepath.ToSlash(filepath.Clean(file))
	return file, file != ".." && !strings.HasPrefix(file, "../")
}

// resolved is the path with its symbolic links followed, so that a path a
// report names and the folder scanned compare equal.
func resolved(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return path
}
