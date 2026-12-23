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

// before is what the files of a scan just made hold, when the tests are to
// run: taken then, ahead of every source's tests, a file saved while any
// of them run is one that has changed.
func before(root string, scan facts.Scan, tests bool) held {
	if !tests {
		return nil
	}
	return holds(root, scan, func(string) bool { return true })
}

// memory is what umlv keeps of a test run it made: the report the run
// wrote, as a hash of its bytes, and what the files held when it began. A
// report written since, by a test run of the person's own or by CI, is
// not that run's: the memory says nothing of it, and it is taken as it is.
// The report's time would not tell the two apart as well: a copy of the
// repo, or a touch, gives the same report another. Was is the same of the
// run before: its report is in place until this run's is moved there, and
// whoever reads the two in that moment is to find it known.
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

// memoryFile is where the memory of a source's last test run is kept.
func memoryFile(root string, src lang.Source) string {
	return filepath.Join(root, ".umlv", "raw", filepath.FromSlash(src.Root), src.Lang.Name+".tested.json")
}

// recall reads what is kept of a source's last test run, if anything is.
func recall(root string, src lang.Source) (memory, bool) {
	var m memory
	data, err := os.ReadFile(memoryFile(root, src))
	return m, err == nil && json.Unmarshal(data, &m) == nil
}

// remember keeps what the source's files held when the test run that
// wrote the report began, for the runs after this one; report is the hash
// of the report's bytes. What was kept of the run before is kept with it.
func remember(root string, src lang.Source, report string, before held, stderr io.Writer) {
	m := memory{Report: report, Files: before}
	if was, ok := recall(root, src); ok && was.Report != report {
		was.Was = nil
		m.Was = &was
	}
	data, _ := json.Marshal(m)
	if err := put(memoryFile(root, src), data); err != nil {
		fmt.Fprintf(stderr, "umlv: could not keep what the files held when the tests ran, so later runs will not tell a file that has changed since: %v\n", err)
	}
}

// placed ends a test run of the part's that ran to its end: what umlv keeps
// of the run is written first, and then its report is put in its place.
// Whoever reads the two in between finds the report before it, which is
// kept as well. It reports whether the report is where it is read.
func placed(root, dir string, p part, c metrics.Command, stderr io.Writer) bool {
	if data, err := os.ReadFile(c.FreshIn(dir)); err == nil {
		remember(root, p.src, sum(data), p.before, stderr)
	}
	if err := c.Place(dir); err != nil {
		fmt.Fprintf(stderr, "umlv: could not put the coverage report in its place: %v\n", err)
		return false
	}
	return true
}

// ran is what the source's files held when the tests that wrote the report
// began; report is the hash of the report's bytes. before is that for a
// run umlv has just made; with none, it is what was kept of the run that
// wrote this report, or nil for a report umlv knows nothing of.
func ran(root string, src lang.Source, report string, before held) held {
	if before != nil {
		return before
	}
	m, _ := recall(root, src)
	return m.of(report)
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
// they have changed since the tests began, and says what measures them
// again. After a test run of this very scan, they changed during it.
func sayStale(stale []string, tested bool, stderr io.Writer) {
	if len(stale) == 0 {
		return
	}
	what, have, their := "files", "have ", "their"
	if len(stale) == 1 {
		what, have, their = "file", "has ", "its"
	}
	when, again := have+"changed since the tests last ran", "Run umlv --metrics to measure them again."
	if tested {
		when, again = "changed while the tests ran", "Run umlv --metrics again to measure them."
	}
	fmt.Fprintf(stderr, "umlv: %d %s %s, so %s functions are not measured: %s. %s\n", len(stale), what, when, their, aFew(stale), again)
}
