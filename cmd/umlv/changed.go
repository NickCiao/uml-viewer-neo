package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/metrics"
)

// A coverage report tells lines by number, so it says nothing sure of a
// file that has changed since the tests ran: the file may have other code
// on those lines now. When umlv is to run the tests it keeps what each
// file held when it was scanned, beside the reports in .umlv/raw, and a
// file that holds something else when the report is read is left unscored.
// A mutation report tells its mutants by line as well, and the same is
// kept of a run of the mutation tool.

// job is one of the two things umlv runs a source's own tools for: its
// tests with coverage, which the first lamps are read from, and its
// mutation tool, for the second. Each writes a report, and umlv keeps a
// memory of each run it makes. The rest is how a job is spoken of.
type job struct {
	// kept names the memory of a run: <language>.<kept>.json.
	kept string
	// report is what the job's report is called, and flag what asks for it.
	report, flag string
	// who runs, as a sentence starts with it, the same with its article,
	// and the word that stands for it.
	who, the, they string
	// lost is what a file that has changed since is without, said of "its"
	// or "their" functions.
	lost string
	// hint says what the language's tool needs, when no report appears,
	// and unrun the same when the tool could not be run at all, if there
	// is more to say then than why it could not.
	hint, unrun func(l lang.Language) string
}

// coverageHint is what a language's tests need to write their report.
func coverageHint(l lang.Language) string { return l.CoverageHint }

var (
	covering = job{
		kept: "tested", report: "coverage report", flag: "--metrics", who: "tests", the: "the tests", they: "they",
		lost: "%s functions are not measured", hint: coverageHint, unrun: coverageHint,
	}
	mutating = job{
		kept: "mutated", report: "mutation report", flag: "--mutate", who: "the mutation tool", the: "the mutation tool", they: "it",
		lost: "the mutants of %s functions are not counted", hint: func(l lang.Language) string { return l.MutateHint },
		// a mutation tool that is not installed has said how to install it
		unrun: func(lang.Language) string { return "" },
	}
)

// held is what each file of a source held, as a hash of its bytes, by the
// file's path in the repo. Only files with functions are in it: no other
// has anything to score.
type held map[string]string

// holds reads the scan's files that wanted takes.
func holds(root string, scan facts.Scan, wanted func(file string) bool) held {
	h := held{}
	for _, m := range scan.Modules {
		for _, f := range m.Functions {
			if _, read := h[f.File]; read || !wanted(f.File) {
				continue
			}
			if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.File))); err == nil {
				h[f.File] = sum(data)
			}
		}
	}
	return h
}

// before is what the files of a scan just made hold, when the tests or the
// mutation tool are to run: taken then, ahead of every source's run, a file
// saved while any of them runs is one that has changed.
func before(root string, scan facts.Scan, runs bool) held {
	if !runs {
		return nil
	}
	return holds(root, scan, all)
}

// memory is what umlv keeps of a test run it made: the report the run
// wrote, as a hash of its bytes, and what the files held when it began. A
// report written since, by a test run of the person's own or by CI, is
// not that run's: the memory says nothing of it, and it is taken as it is.
// The report's time would not tell the two apart as well: a copy of the
// repo, or a touch, gives the same report another. Was is the same of the
// run whose report this run's took the place of: that report is in place
// until this run's is moved there, and whoever reads the two in that
// moment is to find it known.
type memory struct {
	Report string  `json:"report"`
	Files  held    `json:"files"`
	Was    *memory `json:"was,omitempty"`
}

// of is what the files held when the tests that wrote the report began,
// or nil for a report that is neither run's.
func (m memory) of(report string) held {
	switch {
	case m.Report == report:
		return m.Files
	case m.Was != nil && m.Was.Report == report:
		return m.Was.Files
	}
	return nil
}

// sum is a hash of data, as text.
func sum(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

// memoryFile is where the memory of a source's last run of the job is kept.
func (k job) memoryFile(root string, src lang.Source) string {
	return filepath.Join(root, ".umlv", "raw", filepath.FromSlash(src.Root), src.Lang.Name+"."+k.kept+".json")
}

// recall reads what is kept of a source's last run of the job, if anything
// is.
func (k job) recall(root string, src lang.Source) (memory, bool) {
	var m memory
	data, err := os.ReadFile(k.memoryFile(root, src))
	return m, err == nil && json.Unmarshal(data, &m) == nil
}

// remember keeps what the source's files held when the test run that
// wrote the report began, for the runs after this one; report is the hash
// of the report's bytes. inPlace is that of the report in its place now,
// which this run's is about to take: what was kept of that one is kept
// with it, whichever run wrote it, and nothing of any other.
func (k job) remember(root string, src lang.Source, report string, before held, inPlace string, stderr io.Writer) {
	m := memory{Report: report, Files: before}
	if kept, _ := k.recall(root, src); inPlace != report && kept.of(inPlace) != nil {
		m.Was = &memory{Report: inPlace, Files: kept.of(inPlace)}
	}
	data, _ := json.Marshal(m)
	if err := put(k.memoryFile(root, src), data); err != nil {
		fmt.Fprintf(stderr, "umlv: could not keep what the files held when %s ran, so later runs will not tell a file that has changed since: %v\n", k.the, err)
	}
}

// attempt is a test run that ran to its end: where the report it wrote is,
// and the putting of it in its place.
type attempt interface {
	Fresh() string
	Place() (left, err error)
}

// sumOf is the hash of the file's bytes, or "" for a file that cannot be
// read.
func sumOf(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return sum(data)
}

// placed ends a run of the part's that ran to its end: what umlv keeps of
// the run is written first, and then its report is put in place, which is
// where the command reads it. Whoever reads the two in between finds the
// report before it, which is kept as well. It reports whether the report
// is where it is read.
func (k job) placed(root, place string, p part, run attempt, stderr io.Writer) bool {
	was := sumOf(place)
	if fresh := sumOf(run.Fresh()); fresh != "" {
		k.remember(root, p.src, fresh, p.before, was, stderr)
	}
	left, err := run.Place()
	if err != nil {
		fmt.Fprintf(stderr, "umlv: could not put the %s in its place: %v\n", k.report, err)
		return false
	}
	if left != nil {
		fmt.Fprintf(stderr, "umlv: the %s is in its place, but not all that %s wrote beside it: %v\n", k.report, k.the, left)
	}
	if was != "" && sumOf(place) == "" {
		fmt.Fprintf(stderr, "umlv: %s wrote no %s, so the one before it is removed\n", k.the, k.report)
	}
	return true
}

// ran is what the source's files held when the run that wrote the report
// began; report is the hash of the report's bytes. before is that for a
// run umlv has just made; with none, it is what was kept of the run that
// wrote this report, or nil for a report umlv knows nothing of.
func (k job) ran(root string, src lang.Source, report string, before held) held {
	if before != nil {
		return before
	}
	m, _ := k.recall(root, src)
	return m.of(report)
}

// all is every file, for holds to read.
func all(string) bool { return true }

// mutantsSince takes out of the report the mutants in each of the scan's
// files that holds something else than it did when the mutation tool
// began, and notes the file in changed: a mutant is told by its line, and
// the file may have other code on it now. Every file with functions is
// asked, one that has them only now as well: the tool never saw it as it
// is. With then unknown, nothing is taken out.
func mutantsSince(then held, root string, scan facts.Scan, report *metrics.Mutations, changed map[string]bool) {
	if then == nil {
		return
	}
	for file, sum := range holds(root, scan, all) {
		if then[file] != sum {
			changed[file] = true
		}
	}
	report.Mutants = slices.DeleteFunc(report.Mutants, func(m metrics.Mutant) bool { return changed[m.File] })
}

// onPage is the changed files that hold a function of a module on the
// page, in the order of their names.
func onPage(scan facts.Scan, changed map[string]bool) []string {
	var files []string
	for _, m := range scan.Modules {
		for _, f := range m.Functions {
			if changed[f.File] {
				files = append(files, f.File)
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// changedSince takes out of cov each of the scan's files that holds
// something else than it did when the tests began, and notes it in
// changed. Its functions are left unmeasured, which passes no old line for
// a new one. So is a file that has functions now and had none then, a new
// one or one under a new name: the tests never ran it as it is. A file the
// report says nothing of, that was there then, is not asked: no line of
// it is scored. With then unknown, nothing is taken out.
func changedSince(then held, root string, scan facts.Scan, cov *metrics.Coverage, changed map[string]bool) {
	if then == nil {
		return
	}
	asked := func(file string) bool {
		_, known := then[file]
		return cov.Files[file] || !known
	}
	for file, sum := range holds(root, scan, asked) {
		if then[file] != sum {
			delete(cov.Files, file)
			changed[file] = true
		}
	}
}

// unscored is the changed files on the page that have a function with no
// score, in the order of their names. Two sources can both have read a
// file, and the tests of one may have run since it changed.
func unscored(scan facts.Scan, scores facts.Scores, changed map[string]bool) []string {
	var files []string
	for _, m := range scan.Modules {
		for _, f := range m.Functions {
			if _, scored := scores[m.ID].Functions[f.Name]; changed[f.File] && !scored {
				files = append(files, f.File)
			}
		}
	}
	slices.Sort(files)
	return slices.Compact(files)
}

// The most files a warning names: the page has them all.
const staleNamed = 3

// aFew names the first few of the files, and counts the rest.
func aFew(files []string) string {
	names := strings.Join(files[:min(len(files), staleNamed)], ", ")
	if more := len(files) - staleNamed; more > 0 {
		names += fmt.Sprintf(" and %d more", more)
	}
	return names
}

// sayStale warns of the files whose functions are not measured because
// they have changed since the job's run began, and says what measures them
// again. After a run of this very scan, they changed during it.
func (k job) sayStale(stale []string, ranNow bool, stderr io.Writer) {
	if len(stale) == 0 {
		return
	}
	what, have, their := "files", "have ", "their"
	if len(stale) == 1 {
		what, have, their = "file", "has ", "its"
	}
	when, again := have+"changed since "+k.the+" last ran", "Run umlv "+k.flag+" to measure them again."
	if ranNow {
		when, again = "changed while "+k.the+" ran", "Run umlv "+k.flag+" again to measure them."
	}
	fmt.Fprintf(stderr, "umlv: %d %s %s, so %s: %s. %s\n", len(stale), what, when, fmt.Sprintf(k.lost, their), aFew(stale), again)
}
