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
// A report can name a line more than once, in one record or in two about
// the same file: reports joined into one do. The line then counts once, and
// ran if it is ever said to have. So does a function, see function.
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
	r := &lcov{root: resolved(root), byFunction: byFunction, of: map[string]*covered{}}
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
// nil for one that is left out. named are the functions this record has
// named and not yet told of, under the names it gives them, and onLine how
// many alike it has named on one line.
type lcov struct {
	root       string
	byFunction bool
	records    int
	of         map[string]*covered
	files      []string
	now        *covered
	named      map[string][]function
	onLine     map[function]int
}

// covered is what the records about one file say of it, taken together.
type covered struct {
	lines tally[int]
	funcs tally[function]
}

// function is one a file's records name, known by its name, the line it
// starts on and, of those alike on that line, which it is. Where it stands
// among all a record lists says nothing: two runs of one Node command list
// a file's functions in different orders, and each lists only those it
// came to.
type function struct {
	name string
	line int
	nth  int
}

// tally keeps whether each thing ran, in the order they were first named.
// A thing named again ran if it was ever said to have.
type tally[K comparable] struct {
	order []K
	ran   map[K]bool
}

func (t *tally[K]) say(k K, ran bool) {
	if t.ran == nil {
		t.ran = map[K]bool{}
	}
	if _, known := t.ran[k]; !known {
		t.order = append(t.order, k)
	}
	t.ran[k] = t.ran[k] || ran
}

func (r *lcov) record(tag, value string) {
	switch {
	case tag == "SF":
		r.records++
		r.now, r.named, r.onLine = r.about(value), map[string][]function{}, map[function]int{}
	case r.now == nil:
		// about a file that is left out, or about none
	case tag == "DA":
		r.counted(value)
	case !r.byFunction:
		// read by line, a report is not asked about its functions
	case tag == "FN":
		r.names(value)
	case tag == "FNDA":
		r.told(value)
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
		r.of[rel] = &covered{}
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
	if ok && err == nil {
		r.now.lines.say(line, runs > 0)
	}
}

// names reads an FN record, "<line>,<name>".
func (r *lcov) names(value string) {
	line, name, ok := numbered(lastName(value))
	if !ok {
		return
	}
	like := function{name: ownName(name), line: line}
	r.named[name] = append(r.named[name], function{name: like.name, line: line, nth: r.onLine[like]})
	r.onLine[like]++
}

// ownName is the name a report gives a function, or none where the report
// made one up: Node calls a function without a name "anonymous_" and its
// number in that run's list, which is another number in the next run.
func ownName(name string) string {
	if n, made := strings.CutPrefix(name, "anonymous_"); made && n != "" && strings.Trim(n, "0123456789") == "" {
		return ""
	}
	return name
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
// function the record named so that is not yet told of, since two can
// share a name.
func (r *lcov) told(value string) {
	count, name, _ := strings.Cut(value, ",")
	waiting := r.named[name]
	runs, err := strconv.ParseFloat(count, 64)
	if len(waiting) == 0 || err != nil {
		return
	}
	r.named[name] = waiting[1:]
	r.now.funcs.say(waiting[0], runs > 0)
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
		if len(starts[line]) == 0 {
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
