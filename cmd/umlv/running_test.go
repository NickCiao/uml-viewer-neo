package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/lang/golang"
	"uml-viewer-neo/internal/metrics"
)

// slowly sets the Go sample's tests to a script that writes its report to
// the path it is given, which the script knows as $0.
func slowly(t *testing.T, dir, script string) {
	t.Helper()
	files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("[coverage]\ncommand = [\"sh\", \"-c\", %q, \"{report}\"]\n", script)})
}

// kept is the report of the Go sample's last test run and what umlv keeps
// of the run, as they are on disk.
func kept(t *testing.T, dir string) [2]string {
	t.Helper()
	var texts [2]string
	for i, name := range []string{".umlv/raw/cover.out", ".umlv/raw/go.tested.json"} {
		text, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		texts[i] = string(text)
	}
	return texts
}

// staged is what the Go sample's tests have written of their report so far,
// in the folder umlv gave their run, or "" for tests that are not running.
func staged(dir string) string {
	reports, _ := filepath.Glob(filepath.Join(dir, ".umlv/running/run-*/cover.out"))
	if len(reports) != 1 {
		return ""
	}
	text, _ := os.ReadFile(reports[0])
	return string(text)
}

// cleared reports whether nothing is left of the folders umlv gave test runs.
func cleared(dir string) bool {
	left, _ := filepath.Glob(filepath.Join(dir, ".umlv/running/*"))
	return len(left) == 0
}

func TestWhileTestsRunInAnotherUmlvTheReportBeforeThemIsStillTheOneRead(t *testing.T) {
	// Tests take minutes, and can write their report in steps. A page that
	// is served reads the report whenever it changes. Were the tests to
	// write where it reads, it would score the code by half a report, and
	// by one umlv knows nothing of yet: a file saved meanwhile would be
	// scored by lines that have moved.
	dir := copyShop(t)
	tested(t, dir)
	const cart = "github.com/acme/shop/internal/cart"
	whole := byID(readPage(t, dir))[cart].Functions

	// tests that write the start of their report, and the rest when told to go on
	goOn := filepath.Join(t.TempDir(), "go on")
	t.Cleanup(func() { os.WriteFile(goOn, nil, 0o644) }) // tests that wait are not left waiting when this one fails
	slowly(t, dir, fmt.Sprintf(`head -n 3 %q > "$0"; while [ ! -e %q ]; do sleep 0.01; done; cp %q "$0"`, goProfile(t), goOn, goProfile(t)))
	type said struct {
		code        int
		out, errOut string
	}
	ended := make(chan said, 1)
	go func() {
		code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
		ended <- said{code, out, errOut}
	}()
	eventually(t, "the tests write the start of their report", func() bool { return staged(dir) != "" })

	// what another umlv reads meanwhile, as a served page's does at every change
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	p := readPage(t, dir)
	if code != 0 || !strings.Contains(out, "2 green, 0 unlit") || errOut != "" || !p.StaleKnown || p.Stale != nil {
		t.Fatalf("while the tests run: exit %d, summary %q, stderr %q, stale %v known %v", code, out, errOut, p.Stale, p.StaleKnown)
	}
	if got := byID(p)[cart].Functions; !reflect.DeepEqual(got, whole) {
		t.Fatalf("while the tests run, the cart's functions are scored %+v, want them as the whole report before has them: %+v", got, whole)
	}
	// and a file saved meanwhile has changed since the tests it knows of
	add(t, dir, "internal/cart/cart.go", "\n// saved while the tests run\n")
	code, out, errOut, _ = umlv(t, "--no-open", dir)
	if p = readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || errOut != cartStale ||
		!p.StaleKnown || !reflect.DeepEqual(p.Stale, []string{"internal/cart/cart.go"}) || byID(p)[cart].Grade != facts.Unlit {
		t.Fatalf("with a file saved while the tests run: exit %d, summary %q, stderr %q, stale %v known %v", code, out, errOut, p.Stale, p.StaleKnown)
	}

	// The tests end. Their report is in its place, whole, with nothing left beside it, and the file changed while they ran.
	if err := os.WriteFile(goOn, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	run := <-ended
	p = readPage(t, dir)
	if run.code != 0 || !strings.Contains(run.out, "1 green, 1 unlit") || !strings.Contains(run.errOut, "umlv: 1 file changed while the tests ran, so its functions are not measured: internal/cart/cart.go. ") ||
		!p.StaleKnown || !reflect.DeepEqual(p.Stale, []string{"internal/cart/cart.go"}) {
		t.Fatalf("when the tests ended: exit %d, summary %q, stderr %q, stale %v known %v", run.code, run.out, run.errOut, p.Stale, p.StaleKnown)
	}
	profile, _ := os.ReadFile(goProfile(t))
	if got := kept(t, dir)[0]; got != string(profile) {
		t.Fatalf("the report in its place is not the one the tests wrote: %q", got)
	}
	if !cleared(dir) {
		t.Fatal("the folder the tests wrote in is still there")
	}
	// the run after reads the same
	code, out, errOut, _ = umlv(t, "--no-open", dir)
	if p = readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || errOut != cartStale || !p.StaleKnown {
		t.Fatalf("the run after: exit %d, summary %q, stderr %q, known %v", code, out, errOut, p.StaleKnown)
	}
}

// TestMain gives tests that are stopped a moment to end in, where umlv
// gives them ten seconds: most of the tests here that are stopped never
// hear of it, and are killed when that is up.
//
// Started with asItself set, these tests are umlv instead: for a test that
// needs a umlv it can end.
func TestMain(m *testing.M) {
	if os.Getenv(asItself) != "" {
		main()
	}
	metrics.Teardown = 300 * time.Millisecond
	os.Exit(m.Run())
}

const asItself = "UMLV_TESTS_AS_UMLV"

func TestAStoppedScanIsWaitedForLongerThanItsTestsAreGivenToEnd(t *testing.T) {
	// else umlv would be gone before them, with their folder left behind
	patiently(t)
	o, err := parseArgs([]string{"--metrics"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if o.clearing() <= metrics.Teardown {
		t.Errorf("a stopped scan is waited for %v, and its tests are given %v", o.clearing(), metrics.Teardown)
	}
	if o, _ := parseArgs(nil, io.Discard); o.clearing() != 0 {
		t.Errorf("a stopped scan that runs no tests is waited for %v", o.clearing())
	}
}

func TestWhatTheTestsSayAsTheyEndIsHeardThoughUmlvSaysNoMore(t *testing.T) {
	// umlv falls silent when it is stopped. The tests are not umlv: what
	// they say goes where umlv's words go, and not by way of umlv.
	dir := copyShop(t)
	ctx, cancel := context.WithCancelCause(context.Background())
	out := &stopsAt{word: "begun", stop: func() { cancel(metrics.PassOn{Signal: syscall.SIGTERM}) }}
	script := `trap 'echo clearing up; kill $worker; exit 3' TERM; sleep 5 & worker=$!; echo "beg""un"; wait`
	c := metrics.Command{Args: []string{"sh", "-c", script, "{report}"}, Report: ".umlv/raw/cover.out"}
	if _, ran := covering.run(ctx, dir, dir, lang.Source{Lang: golang.Lang}, true, c, quiet{ctx, out}); ran {
		t.Error("tests that were stopped ran to their end")
	}
	if said := out.said.String(); !strings.HasPrefix(said, "umlv: running ") || !strings.Contains(said, "clearing up\n") {
		t.Errorf("heard %q; want what umlv said before the stop and what the tests said after it", said)
	}
}

// patiently gives stopped tests the time umlv really gives them, for the
// length of a test.
func patiently(t *testing.T) {
	t.Helper()
	was := metrics.Teardown
	metrics.Teardown = 10 * time.Second
	t.Cleanup(func() { metrics.Teardown = was })
}

// unstopped keeps the signals that stop umlv from ending the tests, should
// one come when umlv is not listening.
func unstopped(t *testing.T) {
	t.Helper()
	heard := make(chan os.Signal, 4)
	signal.Notify(heard, os.Interrupt, syscall.SIGTERM)
	t.Cleanup(func() { signal.Stop(heard) })
}

func TestTestsThatHadNotBegunWhenUmlvWasStoppedAreNotRunAndKeepTheirReport(t *testing.T) {
	// a second source's tests, or the first's when the stop comes during the scan
	dir := copyShop(t)
	files(t, dir, map[string]string{"build/cover.out": "the report before\n"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := part{src: lang.Source{Lang: golang.Lang}, before: held{}}
	for _, script := range []string{"echo new > build/cover.out", `echo new > "$0"`} { // told where to write, or not
		c := metrics.Command{Args: []string{"sh", "-c", script, "{report}"}, Report: "build/cover.out"}
		if script == "echo new > build/cover.out" {
			c.Args = c.Args[:3]
		}
		var errOut bytes.Buffer
		if covering.reported(ctx, dir, dir, p, true, c, &errOut) || errOut.Len() != 0 {
			t.Errorf("%s: tests were run after the stop, or spoken of: %q", script, errOut.String())
		}
		if got, _ := os.ReadFile(filepath.Join(dir, "build/cover.out")); string(got) != "the report before\n" || !cleared(dir) {
			t.Errorf("%s: the report is %q after a stop that came before the tests", script, got)
		}
	}
}

func TestTestsWriteStraightToWhereUmlvsWordsGo(t *testing.T) {
	// through umlv, a terminal would be none to them, and umlv would wait for whatever they left running
	var out bytes.Buffer
	if got := direct(quiet{context.Background(), &out}); got != io.Writer(&out) {
		t.Errorf("direct of a quiet writer is %T", got)
	}
	if got := direct(&out); got != io.Writer(&out) {
		t.Errorf("direct of a plain writer is %T", got)
	}
}

func TestServingStoppedWhileItsTestsRunHasClearedUpWhenItEnds(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	was := kept(t, dir)
	slowly(t, dir, `echo half > "$0"; exec sleep 30`)
	s := begun(t, fixed, "--metrics", "--no-open", dir)
	eventually(t, "the tests write the start of their report", func() bool { return staged(dir) != "" })
	if err := s.stop(); err != nil {
		t.Errorf("serve returned %v when it was stopped, want nil", err)
	}
	// when umlv has ended, and not a moment after: nothing clears up once it is gone
	if !cleared(dir) {
		t.Error("the folder the tests wrote in is still there")
	}
	if got := kept(t, dir); got != was {
		t.Errorf("the report and what is kept of its run have changed: %q, was %q", got, was)
	}
}

// stopsAt is where tests write what they say. When they say the word, umlv
// is stopped: a moment later, so that they have ended by themselves and
// were not killed, and before umlv learns how they ended.
type stopsAt struct {
	word string
	stop context.CancelFunc
	said bytes.Buffer
}

func (s *stopsAt) Write(p []byte) (int, error) {
	if strings.Contains(string(p), s.word) {
		time.Sleep(50 * time.Millisecond)
		s.stop()
	}
	return s.said.Write(p)
}

func TestTestsThatEndByThemselvesAsUmlvIsStoppedHaveTheirReportDropped(t *testing.T) {
	// Tests that catch the Ctrl-C end by themselves, with a report cut
	// short, and an exit code like any failing run's or none at all.
	dir := copyShop(t)
	tested(t, dir)
	was := kept(t, dir)
	p := part{src: lang.Source{Lang: golang.Lang}, before: held{"internal/cart/cart.go": "as the stopped tests found it"}}
	for _, exit := range []string{"exit 0", "exit 2"} {
		ctx, cancel := context.WithCancel(context.Background())
		out := &stopsAt{word: "interrupted", stop: cancel}
		script := `echo half > "$0"; echo inter""rupted; ` + exit
		c := metrics.Command{Args: []string{"sh", "-c", script, "{report}"}, Report: ".umlv/raw/cover.out"}
		if covering.reported(ctx, dir, dir, p, true, c, out) {
			t.Errorf("tests that ended with %q as umlv was stopped: their report was taken", exit)
		}
		if !strings.Contains(out.said.String(), "interrupted\n") || strings.Contains(out.said.String(), "tests exited") {
			t.Errorf("tests that ended with %q as umlv was stopped: said %q", exit, out.said.String())
		}
		if !cleared(dir) {
			t.Errorf("after tests that ended with %q: the folder they wrote in is still there", exit)
		}
		if got := kept(t, dir); got != was {
			t.Errorf("after tests that ended with %q, the report and what is kept of its run have changed: %q, was %q", exit, got, was)
		}
	}
}

func TestTwoUmlvsRunningTheTestsAtOnceEachPlaceAWholeReport(t *testing.T) {
	// Two terminals, or a page being served and a run by hand. Each run
	// writes in a folder of its own, so neither takes the other's away.
	dir := copyShop(t)
	tested(t, dir)
	goOn := filepath.Join(t.TempDir(), "go on")
	t.Cleanup(func() { os.WriteFile(goOn, nil, 0o644) })
	slowly(t, dir, fmt.Sprintf(`head -n 3 %q > "$0"; while [ ! -e %q ]; do sleep 0.01; done; cp %q "$0"`, goProfile(t), goOn, goProfile(t)))
	type said struct {
		code        int
		out, errOut string
	}
	ended := make(chan said, 2)
	for range 2 {
		go func() {
			code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
			ended <- said{code, out, errOut}
		}()
	}
	eventually(t, "both runs write the start of their reports", func() bool {
		both, _ := filepath.Glob(filepath.Join(dir, ".umlv/running/run-*/cover.out"))
		return len(both) == 2
	})
	if err := os.WriteFile(goOn, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if run := <-ended; run.code != 0 || !strings.Contains(run.out, "2 green, 0 unlit") || strings.Contains(run.errOut, "could not") {
			t.Errorf("a run beside another: exit %d, summary %q, stderr %q", run.code, run.out, run.errOut)
		}
	}
	profile, _ := os.ReadFile(goProfile(t))
	if got := kept(t, dir)[0]; got != string(profile) || !cleared(dir) {
		t.Fatalf("the report in its place is not whole, or a run's folder is left: %q", got)
	}
	// and the report is known for the run after, which tells a file changed since
	add(t, dir, "internal/cart/cart.go", "\n// saved after the tests\n")
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || errOut != cartStale || !p.StaleKnown {
		t.Fatalf("the run after: exit %d, summary %q, stderr %q, known %v", code, out, errOut, p.StaleKnown)
	}
}

func TestATestCommandMayClearTheFolderItsReportGoesIn(t *testing.T) {
	// a clean before the build, as a makefile has: the report is written elsewhere meanwhile, and is not lost with the folder
	dir := copyShop(t)
	script := fmt.Sprintf(`rm -rf build && mkdir -p build && cp %q "$0"`, goProfile(t))
	files(t, dir, map[string]string{
		".umlv/policy.toml":   fmt.Sprintf("[coverage]\ncommand = [\"sh\", \"-c\", %q, \"{report}\"]\nreport = \"build/cover.out\"\n", script),
		"build/cover.out.new": "a file of theirs, which the clean removes and umlv does not\n",
	})
	for _, run := range []string{"first", "second"} {
		code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
		if code != 0 || !strings.Contains(out, "2 green, 0 unlit") || strings.Contains(errOut, "could not") || !cleared(dir) {
			t.Fatalf("the %s run: exit %d, summary %q, stderr %q", run, code, out, errOut)
		}
		if _, err := os.Stat(filepath.Join(dir, "build/cover.out")); err != nil {
			t.Fatalf("the %s run: %v", run, err)
		}
	}
}

func TestTestsThatAreNotToldWhereToWriteAreKeptTrackOfAllTheSame(t *testing.T) {
	// make cover, with the report where the makefile puts it: umlv gives the run no folder, and knows its report
	dir := copyShop(t)
	files(t, dir, map[string]string{
		".umlv/policy.toml": fmt.Sprintf("[coverage]\ncommand = [\"cp\", %q, \"build/cover.out\"]\nreport = \"build/cover.out\"\n", goProfile(t)),
		"build/keep":        "",
	})
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "2 green, 0 unlit") || strings.Contains(errOut, "changed") || !p.StaleKnown {
		t.Fatalf("the tests: exit %d, summary %q, stderr %q, known %v", code, out, errOut, p.StaleKnown)
	}
	if _, err := os.Stat(filepath.Join(dir, ".umlv/running")); err == nil {
		t.Error("a folder was made for a run that is not told where to write")
	}
	add(t, dir, "internal/cart/cart.go", "\n// saved after the tests\n")
	code, out, errOut, _ = umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || errOut != cartStale || !p.StaleKnown {
		t.Fatalf("the run after: exit %d, summary %q, stderr %q, known %v", code, out, errOut, p.StaleKnown)
	}
}

func TestTestsThatWriteNoReportDoNotLeaveTheOneBeforeThemToBeRead(t *testing.T) {
	// The tests may be other tests now, and code is not all that they cover differently for.
	dir := copyShop(t)
	tested(t, dir)
	slowly(t, dir, `exit 1`)
	code, out, errOut, _ := umlv(t, "--metrics", "--no-open", dir)
	if code != 0 || !strings.Contains(out, "none measured") || !strings.Contains(errOut, "umlv: tests exited with code 1; using whatever report they wrote\n") ||
		!strings.Contains(errOut, "umlv: no coverage report at "+filepath.Join(dir, ".umlv/raw/cover.out")+". ") {
		t.Fatalf("exit %d, summary %q, stderr %q", code, out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, ".umlv/raw/cover.out")); err == nil {
		t.Fatal("the report before is still there")
	}
	if code, out, _, _ = umlv(t, "--no-open", dir); code != 0 || !strings.Contains(out, "none measured") {
		t.Fatalf("the run after: exit %d, summary %q", code, out)
	}
}
