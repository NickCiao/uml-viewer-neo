package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/metrics"
)

// goMutants is the report gremlins wrote of the Go sample, by its full
// path: two mutants of Cart.Full, both killed, and one of Run, which lived.
func goMutants(t *testing.T) string {
	t.Helper()
	report, err := filepath.Abs("../../internal/lang/golang/testdata/mutants.json")
	if err != nil {
		t.Fatal(err)
	}
	return report
}

// gremlins puts a program of that name first on PATH, in place of the real
// one, which no test needs installed. It does what the script says: $3 is
// where umlv told it to write its report.
func gremlins(t *testing.T, script string) {
	t.Helper()
	bin := t.TempDir()
	asRun := "[ \"$1\" = unleash ] && [ \"$2\" = --output ] && [ $# = 3 ] || { echo \"not as gremlins is run: $*\" >&2; exit 2; }\n"
	if err := os.WriteFile(filepath.Join(bin, "gremlins"), []byte("#!/bin/sh\n"+asRun+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// writes is a script that writes the Go sample's report.
func writes(t *testing.T) string { return fmt.Sprintf("cp '%s' \"$3\"", goMutants(t)) }

// reportOf is a script that writes a report of one file's mutants, each
// said as "<line> <STATUS>".
func reportOf(file string, mutants ...string) string {
	var list []string
	for _, m := range mutants {
		line, status, _ := strings.Cut(m, " ")
		list = append(list, fmt.Sprintf(`{"status": %q, "line": %s}`, status, line))
	}
	return fmt.Sprintf("cat > \"$3\" <<'END'\n{\"schema_version\": 1, \"files\": [{\"file_name\": %q, \"mutations\": [%s]}]}\nEND", file, strings.Join(list, ", "))
}

const (
	cartID = "github.com/acme/shop/internal/cart"
	shopID = "github.com/acme/shop"

	cartMutantsStale = "umlv: 1 file has changed since the mutation tool last ran, so the mutants of its functions are not counted: internal/cart/cart.go. Run umlv --mutate to measure them again.\n"
	runsGremlins     = "umlv: running gremlins unleash --output {report}\n"
)

// scan runs umlv on dir, which must end well.
func scan(t *testing.T, dir string, args ...string) (out, errOut string, p facts.Page) {
	t.Helper()
	code, out, errOut, _ := umlv(t, append(args, "--no-open", dir)...)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, errOut)
	}
	return out, errOut, readPage(t, dir)
}

func lamp(grade facts.Grade, killed, survived, uncovered int) *facts.Mutation {
	return &facts.Mutation{Grade: grade, Mutants: facts.Mutants{Killed: killed, Survived: survived, Uncovered: uncovered}}
}

func TestMutateRunsTheMutationToolAndLightsTheSecondLamps(t *testing.T) {
	dir := copyShop(t)
	gremlins(t, "[ -f go.mod ] || { echo 'not run in the source' >&2; exit 3; }\n"+writes(t))

	// without --mutate, and with no report yet, the page has no second lamps and nothing is said of them
	out, errOut, p := scan(t, dir)
	if p.Mutation != nil || strings.Contains(out, "mutants") || strings.Contains(errOut, "gremlins") || strings.Contains(errOut, "mutation") {
		t.Fatalf("before the mutation tool ran: mutation %+v, summary %q, stderr %q", p.Mutation, out, errOut)
	}

	lit := func(when, out string, p facts.Page) {
		t.Helper()
		if !strings.HasPrefix(out, "umlv: 2 modules, none measured (run with --metrics); mutants: 1 red, 0 amber, 1 green, 0 unlit → ") {
			t.Fatalf("%s: summary %q", when, out)
		}
		if p.Mutation == nil || p.Mutation.At == "" || !p.Mutation.StaleKnown || p.Mutation.Stale != nil || !reflect.DeepEqual(p.Mutation.Bands, metrics.KilledBands) {
			t.Fatalf("%s: mutation = %+v", when, p.Mutation)
		}
		m := byID(p)
		cart, shop := m[cartID], m[shopID]
		if !reflect.DeepEqual(cart.Mutation, lamp(facts.Green, 2, 0, 0)) || !reflect.DeepEqual(shop.Mutation, lamp(facts.Red, 0, 1, 0)) {
			t.Fatalf("%s: cart %+v, shop %+v", when, cart.Mutation, shop.Mutation)
		}
		for _, f := range append(cart.Functions, shop.Functions...) {
			want := map[string]*facts.Mutants{"Cart.Full": {Killed: 2}, "Run": {Survived: 1}}[f.Name]
			if !reflect.DeepEqual(f.Mutants, want) {
				t.Errorf("%s: %s has %+v, want %+v", when, f.Name, f.Mutants, want)
			}
		}
		// the first lamps are unlit: no test ran for them
		if cart.Grade != facts.Unlit || shop.Grade != facts.Unlit || p.CoverageAt != "" {
			t.Fatalf("%s: first lamps %s and %s, coverage at %q", when, cart.Grade, shop.Grade, p.CoverageAt)
		}
	}

	out, errOut, p = scan(t, dir, "--mutate")
	if !strings.Contains(errOut, runsGremlins) || strings.Contains(errOut, "changed") {
		t.Fatalf("stderr %q", errOut)
	}
	lit("with --mutate", out, p)
	for _, kept := range []string{".umlv/raw/go.mutants.json", ".umlv/raw/go.mutated.json"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s: %v", kept, err)
		}
	}
	if left, _ := os.ReadDir(filepath.Join(dir, ".umlv/running")); len(left) != 0 {
		t.Errorf("left in .umlv/running: %v", left)
	}

	// a run without --mutate reads the report where it is, and runs nothing
	ranAt := p.Mutation.At
	out, errOut, p = scan(t, dir)
	if strings.Contains(errOut, "running") || p.Mutation == nil || p.Mutation.At != ranAt {
		t.Fatalf("read again: stderr %q, mutation %+v, was at %q", errOut, p.Mutation, ranAt)
	}
	lit("read again", out, p)
}

func TestTheTestsAndTheMutationToolAreEachRunOnlyWhenAsked(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	gremlins(t, writes(t))
	const both = "umlv: 2 modules: 0 red, 0 amber, 2 green, 0 unlit; mutants: 1 red, 0 amber, 1 green, 0 unlit → "
	runsTests := "umlv: running cp " + goProfile(t)

	// --mutate alone leaves the coverage report as it is
	out, errOut, _ := scan(t, dir, "--mutate")
	if !strings.HasPrefix(out, both) || !strings.Contains(errOut, runsGremlins) || strings.Contains(errOut, runsTests) || strings.Contains(errOut, "changed") {
		t.Fatalf("--mutate: summary %q, stderr %q", out, errOut)
	}
	// --metrics alone leaves the mutation report
	out, errOut, _ = scan(t, dir, "--metrics")
	if !strings.HasPrefix(out, both) || strings.Contains(errOut, runsGremlins) || !strings.Contains(errOut, runsTests) || strings.Contains(errOut, "changed") {
		t.Fatalf("--metrics: summary %q, stderr %q", out, errOut)
	}
	// with both, the tests run first: a mutation tool wants them passing
	out, errOut, _ = scan(t, dir, "--metrics", "--mutate")
	tests, tool := strings.Index(errOut, runsTests), strings.Index(errOut, runsGremlins)
	if !strings.HasPrefix(out, both) || tests < 0 || tool < tests || strings.Contains(errOut, "changed") {
		t.Fatalf("both: summary %q, stderr %q", out, errOut)
	}
}

func TestAFileChangedSinceTheMutationToolRanHasItsMutantsLeftOut(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	gremlins(t, writes(t))
	scan(t, dir, "--mutate")
	second := func(p facts.Page) (cart, shop *facts.Mutation) {
		return byID(p)[cartID].Mutation, byID(p)[shopID].Mutation
	}

	// cart.go is another file now: its mutants were told by line, as its coverage was
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	out, errOut, p := scan(t, dir)
	if !strings.Contains(errOut, cartStale) || !strings.Contains(errOut, cartMutantsStale) ||
		!strings.Contains(out, "1 green, 1 unlit; mutants: 1 red, 0 amber, 0 green, 1 unlit") {
		t.Fatalf("with cart.go changed: summary %q, stderr %q", out, errOut)
	}
	cart, shop := second(p)
	if !slices.Equal(p.Mutation.Stale, []string{"internal/cart/cart.go"}) || cart != nil || !reflect.DeepEqual(shop, lamp(facts.Red, 0, 1, 0)) {
		t.Fatalf("stale = %v, cart %+v, shop %+v", p.Mutation.Stale, cart, shop)
	}
	for _, f := range byID(p)[cartID].Functions {
		if f.Mutants != nil {
			t.Errorf("%s of the changed file has mutants: %+v", f.Name, f.Mutants)
		}
	}

	// The tests run again, and the mutation tool does not: the tests ran what cart.go holds now,
	// and the mutation report is no newer for it.
	out, errOut, p = scan(t, dir, "--metrics")
	if strings.Contains(errOut, cartStale) || !strings.Contains(errOut, cartMutantsStale) ||
		!strings.Contains(out, "2 green, 0 unlit; mutants: 1 red, 0 amber, 0 green, 1 unlit") {
		t.Fatalf("with the tests run again: summary %q, stderr %q", out, errOut)
	}
	if cart, _ := second(p); cart != nil || p.Stale != nil || !slices.Equal(p.Mutation.Stale, []string{"internal/cart/cart.go"}) {
		t.Fatalf("with the tests run again: cart %+v, stale %v, mutants stale %v", cart, p.Stale, p.Mutation.Stale)
	}

	// the mutation tool runs again: it made its mutants of what the file holds now
	out, errOut, p = scan(t, dir, "--mutate")
	if strings.Contains(errOut, "changed") || !strings.Contains(out, "2 green, 0 unlit; mutants: 1 red, 0 amber, 1 green, 0 unlit") {
		t.Fatalf("with the mutation tool run again: summary %q, stderr %q", out, errOut)
	}
	if cart, _ := second(p); !reflect.DeepEqual(cart, lamp(facts.Green, 2, 0, 0)) || p.Mutation.Stale != nil {
		t.Fatalf("with the mutation tool run again: cart %+v, stale %v", cart, p.Mutation.Stale)
	}

	// And the other way about: shop.go changes, and only the mutation tool runs again.
	add(t, dir, "shop.go", "\n// more\n")
	const shopStale = "umlv: 1 file has changed since the tests last ran, so its functions are not measured: shop.go. Run umlv --metrics to measure them again.\n"
	out, errOut, p = scan(t, dir, "--mutate")
	if !strings.Contains(errOut, shopStale) || strings.Contains(errOut, "mutation tool last ran") ||
		!strings.Contains(out, "1 green, 1 unlit; mutants: 1 red, 0 amber, 1 green, 0 unlit") {
		t.Fatalf("with shop.go changed and the mutation tool run: summary %q, stderr %q", out, errOut)
	}
	if !slices.Equal(p.Stale, []string{"shop.go"}) || p.Mutation.Stale != nil || byID(p)[shopID].Grade != facts.Unlit {
		t.Fatalf("stale %v, mutants stale %v, shop %s", p.Stale, p.Mutation.Stale, byID(p)[shopID].Grade)
	}
}

func TestAFileChangedWhileTheMutationToolRanHasItsMutantsLeftOut(t *testing.T) {
	dir := copyShop(t)
	// The tool takes its time, and someone goes on working: cart.go is saved before the report is
	// written. Which of the two the mutants were made of, no one can tell.
	gremlins(t, "echo '// saved meanwhile' >> internal/cart/cart.go\n"+writes(t))
	out, errOut, p := scan(t, dir, "--mutate")
	const during = "umlv: 1 file changed while the mutation tool ran, so the mutants of its functions are not counted: internal/cart/cart.go. Run umlv --mutate again to measure them.\n"
	if !strings.Contains(errOut, during) || !strings.Contains(out, "mutants: 1 red, 0 amber, 0 green, 1 unlit") || !slices.Equal(p.Mutation.Stale, []string{"internal/cart/cart.go"}) {
		t.Fatalf("summary %q, stderr %q, stale %v", out, errOut, p.Mutation.Stale)
	}
	// read again, it is a file that has changed since
	if _, errOut, _ = scan(t, dir); !strings.Contains(errOut, cartMutantsStale) {
		t.Fatalf("read again: stderr %q", errOut)
	}
}

func TestAMutationReportUmlvDidNotSeeWrittenIsTakenAsItIs(t *testing.T) {
	dir := copyShop(t)
	// written by the person's own run of gremlins, or by CI: what the files held then is not known
	data, _ := os.ReadFile(goMutants(t))
	files(t, dir, map[string]string{".umlv/raw/go.mutants.json": string(data)})
	out, errOut, p := scan(t, dir)
	if !strings.Contains(out, "mutants: 1 red, 0 amber, 1 green, 0 unlit") || strings.Contains(errOut, "changed") || p.Mutation == nil || p.Mutation.StaleKnown {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
}

func TestMutateSaysWhatTheMutationToolCouldNotJudge(t *testing.T) {
	dir := copyShop(t)
	gremlins(t, reportOf("shop.go", "13 KILLED", "13 TIMED OUT", "13 ERRORED", "13 NOT VIABLE", "13 SKIPPED"))
	out, errOut, p := scan(t, dir, "--mutate")
	const two = "umlv: the mutation tool could not judge 2 of the go mutants, as when their tests time out; they are counted neither way\n"
	if !strings.Contains(errOut, two) || !strings.Contains(out, "mutants: 0 red, 0 amber, 1 green, 1 unlit") || !reflect.DeepEqual(byID(p)[shopID].Mutation, lamp(facts.Green, 1, 0, 0)) {
		t.Fatalf("summary %q, stderr %q, shop %+v", out, errOut, byID(p)[shopID].Mutation)
	}
	// read again without --mutate, it is not said again: the run that asked has heard it
	if _, errOut, _ = scan(t, dir); strings.Contains(errOut, "judge") {
		t.Fatalf("read again: stderr %q", errOut)
	}
	gremlins(t, reportOf("shop.go", "13 FLAKY"))
	const one = "umlv: the mutation tool could not judge 1 of the go mutants, as when its tests time out; it is counted neither way\n"
	if out, errOut, _ = scan(t, dir, "--mutate"); !strings.Contains(errOut, one) || !strings.Contains(out, "mutants: 0 red, 0 amber, 0 green, 2 unlit") {
		t.Fatalf("with one: summary %q, stderr %q", out, errOut)
	}
}

func TestAMutantOutsideEveryFunctionIsNotCounted(t *testing.T) {
	dir := copyShop(t)
	// line 3 of shop.go is above its functions: a constant's value, say
	gremlins(t, reportOf("shop.go", "3 LIVED", "13 KILLED"))
	if _, _, p := scan(t, dir, "--mutate"); !reflect.DeepEqual(byID(p)[shopID].Mutation, lamp(facts.Green, 1, 0, 0)) {
		t.Fatalf("shop = %+v", byID(p)[shopID].Mutation)
	}
}

func TestAMutationToolThatEndsBadlyStillHasItsReportRead(t *testing.T) {
	dir := copyShop(t)
	// gremlins ends with 10 when the repo's own .gremlins.yaml sets a threshold the run is under
	gremlins(t, writes(t)+"\nexit 10")
	out, errOut, _ := scan(t, dir, "--mutate")
	if !strings.Contains(errOut, "umlv: the mutation tool exited with code 10; using whatever report it wrote\n") || !strings.Contains(out, "mutants: 1 red, 0 amber, 1 green, 0 unlit") {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
}

func TestMutateWithoutAReportSaysWhyAndLightsNothing(t *testing.T) {
	const hint = "Go's mutants are made by gremlins, which needs `go test ./...` to pass."
	cases := []struct{ name, script, want string }{
		{"the tests fail, and gremlins writes nothing", "echo 'ERROR: failed to gather coverage' >&2; exit 1",
			"umlv: the mutation tool exited with code 1; using whatever report it wrote\numlv: no mutation report at "},
		{"a report of a dry run", reportOf("shop.go", "13 RUNNABLE"),
			"umlv: could not read the mutation report: it is of a dry run, which judges no mutant. " + hint},
		{"a report umlv cannot read", "echo '{\"schema_version\": 7}' > \"$3\"",
			"umlv: could not read the mutation report: it says schema_version 7, and umlv reads 1, which gremlins writes from 0.9 on. " + hint},
	}
	for _, c := range cases {
		dir := copyShop(t)
		gremlins(t, writes(t))
		scan(t, dir, "--mutate") // an older report is in place
		gremlins(t, c.script)
		out, errOut, p := scan(t, dir, "--mutate")
		if !strings.Contains(errOut, c.want) || !strings.Contains(errOut, hint) || strings.Contains(out, "mutants") || p.Mutation != nil {
			t.Errorf("%s: summary %q, stderr %q, mutation %+v", c.name, out, errOut, p.Mutation)
		}
	}
}

func TestMutateWithoutGremlinsSaysHowToInstallIt(t *testing.T) {
	dir := copyShop(t)
	gremlins(t, writes(t))
	scan(t, dir, "--mutate") // an older report is in place
	// a PATH with Go on it, which the scan needs, and nothing else
	goTool, err := exec.LookPath("go")
	if err != nil {
		t.Skip("needs go on PATH")
	}
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte(fmt.Sprintf("#!/bin/sh\nexec '%s' \"$@\"\n", goTool)), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	out, errOut, p := scan(t, dir, "--mutate")
	const missing = "umlv: gremlins is not installed or not on PATH; install it with `go install github.com/go-gremlins/gremlins/cmd/gremlins@latest`\n"
	// the older report is not read: it is older than the request
	if !strings.Contains(errOut, missing) || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
}

func TestMutateSaysWhichLanguageHasNoMutationToolYet(t *testing.T) {
	dir := copySample(t, "python")
	out, errOut, p := scan(t, dir, "--mutate")
	if !strings.Contains(errOut, "umlv: no mutation tool is known for python yet, so it has no second lamps\n") || strings.Contains(out, "mutants") || p.Mutation != nil {
		t.Fatalf("summary %q, stderr %q, mutation %+v", out, errOut, p.Mutation)
	}
	// and without --mutate nothing is said of it
	if _, errOut, _ = scan(t, dir); strings.Contains(errOut, "mutation") {
		t.Fatalf("without --mutate: stderr %q", errOut)
	}
}

func TestASourceInASubFolderIsMutatedThereAndItsReportKeptInTheRepos(t *testing.T) {
	shop := copyTree(t, "../../internal/lang/golang/testdata/shop", "my repo/services/shop")
	dir := filepath.Dir(filepath.Dir(shop))
	files(t, dir, map[string]string{
		".umlv/policy.toml": "[[sources]]\nlang = \"python\"\n\n[[sources]]\nlang = \"go\"\nroot = \"services/shop\"\n",
		"tool.py":           "def run():\n    return 1\n",
	})
	gremlins(t, "[ -f go.mod ] || { echo 'not run in the source' >&2; exit 3; }\n"+writes(t))
	out, errOut, p := scan(t, dir, "--mutate")
	if !strings.Contains(errOut, "umlv: running gremlins unleash --output {report} in services/shop\n") ||
		!strings.Contains(errOut, "umlv: no mutation tool is known for python yet, so it has no second lamps\n") {
		t.Fatalf("stderr %q", errOut)
	}
	// the Python module's second lamp is unlit: its source has no report
	if !strings.Contains(out, "mutants: 1 red, 0 amber, 1 green, 1 unlit") {
		t.Fatalf("summary %q", out)
	}
	for _, kept := range []string{".umlv/raw/services/shop/go.mutants.json", ".umlv/raw/services/shop/go.mutated.json"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Errorf("%s: %v", kept, err)
		}
	}
	if _, err := os.Stat(filepath.Join(shop, ".umlv")); err == nil {
		t.Error("umlv wrote in the source's own folder")
	}
	var run *facts.PageFunction
	for _, m := range p.Modules {
		for i, f := range m.Functions {
			if f.Name == "Run" {
				run = &m.Functions[i]
			}
		}
	}
	// the report tells its files from the source's folder, and the page from the repo's
	if run == nil || run.File != "services/shop/shop.go" || !reflect.DeepEqual(run.Mutants, &facts.Mutants{Survived: 1}) {
		t.Fatalf("Run = %+v", run)
	}
	add(t, dir, "services/shop/shop.go", "\n// more\n")
	const stale = "umlv: 1 file has changed since the mutation tool last ran, so the mutants of its functions are not counted: services/shop/shop.go. Run umlv --mutate to measure them again.\n"
	if _, errOut, _ = scan(t, dir); !strings.Contains(errOut, stale) {
		t.Fatalf("with shop.go changed: stderr %q", errOut)
	}
}

func TestOnlyTheFirstScanOfAServedPageRunsTheMutationTool(t *testing.T) {
	first, later := options{mutate: true}, options{mutate: true, later: true}
	if !first.mutates() || !first.runs() || first.tests() || first.clearing() == 0 {
		t.Errorf("the first scan: mutates %v, runs %v, tests %v, clearing %v", first.mutates(), first.runs(), first.tests(), first.clearing())
	}
	if later.mutates() || later.runs() || later.clearing() != 0 {
		t.Errorf("a later scan: mutates %v, runs %v, clearing %v", later.mutates(), later.runs(), later.clearing())
	}
	if both := (options{metrics: true, mutate: true}); !both.tests() || !both.mutates() || !both.runs() {
		t.Errorf("with both flags: %+v", both)
	}
}

func TestUsageNamesMutate(t *testing.T) {
	code, _, errOut, _ := umlv(t, "--no-such-flag")
	if code == 0 || !strings.Contains(errOut, "[--mutate]") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
}

// testdata/bakery.mutants.json is what gremlins wrote of the tutorial's
// example. It tells its mutants by line, so when the example changes the
// report is to be written again, by `umlv --mutate examples/bakery` with
// gremlins installed, and the tutorial read against the new numbers.
func TestTheTutorialExampleLightsTheSecondLampsTheTutorialDescribes(t *testing.T) {
	dir := copyTree(t, "../../examples/bakery", "bakery")
	report, err := filepath.Abs("testdata/bakery.mutants.json")
	if err != nil {
		t.Fatal(err)
	}
	gremlins(t, fmt.Sprintf("cp '%s' \"$3\"", report))
	out, _, p := scan(t, dir, "--mutate")
	if !strings.Contains(out, "mutants: 2 red, 1 amber, 3 green, 0 unlit") {
		t.Fatalf("summary %q", out)
	}
	got := map[string]*facts.Mutation{}
	for _, m := range p.Modules {
		got[m.ID] = m.Mutation
	}
	want := map[string]*facts.Mutation{
		// main is simple, and nothing tests it
		"bakery/cmd/bakery":  lamp(facts.Red, 0, 0, 1),
		"bakery/menu":        lamp(facts.Green, 1, 0, 0),
		"bakery/money":       lamp(facts.Green, 6, 1, 0),
		"bakery/orders/cart": lamp(facts.Green, 6, 0, 0),
		// 5 of 7: Pay is fully covered, and its one mutant lived
		"bakery/orders/checkout": lamp(facts.Amber, 5, 2, 0),
		// Daily has 29 mutants and no test runs any of them
		"bakery/report": lamp(facts.Red, 2, 0, 29),
	}
	if !reflect.DeepEqual(got, want) {
		for id, m := range got {
			t.Logf("%s: %+v", id, m)
		}
		t.Fatal("the second lamps are not the tutorial's")
	}
	mutants := map[string]facts.Mutants{}
	for _, m := range p.Modules {
		for _, f := range m.Functions {
			if f.Mutants != nil {
				mutants[f.Name] = *f.Mutants
			}
		}
	}
	if mutants["Pay"] != (facts.Mutants{Survived: 1}) || mutants["Daily"] != (facts.Mutants{Uncovered: 29}) || mutants["main"] != (facts.Mutants{Uncovered: 1}) {
		t.Fatalf("Pay %+v, Daily %+v, main %+v", mutants["Pay"], mutants["Daily"], mutants["main"])
	}
	// orders/ takes the mutants of all inside together: 11 of 13
	if got := p.Folders["orders"].Mutation; !reflect.DeepEqual(got, lamp(facts.Green, 11, 2, 0)) {
		t.Fatalf("orders/ = %+v", got)
	}
}
