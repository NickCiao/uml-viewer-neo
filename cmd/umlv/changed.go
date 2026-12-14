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
	"time"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/metrics"
)

// A coverage report tells lines by number, so it says nothing sure of a
// file that has changed since the tests ran: the file may have other code
// on those lines now. When umlv runs the tests it keeps what each file
// held as they began, beside the reports in .umlv/raw, and a file that
// holds something else when the report is read is left unscored.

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
				h[f.File] = fmt.Sprintf("%x", sha256.Sum256(data))
			}
		}
	}
	return h
}

// memory is what umlv keeps of a test run it made: the report the run
// wrote, and what the files held when it began. A report written since,
// by a test run of the person's own or by CI, is not that run's: the
// memory says nothing of it, and it is taken as it is.
type memory struct {
	Report string `json:"report"`
	Files  held   `json:"files"`
}

// reportMark tells one writing of a report from another, by its time and
// its size.
func reportMark(report os.FileInfo) string {
	return fmt.Sprintf("%s %d", report.ModTime().UTC().Format(time.RFC3339Nano), report.Size())
}

// memoryFile is where the memory of a source's last test run is kept.
func memoryFile(root string, src lang.Source) string {
	return filepath.Join(root, ".umlv", "raw", filepath.FromSlash(src.Root), src.Lang.Name+".sums")
}

// ran is what the source's files held when the tests that wrote the report
// began. before is that for a run umlv has just made, and is kept for the
// runs after it; with none, it is what was kept then, or nil for a report
// umlv knows nothing of.
func ran(root string, src lang.Source, report os.FileInfo, before held) held {
	file := memoryFile(root, src)
	if before != nil {
		// One that cannot be kept leaves a report later runs take as it is.
		if data, err := json.Marshal(memory{Report: reportMark(report), Files: before}); err == nil && os.MkdirAll(filepath.Dir(file), 0o755) == nil {
			os.WriteFile(file, data, 0o644)
		}
		return before
	}
	var m memory
	if data, err := os.ReadFile(file); err != nil || json.Unmarshal(data, &m) != nil || m.Report != reportMark(report) {
		return nil
	}
	return m.Files
}

// changedSince takes out of cov each of the scan's files that holds
// something else than it did when the tests ran, and notes it in changed.
// Its functions are left unmeasured, which passes no old line for a new
// one. With then unknown, nothing is taken out.
func changedSince(then held, root string, scan facts.Scan, cov *metrics.Coverage, changed map[string]bool) {
	if then == nil {
		return
	}
	for file, sum := range holds(root, scan, func(file string) bool { return cov.Files[file] }) {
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
	names := strings.Join(stale[:min(len(stale), staleNamed)], ", ")
	if more := len(stale) - staleNamed; more > 0 {
		names += fmt.Sprintf(" and %d more", more)
	}
	fmt.Fprintf(stderr, "umlv: %d %s %s, so %s functions are not measured: %s. %s\n", len(stale), what, when, their, names, again)
}
