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
// A report can name one file in more than one record: reports merged into
// one do. A line then counts once, and ran if any record says it ran; and
// so does a function.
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
	r := &lcov{root: resolved(root), byFunction: byFunction, of: map[string]*covered{}, named: map[string][]int{}, next: map[string]int{}}
	lines := bufio.NewScanner(bytes.NewReader(data))
	lines.Buffer(nil, 1<<24)
	for lines.Scan() {
		tag, value, _ := strings.Cut(strings.TrimSpace(lines.Text()), ":")
		r.record(tag, value)
	}
	if r.records == 0 {
		return Coverage{}, errors.New("lcov report: no SF: records in it")
	}
	return r.coverage(), lines.Err()
}

// lcov is a report being read: what it says of each file, and the files in
// the order it first names them. now is the file its records are about,
// nil for one that is left out. named are the lines the functions by each
// name start on in this record, and next how many by that name it has
// told of, since two can share a name.
type lcov struct {
	root       string
	byFunction bool
	records    int
	of         map[string]*covered
	files      []string
	now        *covered
	named      map[string][]int
	next       map[string]int
}

// covered is what the records about one file say of it, taken together.
type covered struct {
	lines tally[int]
	funcs tally[function]
}

// function is one a record names: the nth by its name, and the line it
// starts on.
type function struct {
	name string
	nth  int
	line int
}

// tally keeps whether each thing ran, in the order they were first named.
// A thing named again ran if it was ever said to have.
type tally[K comparable] struct {
	order []K
	ran   map[K]bool
}

func (t *tally[K]) say(k K, ran bool) {
	if _, known := t.ran[k]; !known {
		t.order = append(t.order, k)
	}
	t.ran[k] = t.ran[k] || ran
}

func (r *lcov) record(tag, value string) {
	switch tag {
	case "SF":
		r.records++
		r.now, r.named, r.next = r.about(value), map[string][]int{}, map[string]int{}
	case "FN":
		if line, name, ok := numbered(lastName(value)); ok {
			r.named[name] = append(r.named[name], line)
		}
	case "FNDA":
		r.told(value)
	case "DA":
		r.counted(value)
	}
}

// about is what the report has said so far of the file a record names,
// nil for a file that is left out.
func (r *lcov) about(file string) *covered {
	rel, inside := r.reported(file)
	if !inside {
		return nil
	}
	if r.of[rel] == nil {
		r.of[rel] = &covered{lines: tally[int]{ran: map[int]bool{}}, funcs: tally[function]{ran: map[function]bool{}}}
		r.files = append(r.files, rel)
	}
	return r.of[rel]
}

// counted reads the "<line>,<times run>" of a DA record. A checksum may
// follow the count.
func (r *lcov) counted(value string) {
	line, rest, ok := numbered(value)
	count, _, _ := strings.Cut(rest, ",")
	runs, err := strconv.ParseFloat(count, 64)
	if r.now != nil && ok && err == nil {
		r.now.lines.say(line, runs > 0)
	}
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
	lines, nth := r.named[name], r.next[name]
	runs, err := strconv.ParseFloat(count, 64)
	if r.now == nil || nth >= len(lines) || err != nil {
		return
	}
	r.next[name]++
	r.now.funcs.say(function{name: name, nth: nth, line: lines[nth]}, runs > 0)
}

// coverage is the whole report, file by file.
func (r *lcov) coverage() Coverage {
	cov := Coverage{Files: map[string]bool{}}
	for _, file := range r.files {
		cov.Files[file] = true
		cov.Units = append(cov.Units, r.units(file, r.of[file])...)
	}
	return cov
}

// units turns what was read of one file into units.
func (r *lcov) units(file string, c *covered) []Unit {
	starts := map[int][]bool{}
	for _, f := range c.funcs.order {
		starts[f.line] = append(starts[f.line], c.funcs.ran[f])
	}
	var units []Unit
	for _, line := range c.lines.order {
		u := Unit{File: file, Line: line, Col: NoCol, Weight: 1, Hit: c.lines.ran[line]}
		if !r.byFunction || len(starts[line]) == 0 {
			units = append(units, u)
			continue
		}
		for _, called := range starts[line] {
			u.Hit, u.Call = called, true
			units = append(units, u)
		}
	}
	return units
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
