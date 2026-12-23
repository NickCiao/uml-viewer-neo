// Command umlv scans a Go, TypeScript, Python or Rust repo and writes one HTML
// page of its modules, imports and grades to <repo>/.umlv/index.html, with
// the same data in .umlv/data.json. With --serve it stays, and scans again
// whenever a file changes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/lang/golang"
	"uml-viewer-neo/internal/lang/python"
	"uml-viewer-neo/internal/lang/rust"
	"uml-viewer-neo/internal/lang/typescript"
	"uml-viewer-neo/internal/metrics"
	"uml-viewer-neo/internal/page"
	"uml-viewer-neo/internal/policy"
)

// languages, in the order detection tries them.
var languages = []lang.Language{golang.Lang, python.Lang, typescript.Lang, rust.Lang}

const usage = "usage: umlv [--metrics] [--serve [--port n]] [--lang go|typescript|python|rust] [--no-open] [repo]"

// The port --serve listens on unless --port names another: UMLV on a phone's keys.
const defaultPort = 8658

type options struct {
	root, lang             string
	metrics, noOpen, serve bool
	port                   int
	// later marks a scan after the first of a --serve: it runs no tests
	// and writes no policy, for nobody asked it to just then.
	later bool
}

// tests is whether this scan is to run the repo's tests.
func (o options) tests() bool { return o.metrics && !o.later }

// clearing is how long a scan that was stopped is waited for. Tests that
// were stopped with it are given a while to end, and what they wrote is
// cleared away when they have; a scan without tests has nothing to end
// well.
func (o options) clearing() time.Duration {
	if o.tests() {
		return metrics.Teardown + 2*time.Second
	}
	return 0
}

// writes is whether this scan may write a policy where there is none.
func (o options) writes(ctx context.Context) bool { return !o.later && ctx.Err() == nil }

// usageError is a mistake on the command line, exit code 2. msg is empty
// when the flag package has already explained it.
type usageError struct{ msg string }

func (e usageError) Error() string { return e.msg }

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr, openBrowser, time.Now))
}

func run(args []string, stdout, stderr io.Writer, open func(string) error, now func() time.Time) int {
	o, err := parseArgs(args, stderr)
	if err != nil {
		return fail(err, stderr)
	}
	if o.serve {
		ctx, stop := stoppable()
		defer stop()
		err = serve(ctx, o, stdout, stderr, open, now)
	} else {
		err = once(o, stdout, stderr, open, now)
	}
	switch {
	case errors.Is(err, errStopped):
		return interrupted
	case err != nil:
		return fail(err, stderr)
	}
	return 0
}

// interrupted is the exit code of a run that was stopped, as a shell gives
// it to a program that a Ctrl-C ended.
const interrupted = 130

// stoppable is a context that is done when umlv is told to stop: by a
// Ctrl-C, or by the signal a kill sends. A Ctrl-C typed at the terminal
// umlv runs at the front of reaches the tests umlv runs as well. Any other
// signal came to umlv alone, as far as umlv can tell, and is the cause of
// the context then, for the tests to be told. Told a second time, umlv
// ends at once, as any program does.
func stoppable() (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancelCause(context.Background())
	heard := make(chan os.Signal, 1)
	signal.Notify(heard, os.Interrupt, syscall.SIGTERM)
	go func() {
		defer signal.Stop(heard)
		select {
		case by := <-heard:
			if by != os.Interrupt || !atFront() {
				cancel(metrics.PassOn{Signal: by})
			}
			cancel(nil)
		case <-ctx.Done():
		}
	}()
	return ctx, func() { cancel(nil) }
}

// atFront is atTerminal, for tests to say what umlv runs at.
var atFront = atTerminal

// once scans one time and opens the page. A scan that runs the tests hears
// the signal that stops it, where any other is ended by it: the tests are
// stopped, and what they were writing is cleared away before umlv ends.
func once(o options, stdout, stderr io.Writer, open func(string) error, now func() time.Time) error {
	scan := func() (result, error) { return scanned(context.Background(), o, stdout, stderr, now) }
	if o.tests() {
		ctx, stop := stoppable()
		defer stop()
		stdout, stderr := quiet{ctx, stdout}, quiet{ctx, stderr}
		scan = func() (result, error) {
			return until(ctx, o.clearing(), func() (result, error) { return scanned(ctx, o, stdout, stderr, now) })
		}
	}
	r, err := scan()
	if err == nil {
		openPage(o, r.out, open, stderr)
	}
	return err
}

// scanned makes the page and says what the scan found. Once ctx is done it
// writes nothing more, and stops the tests if they are running.
func scanned(ctx context.Context, o options, stdout, stderr io.Writer, now func() time.Time) (result, error) {
	r, err := generate(ctx, o, stderr, now)
	if err != nil {
		return r, err
	}
	if broken := ruleBreaks(r.page); broken != "" {
		fmt.Fprintln(stderr, broken)
	}
	fmt.Fprintln(stdout, summary(r, o.metrics))
	return r, nil
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("umlv", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, usage); flags.PrintDefaults() }
	flags.BoolVar(&o.metrics, "metrics", false, "run the repo's tests with coverage first")
	flags.StringVar(&o.lang, "lang", "", "go, typescript, python or rust; overrides detection")
	flags.BoolVar(&o.noOpen, "no-open", false, "write the page without opening a browser")
	flags.BoolVar(&o.serve, "serve", false, "serve the page on this machine, and scan again when a file changes")
	flags.IntVar(&o.port, "port", defaultPort, "the port for --serve; 0 picks a free one")
	if err := flags.Parse(args); err != nil {
		return o, usageError{}
	}
	if flags.NArg() > 1 {
		return o, usageError{usage}
	}
	if o.port < 0 || o.port > 65535 || (given(flags, "port") && !o.serve) {
		return o, usageError{"--port is a port for --serve, from 0 to 65535"}
	}
	root, err := filepath.Abs(flags.Arg(0)) // "" means the current directory
	if err != nil {
		return o, err
	}
	if st, err := os.Stat(root); err != nil || !st.IsDir() {
		return o, fmt.Errorf("%s is not a directory", root)
	}
	o.root = root
	return o, nil
}

// given is whether the flag was on the command line, whatever its value.
func given(flags *flag.FlagSet, name string) bool {
	found := false
	flags.Visit(func(f *flag.Flag) { found = found || f.Name == name })
	return found
}

func fail(err error, stderr io.Writer) int {
	var u usageError
	if errors.As(err, &u) {
		if u.msg != "" {
			fmt.Fprintln(stderr, "umlv:", u.msg)
		}
		return 2
	}
	fmt.Fprintln(stderr, "umlv:", explain(err))
	return 1
}

// result is what a run made: the page, where it was written and as what,
// how many modules the policy's omit list left out of it, and where it
// looked for the coverage reports.
type result struct {
	page    facts.Page
	out     string
	html    []byte
	omitted int
	reports []string
}

// part is one source and what its scanner found, placed in the repo.
type part struct {
	src     lang.Source
	scan    facts.Scan
	scanned bool
	// before is what its files held when it was scanned, for a scan that is
	// to run the tests.
	before held
	// command and report, when set, replace the language's coverage command.
	command []string
	report  string
}

// generate scans the repo's sources, applies its policy and writes the page.
func generate(ctx context.Context, o options, stderr io.Writer, now func() time.Time) (result, error) {
	if _, err := lang.ByName(o.lang, languages); o.lang != "" && err != nil {
		return result{}, usageError{err.Error()} // a bad flag is said first, whatever the policy holds
	}
	pol, written, err := policy.Load(o.root)
	if err != nil {
		return result{}, err
	}
	parts, chosen, err := pickSources(o, pol)
	if err != nil {
		return result{}, err
	}
	scan, complete, err := scanAll(o.root, parts, chosen, o.tests())
	if err != nil {
		return result{}, err
	}
	if !written {
		if pol, err = firstPolicy(o.root, scan, complete && o.writes(ctx)); err != nil {
			return result{}, err
		}
	}
	found := len(scan.Modules)
	scan, rules, err := ruled(pol, scan)
	if err != nil {
		return result{}, err
	}
	for _, n := range scan.Notes {
		fmt.Fprintln(stderr, "umlv: note:", n)
	}
	sayUnread(unread(scan), stderr)
	scores, fresh := coverage(ctx, o, parts, scan, stderr)
	p := page.Build(scan, scores, page.Options{
		Repo: filepath.Base(o.root), ScannedAt: now().UTC().Format(time.RFC3339),
		CoverageAt: fresh.at, Stale: fresh.stale, StaleKnown: fresh.known(),
		EditorPrefix: pol.EditorPrefix(o.root), Libraries: pol.Libraries, Bands: metrics.Bands,
		Levels: rules.levels, Ranks: rules.ranks, Proposals: rules.proposals,
	})
	out, html, err := write(ctx, o.root, p)
	return result{page: p, out: out, html: html, omitted: found - len(scan.Modules), reports: reports(o.root, parts)}, err
}

// reports is where each source's coverage report is looked for, and what
// umlv keeps of the test run that wrote it.
func reports(root string, parts []part) []string {
	var out []string
	for _, p := range parts {
		dir := filepath.Join(root, filepath.FromSlash(p.src.Root))
		out = append(out, coverageCommand(p, root, dir).ReportIn(dir), memoryFile(root, p.src))
	}
	return out
}

// firstPolicy is the policy for a repo that has none, written to it for the
// person to edit when keep says so. A scan with a source left out would
// write one without that source's libraries, and a policy is never
// rewritten, so only a whole scan's is kept; nor is one written by a scan
// nobody asked for, as when a served repo is switched to a branch without
// one. Until one is kept the same defaults are worked out each run.
func firstPolicy(root string, scan facts.Scan, keep bool) (policy.Policy, error) {
	pol := policy.Default(scan)
	if !keep {
		return pol, nil
	}
	return pol, policy.Write(root, pol)
}

// rules is the policy as it falls on a scan: each ranked module's level,
// how many levels are in use, and each proposal's regrouping.
type rules struct {
	ranks     map[string]int
	levels    int
	proposals []facts.Regrouping
}

// ruled applies the policy's omit list, levels and proposals to the scan:
// it returns what is left, and the rules for it.
func ruled(pol policy.Policy, scan facts.Scan) (facts.Scan, rules, error) {
	scan, ranks, err := pol.Ranked(pol.OmitFrom(scan))
	if err != nil {
		return scan, rules{}, fmt.Errorf("%s: %w", policy.File, err)
	}
	scan, proposals := pol.Regrouped(scan)
	r := rules{ranks: ranks, proposals: proposals}
	if len(ranks) > 0 {
		r.levels = len(pol.Levels) // when no module is in any level, there is no rule to show
	}
	return scan, r, nil
}

// pickSources says what to scan: the one language --lang names, else the
// sources the policy lists, else whatever the repo's marker files show.
// chosen is whether a person picked them, so that none may be skipped. The
// policy's [coverage] fills in what the first source does not say for
// itself, as it did when there was only one.
func pickSources(o options, pol policy.Policy) (parts []part, chosen bool, err error) {
	switch {
	case o.lang != "":
		parts, chosen = []part{named(o.lang, pol)}, true
	case len(pol.Sources) > 0:
		if parts, err = listed(o.root, pol.Sources); err != nil {
			return nil, true, fmt.Errorf("%s: sources: %w", policy.File, err)
		}
		chosen = true
	default:
		if parts, err = detected(o.root); err != nil {
			return nil, false, err
		}
	}
	if first := &parts[0]; len(first.command) == 0 {
		first.command = pol.Coverage.Command
	}
	if first := &parts[0]; first.report == "" {
		first.report = pol.Coverage.Report
	}
	return parts, chosen, nil
}

// named is the one source --lang asks for, at the top of the repo, with the
// settings the policy gives that source when it lists it.
func named(name string, pol policy.Policy) part {
	l, _ := lang.ByName(name, languages) // generate checked the name
	only := part{src: lang.Source{Lang: l}}
	for _, s := range pol.Sources {
		if s.Lang == name && s.Root == "" {
			only.command, only.report = s.Command, s.Report
		}
	}
	return only
}

// listed turns the policy's sources into parts: each needs a language umlv
// knows and a folder that exists and, links followed, lies in the repo.
func listed(root string, sources []policy.Source) ([]part, error) {
	var parts []part
	for _, s := range sources {
		l, err := lang.ByName(s.Lang, languages)
		if err != nil {
			return nil, err
		}
		dir := filepath.Join(root, filepath.FromSlash(s.Root))
		if st, err := os.Stat(dir); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("%q is not a folder in this repo", s.Root)
		}
		if !inside(root, dir) {
			return nil, fmt.Errorf("%q leads out of this repo", s.Root)
		}
		parts = append(parts, part{src: lang.Source{Lang: l, Root: s.Root}, command: s.Command, report: s.Report})
	}
	return parts, nil
}

// inside is whether dir, links followed, is root or a folder under it.
func inside(root, dir string) bool {
	realRoot, err1 := filepath.EvalSymlinks(root)
	realDir, err2 := filepath.EvalSymlinks(dir)
	if err1 != nil || err2 != nil {
		return false
	}
	rel, err := filepath.Rel(realRoot, realDir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// detected is a part for each source the repo's marker files show.
func detected(root string) ([]part, error) {
	found, err := lang.Sources(root, languages)
	if err != nil {
		return nil, fmt.Errorf("%w; pass --lang to choose one", err)
	}
	var parts []part
	for _, src := range found {
		parts = append(parts, part{src: src})
	}
	return parts, nil
}

// scanAll scans every source into its part and returns them merged, and
// whether that is all of them. The first source must scan, and so must
// every source a person chose; another that umlv found by itself and cannot
// scan, for want of its toolchain say, is left out with a note, as the
// repo's main language still makes a page. With several sources, notes and
// errors say which one they come from.
func scanAll(root string, parts []part, chosen, tests bool) (merged facts.Scan, complete bool, err error) {
	var sources []lang.Source
	var scans []*facts.Scan
	var skipped []string
	alone := len(parts) == 1
	for i := range parts {
		p := &parts[i]
		scan, err := scanOne(root, p.src, alone)
		if err != nil && (chosen || i == 0) {
			return facts.Scan{}, false, err
		}
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("Left out %s.", explain(err)))
			continue
		}
		p.scan, p.scanned, p.before = scan, true, before(root, scan, tests)
		sources, scans = append(sources, p.src), append(scans, &p.scan)
	}
	merged = lang.Merge(sources, scans)
	if len(skipped) > 0 {
		merged.Notes = append(append([]string{}, merged.Notes...), skipped...)
	}
	return merged, len(skipped) == 0, nil
}

// scanOne scans one source. Beside other sources, its notes and its error
// say which source they come from.
func scanOne(root string, src lang.Source, alone bool) (facts.Scan, error) {
	scan, err := src.Scan(root, alone)
	if alone {
		return scan, err
	}
	if err != nil {
		return scan, fmt.Errorf("%s: %w", src.Label(), err)
	}
	for i, note := range scan.Notes {
		scan.Notes[i] = src.Label() + ": " + note
	}
	return scan, nil
}

// freshness is how the reports behind the scores stand to the code: when
// the oldest was written, the files on the page that are not scored
// because they have changed since the tests ran, and of how many of the
// reports read umlv cannot tell what has changed since, having not seen
// them written.
type freshness struct {
	at          string
	stale       []string
	read, blind int
}

// take notes one source's reading.
func (f *freshness) take(r reading) {
	if at := r.at.UTC().Format(time.RFC3339); f.at == "" || at < f.at {
		f.at = at
	}
	f.read++
	if r.ran == nil {
		f.blind++
	}
}

// known is whether stale is all the files that have changed: something was
// measured, and umlv saw every report behind it written.
func (f freshness) known() bool { return f.read > 0 && f.blind == 0 }

// coverage returns the scores, and how fresh the reports behind them are.
// Each source is measured by itself: from a fresh test run with --metrics,
// else from its last report on disk. Problems only warn, and that
// source's lamps stay unlit. A source with no module left in scan, because
// it could not be scanned or the policy omits all of it, is not measured:
// its tests would run for nothing.
func coverage(ctx context.Context, o options, parts []part, scan facts.Scan, stderr io.Writer) (facts.Scores, freshness) {
	kept := map[string]bool{}
	for _, m := range scan.Modules {
		kept[m.ID] = true
	}
	scores, changed, fresh := facts.Scores{}, map[string]bool{}, freshness{}
	for i, p := range parts {
		if !p.shown(kept) {
			continue
		}
		r, ok := measure(ctx, o, p, i == 0, stderr)
		if !ok {
			continue
		}
		changedSince(r.ran, o.root, p.scan, &r.cov, changed)
		for id, s := range metrics.Score(p.scan, &r.cov) {
			scores[id] = s
		}
		fresh.take(r)
	}
	fresh.stale = unscored(scan, scores, changed)
	sayStale(fresh.stale, o.tests(), stderr)
	return scores, fresh
}

// shown is whether any module of the part is on the page.
func (p part) shown(kept map[string]bool) bool {
	for _, m := range p.scan.Modules {
		if p.scanned && kept[m.ID] {
			return true
		}
	}
	return false
}

// reading is one source's coverage as its report gives it, when the report
// was written, and what the source's files held when the tests that wrote
// it began: nil for a report umlv did not see written.
type reading struct {
	cov metrics.Coverage
	at  time.Time
	ran held
}

// measure reads one source's coverage, running its tests first with
// --metrics. When --metrics could not start the tests, the report on disk
// is not read: it is older than the request.
func measure(ctx context.Context, o options, p part, first bool, stderr io.Writer) (reading, bool) {
	dir := filepath.Join(o.root, filepath.FromSlash(p.src.Root))
	c := coverageCommand(p, o.root, dir)
	if o.tests() && !reported(ctx, o.root, dir, p, first, c, stderr) {
		return reading{}, false
	}
	cov, report, err := readReport(dir, p.src.Lang, c, p.scan)
	if err != nil {
		if o.tests() {
			fmt.Fprintf(stderr, "umlv: %v. %s\n", err, p.src.Lang.CoverageHint)
		}
		return reading{}, false
	}
	return reading{p.src.Placed(cov), report.at, ran(o.root, p.src, report.sum, p.before)}, true
}

// reported runs the part's tests and puts the report they wrote in its
// place. It reports whether there is a report of theirs to read there,
// or would be had they written one.
func reported(ctx context.Context, root, dir string, p part, first bool, c metrics.Command, stderr io.Writer) bool {
	if ctx.Err() != nil {
		return false // stopped before these tests began: their report stays as it was
	}
	run, ran := runTests(ctx, root, dir, p.src, first, c, stderr)
	if ran {
		return placed(root, c.ReportIn(dir), p, run, stderr)
	}
	// They could not run, or were stopped: and however they took the stop,
	// what they wrote is half a report at best. (The hint is for the first;
	// a umlv that was stopped says no more.)
	fmt.Fprintln(stderr, "umlv:", p.src.Lang.CoverageHint)
	run.Drop()
	return false
}

// coverageCommand is the language's command for the source in dir, with the
// policy's overrides. A language keeps its raw report in .umlv/raw of the
// folder its tests run in; for a source in a sub-folder that is moved to the
// repo's own .umlv/raw, under the source's folder, so that umlv writes in
// one place only.
func coverageCommand(p part, root, dir string) metrics.Command {
	c := p.src.Lang.Coverage(dir)
	if raw := ".umlv/raw/"; p.src.Root != "" && strings.HasPrefix(c.Report, raw) {
		c.Report = filepath.Join(root, ".umlv", "raw", filepath.FromSlash(p.src.Root), filepath.FromSlash(strings.TrimPrefix(c.Report, raw)))
	}
	if len(p.command) > 0 {
		c.Args, c.Note = p.command, "" // the note was about the language's own command
	}
	if p.report != "" {
		c.Report = p.report
	}
	return c
}

// runTests runs the source's coverage command in dir and reports whether it
// ran, even to a failing exit. It warns when it did not start.
func runTests(ctx context.Context, root, dir string, src lang.Source, first bool, c metrics.Command, stderr io.Writer) (*metrics.Attempt, bool) {
	if len(c.Args) == 0 {
		// [coverage] is the first source's; any other needs a table of its own
		where := "set [coverage] in " + policy.File
		if !first {
			where = fmt.Sprintf("list the sources in %s and give this one a command", policy.File)
		}
		fmt.Fprintf(stderr, "umlv: no known way to run the %s tests; %s\n", src.Label(), where)
		return nil, false
	}
	where := ""
	if src.Root != "" {
		where = " in " + src.Root
	}
	fmt.Fprintf(stderr, "umlv: running %s%s\n", strings.Join(c.Args, " "), where)
	if c.Note != "" {
		fmt.Fprintln(stderr, "umlv:", c.Note)
	}
	run, err := c.Begin(dir, running(root))
	if err == nil {
		err = run.Run(ctx, direct(stderr))
	}
	return run, ended(ctx, err, stderr)
}

// direct is where the tests write what they say: where umlv's own words
// go, and not by way of umlv. A terminal is then one to the tests as well,
// and what they leave running, with their output open, is not waited for.
func direct(w io.Writer) io.Writer {
	if q, ok := w.(quiet); ok {
		return q.w
	}
	return w
}

// running is the folder of umlv's own in which each test run is given one
// to write in: beside the reports, and none of them.
func running(root string) string { return filepath.Join(root, ".umlv", "running") }

// ended says how a test run ended, and reports whether it ran to an end of
// its own. Tests that ended as umlv was being stopped ended of the same
// Ctrl-C, whether by the signal, with an exit code of their own, or as if
// all were well: they did not run to their end, and nothing is said of
// them.
func ended(ctx context.Context, err error, stderr io.Writer) bool {
	var exit *exec.ExitError
	switch failed := errors.As(err, &exit); {
	case err != nil && !failed:
		if ctx.Err() == nil {
			fmt.Fprintln(stderr, "umlv:", explain(err))
		}
		return false
	case stopping(ctx):
		return false
	case failed:
		fmt.Fprintf(stderr, "umlv: tests exited with code %d; using whatever report they wrote\n", exit.ExitCode())
	}
	return true
}

// stopping is whether ctx is done, or is within a moment. A Ctrl-C reaches
// the tools umlv runs when it reaches umlv, and one of them may end of it
// just before umlv hears.
func stopping(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	case <-time.After(100 * time.Millisecond):
		return false
	}
}

// written is one writing of a report: when, and a hash of its bytes.
type written struct {
	at  time.Time
	sum string
}

// readReport reads the report c names, and says which writing of it this is.
func readReport(root string, l lang.Language, c metrics.Command, scan facts.Scan) (metrics.Coverage, written, error) {
	path := c.ReportIn(root)
	if c.Report == "" {
		return metrics.Coverage{}, written{}, fmt.Errorf("no coverage report at %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return metrics.Coverage{}, written{}, fmt.Errorf("no coverage report at %s", path)
	}
	defer f.Close()
	// the time and the bytes of the one file: a test run may put another in its place between the two
	st, err := f.Stat()
	if err != nil {
		return metrics.Coverage{}, written{}, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return metrics.Coverage{}, written{}, err
	}
	cov, err := l.Read(data, root, scan)
	if err != nil {
		return metrics.Coverage{}, written{}, fmt.Errorf("could not read the coverage report: %w", err)
	}
	return cov, written{st.ModTime(), sum(data)}, nil
}

var installHints = map[string]string{
	"go":      "install Go from https://go.dev/dl",
	"node":    "install Node.js from https://nodejs.org",
	"python3": "install Python 3 from https://www.python.org/downloads",
	"cargo":   "install Rust from https://rustup.rs",
}

// explain adds an install hint when the error is a missing tool.
func explain(err error) string {
	var missing *facts.MissingToolError
	if errors.As(err, &missing) && installHints[missing.Tool] != "" {
		return fmt.Sprintf("%v; %s", err, installHints[missing.Tool])
	}
	return err.Error()
}

// write puts index.html and data.json in root's .umlv/ and returns the
// page's path and the page. Once ctx is done it writes nothing: a scan that
// was stopped half way may have found half of what is there.
func write(ctx context.Context, root string, p facts.Page) (string, []byte, error) {
	dir := filepath.Join(root, ".umlv")
	html, err := page.Render(p)
	if err != nil {
		return "", nil, err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", nil, err
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if err := put(filepath.Join(dir, "data.json"), append(data, '\n')); err != nil {
		return "", nil, err
	}
	out := filepath.Join(dir, "index.html")
	return out, html, put(out, html)
}

// put writes a file whole or not at all: beside its place first, then moved
// into it, so that whoever reads it while umlv writes never finds half.
func put(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	beside, err := besideOf(path)
	if err != nil {
		return err
	}
	_, err = beside.Write(data)
	if closed := beside.Close(); err == nil {
		err = closed
	}
	if err == nil {
		err = os.Rename(beside.Name(), path)
	}
	if err != nil {
		os.Remove(beside.Name())
	}
	return err
}

// besideOf makes a new file beside path, under a name nothing else has.
// Another umlv may be writing the same file, and whatever else is there by
// a name is not umlv's to write to or through. Who may read the file is
// left to the person's umask, which os.CreateTemp does not leave it to.
func besideOf(path string) (*os.File, error) {
	var made *os.File
	err := fs.ErrExist
	for try := 0; try < 1000 && errors.Is(err, fs.ErrExist); try++ {
		made, err = os.OpenFile(path+"."+newName()+".new", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	}
	return made, err
}

// newName is a name drawn by chance, for a file that is to be no other's.
var newName = func() string { return strconv.FormatUint(rand.Uint64(), 36) }

// summary says what the scan found; ranMetrics is whether --metrics was
// given. With nothing to show it names the cause, never --metrics.
func summary(r result, ranMetrics bool) string {
	p, n := r.page, map[facts.Grade]int{}
	for _, m := range p.Modules {
		n[m.Grade]++
	}
	modules := fmt.Sprintf("%d modules", len(p.Modules))
	if len(p.Modules) == 1 {
		modules = "1 module"
	}
	switch {
	case len(p.Modules) == 0 && r.omitted > 0:
		return fmt.Sprintf("umlv: no modules to show: omit in %s leaves out all %d → %s", policy.File, r.omitted, r.out)
	case len(p.Modules) == 0:
		return fmt.Sprintf("umlv: no modules found → %s", r.out)
	case n[facts.Unlit] == len(p.Modules):
		advice := "run with --metrics"
		if ranMetrics {
			advice = "see the warning above"
		}
		return fmt.Sprintf("umlv: %s, none measured (%s) → %s", modules, advice, r.out)
	}
	return fmt.Sprintf("umlv: %s: %d red, %d amber, %d green, %d unlit → %s",
		modules, n[facts.Red], n[facts.Amber], n[facts.Green], n[facts.Unlit], r.out)
}

// ruleBreaks says how many imports break the policy's dependency rule, or
// nothing when none does.
func ruleBreaks(p facts.Page) string {
	n := 0
	for _, m := range p.Modules {
		n += len(m.Breaks)
	}
	switch n {
	case 0:
		return ""
	case 1:
		return "umlv: 1 import breaks the dependency rule"
	}
	return fmt.Sprintf("umlv: %d imports break the dependency rule", n)
}

func openPage(o options, out string, open func(string) error, stderr io.Writer) {
	if o.noOpen {
		return
	}
	if err := open(out); err != nil {
		fmt.Fprintf(stderr, "umlv: could not open a browser (%v); open %s yourself\n", err, out)
	}
}

func openBrowser(path string) error {
	name := "xdg-open"
	if runtime.GOOS == "darwin" {
		name = "open"
	}
	return exec.Command(name, path).Start()
}
