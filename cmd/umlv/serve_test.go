package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"uml-viewer-neo/internal/facts"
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
	old := tick
	tick = 5 * time.Millisecond
	o, err := parseArgs(append([]string{"--serve", "--port", "0"}, args...), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s := serving{out: &shared{}, errOut: &shared{}}
	var mu sync.Mutex
	var opened []string
	s.opened = func() []string { mu.Lock(); defer mu.Unlock(); return append([]string{}, opened...) }
	open := func(p string) error { mu.Lock(); defer mu.Unlock(); opened = append(opened, p); return nil }
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- serve(ctx, o, s.out, s.errOut, open, fixed) }()
	s.stop = func() error {
		cancel()
		select {
		case err := <-done:
			done <- err
			return err
		case <-time.After(20 * time.Second):
			t.Fatal("serve did not return when its context was done")
			return nil
		}
	}
	t.Cleanup(func() { s.stop(); tick = old })
	eventually(t, "umlv says where it serves: "+s.errOut.String(), func() bool { return servingAt.MatchString(s.out.String()) })
	s.url = servingAt.FindStringSubmatch(s.out.String())[1]
	return s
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

var follows = regexp.MustCompile(`<body data-live="(events\?since=[0-9a-f]+)">`)

// followed opens the events the served page says to follow, as the page
// would, and returns a function that reads the next one.
func followed(t *testing.T, s serving) func() (name, data string) {
	t.Helper()
	m := follows.FindStringSubmatch(fetch(t, s.url))
	if m == nil {
		t.Fatal("the served page does not say where to hear of the next scan")
	}
	res, err := http.Get(s.url + m[1])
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

	// The report is written anew with nothing covered, as another test run might.
	reports, _ := filepath.Glob(filepath.Join(dir, ".umlv/raw/*"))
	if len(reports) != 1 {
		t.Fatalf("reports in .umlv/raw: %v, want one", reports)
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
