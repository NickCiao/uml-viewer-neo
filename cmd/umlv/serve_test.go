package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/lang/golang"
	"uml-viewer-neo/internal/metrics"
)

// shared is a buffer two goroutines can use: the server writes, the test reads.
type shared struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *shared) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *shared) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// eventually waits for what is said to hold, and fails the test if it never does.
func eventually(t *testing.T, what string, holds func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if holds() {
			return
		}
	}
	t.Fatalf("never happened: %s", what)
}

type serving struct {
	url         string
	out, errOut *shared
	opened      func() []string
	stop        func() error // ends the serving and returns what serve returned
}

var servingAt = regexp.MustCompile(`umlv: serving (http://127\.0\.0\.1:\d+/), and scanning again when a file changes; Ctrl-C stops\n`)

// served runs umlv --serve with the arguments given, on a free port and
// looking for changes every few milliseconds, and waits until it says where.
func served(t *testing.T, args ...string) serving {
	t.Helper()
	s := begun(t, fixed, args...)
	s.wait(t)
	return *s
}

// begun starts umlv --serve as served does, with a clock of the test's own,
// and does not wait for it to say anything. stop ends it, and fails the
// test when that takes more than a moment.
func begun(t *testing.T, now func() time.Time, args ...string) *serving {
	t.Helper()
	old := tick
	tick = 5 * time.Millisecond
	o, err := parseArgs(append([]string{"--serve", "--port", "0"}, args...), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s := &serving{out: &shared{}, errOut: &shared{}}
	var mu sync.Mutex
	var opened []string
	s.opened = func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, opened...) }
	open := func(p string) error { mu.Lock(); defer mu.Unlock(); opened = append(opened, p); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, o, s.out, s.errOut, open, now) }()
	s.stop = func() error {
		cancel()
		select {
		case err := <-done:
			done <- err
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("serve did not return when its context was done")
			return nil
		}
	}
	t.Cleanup(func() { s.stop(); tick = old })
	return s
}

// wait waits until umlv says where it serves.
func (s *serving) wait(t *testing.T) {
	t.Helper()
	eventually(t, "umlv says where it serves: "+s.errOut.String(), func() bool { return servingAt.MatchString(s.out.String()) })
	s.url = servingAt.FindStringSubmatch(s.out.String())[1]
}

// gate is a clock a test can shut. A scan asks the time once it has read
// the code and before it writes the page: while the gate is shut it waits
// there, and says so on waiting.
type gate struct {
	mu      sync.Mutex
	shut    chan struct{}
	waiting chan struct{}
}

func shutGate() *gate {
	return &gate{shut: make(chan struct{}), waiting: make(chan struct{}, 16)}
}

func (g *gate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.shut = make(chan struct{})
}

func (g *gate) open() {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.shut != nil {
		close(g.shut)
		g.shut = nil
	}
}

func (g *gate) now() time.Time {
	g.mu.Lock()
	shut := g.shut
	g.mu.Unlock()
	if shut != nil {
		g.waiting <- struct{}{}
		<-shut
	}
	return fixed()
}

// reached waits for a scan to come to the gate.
func (g *gate) reached(t *testing.T) {
	t.Helper()
	select {
	case <-g.waiting:
	case <-time.After(20 * time.Second):
		t.Fatal("no scan came as far as asking the time")
	}
}

func fetch(t *testing.T, url string) string {
	t.Helper()
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 {
		t.Fatalf("%s: status %d: %s", url, res.StatusCode, body)
	}
	return string(body)
}

var follows = regexp.MustCompile(`<body data-live="events" data-scan="([0-9a-f]+)">`)

// followed opens the events the served page says to follow, as the page
// would, and returns a function that reads the next one.
func followed(t *testing.T, s serving) func() (name, data string) {
	t.Helper()
	events := listened(t, s)
	return func() (string, string) {
		t.Helper()
		select {
		case e := <-events:
			return e[0], e[1]
		case <-time.After(20 * time.Second):
			t.Fatalf("no event came; umlv said %s%s", s.out, s.errOut)
			return "", ""
		}
	}
}

// listened opens the events the served page says to follow, and returns
// them as they come: the name and the data of each.
func listened(t *testing.T, s serving) chan [2]string {
	t.Helper()
	m := follows.FindStringSubmatch(fetch(t, s.url))
	if m == nil {
		t.Fatal("the served page does not say where to hear of the next scan")
	}
	res, err := http.Get(s.url + "events?since=" + m[1])
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { res.Body.Close() })
	events := make(chan [2]string, 16)
	go func() {
		var e [2]string
		lines := bufio.NewScanner(res.Body)
		lines.Buffer(nil, 1<<24)
		for lines.Scan() {
			switch field, value, _ := strings.Cut(lines.Text(), ": "); field {
			case "event":
				e[0] = value
			case "data":
				e[1] = value
			case "":
				events <- e
			}
		}
	}()
	return events
}

func modules(t *testing.T, data string) []string {
	t.Helper()
	var p facts.Page
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		t.Fatalf("the page's data does not read as a page: %v\n%s", err, data)
	}
	var ids []string
	for _, m := range p.Modules {
		ids = append(ids, m.ID)
	}
	return ids
}

func TestServeShowsTheOpenPageEachScanAfterAFileChanges(t *testing.T) {
	dir := copyShop(t)
	s := served(t, dir)
	if opened := s.opened(); len(opened) != 1 || opened[0] != s.url {
		t.Errorf("opened %v, want the served page at %s", opened, s.url)
	}
	if page := fetch(t, s.url); !strings.Contains(page, "<title>my shop · umlv</title>") {
		t.Errorf("the page served is not the repo's page:\n%.300s", page)
	}
	next := followed(t, s)

	files(t, dir, map[string]string{"internal/till/till.go": "package till\n\nfunc Ring() int { return 1 }\n"})
	name, data := next()
	if got := modules(t, data); name != "page" || len(got) != 3 || !strings.Contains(strings.Join(got, " "), "shop/internal/till") {
		t.Fatalf("after a folder was added: event %q with modules %v; want a page with the new module", name, got)
	}
	if out := s.out.String(); strings.Count(out, "umlv: 2 modules") != 1 || strings.Count(out, "umlv: 3 modules") != 1 {
		t.Errorf("umlv said:\n%s\nwant a summary of the first scan and one of the second", out)
	}
	if got := len(readPage(t, dir).Modules); got != 3 {
		t.Errorf("the page on disk has %d modules, want the 3 of the last scan", got)
	}
	if again := followed(t, s); again == nil || !strings.Contains(fetch(t, s.url), "shop/internal/till") {
		t.Error("the page served after the second scan is not that scan's")
	}

	// A scan that fails is said, and the page of the last good scan stays.
	policy := filepath.Join(dir, ".umlv/policy.toml")
	good, _ := os.ReadFile(policy)
	os.WriteFile(policy, []byte("omit = 3\n"), 0o644)
	if name, data := next(); name != "problem" || !strings.Contains(data, "policy.toml") {
		t.Fatalf("after the policy was broken: event %q with %s; want a problem naming the policy", name, data)
	}
	if errOut := s.errOut.String(); !strings.Contains(errOut, "umlv: ") || !strings.Contains(errOut, "policy.toml") {
		t.Errorf("umlv did not say the scan failed: %q", errOut)
	}
	if !strings.Contains(fetch(t, s.url), "shop/internal/till") {
		t.Error("after a failed scan the last good page is no longer served")
	}

	// The scan is not tried again until something changes.
	time.Sleep(20 * tick)
	if errOut := s.errOut.String(); strings.Count(errOut, "policy.toml") != 1 {
		t.Errorf("umlv said the scan failed more than once, with nothing changed in between:\n%s", errOut)
	}

	// Mended, the same page is scanned again, and the problem is over.
	os.WriteFile(policy, good, 0o644)
	if name, data := next(); name != "problem" || data != `""` {
		t.Fatalf("after the policy was mended: event %q with %s; want an empty problem", name, data)
	}

	if err := s.stop(); err != nil {
		t.Errorf("serve returned %v when it was stopped, want nil", err)
	}
}

func TestServeRunsTheTestsOnceAndThenReadsTheirReportWheneverItIsWritten(t *testing.T) {
	if testing.Short() {
		t.Skip("runs the sample repo's own go test")
	}
	dir := copyShop(t)
	s := served(t, "--metrics", "--no-open", dir)
	if len(s.opened()) != 0 {
		t.Errorf("opened %v with --no-open", s.opened())
	}
	if out := s.out.String(); !strings.Contains(out, "2 modules: 0 red, 0 amber, 2 green, 0 unlit") {
		t.Fatalf("the first scan said %q, want both modules measured", out)
	}
	next := followed(t, s)

	// The report is written anew with nothing covered, as another test run might. Beside it is
	// what umlv keeps of its own run, which says nothing of this one.
	reports, _ := filepath.Glob(filepath.Join(dir, ".umlv/raw/*.out"))
	if kept, _ := filepath.Glob(filepath.Join(dir, ".umlv/raw/*")); len(reports) != 1 || len(kept) != 2 {
		t.Fatalf("in .umlv/raw: %v, want one report and what umlv keeps of the run", kept)
	}
	report, _ := os.ReadFile(reports[0])
	os.WriteFile(reports[0], regexp.MustCompile(`(?m) \d+$`).ReplaceAll(report, []byte(" 0")), 0o644)
	name, data := next()
	var p facts.Page
	json.Unmarshal([]byte(data), &p)
	measured, covered := 0, 0.0
	for _, m := range p.Modules {
		for _, f := range m.Functions {
			if f.Coverage != nil {
				measured++
				covered += *f.Coverage
			}
		}
	}
	if name != "page" || measured == 0 || covered != 0 {
		t.Errorf("after the report was rewritten: event %q, %d functions measured, coverage adding up to %v; want the page with nothing covered", name, measured, covered)
	}
	if errOut := s.errOut.String(); strings.Count(errOut, "umlv: running") != 1 {
		t.Errorf("the tests ran more or less than once:\n%s", errOut)
	}
	if out := s.out.String(); strings.Count(out, "umlv: 2 modules") != 2 {
		t.Errorf("umlv scanned more or less than twice:\n%s", out)
	}
}

func TestServeScansAgainForAFileSavedWhileItWasScanning(t *testing.T) {
	dir := copyShop(t)
	old := tick
	tick = 5 * time.Millisecond
	defer func() { tick = old }()
	o, err := parseArgs([]string{"--serve", "--port", "0", "--no-open", dir}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	// The scan asks the time as it goes: the first to ask finds a file saved
	// under it, too late or too early to say which.
	var saved sync.Once
	now := func() time.Time {
		saved.Do(func() {
			files(t, dir, map[string]string{"internal/till/till.go": "package till\n\nfunc Ring() int { return 1 }\n"})
		})
		return fixed()
	}
	out, errOut := &shared{}, &shared{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, o, out, errOut, func(string) error { return nil }, now) }()
	defer func() { cancel(); <-done }()
	eventually(t, "a scan that has the file saved during the first one: "+out.String()+errOut.String(), func() bool {
		said := out.String()
		return strings.Contains(said, "serving") && strings.Contains(said[strings.Index(said, "serving"):], "umlv: 3 modules")
	})
}

func TestServeWatchesTheReportsOfTheLastScanNotOfTheFirst(t *testing.T) {
	dir := copyShop(t)
	s := served(t, "--no-open", dir)
	next := followed(t, s)

	// The policy comes to name a report of its own, out of the tree's sight.
	policy := filepath.Join(dir, ".umlv/policy.toml")
	mine := filepath.Join(dir, ".umlv/mine.out")
	text, _ := os.ReadFile(policy)
	os.WriteFile(policy, append(text, []byte("\n[coverage]\ncommand = [\"true\"]\nreport = \".umlv/mine.out\"\n")...), 0o644)
	eventually(t, "a scan after the policy named a report", func() bool { return strings.Count(s.out.String(), "umlv: 2 modules") >= 2 })

	// Written, that report is read.
	profile, err := os.ReadFile("../../internal/lang/golang/testdata/cover.out")
	if err != nil {
		t.Fatal(err)
	}
	os.WriteFile(mine, profile, 0o644)
	name, data := next()
	var p facts.Page
	json.Unmarshal([]byte(data), &p)
	if name != "page" || p.CoverageAt == "" {
		t.Errorf("after the report the policy names was written: event %q, coverage measured at %q; want a page that read it", name, p.CoverageAt)
	}
}

func TestServeLeavesAFileChangedSinceTheTestsUnscoredUntilTheyRunAgain(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	s := served(t, "--no-open", dir)
	next := followed(t, s)
	page := func(when string) facts.Page {
		t.Helper()
		name, data := next()
		var p facts.Page
		if json.Unmarshal([]byte(data), &p); name != "page" {
			t.Fatalf("%s: event %q, want a page", when, name)
		}
		return p
	}
	if !strings.Contains(s.out.String(), "2 green, 0 unlit") || strings.Contains(s.errOut.String(), "changed") {
		t.Fatalf("the first scan said %s%s", s.out, s.errOut)
	}

	// Three lines added at the top of cart.go: every line the report names is another now.
	cart := filepath.Join(dir, "internal/cart/cart.go")
	text, _ := os.ReadFile(cart)
	os.WriteFile(cart, append([]byte("// one\n// two\n// three\n"), text...), 0o644)
	p := page("after the edit")
	if m := byID(p)["github.com/acme/shop/internal/cart"]; !slices.Equal(p.Stale, []string{"internal/cart/cart.go"}) || m.Grade != facts.Unlit {
		t.Fatalf("after the edit: stale %v, cart %+v", p.Stale, m)
	}
	if !strings.Contains(s.errOut.String(), cartStale) {
		t.Errorf("after the edit umlv said %s", s.errOut)
	}

	// The tests run again, in another terminal. Their report goes and comes back, and then what
	// umlv keeps of the run: the page follows, and ends with the file scored.
	if code, _, errOut, _ := umlv(t, "--metrics", "--no-open", dir); code != 0 {
		t.Fatalf("the tests, run again: exit %d: %s", code, errOut)
	}
	for pages := 1; ; pages++ {
		p = page("after the tests ran again")
		m := byID(p)["github.com/acme/shop/internal/cart"]
		if p.Stale == nil && m.Grade != facts.Unlit {
			break
		}
		if pages == 6 {
			t.Fatalf("after the tests ran again: stale %v, cart %+v", p.Stale, m)
		}
	}
}

func TestServeThatRanTheTestsSaysOfALaterSaveThatItCameSinceThem(t *testing.T) {
	dir := copyShop(t)
	files(t, dir, map[string]string{".umlv/policy.toml": fmt.Sprintf("[coverage]\ncommand = [\"cp\", %q, \"{report}\"]\n", goProfile(t))})
	s := served(t, "--metrics", "--no-open", dir)
	next := followed(t, s)
	if errOut := s.errOut.String(); !strings.Contains(s.out.String(), "2 green, 0 unlit") || strings.Contains(errOut, "changed") {
		t.Fatalf("the first scan said %s%s", s.out, errOut)
	}

	// The tests ran once, before this save: the scan it brings on runs none, and says so.
	add(t, dir, "internal/cart/cart.go", "\n// more\n")
	name, data := next()
	var p facts.Page
	if json.Unmarshal([]byte(data), &p); name != "page" || !slices.Equal(p.Stale, []string{"internal/cart/cart.go"}) || !p.StaleKnown {
		t.Fatalf("after the save: event %q, stale %v, known %v", name, p.Stale, p.StaleKnown)
	}
	if errOut := s.errOut.String(); !strings.Contains(errOut, cartStale) || strings.Contains(errOut, "while the tests ran") {
		t.Errorf("after the save umlv said %s", errOut)
	}
}

func TestServeStoppedDuringItsFirstScanServesAndOpensNothing(t *testing.T) {
	dir := copyShop(t)
	g := shutGate()
	s := begun(t, g.now, dir)
	g.reached(t)
	if err := s.stop(); err != nil { // at once, though the scan is not over
		t.Errorf("serve returned %v when it was stopped, want nil", err)
	}
	g.open()
	time.Sleep(50 * time.Millisecond) // the scan left behind has nothing more to say
	if out, errOut := s.out.String(), s.errOut.String(); out != "" || errOut != "" || len(s.opened()) != 0 {
		t.Errorf("stopped during its first scan, umlv said %q and %q and opened %v; want nothing", out, errOut, s.opened())
	}
}

func TestServeStoppedDuringALaterScanStopsAtOnce(t *testing.T) {
	dir := copyShop(t)
	g := shutGate()
	g.open()
	s := begun(t, g.now, "--no-open", dir)
	s.wait(t)
	events := listened(t, *s)
	g.close()
	t.Cleanup(g.open)
	files(t, dir, map[string]string{"internal/till/till.go": "package till\n\nfunc Ring() int { return 1 }\n"})
	g.reached(t)
	if err := s.stop(); err != nil {
		t.Errorf("serve returned %v when it was stopped, want nil", err)
	}
	select {
	case e := <-events:
		t.Errorf("the open page was told of a %s (%s) as umlv was stopped; want nothing: no scan failed", e[0], e[1])
	case <-time.After(100 * time.Millisecond):
	}
	if got := len(readPage(t, dir).Modules); got != 2 {
		t.Errorf("the page on disk has %d modules, want the 2 of the last scan that was finished", got)
	}
}

func TestAScanWritesNothingOnceItIsStopped(t *testing.T) {
	for _, when := range []string{"before it began", "while it read the code"} {
		dir := copyShop(t)
		ctx, cancel := context.WithCancel(context.Background())
		now := func() time.Time { cancel(); return fixed() } // asked after the code is read, before the page is written
		if when == "before it began" {
			cancel()
		}
		o, err := parseArgs([]string{"--no-open", dir}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		_, err = scanned(ctx, o, io.Discard, io.Discard, now)
		if err == nil {
			t.Errorf("stopped %s: the scan returned no error", when)
		}
		for _, name := range []string{"index.html", "data.json", "index.html.new", "data.json.new"} {
			if _, err := os.Stat(filepath.Join(dir, ".umlv", name)); err == nil {
				t.Errorf("stopped %s: the scan wrote .umlv/%s", when, name)
			}
		}
		if _, err := os.Stat(filepath.Join(dir, ".umlv/policy.toml")); err == nil && when == "before it began" {
			t.Errorf("stopped %s: the scan wrote a policy", when)
		}
	}
}

func TestAScanThatFailsAsTheStopComesIsTakenForStopped(t *testing.T) {
	failed := errors.New("go list failed: signal: interrupt")
	ctx, cancel := context.WithCancel(context.Background())
	_, err := until(ctx, 0, func() (result, error) {
		time.AfterFunc(10*time.Millisecond, cancel) // umlv hears of the Ctrl-C a moment after its tool died of it
		return result{}, failed
	})
	if !errors.Is(err, errStopped) {
		t.Errorf("a scan that failed 10 ms before the stop: %v, want it taken for stopped", err)
	}
	if _, err := until(context.Background(), 0, func() (result, error) { return result{}, failed }); err != failed {
		t.Errorf("a scan that failed with no stop coming: %v, want its own error", err)
	}
	if r, err := until(context.Background(), 0, func() (result, error) { return result{out: "page"}, nil }); err != nil || r.out != "page" {
		t.Errorf("a scan that worked: %v and %v, want what it made", r.out, err)
	}
	// A scan that ends well just as the stop comes is stopped too, whichever is heard of first.
	for i := 0; i < 50; i++ {
		ctx, cancel := context.WithCancel(context.Background())
		_, err := until(ctx, 0, func() (result, error) { cancel(); return result{out: "page"}, nil })
		if !errors.Is(err, errStopped) {
			t.Fatalf("a scan that ended as the stop came: %v, want it taken for stopped", err)
		}
	}
}

func TestAStoppedScanIsWaitedForWhileItClearsUpAndNoLonger(t *testing.T) {
	// tests that were stopped have a folder to clear away, which is done when the scan ends
	ctx, cancel := context.WithCancel(context.Background())
	cleared := false
	_, err := until(ctx, time.Minute, func() (result, error) {
		cancel()
		time.Sleep(50 * time.Millisecond)
		cleared = true
		return result{}, errors.New("signal: killed")
	})
	if !errors.Is(err, errStopped) || !cleared {
		t.Errorf("a scan that cleared up in 50 ms: %v, cleared %v", err, cleared)
	}
	// one that never ends is not waited for beyond that
	ctx, cancel = context.WithCancel(context.Background())
	hung := make(chan struct{})
	defer close(hung)
	began := time.Now()
	_, err = until(ctx, 20*time.Millisecond, func() (result, error) { cancel(); <-hung; return result{}, nil })
	if !errors.Is(err, errStopped) || time.Since(began) > 10*time.Second {
		t.Errorf("a scan that hung: %v after %v", err, time.Since(began))
	}
	// only a scan that runs the tests has anything to clear
	o := options{metrics: true}
	if o.clearing() == 0 || (options{}).clearing() != 0 || (options{metrics: true, later: true}).clearing() != 0 {
		t.Errorf("clearing: %v with tests, %v without, %v for a later scan", o.clearing(), (options{}).clearing(), (options{metrics: true, later: true}).clearing())
	}
}

func TestAScanLeftBehindByTheStopSaysNothingMore(t *testing.T) {
	dir := copyShop(t)
	files(t, dir, map[string]string{".umlv/policy.toml": "[coverage]\ncommand = [\"sleep\", \"30\"]\nreport = \".umlv/none.out\"\n"})
	s := begun(t, fixed, "--metrics", "--no-open", dir)
	eventually(t, "the tests are run", func() bool { return strings.Contains(s.errOut.String(), "umlv: running sleep 30") })
	if err := s.stop(); err != nil {
		t.Errorf("serve returned %v when it was stopped, want nil", err)
	}
	time.Sleep(300 * time.Millisecond) // the tests are stopped, and the scan goes on to its end
	if out, errOut := s.out.String(), s.errOut.String(); out != "" || strings.Count(errOut, "umlv:") != 1 {
		t.Errorf("after it was stopped umlv said %q and %q; want nothing but that it ran the tests", out, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, ".umlv/index.html")); err == nil {
		t.Error("a scan that was stopped wrote a page")
	}
}

func TestTestsThatDieOfTheStopAreNotSpokenOf(t *testing.T) {
	died := exec.Command("sh", "-c", "kill -INT $$").Run() // of a signal
	failed := exec.Command("sh", "-c", "exit 3").Run()     // by themselves
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	for _, c := range []struct {
		what string
		ctx  context.Context
		err  error
		ran  bool
		says string
	}{
		{"died of a signal as umlv was stopped", stopped, died, false, ""},
		{"died of a signal with no stop coming", context.Background(), died, true, "umlv: tests exited with code -1; using whatever report they wrote\n"},
		{"failed as umlv was stopped", stopped, failed, false, ""}, // as tests do that catch the Ctrl-C and exit
		{"failed with no stop coming", context.Background(), failed, true, "umlv: tests exited with code 3; using whatever report they wrote\n"},
		{"passed", context.Background(), nil, true, ""},
		{"could not be started", context.Background(), errors.New("no such tool"), false, "umlv: no such tool\n"},
		{"ended well when told to, as umlv was stopped", stopped, context.Canceled, false, ""},
		{"ended as if all were well, as umlv was stopped", stopped, nil, false, ""},
	} {
		var said bytes.Buffer
		if ran := covering.ended(c.ctx, c.err, &said); ran != c.ran || said.String() != c.says {
			t.Errorf("tests that %s: ran %v, said %q; want %v and %q", c.what, ran, said.String(), c.ran, c.says)
		}
	}

	// And umlv may hear of the stop a moment after the tests died of it.
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(10*time.Millisecond, cancel)
	var said bytes.Buffer
	dies := metrics.Command{Args: []string{"sh", "-c", "kill -INT $$"}, Report: "r.out"}
	dir := t.TempDir()
	if _, ran := covering.run(ctx, dir, dir, lang.Source{Lang: golang.Lang}, true, dies, &said); ran || strings.Contains(said.String(), "tests exited") {
		t.Errorf("tests that died of a signal 10 ms before umlv was stopped: said %q; want only that they were run", said.String())
	}
}

func TestServeSeesThePolicyEditedDuringItsFirstScan(t *testing.T) {
	dir := copyShop(t)
	if code, _, errOut, _ := umlv(t, "--no-open", dir); code != 0 { // a first run, which writes the policy
		t.Fatal(errOut)
	}
	g := shutGate()
	s := begun(t, g.now, "--no-open", dir)
	g.reached(t)
	os.WriteFile(filepath.Join(dir, ".umlv/policy.toml"), []byte("omit = 3\n"), 0o644)
	g.open()
	s.wait(t)
	eventually(t, "a second scan, which reads the policy as edited: "+s.out.String(), func() bool {
		return strings.Contains(s.errOut.String(), "policy.toml")
	})
}

func TestServeTakesThePolicyItsFirstScanWroteAsRead(t *testing.T) {
	dir := copyShop(t)
	s := served(t, "--no-open", dir)
	if _, err := os.Stat(filepath.Join(dir, ".umlv/policy.toml")); err != nil {
		t.Fatal("the first scan wrote no policy")
	}
	time.Sleep(20 * tick)
	if out := s.out.String(); strings.Count(out, "umlv: 2 modules") != 1 {
		t.Errorf("umlv scanned again for the policy it wrote itself:\n%s", out)
	}
}

func TestOnlyTheFirstScanOfAServeWritesAPolicy(t *testing.T) {
	dir := copyShop(t)
	s := served(t, "--no-open", dir)
	policy := filepath.Join(dir, ".umlv/policy.toml")
	if err := os.Remove(policy); err != nil { // as when a branch without one is switched to
		t.Fatal(err)
	}
	eventually(t, "a scan after the policy went", func() bool { return strings.Count(s.out.String(), "umlv: 2 modules") == 2 })
	if _, err := os.Stat(policy); err == nil {
		t.Error("a later scan wrote a policy that nobody asked for")
	}
}

func TestServeScansOnlyForFilesAScanReads(t *testing.T) {
	dir := copyShop(t)
	s := served(t, "--no-open", dir)
	files(t, dir, map[string]string{"logs/dev.log": "GET /orders 200\n", "notes.txt": "to do\n", "internal/shop.db": "x"})
	time.Sleep(20 * tick)
	if out := s.out.String(); strings.Count(out, "umlv: 2 modules") != 1 {
		t.Errorf("umlv scanned again for files no scan reads:\n%s", out)
	}
	files(t, dir, map[string]string{"internal/till/till.go": "package till\n"})
	eventually(t, "a scan for the new package", func() bool { return strings.Contains(s.out.String(), "umlv: 3 modules") })
}

func TestServeWithMetricsKeepsSayingWhyNothingIsMeasured(t *testing.T) {
	dir := copyShop(t)
	files(t, dir, map[string]string{".umlv/policy.toml": "[coverage]\ncommand = [\"true\"]\nreport = \".umlv/none.out\"\n"})
	s := served(t, "--metrics", "--no-open", dir)
	files(t, dir, map[string]string{"internal/till/till.go": "package till\n"})
	eventually(t, "a second scan", func() bool { return strings.Contains(s.out.String(), "umlv: 3 modules") })
	if out := s.out.String(); strings.Contains(out, "run with --metrics") || strings.Count(out, "see the warning above") != 2 {
		t.Errorf("umlv --serve --metrics said:\n%s\nwant no advice to pass --metrics, which was passed", out)
	}
	if errOut := s.errOut.String(); strings.Count(errOut, "umlv: running true") != 1 {
		t.Errorf("the tests ran more or less than once:\n%s", errOut)
	}
}

func TestARunThatFailsOpensNothing(t *testing.T) {
	code, _, errOut, opened := umlv(t, t.TempDir())
	if code != 1 || len(opened) != 0 {
		t.Errorf("exit %d, said %q, opened %v; want 1 and nothing opened", code, errOut, opened)
	}
}

func TestServeStopsBeforeScanningWhenItsPortIsTaken(t *testing.T) {
	taken, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer taken.Close()
	port := fmt.Sprint(taken.Addr().(*net.TCPAddr).Port)
	dir := copyShop(t)
	code, out, errOut, opened := umlv(t, "--serve", "--port", port, dir)
	if code != 1 || !strings.Contains(errOut, "could not serve on port "+port) || !strings.Contains(errOut, "pass --port to choose another") {
		t.Errorf("exit %d, said %q; want 1 and how to choose another port", code, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, ".umlv")); err == nil || out != "" || len(opened) != 0 {
		t.Errorf("umlv scanned or opened something (said %q, opened %v) before finding its port taken", out, opened)
	}
}

func TestServeStopsWhenTheFirstScanFails(t *testing.T) {
	code, out, errOut, opened := umlv(t, "--serve", "--port", "0", t.TempDir())
	if code != 1 || !strings.Contains(errOut, "pass --lang") || strings.Contains(out, "serving") || len(opened) != 0 {
		t.Errorf("exit %d, said %q and %q, opened %v; want 1 and the scan's own error, with nothing served", code, out, errOut, opened)
	}
}

func TestPortIsAPortAndGoesWithServe(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"--port", "9000", dir},
		{"--port", "8658", dir},
		{"--serve", "--port", "70000", dir},
		{"--serve", "--port", "-1", dir},
		{"--serve", "--port", "http", dir},
	} {
		if code, _, errOut, _ := umlv(t, args...); code != 2 || !strings.Contains(errOut, "port") {
			t.Errorf("umlv %s: exit %d, said %q; want 2 and a word about the port", strings.Join(args[:len(args)-1], " "), code, errOut)
		}
	}
	for _, args := range [][]string{{"--serve", dir}, {"--serve", "--port", "0", dir}, {"--serve", "--port", "65535", dir}, {dir}} {
		if _, err := parseArgs(args, io.Discard); err != nil {
			t.Errorf("umlv %s: %v; want it taken", strings.Join(args[:len(args)-1], " "), err)
		}
	}
	if o, _ := parseArgs([]string{"--serve", dir}, io.Discard); o.port != 8658 || !o.serve {
		t.Errorf("--serve alone: port %d, serve %v; want port 8658", o.port, o.serve)
	}
}

func TestTestsThatEndWellJustBeforeUmlvHearsOfTheStopDidNotRunToTheirEnd(t *testing.T) {
	// A Ctrl-C reaches the tests when it reaches umlv, and tests that take it
	// to mean "end now, and well" may have ended before umlv has heard.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	time.AfterFunc(20*time.Millisecond, cancel)
	var said bytes.Buffer
	if covering.ended(ctx, nil, &said) || said.Len() != 0 {
		t.Errorf("tests that ended well a moment before the stop was heard ran to their end, or were spoken of: %q", said.String())
	}
}
