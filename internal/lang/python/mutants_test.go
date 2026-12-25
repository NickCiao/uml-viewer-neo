package python

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"uml-viewer-neo/internal/metrics"
)

// put writes files under dir, by their slash paths.
func put(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// afterMutmut is a copy of the sample shop as mutmut 3.10 left it: with
// testdata/mutmut, the .meta files it wrote of the shop, in its mutants/.
func afterMutmut(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for from, to := range map[string]string{"testdata/shop": "", "testdata/mutmut": workFolder} {
		if err := os.CopyFS(filepath.Join(dir, to), os.DirFS(from)); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// gatherIn gathers what mutmut left in dir and reads the report.
func gatherIn(t *testing.T, dir string) (metrics.Mutations, error) {
	t.Helper()
	report := filepath.Join(t.TempDir(), "report.json")
	if err := gather(dir, report); err != nil {
		if _, statErr := os.Stat(report); statErr == nil {
			t.Errorf("a report was written all the same")
		}
		return metrics.Mutations{}, err
	}
	data, err := os.ReadFile(report)
	if err != nil {
		t.Fatal(err)
	}
	return ReadMutants(data)
}

func TestGatherMakesOneReportOfWhatMutmutLeft(t *testing.T) {
	dir := afterMutmut(t)
	report := filepath.Join(t.TempDir(), "report.json")
	if err := gather(dir, report); err != nil {
		t.Fatal(err)
	}
	// testdata/mutants.json is what umlv --mutate wrote of the same run
	got, _ := os.ReadFile(report)
	want, err := os.ReadFile("testdata/mutants.json")
	if err != nil || string(got) != string(want) {
		t.Fatalf("gathered:\n%s\nwant:\n%s (%v)", got, want, err)
	}
	mutants, err := ReadMutants(got)
	if err != nil || mutants.Unjudged != 0 || mutants.Skipped != 0 {
		t.Fatalf("mutants = %+v, err = %v", mutants, err)
	}
	// the files are told from the folder mutmut ran in, and each mutant by the line it changes
	said := map[metrics.Fate]string{metrics.Killed: "killed", metrics.Survived: "survived", metrics.Uncovered: "not covered"}
	count := map[string]int{}
	for _, m := range mutants.Mutants {
		count[fmt.Sprintf("%s:%d %s", m.File, m.Line, said[m.Fate])]++
	}
	wantCount := map[string]int{
		"src/shop/cart/basket.py:3 killed": 1, "src/shop/cart/basket.py:6 survived": 1, "src/shop/cart/basket.py:9 killed": 2,
		"src/shop/checkout.py:16 killed": 1, "src/shop/checkout.py:19 killed": 1, "src/shop/checkout.py:20 killed": 1,
		"src/shop/checkout.py:24 not covered": 2, // never_called, which no test runs
	}
	if !reflect.DeepEqual(count, wantCount) {
		t.Fatalf("mutants = %v", count)
	}
}

func TestGatherLeavesOutWhatMutmutKeepsOfACodeFileThatIsGone(t *testing.T) {
	dir := afterMutmut(t)
	if err := os.Remove(filepath.Join(dir, "src/shop/checkout.py")); err != nil {
		t.Fatal(err)
	}
	got, err := gatherIn(t, dir)
	if err != nil || len(got.Mutants) != 4 {
		t.Fatalf("mutants = %+v, err = %v", got, err)
	}
	for _, m := range got.Mutants {
		if m.File != "src/shop/cart/basket.py" {
			t.Errorf("a mutant of %s", m.File)
		}
	}
}

func TestGatherSaysWhatItCannotMakeAReportOf(t *testing.T) {
	const noSpans = `{"exit_code_by_key": {"pkg.mod.x_f__mutmut_1": 1}}`
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"no folder of mutmut's", map[string]string{"pkg/mod.py": "x = 1\n"},
			"mutmut left no mutants/ folder, and umlv reads its results only there: mutmut's mutants_dir setting puts them elsewhere"},
		{"a file where the folder would be", map[string]string{"mutants": "not a folder\n"},
			"mutmut left no mutants/ folder"},
		{"a mutmut that does not say where its mutants are", map[string]string{"pkg/mod.py": "x = 1\n", "mutants/pkg/mod.py.meta": noSpans},
			"could not read what mutmut left: mutants/pkg/mod.py.meta: it does not say where its mutants are, which mutmut does from 3.9 on (pip install --upgrade mutmut)"},
		{"a file that is no JSON", map[string]string{"pkg/mod.py": "x = 1\n", "mutants/pkg/mod.py.meta": "{"},
			"could not read what mutmut left: mutants/pkg/mod.py.meta: "},
	} {
		dir := t.TempDir()
		put(t, dir, c.files)
		if _, err := gatherIn(t, dir); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	// a file mutmut made no mutant of says nothing of where they are, and is no cause to refuse
	dir := t.TempDir()
	put(t, dir, map[string]string{"pkg/mod.py": "x = 1\n", "mutants/pkg/mod.py.meta": `{"exit_code_by_key": {}}`})
	if got, err := gatherIn(t, dir); err != nil || len(got.Mutants) != 0 {
		t.Fatalf("no mutants: %+v, err = %v", got, err)
	}
}

// reportOf is a gathered report of one file's mutants, each said as
// "<line> <exit code>", with null for a mutant mutmut has not tried.
func reportOf(file string, mutants ...string) []byte {
	var list []string
	for i, m := range mutants {
		line, exit, _ := strings.Cut(m, " ")
		list = append(list, fmt.Sprintf(`{"name": "m%d", "exit_code": %s, "line": %s}`, i, exit, line))
	}
	return []byte(fmt.Sprintf(`{"schema_version": 1, "tool": "mutmut", "files": [{"file_name": %q, "mutants": [%s]}]}`, file, strings.Join(list, ", ")))
}

func TestReadMutantsCountsEachMutantAsMutmutJudgedIt(t *testing.T) {
	// the codes are those of mutmut's own table of them, and every one of it is here
	got, err := ReadMutants(reportOf("pkg/mod.py",
		"1 1", "2 3", // the tests failed: killed
		"3 0",         // they passed: survived
		"4 5", "5 33", // no test runs the function: not covered
		"6 36", "7 24", "8 -24", "9 152", "10 255", // timed out
		"11 35", "12 -11", "13 -9", "14 99", // suspicious, crashed, and a code mutmut has no name for
		"15 null", "16 2", "17 34", // not tried, stopped, skipped
		"18 37", // turned down by the type checker: no mutant
	))
	if err != nil {
		t.Fatal(err)
	}
	want := metrics.Mutations{Unjudged: 9, Skipped: 3, Mutants: []metrics.Mutant{
		{File: "pkg/mod.py", Line: 1, Fate: metrics.Killed}, {File: "pkg/mod.py", Line: 2, Fate: metrics.Killed},
		{File: "pkg/mod.py", Line: 3, Fate: metrics.Survived},
		{File: "pkg/mod.py", Line: 4, Fate: metrics.Uncovered}, {File: "pkg/mod.py", Line: 5, Fate: metrics.Uncovered},
	}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("mutants = %+v", got)
	}
}

func TestReadMutantsRefusesWhatIsNoReportOfItsOwn(t *testing.T) {
	for _, c := range []struct{ name, report, want string }{
		{"no JSON", "{", "unexpected end of JSON input"},
		{"a gremlins report", `{"schema_version": 1, "files": []}`, `it says schema_version 1 of "", and umlv reads 1 of "mutmut", which umlv --mutate writes`},
		{"a later version", `{"schema_version": 2, "tool": "mutmut"}`, `it says schema_version 2 of "mutmut", and umlv reads 1 of "mutmut", which umlv --mutate writes`},
		{"a judged mutant with no line", string(reportOf("pkg/mod.py", "0 1")), `it has a mutant, "m0", with no file or no line`},
		{"a judged mutant with no file", string(reportOf("", "4 0")), `it has a mutant, "m0", with no file or no line`},
	} {
		if _, err := ReadMutants([]byte(c.report)); err == nil || err.Error() != c.want {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	// one that is not counted needs no line
	if got, err := ReadMutants(reportOf("pkg/mod.py", "0 36", "0 null", "0 37")); err != nil || got.Unjudged != 1 || got.Skipped != 1 || len(got.Mutants) != 0 {
		t.Fatalf("uncounted mutants with no line: %+v, err = %v", got, err)
	}
}

func TestTheMutationCommandRunsMutmutAndSaysOnceWhereItKeepsItsWork(t *testing.T) {
	dir := t.TempDir()
	c := mutateCommand(dir)
	if !reflect.DeepEqual(c.Args, []string{"mutmut", "run"}) || c.Report != ".umlv/raw/python.mutants.json" || c.Gather == nil {
		t.Fatalf("command = %+v", c)
	}
	const note = "mutmut keeps its mutated copies of the code in mutants/, which is best left out of version control"
	if c.Note != note {
		t.Fatalf("note = %q", c.Note)
	}
	// with the folder there, the person has been told
	put(t, dir, map[string]string{"mutants/pkg/mod.py.meta": "{}"})
	if c := mutateCommand(dir); c.Note != "" {
		t.Fatalf("note with the folder there = %q", c.Note)
	}
	if Lang.Mutate == nil || Lang.ReadMutants == nil || !strings.Contains(Lang.MutateHint, "mutmut") {
		t.Fatal("Python has no mutation tool")
	}
}

func TestTheTestsPassByTheCopiesMutmutKeepsOfThem(t *testing.T) {
	// pytest would take mutants/tests/test_shop.py for more tests, and stop
	// at two files of one name.
	plain := []string{"python3", "-m", "pytest", "-q", "--cov", "--cov-report", "json:{report}"}
	if c := coverageCommand(t.TempDir()); !reflect.DeepEqual(c.Args, plain) {
		t.Fatalf("with no mutants/: %v", c.Args)
	}
	if c := coverageCommand(afterMutmut(t)); !reflect.DeepEqual(c.Args, append(slices.Clone(plain), "--ignore=mutants")) {
		t.Fatalf("after mutmut: %v", c.Args)
	}
	// a folder that is only called mutants holds the repo's own tests
	dir := t.TempDir()
	put(t, dir, map[string]string{"mutants/test_ooze.py": "def test_ooze(): pass\n"})
	if c := coverageCommand(dir); !reflect.DeepEqual(c.Args, plain) {
		t.Fatalf("with a package called mutants: %v", c.Args)
	}
}

func TestScanLeavesOutTheCopiesMutmutKeepsOfTheCode(t *testing.T) {
	clean, err := Scan("testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	dir := afterMutmut(t)
	// mutmut's copies of the code, as it leaves them beside its .meta files
	err = fs.WalkDir(os.DirFS(filepath.Join(dir, "src")), ".", func(path string, d fs.DirEntry, err error) error {
		if err == nil && strings.HasSuffix(path, ".py") {
			put(t, dir, map[string]string{"mutants/src/" + path: "def x_mutated(): pass\n"})
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := func(dir string) []string {
		t.Helper()
		s, err := Scan(dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range s.Modules {
			out = append(out, m.ID)
		}
		return out
	}
	var want []string
	for _, m := range clean.Modules {
		want = append(want, m.ID)
	}
	// where the tests fail, mutmut stops before it has written its stats, and its copies are its all the same
	if got := ids(dir); len(want) != 5 || !reflect.DeepEqual(got, want) {
		t.Fatalf("modules with no stats file = %v, want %v", got, want)
	}
	put(t, dir, map[string]string{"mutants/" + statsFile: "{}"})
	if err := os.Remove(filepath.Join(dir, "mutants/src/shop/checkout.py.meta")); err != nil {
		t.Fatal(err)
	}
	if got := ids(dir); !reflect.DeepEqual(got, want) {
		t.Fatalf("modules = %v, want %v", got, want)
	}
	// a package that is only called mutants is the repo's own code
	own := t.TempDir()
	put(t, own, map[string]string{"game/__init__.py": "", "game/mutants/__init__.py": "", "game/mutants/ooze.py": "def ooze(): pass\n"})
	if got := ids(own); !reflect.DeepEqual(got, []string{"game/__init__.py", "game/mutants/__init__.py", "game/mutants/ooze.py"}) {
		t.Fatalf("a package called mutants: modules = %v", got)
	}
}

func TestTheSavedReportIsOfTheSavedMetaFiles(t *testing.T) {
	// testdata/mutants.json names every mutant by the name mutmut gave it
	data, err := os.ReadFile("testdata/mutants.json")
	if err != nil {
		t.Fatal(err)
	}
	var r gathered
	if err := json.Unmarshal(data, &r); err != nil || len(r.Files) != 2 {
		t.Fatalf("files = %+v, err = %v", r.Files, err)
	}
	if got := r.Files[0].Mutants[0]; got.Name != "shop.cart.basket.xǁBasketǁ__init____mutmut_1" || got.Exit == nil || *got.Exit != 1 || got.Line != 3 {
		t.Fatalf("first mutant = %+v", got)
	}
}
