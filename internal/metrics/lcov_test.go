package metrics

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func lineUnit(file string, line int, hit bool) Unit {
	return Unit{File: file, Line: line, Col: NoCol, Weight: 1, Hit: hit}
}

func callUnit(file string, line int, hit bool) Unit {
	return Unit{File: file, Line: line, Col: NoCol, Weight: 1, Hit: hit, Call: true}
}

func TestReadLCOVTurnsEachLineIntoAUnit(t *testing.T) {
	root := t.TempDir()
	report := strings.Join([]string{
		"TN:",
		"FN:1,before::any::file", // no file yet: passed over
		"SF:" + filepath.Join(root, "src", "lib.rs"),
		"FN:3,shop::open",
		"FNDA:0,shop::open",
		"DA:3,2",
		"DA:4,0",
		"DA:5,1,abc123", // a checksum may follow the count
		"DA:x,1",        // not a line: passed over
		"DA:9",
		"DA:10,many",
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
		"SF:src/../../up.rs",
		"DA:1,1",
	}, "\n")
	cov, err := ReadLCOV([]byte(report), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]bool{"src/lib.rs": true, "src/money.rs": true}; !reflect.DeepEqual(cov.Files, want) {
		t.Fatalf("files = %v", cov.Files)
	}
	// read by line, a line is what its DA says, whatever is said of the function that starts on it
	want := []Unit{lineUnit("src/lib.rs", 3, true), lineUnit("src/lib.rs", 4, false), lineUnit("src/lib.rs", 5, true), lineUnit("src/money.rs", 7, false)}
	if !reflect.DeepEqual(cov.Units, want) {
		t.Fatalf("units = %+v", cov.Units)
	}
	// the units land on the functions of a scan of the same folder
	f := facts.Function{Name: "open", File: "src/lib.rs", Start: 3, End: 5, CC: 1}
	if got := FunctionCoverage(f, cov.Units); got < 0.66 || got > 0.67 {
		t.Fatalf("coverage = %v", got)
	}
}

func TestReadLCOVRefusesWhatIsNoReport(t *testing.T) {
	if _, err := ReadLCOV([]byte("{\"data\": []}\n"), t.TempDir(), false); err == nil || !strings.Contains(err.Error(), "no SF: records") {
		t.Fatalf("err = %v", err)
	}
}

func TestReadLCOVFindsAFileThroughALinkAndFromAFolderGivenFromHere(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip(err)
	}
	os.WriteFile(filepath.Join(real, "a.js"), nil, 0o644)
	// the report names the real folder, the scan was given the link; and the other way round
	for root, file := range map[string]string{link: filepath.Join(real, "a.js"), real: filepath.Join(link, "a.js")} {
		cov, err := ReadLCOV([]byte("SF:"+file+"\nDA:1,1\n"), root, false)
		if err != nil || !cov.Files["a.js"] {
			t.Errorf("root %s, file %s: cov = %+v, err = %v", root, file, cov, err)
		}
	}
	t.Chdir(filepath.Dir(real))
	cov, err := ReadLCOV([]byte("SF:"+filepath.Join(real, "a.js")+"\nDA:1,1\n"), filepath.Base(real), false)
	if err != nil || !cov.Files["a.js"] {
		t.Fatalf("cov = %+v, err = %v", cov, err)
	}
}

func TestReadLCOVReadsAReportWithWindowsLineEndsAndSpaceAroundALine(t *testing.T) {
	cov, err := ReadLCOV([]byte("SF:lib/m.js\r\nFN:1,f\r\n  FNDA:0,f\r\nDA:1,1\r\nDA:2,1 \r\nend_of_record\r\n"), t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []Unit{callUnit("lib/m.js", 1, false), lineUnit("lib/m.js", 2, true)}; !cov.Files["lib/m.js"] || !reflect.DeepEqual(cov.Units, want) {
		t.Fatalf("cov = %+v", cov)
	}
}

func TestReadLCOVByFunctionCountsALineWhereFunctionsStartOnceForEach(t *testing.T) {
	// what Node writes for testdata-like code: every line is "run" once the file is loaded
	report := strings.Join([]string{
		"SF:lib/m.js",
		"FN:1,used", "FN:2,unused", "FN:3,multi", "FN:7,never", "FN:10,hit", "FN:10,miss", "FN:11,a", "FN:12,13,a", "FN:14,404", "FN:15,16,200",
		"FN:20,nothing::said", "FN:30,no::line",
		"FNDA:1,used", "FNDA:0,unused", "FNDA:4,multi", "FNDA:0,never", "FNDA:1,hit", "FNDA:0,miss", "FNDA:0,a", "FNDA:2,a",
		"FNDA:1,a", "FNDA:1,unknown", "FNDA:x,used", "FNDA:0,404", "FNDA:0,200", "FNDA:0,no::line",
		"DA:1,1", "DA:2,1", "DA:3,1", "DA:4,4", "DA:5,0", "DA:6,4", "DA:7,1", "DA:8,0", "DA:9,0", "DA:10,1", "DA:11,1", "DA:12,0",
		"DA:14,1", "DA:15,1", "DA:20,1",
		"end_of_record",
		"SF:lib/other.js",
		"FN:1,used",
		"FNDA:0,used",
		"DA:1,1",
		"DA:2,1",
	}, "\n")
	cov, err := ReadLCOV([]byte(report), t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	m := func(line int, hit bool) Unit { return lineUnit("lib/m.js", line, hit) }
	call := func(line int, hit bool) Unit { return callUnit("lib/m.js", line, hit) }
	want := []Unit{
		call(1, true), call(2, false), // a function on one line ran, or did not, whatever its line says
		call(3, true), m(4, true), m(5, false), m(6, true),
		call(7, false), m(8, false), m(9, false), // the line that declares a function that never ran did not run
		call(10, true), call(10, false), // two functions on a line: once for each
		call(11, false), call(12, true), // two by one name are told of in the order they are declared; an end line is passed over
		call(14, false), call(15, false), // a name can be a number, after an end line or without one
		m(20, true), // nothing said of the function: the line is what its DA says
		// a function on a line the report does not count adds nothing; and
		// what one file says of a name is not said of another's
		callUnit("lib/other.js", 1, false), lineUnit("lib/other.js", 2, true),
	}
	if !reflect.DeepEqual(cov.Units, want) {
		t.Fatalf("units\n got %+v\nwant %+v", cov.Units, want)
	}
	// a function that never ran is not covered at all, on one line or on three
	for _, f := range []facts.Function{{Name: "unused", File: "lib/m.js", Start: 2, End: 2}, {Name: "never", File: "lib/m.js", Start: 7, End: 9}} {
		if got := FunctionCoverage(f, cov.Units); got != 0 {
			t.Errorf("%s: coverage = %v", f.Name, got)
		}
	}
}

func TestReadLCOVCountsALineOnceWhenTwoRecordsNameItsFile(t *testing.T) {
	root := t.TempDir()
	twice := strings.Join([]string{
		"SF:src/lib.rs",
		"DA:3,1", "DA:4,0", "DA:5,0",
		"end_of_record",
		"SF:src/money.rs", // another file between the two
		"DA:1,0",
		"end_of_record",
		"SF:/elsewhere/dep.rs", // and one that is left out
		"DA:4,9",
		"end_of_record",
		"SF:" + filepath.Join(root, "src", "lib.rs"), // the same file, named from the top
		"DA:3,0", "DA:4,2", "DA:5,0", "DA:6,1", // 3 ran in the first, 4 in this one, 5 in neither, 6 is new
		"DA:6,0", // and a line a record names twice is one line too
		"end_of_record",
	}, "\n")
	once := strings.Join([]string{
		"SF:src/lib.rs",
		"DA:3,1", "DA:4,2", "DA:5,0", "DA:6,1",
		"end_of_record",
		"SF:src/money.rs",
		"DA:1,0",
	}, "\n")
	got, err := ReadLCOV([]byte(twice), root, false)
	if err != nil {
		t.Fatal(err)
	}
	want, err := ReadLCOV([]byte(once), root, false)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("two records\n got %+v\nwant %+v", got, want)
	}
	lib := func(line int, hit bool) Unit { return lineUnit("src/lib.rs", line, hit) }
	if units := []Unit{lib(3, true), lib(4, true), lib(5, false), lib(6, true), lineUnit("src/money.rs", 1, false)}; !reflect.DeepEqual(got.Units, units) {
		t.Fatalf("units = %+v", got.Units)
	}
	f := facts.Function{Name: "open", File: "src/lib.rs", Start: 2, End: 6, CC: 1}
	if c := FunctionCoverage(f, got.Units); c != 0.75 {
		t.Fatalf("coverage = %v", c)
	}
}

func TestReadLCOVByFunctionCountsAFunctionOnceWhenTwoRecordsNameItsFile(t *testing.T) {
	twice := strings.Join([]string{
		"SF:lib/m.js",
		"FN:1,first", "FN:5,second", "FN:9,hit", "FN:9,miss", "FN:12,a", "FN:14,a", "FN:16,x", "FN:16,x", "FN:20,gone",
		"FNDA:1,first", "FNDA:0,second", "FNDA:1,hit", "FNDA:0,miss", "FNDA:0,a", "FNDA:0,a", "FNDA:1,x", "FNDA:0,x", "FNDA:0,gone",
		"DA:1,1", "DA:2,1", "DA:5,1", "DA:6,0", "DA:9,1", "DA:12,1", "DA:14,1", "DA:16,1",
		"end_of_record",
		"SF:lib/other.js", // a file between the two, whose first starts on another line
		"FN:3,first",
		"FNDA:0,first",
		"DA:3,1",
		"end_of_record",
		"SF:/elsewhere/dep.js", // and one that is left out, functions and all
		"FN:1,first",
		"FNDA:1,first",
		"DA:1,1",
		"end_of_record",
		"SF:lib/m.js",
		"FN:1,first", "FN:5,second", "FN:9,hit", "FN:9,miss", "FN:12,a", "FN:14,a", "FN:16,x", "FN:16,x", "FN:30,new",
		// the two on line 9 are told of the other way round, and only the second a ran
		"FNDA:0,first", "FNDA:2,second", "FNDA:0,miss", "FNDA:5,hit", "FNDA:0,a", "FNDA:3,a", "FNDA:0,x", "FNDA:0,x", "FNDA:1,new",
		"DA:1,1", "DA:2,0", "DA:5,1", "DA:6,3", "DA:9,1", "DA:12,1", "DA:14,1", "DA:16,1", "DA:30,1",
	}, "\n")
	cov, err := ReadLCOV([]byte(twice), t.TempDir(), true)
	if err != nil {
		t.Fatal(err)
	}
	m := func(line int, hit bool) Unit { return lineUnit("lib/m.js", line, hit) }
	call := func(line int, hit bool) Unit { return callUnit("lib/m.js", line, hit) }
	want := []Unit{
		call(1, true), m(2, true), // called in the first record only
		call(5, true), m(6, true), // and in the second only
		call(9, true), call(9, false), // each of two on a line is told apart by its name
		call(12, false), call(14, true), // and each of two by a name by which of them it is,
		call(16, true), call(16, false), // on one line too
		call(30, true), // a function only the second record knows; one on a line no record counts adds nothing
		callUnit("lib/other.js", 3, false),
	}
	if !reflect.DeepEqual(cov.Units, want) {
		t.Fatalf("units\n got %+v\nwant %+v", cov.Units, want)
	}
	if want := map[string]bool{"lib/m.js": true, "lib/other.js": true}; !reflect.DeepEqual(cov.Files, want) {
		t.Fatalf("files = %v", cov.Files)
	}
}
