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

// generate scans the repo, applies its policy and writes the page.
func generate(o options, stderr io.Writer, now func() time.Time) (result, error) {
	l, err := pickLanguage(o.root, o.lang)
	if err != nil {
		return result{}, err
	}
	scan, err := l.Scan(o.root)
	if err != nil {
		return result{}, err
	}
	pol, err := loadPolicy(o.root, scan)
	if err != nil {
		return result{}, err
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
	scores, coverageAt := coverage(o, l, pol, scan, stderr)
	p := page.Build(scan, scores, page.Options{
		Repo: filepath.Base(o.root), ScannedAt: now().UTC().Format(time.RFC3339), CoverageAt: coverageAt,
		EditorPrefix: pol.EditorPrefix(o.root), Libraries: pol.Libraries, Bands: metrics.Bands,
		Levels: levels, Ranks: ranks,
	})
	out, err := write(o.root, p)
	return result{page: p, out: out, omitted: found - len(scan.Modules)}, err
}

// coverage returns the scores, and when their report was written: from a
// fresh test run with --metrics, else from the last report on disk.
// Problems only warn; the lamps stay unlit. When --metrics could not start
// the tests, the report on disk is not read: it is older than the request.
func coverage(o options, l lang.Language, pol policy.Policy, scan facts.Scan, stderr io.Writer) (facts.Scores, string) {
	c := coverageCommand(l, pol, o.root)
	if o.metrics && !runTests(o.root, c, stderr) {
		fmt.Fprintln(stderr, "umlv:", l.CoverageHint)
		return facts.Scores{}, ""
	}
	cov, at, err := readReport(o.root, l, c, scan)
	if err != nil {
		if o.metrics {
			fmt.Fprintf(stderr, "umlv: %v. %s\n", err, l.CoverageHint)
		}
		return facts.Scores{}, ""
	}
	return metrics.Score(scan, &cov), at
}

// coverageCommand is the language's command, with the policy's overrides.
func coverageCommand(l lang.Language, pol policy.Policy, root string) metrics.Command {
	c := l.Coverage(root)
	if len(pol.Coverage.Command) > 0 {
		c.Args = pol.Coverage.Command
	}
	if pol.Coverage.Report != "" {
		c.Report = pol.Coverage.Report
	}
	return c
}

// runTests runs the coverage command and reports whether it ran, even to a
// failing exit. It warns when it did not start.
func runTests(root string, c metrics.Command, stderr io.Writer) bool {
	if len(c.Args) == 0 {
		fmt.Fprintln(stderr, "umlv: no known way to run this repo's tests; set [coverage] in .umlv/policy.toml")
		return false
	}
	fmt.Fprintln(stderr, "umlv: running", strings.Join(c.Args, " "))
	err := metrics.Run(root, c, stderr)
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

func pickLanguage(root, name string) (lang.Language, error) {
	if name != "" {
		l, err := lang.ByName(name, languages)
		if err != nil {
			return l, usageError{err.Error()}
		}
		return l, nil
	}
	l, err := lang.Detect(root, languages)
	if err != nil {
		return l, fmt.Errorf("%w; pass --lang to choose one", err)
	}
	return l, nil
}

// loadPolicy reads the repo's policy, writing the default on a first scan.
func loadPolicy(root string, scan facts.Scan) (policy.Policy, error) {
	p, ok, err := policy.Load(root)
	if err != nil || ok {
		return p, err
	}
	p = policy.Default(scan)
	return p, policy.Write(root, p)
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
