package rust

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

func TestReadLCOVTurnsEachLineIntoAUnit(t *testing.T) {
	root := t.TempDir()
	report := strings.Join([]string{
		"TN:",
		"SF:" + filepath.Join(root, "src", "lib.rs"),
		"FN:3,shop::open",
		"FNDA:2,shop::open",
		"DA:3,2",
		"DA:4,0",
		"DA:5,1,abc123", // a checksum may follow the count
		"DA:x,1",        // not a line: passed over
		"DA:9",
		"LF:3",
		"LH:2",
		"end_of_record",
		"SF:/home/someone/.cargo/registry/src/serde/lib.rs", // a dependency: left out
		"DA:1,5",
		"end_of_record",
		"SF:src/money.rs", // a path that is not absolute starts at the root
		"DA:7,0",
		"end_of_record",
		"SF:../elsewhere.rs",
		"DA:1,1",
		"end_of_record",
	}, "\n")
	cov, err := ReadLCOV([]byte(report), root)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"src/lib.rs": true, "src/money.rs": true}; !reflect.DeepEqual(cov.Files, want) {
		t.Fatalf("files = %v", cov.Files)
	}
	unit := func(file string, line int, hit bool) metrics.Unit {
		return metrics.Unit{File: file, Line: line, Col: metrics.NoCol, Weight: 1, Hit: hit}
	}
	want := []metrics.Unit{unit("src/lib.rs", 3, true), unit("src/lib.rs", 4, false), unit("src/lib.rs", 5, true), unit("src/money.rs", 7, false)}
	if !reflect.DeepEqual(cov.Units, want) {
		t.Fatalf("units = %+v", cov.Units)
	}
	// the units land on the functions of a scan of the same folder
	f := facts.Function{Name: "open", File: "src/lib.rs", Start: 3, End: 5, CC: 1}
	if got := metrics.FunctionCoverage(f, cov.Units); got < 0.66 || got > 0.67 {
		t.Fatalf("coverage = %v", got)
	}
}

func TestReadLCOVRefusesWhatIsNoReport(t *testing.T) {
	if _, err := ReadLCOV([]byte("{\"data\": []}\n"), t.TempDir()); err == nil || !strings.Contains(err.Error(), "no SF: records") {
		t.Fatalf("err = %v", err)
	}
}

func TestCoverageRunsCargoLlvmCovOverTheWholeWorkspace(t *testing.T) {
	c := Lang.Coverage("")
	if got := strings.Join(c.Args, " "); got != "cargo llvm-cov --workspace --lcov --output-path {report}" || c.Report != ".umlv/raw/lcov.info" {
		t.Fatalf("command = %+v", c)
	}
	root := t.TempDir()
	cov, err := Lang.Read([]byte("SF:"+filepath.Join(root, "a.rs")+"\nDA:1,1\n"), root, facts.Scan{})
	if err != nil || !cov.Files["a.rs"] || len(cov.Units) != 1 {
		t.Fatalf("cov = %+v, err = %v", cov, err)
	}
	if !strings.Contains(Lang.CoverageHint, "cargo install cargo-llvm-cov") || Lang.Name != "rust" || !Lang.FileIDs {
		t.Fatalf("lang = %+v", Lang)
	}
}
