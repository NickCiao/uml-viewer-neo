package main

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func TestAFileThatCouldNotBeReadLeavesWhatHoldsItWithoutAGrade(t *testing.T) {
	dir := copyShop(t)
	tested(t, dir)
	run := func() (string, string, facts.Page) {
		t.Helper()
		code, out, errOut, _ := umlv(t, "--no-open", dir)
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut)
		}
		return out, errOut, readPage(t, dir)
	}
	const cart = "github.com/acme/shop/internal/cart"
	had := len(byID(readPage(t, dir))[cart].Functions)

	// A second file of the cart's package, saved with a mistake in it. The report still scores
	// cart.go, whose functions are all the scan finds: lit by them the package would be green.
	files(t, dir, map[string]string{"internal/cart/half.go": "package cart\n\nfunc Whole() {}\n\nfunc half( {\n"})
	out, errOut, p := run()
	const said = "umlv: 1 file could not be read as code, so its functions are not on the page and what holds it has no grade: " +
		"internal/cart/half.go (line 5: expected ')', found '{').\n"
	if !strings.Contains(out, "1 green, 1 unlit") || !strings.Contains(errOut, said) || strings.Contains(errOut, "changed") {
		t.Fatalf("summary %q, stderr %q", out, errOut)
	}
	c := byID(p)[cart]
	if c.Grade != facts.Unlit || c.Stats != nil || !reflect.DeepEqual(c.Unread, []facts.Unread{{File: "internal/cart/half.go", Line: 5, Why: "expected ')', found '{'"}}) {
		t.Fatalf("cart = %+v", c)
	}
	// none of the file's functions is on the page; the ones that were read keep their scores
	if len(c.Functions) != had {
		t.Fatalf("functions = %+v", c.Functions)
	}
	for _, f := range c.Functions {
		if f.File != "internal/cart/cart.go" || f.CRAP == nil {
			t.Errorf("%s of %s: %+v", f.Name, f.File, f)
		}
	}
	// nor is the folder it is in graded, and nothing is said to have changed since the tests: no file the report scores has
	if _, graded := p.Folders["internal"]; graded || p.Stale != nil {
		t.Fatalf("folders = %+v, stale = %v", p.Folders, p.Stale)
	}
	if shop := byID(p)["github.com/acme/shop"]; shop.Grade != facts.Green || shop.Unread != nil {
		t.Fatalf("shop = %+v", shop)
	}

	// with the mistake mended the file is read, and is one that has changed since the tests
	files(t, dir, map[string]string{"internal/cart/half.go": "package cart\n\nfunc Whole() {}\n"})
	out, errOut, p = run()
	if strings.Contains(errOut, "could not be read") || !strings.Contains(errOut, "internal/cart/half.go") || byID(p)[cart].Unread != nil ||
		!reflect.DeepEqual(p.Stale, []string{"internal/cart/half.go"}) || !strings.Contains(out, "1 green, 1 unlit") {
		t.Fatalf("mended: summary %q, stderr %q, page stale %v", out, errOut, p.Stale)
	}
}

func TestAFileThatCouldNotBeReadIsSaidWithNoReportToo(t *testing.T) {
	// with nothing measured there is no grade to lose, but the functions are missing from the page all the same
	dir := copySample(t, "python")
	files(t, dir, map[string]string{"src/shop/pricing.py": "def total(:\n"})
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(out, "none measured") ||
		!strings.Contains(errOut, "umlv: 1 file could not be read as code, so its functions are not on the page and what holds it has no grade: src/shop/pricing.py (line 1: ") {
		t.Fatalf("exit %d, summary %q, stderr %q", code, out, errOut)
	}
	// the file is still a module of the page, and what imports it still points at it
	m := byID(readPage(t, dir))
	pricing := m["src/shop/pricing.py"]
	if len(pricing.Unread) != 1 || pricing.Unread[0].File != "src/shop/pricing.py" || len(pricing.Functions) != 0 {
		t.Fatalf("pricing = %+v", pricing)
	}
	if uses := m["src/shop/checkout.py"].Uses; !slices.Contains(uses, "src/shop/pricing.py") {
		t.Fatalf("checkout uses %v", uses)
	}
}

func TestAnUnreadFileOfASourceInASubFolderIsNamedByItsPathInTheRepo(t *testing.T) {
	dir := copyShop(t)
	withWeb(t, dir)
	files(t, dir, map[string]string{"web/lib/helper.js": "export function help() {\n"})
	code, _, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || !strings.Contains(errOut, "has no grade: web/lib/helper.js (line 2: '}' expected.).\n") {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	helper := byID(readPage(t, dir))["web/lib/helper.js"]
	if want := []facts.Unread{{File: "web/lib/helper.js", Line: 2, Why: "'}' expected."}}; !reflect.DeepEqual(helper.Unread, want) {
		t.Fatalf("helper = %+v", helper)
	}
}

func TestAModuleThePolicyLeavesOutHasNoUnreadFileToSpeakOf(t *testing.T) {
	dir := copyShop(t)
	files(t, dir, map[string]string{
		"internal/cart/half.go": "package cart\n\nfunc half( {\n",
		".umlv/policy.toml":     "omit = [\"internal/cart\"]\n",
	})
	code, out, errOut, _ := umlv(t, "--no-open", dir)
	if code != 0 || strings.Contains(errOut, "could not be read") || !strings.HasPrefix(out, "umlv: 1 module") {
		t.Fatalf("exit %d, summary %q, stderr %q", code, out, errOut)
	}
}

func TestTheWarningOfUnreadFilesSaysWhyAndNamesAFew(t *testing.T) {
	mod := func(unread ...facts.Unread) facts.Module { return facts.Module{Unread: unread} }
	scan := facts.Scan{Modules: []facts.Module{
		mod(facts.Unread{File: "d.rs", Line: 7, Why: "'{' is never closed"}, facts.Unread{File: "b.go", Line: 3}),
		mod(),
		mod(facts.Unread{File: "c.ts", Why: "its code nests too deep to read"}, facts.Unread{File: "a.py"}),
		mod(facts.Unread{File: "a.py"}), // a file two modules have is said once
	}}
	// in the order of their names, each with the line and the reason its scanner gave
	all := unread(scan)
	if want := []string{"a.py", "b.go (line 3)", "c.ts (its code nests too deep to read)", "d.rs (line 7: '{' is never closed)"}; !reflect.DeepEqual(all, want) {
		t.Fatalf("unread = %q, want %q", all, want)
	}
	if got := unread(facts.Scan{Modules: []facts.Module{mod()}}); got != nil {
		t.Fatalf("with every file read: %q", got)
	}
	const so, grade = " could not be read as code, so ", " has no grade: "
	for _, c := range []struct {
		files []string
		want  string
	}{
		{nil, ""},
		{all[:1], "umlv: 1 file" + so + "its functions are not on the page and what holds it" + grade + "a.py.\n"},
		{all[:3], "umlv: 3 files" + so + "their functions are not on the page and what holds them" + grade + "a.py, b.go (line 3), c.ts (its code nests too deep to read).\n"},
		{all, "umlv: 4 files" + so + "their functions are not on the page and what holds them" + grade + "a.py, b.go (line 3), c.ts (its code nests too deep to read) and 1 more.\n"},
	} {
		var said strings.Builder
		if sayUnread(c.files, &said); said.String() != c.want {
			t.Errorf("of %q umlv said %q, want %q", c.files, said.String(), c.want)
		}
	}
}
