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
	"time"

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

// leftByMutmut is a copy of the sample shop as mutmut 3.10 left it: with
// testdata/mutmut, the .meta files and the stats it wrote of the shop, in
// its mutants/.
func leftByMutmut(t *testing.T) string {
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
	dir := leftByMutmut(t)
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

func TestGatherLeavesOutTheMutantsOfFunctionsMutmutNoLongerMutates(t *testing.T) {
	// mutmut never clears a .meta away. When its settings come to leave a
	// file out, or the file is gone, what it wrote of the file's mutants
	// stays, and its stats no longer have the file's functions.
	dir := leftByMutmut(t)
	put(t, dir, map[string]string{"mutants/" + statsFile: `{"function_hashes": {"shop.checkout.x_run": "1eec5aa959f3", "shop.checkout.x_never_called": "3b7ae3afb678"}}`})
	got, err := gatherIn(t, dir)
	if err != nil || len(got.Mutants) != 5 {
		t.Fatalf("mutants = %+v, err = %v", got, err)
	}
	for _, m := range got.Mutants {
		if m.File != "src/shop/checkout.py" {
			t.Errorf("a mutant of %s", m.File)
		}
	}
	// and of one function of a file that has others: only that function's are left out
	put(t, dir, map[string]string{"mutants/" + statsFile: `{"function_hashes": {"shop.checkout.x_never_called": "3b7ae3afb678"}}`})
	if got, err = gatherIn(t, dir); err != nil || len(got.Mutants) != 2 || got.Mutants[0].Line != 24 || got.Mutants[0].Fate != metrics.Uncovered {
		t.Fatalf("with one function left: mutants = %+v, err = %v", got, err)
	}
	// a function whose name starts as another's does is another: f_more is not f
	other := t.TempDir()
	put(t, other, map[string]string{
		"mutants/" + statsFile:    `{"function_hashes": {"pkg.mod.x_f": "1"}}`,
		"mutants/pkg/mod.py.meta": `{"exit_code_by_key": {"pkg.mod.x_f__mutmut_1": 1, "pkg.mod.x_f_more__mutmut_1": 0}, "source_span_by_key": {"pkg.mod.x_f__mutmut_1": [3, 4, 3, 9], "pkg.mod.x_f_more__mutmut_1": [7, 4, 7, 9]}}`,
	})
	if got, err = gatherIn(t, other); err != nil || !reflect.DeepEqual(got.Mutants, []metrics.Mutant{{File: "pkg/mod.py", Line: 3, Fate: metrics.Killed}}) {
		t.Fatalf("mutants = %+v, err = %v", got, err)
	}
}

func TestAMutantIsOnTheLineItsChangeStartsOn(t *testing.T) {
	// a change that takes in more than one line is told by its first
	dir := t.TempDir()
	put(t, dir, map[string]string{
		"mutants/" + statsFile:    `{"function_hashes": {"pkg.mod.x_f": "1"}}`,
		"mutants/pkg/mod.py.meta": `{"exit_code_by_key": {"pkg.mod.x_f__mutmut_1": 0}, "source_span_by_key": {"pkg.mod.x_f__mutmut_1": [12, 4, 15, 9]}}`,
	})
	if got, err := gatherIn(t, dir); err != nil || !reflect.DeepEqual(got.Mutants, []metrics.Mutant{{File: "pkg/mod.py", Line: 12, Fate: metrics.Survived}}) {
		t.Fatalf("mutants = %+v, err = %v", got, err)
	}
}

func TestGatherSaysWhatItCannotMakeAReportOf(t *testing.T) {
	const (
		functions = `{"function_hashes": {"pkg.mod.x_f": "1"}}`
		noSpans   = `{"exit_code_by_key": {"pkg.mod.x_f__mutmut_1": 1}}`
		// as a mutmut that says where mutants are writes anew what an older one left: every mutant untried, and none placed
		emptySpans = `{"exit_code_by_key": {"pkg.mod.x_f__mutmut_1": null}, "source_span_by_key": {}}`
		upgrade    = "upgrade mutmut to 3.9 or later (pip install --upgrade mutmut), delete mutants/ and run umlv --mutate again"
	)
	for _, c := range []struct {
		name  string
		files map[string]string
		want  string
	}{
		{"no stats of mutmut's", map[string]string{"mutants/pkg/mod.py.meta": noSpans},
			"could not read what mutmut left: mutants/mutmut-stats.json: open "},
		{"stats that are no JSON", map[string]string{"mutants/" + statsFile: ""},
			"could not read what mutmut left: mutants/mutmut-stats.json: unexpected end of JSON input: delete mutants/ and run umlv --mutate again"},
		{"stats that do not say which functions were mutated", map[string]string{"mutants/" + statsFile: `{"stats_time": 1}`},
			"could not read what mutmut left: mutants/mutmut-stats.json: it does not say which functions mutmut made mutants of: " + upgrade},
		{"a mutmut that does not say where its mutants are", map[string]string{"mutants/" + statsFile: functions, "mutants/pkg/mod.py.meta": noSpans},
			"could not read what mutmut left: mutants/pkg/mod.py.meta: it does not say where its mutants are: " + upgrade},
		{"what an older mutmut left, written anew", map[string]string{"mutants/" + statsFile: functions, "mutants/pkg/mod.py.meta": emptySpans},
			"could not read what mutmut left: mutants/pkg/mod.py.meta: it does not say where its mutants are: " + upgrade},
		// mutmut writes the file whole after every mutant, and one that is killed as it writes leaves it torn, or empty
		{"a file torn as mutmut was stopped", map[string]string{"mutants/" + statsFile: functions, "mutants/pkg/mod.py.meta": ""},
			"could not read what mutmut left: mutants/pkg/mod.py.meta: unexpected end of JSON input: delete mutants/ and run umlv --mutate again"},
	} {
		dir := t.TempDir()
		put(t, dir, c.files)
		_, err := gatherIn(t, dir)
		if exact := !strings.HasSuffix(c.want, "open "); err == nil || !strings.HasPrefix(err.Error(), c.want) || exact && err.Error() != c.want {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
	// a file mutmut made no mutant of says nothing of where they are, and is no cause to refuse; nor is one whose
	// mutants are of functions mutmut no longer mutates
	dir := t.TempDir()
	put(t, dir, map[string]string{"mutants/" + statsFile: `{"function_hashes": {}}`, "mutants/pkg/mod.py.meta": `{"exit_code_by_key": {}}`, "mutants/pkg/old.py.meta": noSpans})
	if got, err := gatherIn(t, dir); err != nil || len(got.Mutants) != 0 {
		t.Fatalf("no mutants: %+v, err = %v", got, err)
	}
}

func TestOnlyWhatMutmutWroteInThisRunIsGathered(t *testing.T) {
	const elsewhere = "mutmut wrote no mutants/mutmut-stats.json in this run, and umlv reads its results only in mutants/: mutmut's mutants_dir setting puts them elsewhere"
	report := filepath.Join(t.TempDir(), "report.json")
	gatheredOf := func() string {
		data, _ := os.ReadFile(report)
		os.Remove(report)
		return string(data)
	}
	old := time.Date(2026, 9, 30, 20, 0, 0, 0, time.UTC)
	written := func(dir string, at time.Time) {
		t.Helper()
		if err := os.Chtimes(filepath.Join(dir, workFolder, statsFile), at, at); err != nil {
			t.Fatal(err)
		}
	}

	// no folder of mutmut's, before or after: where the repo has it moved, or keeps a package of its own called mutants
	dir := t.TempDir()
	put(t, dir, map[string]string{"mutants/ooze.py": "def ooze(): pass\n"})
	after := mutateCommand(dir).Gather(dir)
	if err := after(report, false); err == nil || err.Error() != elsewhere || gatheredOf() != "" {
		t.Fatalf("with no stats of mutmut's: %v", err)
	}
	// mutmut keeps its results from one run to the next, so what is in its folder when it ends badly is of an earlier run
	dir = leftByMutmut(t)
	written(dir, old)
	after = mutateCommand(dir).Gather(dir)
	written(dir, old.Add(time.Minute)) // it writes its stats before it runs the tests that fail
	if err := after(report, true); err != nil || gatheredOf() != "" {
		t.Fatalf("of a mutmut that ended badly: %v", err)
	}
	// a folder left by the runs before the repo had it moved: this run wrote nothing in it
	after = mutateCommand(dir).Gather(dir)
	if err := after(report, false); err == nil || err.Error() != elsewhere || gatheredOf() != "" {
		t.Fatalf("with the stats as they were before the run: %v", err)
	}
	// nor did it where the folder that was there is gone
	gone := leftByMutmut(t)
	after = mutateCommand(gone).Gather(gone)
	if err := os.RemoveAll(filepath.Join(gone, workFolder)); err != nil {
		t.Fatal(err)
	}
	if err := after(report, false); err == nil || err.Error() != elsewhere || gatheredOf() != "" {
		t.Fatalf("with mutmut's folder gone: %v", err)
	}
	after = mutateCommand(dir).Gather(dir)
	// a run that ended well wrote its stats anew, of the same length as before when nothing has changed
	written(dir, old.Add(time.Hour))
	if err := after(report, false); err != nil {
		t.Fatal(err)
	}
	if got := gatheredOf(); !strings.Contains(got, "shop.checkout.x_run__mutmut_1") {
		t.Fatalf("of a mutmut that ended well: %s", got)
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
	// a package of the repo's own that is called mutants is not mutmut's folder
	put(t, dir, map[string]string{"mutants/ooze.py": "def ooze(): pass\n"})
	if c := mutateCommand(dir); c.Note != note {
		t.Fatalf("note with a package called mutants = %q", c.Note)
	}
	// with the folder there, the person has been told
	put(t, dir, map[string]string{"mutants/pkg/mod.py.meta": "{}"})
	if c := mutateCommand(dir); c.Note != "" {
		t.Fatalf("note with the folder there = %q", c.Note)
	}
	// and where the repo has had the folder moved, it is not in mutants/ that mutmut keeps its copies
	moved := t.TempDir()
	put(t, moved, map[string]string{"work/" + statsFile: "{}"})
	if c := mutateCommand(moved); c.Note != "" {
		t.Fatalf("note with the folder moved = %q", c.Note)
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
	if c := coverageCommand(leftByMutmut(t)); !reflect.DeepEqual(c.Args, append(slices.Clone(plain), "--ignore=mutants")) {
		t.Fatalf("after mutmut: %v", c.Args)
	}
	// a folder that is only called mutants holds the repo's own tests
	dir := t.TempDir()
	put(t, dir, map[string]string{"mutants/test_ooze.py": "def test_ooze(): pass\n"})
	if c := coverageCommand(dir); !reflect.DeepEqual(c.Args, plain) {
		t.Fatalf("with a package called mutants: %v", c.Args)
	}
	// where the repo has had mutmut's folder moved, it is passed by under the name it has
	put(t, dir, map[string]string{"work/" + statsFile: "{}", "work/tests/test_shop.py": "def test_run(): pass\n"})
	if c := coverageCommand(dir); !reflect.DeepEqual(c.Args, append(slices.Clone(plain), "--ignore=work")) {
		t.Fatalf("with mutmut's folder moved: %v", c.Args)
	}
}

func TestScanLeavesOutTheCopiesMutmutKeepsOfTheCode(t *testing.T) {
	clean, err := Scan("testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	dir := leftByMutmut(t)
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
	// where the repo has had mutmut's folder moved, its stats tell it, whatever it is called
	moved := t.TempDir()
	put(t, moved, map[string]string{
		"shopflat/calc.py":           "def add(a, b): return a + b\n",
		".mutmut-cache/" + statsFile: "{}", ".mutmut-cache/shopflat/calc.py": "def x_add__mutmut_1(a, b): return a - b\n",
		"work/" + statsFile: "{}", "work/shopflat/calc.py": "def x_add__mutmut_1(a, b): return a - b\n",
	})
	if got := ids(moved); !reflect.DeepEqual(got, []string{"shopflat/calc.py"}) {
		t.Fatalf("with mutmut's folder moved: modules = %v", got)
	}
	// a folder with mutmut's folder in it is not mutmut's: a project below the scan's root keeps its code
	nested := t.TempDir()
	put(t, nested, map[string]string{
		"svc/app.py": "def serve(): pass\n", "svc/mutants/app.py": "def x_serve__mutmut_1(): pass\n",
		"svc/mutants/app.py.meta": "{}", "svc/mutants/" + statsFile: "{}",
	})
	if got := ids(nested); !reflect.DeepEqual(got, []string{"svc/app.py"}) {
		t.Fatalf("with a project below the root: modules = %v", got)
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
