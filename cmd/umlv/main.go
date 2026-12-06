// Command umlv scans a Go, TypeScript or Python repo and writes one HTML
// page of its modules, imports and grades to <repo>/.umlv/index.html, with
// the same data in .umlv/data.json.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
	"uml-viewer-neo/internal/lang/golang"
	"uml-viewer-neo/internal/lang/python"
	"uml-viewer-neo/internal/lang/typescript"
	"uml-viewer-neo/internal/metrics"
	"uml-viewer-neo/internal/page"
	"uml-viewer-neo/internal/policy"
)

// languages, in the order detection tries them.
var languages = []lang.Language{golang.Lang, python.Lang, typescript.Lang}

const usage = "usage: umlv [--metrics] [--lang go|typescript|python] [--no-open] [repo]"

type options struct {
	root, lang      string
	metrics, noOpen bool
}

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
	r, err := generate(o, stderr, now)
	if err != nil {
		return fail(err, stderr)
	}
	if broken := ruleBreaks(r.page); broken != "" {
		fmt.Fprintln(stderr, broken)
	}
	fmt.Fprintln(stdout, summary(r, o.metrics))
	openPage(o, r.out, open, stderr)
	return 0
}

func parseArgs(args []string, stderr io.Writer) (options, error) {
	var o options
	flags := flag.NewFlagSet("umlv", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprintln(stderr, usage); flags.PrintDefaults() }
	flags.BoolVar(&o.metrics, "metrics", false, "run the repo's tests with coverage first")
	flags.StringVar(&o.lang, "lang", "", "go, typescript or python; overrides detection")
	flags.BoolVar(&o.noOpen, "no-open", false, "write the page without opening a browser")
	if err := flags.Parse(args); err != nil {
		return o, usageError{}
	}
	if flags.NArg() > 1 {
		return o, usageError{usage}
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

// result is what a run made: the page, where it was written, and how many
// modules the policy's omit list left out of it.
type result struct {
	page    facts.Page
	out     string
	omitted int
}

// part is one source and what its scanner found, placed in the repo.
type part struct {
	src     lang.Source
	scan    facts.Scan
	scanned bool
	// command and report, when set, replace the language's coverage command.
	command []string
	report  string
}

// generate scans the repo's sources, applies its policy and writes the page.
func generate(o options, stderr io.Writer, now func() time.Time) (result, error) {
	pol, written, err := policy.Load(o.root)
	if err != nil {
		return result{}, err
	}
	parts, chosen, err := pickSources(o, pol)
	if err != nil {
		return result{}, err
	}
	scan, err := scanAll(o.root, parts, chosen)
	if err != nil {
		return result{}, err
	}
	if !written {
		pol = policy.Default(scan)
		if err := policy.Write(o.root, pol); err != nil {
			return result{}, err
		}
	}
	found := len(scan.Modules)
	scan, ranks, err := pol.Ranked(pol.OmitFrom(scan))
	if err != nil {
		return result{}, fmt.Errorf("%s: %w", policy.File, err)
	}
	levels := len(pol.Levels)
	if len(ranks) == 0 {
		levels = 0 // no module is in any level, so there is no rule to show
	}
	for _, n := range scan.Notes {
		fmt.Fprintln(stderr, "umlv: note:", n)
	}
	scores, coverageAt := coverage(o, parts, stderr)
	p := page.Build(scan, scores, page.Options{
		Repo: filepath.Base(o.root), ScannedAt: now().UTC().Format(time.RFC3339), CoverageAt: coverageAt,
		EditorPrefix: pol.EditorPrefix(o.root), Libraries: pol.Libraries, Bands: metrics.Bands,
		Levels: levels, Ranks: ranks,
	})
	out, err := write(o.root, p)
	return result{page: p, out: out, omitted: found - len(scan.Modules)}, err
}

// pickSources says what to scan: the one language --lang names, else the
// sources the policy lists, else whatever the repo's marker files show.
// chosen is whether a person picked them, so that none may be skipped. The
// policy's [coverage] replaces the first source's command, as it did when
// there was only one.
func pickSources(o options, pol policy.Policy) (parts []part, chosen bool, err error) {
	switch {
	case o.lang != "":
		l, err := lang.ByName(o.lang, languages)
		if err != nil {
			return nil, true, usageError{err.Error()}
		}
		parts, chosen = []part{{src: lang.Source{Lang: l}}}, true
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
	if first := &parts[0]; len(first.command) == 0 && first.report == "" {
		first.command, first.report = pol.Coverage.Command, pol.Coverage.Report
	}
	return parts, chosen, nil
}

// listed turns the policy's sources into parts: each needs a language umlv
// knows and a folder that exists.
func listed(root string, sources []policy.Source) ([]part, error) {
	var parts []part
	for _, s := range sources {
		l, err := lang.ByName(s.Lang, languages)
		if err != nil {
			return nil, err
		}
		if st, err := os.Stat(filepath.Join(root, filepath.FromSlash(s.Root))); err != nil || !st.IsDir() {
			return nil, fmt.Errorf("%q is not a folder in this repo", s.Root)
		}
		parts = append(parts, part{src: lang.Source{Lang: l, Root: s.Root}, command: s.Command, report: s.Report})
	}
	return parts, nil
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

// scanAll scans every source into its part and returns them merged. The
// first source must scan, and so must every source a person chose; another
// that umlv found by itself and cannot scan, for want of its toolchain say,
// is left out with a note, as the repo's main language still makes a page.
func scanAll(root string, parts []part, chosen bool) (facts.Scan, error) {
	var scans []facts.Scan
	var skipped []string
	for i := range parts {
		scan, err := parts[i].src.Scan(root)
		if err != nil && (chosen || i == 0) {
			return facts.Scan{}, err
		}
		if err != nil {
			skipped = append(skipped, fmt.Sprintf("Left out %s: %s.", parts[i].src.Label(), explain(err)))
			continue
		}
		parts[i].scan, parts[i].scanned = scan, true
		scans = append(scans, scan)
	}
	merged := lang.Merge(scans)
	if len(skipped) > 0 {
		merged.Notes = append(append([]string{}, merged.Notes...), skipped...)
	}
	return merged, nil
}

// coverage returns the scores, and when the oldest report behind them was
// written. Each source is measured by itself: from a fresh test run with
// --metrics, else from its last report on disk. Problems only warn, and
// that source's lamps stay unlit.
func coverage(o options, parts []part, stderr io.Writer) (facts.Scores, string) {
	scores, oldest := facts.Scores{}, ""
	for _, p := range parts {
		cov, at, ok := metrics.Coverage{}, "", false
		if p.scanned {
			cov, at, ok = measure(o, p, stderr)
		}
		if !ok {
			continue
		}
		for id, s := range metrics.Score(p.scan, &cov) {
			scores[id] = s
		}
		if oldest == "" || at < oldest {
			oldest = at
		}
	}
	return scores, oldest
}

// measure reads one source's coverage, running its tests first with
// --metrics. When --metrics could not start the tests, the report on disk
// is not read: it is older than the request.
func measure(o options, p part, stderr io.Writer) (metrics.Coverage, string, bool) {
	dir := filepath.Join(o.root, filepath.FromSlash(p.src.Root))
	c := coverageCommand(p, dir)
	if o.metrics && !runTests(dir, p.src, c, stderr) {
		fmt.Fprintln(stderr, "umlv:", p.src.Lang.CoverageHint)
		return metrics.Coverage{}, "", false
	}
	cov, at, err := readReport(dir, p.src.Lang, c, p.scan)
	if err != nil {
		if o.metrics {
			fmt.Fprintf(stderr, "umlv: %v. %s\n", err, p.src.Lang.CoverageHint)
		}
		return metrics.Coverage{}, "", false
	}
	return p.src.Placed(cov), at, true
}

// coverageCommand is the language's command for the source in dir, with the
// policy's overrides.
func coverageCommand(p part, dir string) metrics.Command {
	c := p.src.Lang.Coverage(dir)
	if len(p.command) > 0 {
		c.Args = p.command
	}
	if p.report != "" {
		c.Report = p.report
	}
	return c
}

// runTests runs the source's coverage command in dir and reports whether it
// ran, even to a failing exit. It warns when it did not start.
func runTests(dir string, src lang.Source, c metrics.Command, stderr io.Writer) bool {
	if len(c.Args) == 0 {
		fmt.Fprintf(stderr, "umlv: no known way to run the %s tests; set a coverage command in %s\n", src.Label(), policy.File)
		return false
	}
	where := ""
	if src.Root != "" {
		where = " in " + src.Root
	}
	fmt.Fprintf(stderr, "umlv: running %s%s\n", strings.Join(c.Args, " "), where)
	err := metrics.Run(dir, c, stderr)
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		fmt.Fprintf(stderr, "umlv: tests exited with code %d; using whatever report they wrote\n", exit.ExitCode())
	} else if err != nil {
		fmt.Fprintln(stderr, "umlv:", explain(err))
	}
	return err == nil || exit != nil
}

// readReport reads the report c names, and when it was written.
func readReport(root string, l lang.Language, c metrics.Command, scan facts.Scan) (metrics.Coverage, string, error) {
	path := filepath.Join(root, c.Report)
	st, err := os.Stat(path)
	if c.Report == "" || err != nil {
		return metrics.Coverage{}, "", fmt.Errorf("no coverage report at %s", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return metrics.Coverage{}, "", err
	}
	cov, err := l.Read(data, root, scan)
	if err != nil {
		return metrics.Coverage{}, "", fmt.Errorf("could not read the coverage report: %w", err)
	}
	return cov, st.ModTime().UTC().Format(time.RFC3339), nil
}

var installHints = map[string]string{
	"go":      "install Go from https://go.dev/dl",
	"node":    "install Node.js from https://nodejs.org",
	"python3": "install Python 3 from https://www.python.org/downloads",
}

// explain adds an install hint when the error is a missing tool.
func explain(err error) string {
	var missing *facts.MissingToolError
	if errors.As(err, &missing) && installHints[missing.Tool] != "" {
		return fmt.Sprintf("%v; %s", err, installHints[missing.Tool])
	}
	return err.Error()
}

// write puts index.html and data.json in root's .umlv/ and returns the page's path.
func write(root string, p facts.Page) (string, error) {
	dir := filepath.Join(root, ".umlv")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	html, err := page.Render(p)
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "data.json"), append(data, '\n'), 0o644); err != nil {
		return "", err
	}
	out := filepath.Join(dir, "index.html")
	return out, os.WriteFile(out, html, 0o644)
}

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
