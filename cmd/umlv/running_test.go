package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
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
	half := filepath.Join(dir, ".umlv/raw/cover.out.new/cover.out")
	eventually(t, "the tests write the start of their report", func() bool {
		st, err := os.Stat(half)
		return err == nil && st.Size() > 0
	})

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
	if _, err := os.Stat(filepath.Dir(half)); err == nil {
		t.Fatal("the folder the tests wrote in is still there")
	}
	// the run after reads the same
	code, out, errOut, _ = umlv(t, "--no-open", dir)
	if p = readPage(t, dir); code != 0 || !strings.Contains(out, "1 green, 1 unlit") || errOut != cartStale || !p.StaleKnown {
		t.Fatalf("the run after: exit %d, summary %q, stderr %q, known %v", code, out, errOut, p.StaleKnown)
	}
}

func TestTestsStoppedHalfWayLeaveTheReportBeforeThemAsItWas(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	was := kept(t, dir)
	slowly(t, dir, `echo half > "$0"; exec sleep 30`)
	half := filepath.Join(dir, ".umlv/raw/cover.out.new/cover.out")

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		eventually(t, "the tests write the start of their report", func() bool { _, err := os.Stat(half); return err == nil })
		cancel() // Ctrl-C
	}()
	o, err := parseArgs([]string{"--metrics", "--no-open", dir}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	var errOut bytes.Buffer
	if _, err := scanned(ctx, o, io.Discard, &errOut, fixed); err == nil {
		t.Fatalf("a scan stopped while its tests ran returned no error; it said %q", errOut.String())
	}
	// nothing is left of the run, and nothing is lost of the one before
	if _, err := os.Stat(filepath.Dir(half)); err == nil {
		t.Error("the folder the tests wrote in is still there")
	}
	if got := kept(t, dir); got != was {
		t.Errorf("the report and what is kept of its run have changed: %q, was %q", got, was)
	}
	files(t, dir, map[string]string{".umlv/policy.toml": ""})
	code, out, said, _ := umlv(t, "--no-open", dir)
	if p := readPage(t, dir); code != 0 || !strings.Contains(out, "2 green, 0 unlit") || said != "" || !p.StaleKnown || p.Stale != nil {
		t.Errorf("the run after: exit %d, summary %q, stderr %q, stale %v known %v", code, out, said, p.Stale, p.StaleKnown)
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
