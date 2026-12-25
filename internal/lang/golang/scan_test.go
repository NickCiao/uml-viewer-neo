package golang

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func scanShop(t *testing.T) map[string]facts.Module {
	t.Helper()
	s, err := Scan("testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	if s.Lang != "go" || s.Prefix != "github.com/acme/shop" {
		t.Fatalf("scan = %+v", s)
	}
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	return byID
}

func TestScanFindsPackagesAndTheirImports(t *testing.T) {
	byID := scanShop(t)
	root, cart := byID["github.com/acme/shop"], byID["github.com/acme/shop/internal/cart"]
	if root.Path != "" || root.Name != "shop" || cart.Path != "internal/cart" || cart.Dir != "internal/cart" {
		t.Fatalf("root = %+v, cart = %+v", root, cart)
	}
	var sawCart, sawFmt bool
	for _, imp := range root.Imports {
		sawCart = sawCart || (imp.To == "github.com/acme/shop/internal/cart" && imp.Project)
		sawFmt = sawFmt || (imp.To == "fmt" && imp.Std)
	}
	if !sawCart || !sawFmt {
		t.Fatalf("imports = %+v", root.Imports)
	}
}

func TestScanFindsFunctionsWithLinesAndComplexity(t *testing.T) {
	byID := scanShop(t)
	run := byID["github.com/acme/shop"].Functions[0]
	if run.Name != "Run" || run.File != "shop.go" || run.Start != 10 || run.End != 18 || run.CC != 3 {
		t.Fatalf("Run = %+v", run)
	}
	var names []string
	for _, f := range byID["github.com/acme/shop/internal/cart"].Functions {
		names = append(names, f.Name)
	}
	if got := len(names); got != 4 || names[0] != "New" || names[1] != "Cart.Add" || names[3] != "Cart.Full" {
		t.Fatalf("cart functions = %v", names)
	}
}

func TestScanLeavesOutTests(t *testing.T) {
	for _, m := range scanShop(t) {
		for _, f := range m.Functions {
			if len(f.Name) > 4 && f.Name[:4] == "Test" {
				t.Fatalf("test function %s was scanned", f.Name)
			}
		}
	}
}

func TestImportsResolveLibrariesToTheirModule(t *testing.T) {
	got := imports([]string{"github.com/spf13/pflag/sub", "fmt", "github.com/acme/shop/x", "C", "golang.org/x/tools/go/ast"},
		"github.com/acme/shop", []string{"github.com/spf13/pflag", "golang.org/x/tools"}, nil)
	want := []facts.Import{
		{To: "github.com/spf13/pflag/sub", Module: "github.com/spf13/pflag"},
		{To: "fmt", Std: true, Module: "fmt"},
		{To: "github.com/acme/shop/x", Project: true},
		{To: "golang.org/x/tools/go/ast", Module: "golang.org/x/tools"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestReadRequiresReadsBlocksAndSingleLines(t *testing.T) {
	gomod := filepath.Join(t.TempDir(), "go.mod")
	text := "module x\n\nrequire github.com/a/b v1.0.0 // indirect\n\nrequire (\n\tgolang.org/x/tools v0.1.0\n\t// a comment\n\tgithub.com/spf13/pflag v1.0.5\n)\n"
	if err := os.WriteFile(gomod, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{"github.com/spf13/pflag", "golang.org/x/tools", "github.com/a/b"} // longest first
	if got := readRequires(gomod); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v", got)
	}
	if readRequires(filepath.Join(t.TempDir(), "missing")) != nil {
		t.Fatal("a missing go.mod has no requires")
	}
}

func TestMethodNamesUseTheReceiverTypeEvenWhenGeneric(t *testing.T) {
	src := "package p\ntype S[T any] struct{}\nfunc (s *S[T]) A() {}\ntype M[K, V any] struct{}\nfunc (m M[K, V]) B() {}\nfunc C() {}\n"
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, d := range f.Decls {
		if fd, ok := d.(*ast.FuncDecl); ok {
			got = append(got, funcName(fd))
		}
	}
	if !reflect.DeepEqual(got, []string{"S.A", "M.B", "C"}) {
		t.Fatalf("got %v", got)
	}
}

func TestLangIsRecognisedByGoMod(t *testing.T) {
	if Lang.Name != "go" || Lang.Markers[0] != "go.mod" || Lang.Scan == nil {
		t.Fatalf("Lang = %+v", Lang)
	}
}

func parseFunc(t *testing.T, decls string) *ast.FuncDecl {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", "package p\n"+decls, 0)
	if err != nil {
		t.Fatal(err)
	}
	return f.Decls[len(f.Decls)-1].(*ast.FuncDecl)
}

func TestAScanBelowGoModTakesTheFoldersOwnImportPathForCoverage(t *testing.T) {
	whole, err := Scan("testdata/shop")
	if err != nil || whole.Prefix != "github.com/acme/shop" {
		t.Fatalf("prefix = %q, err = %v", whole.Prefix, err)
	}
	part, err := Scan("testdata/shop/internal")
	if err != nil || part.Prefix != "github.com/acme/shop/internal" {
		t.Fatalf("prefix = %q, err = %v", part.Prefix, err)
	}
	// its one package and that package's files are named from the scanned folder
	if cart := part.Modules[0]; len(part.Modules) != 1 || cart.Dir != "cart" || cart.Functions[0].File != "cart/cart.go" {
		t.Fatalf("modules = %+v", part.Modules)
	}
	// so a profile of the whole module, read with that path, gives the same names
	profile, _ := os.ReadFile("testdata/cover.out")
	cov, _ := ReadProfile(profile, part.Prefix)
	if !cov.Files["cart/cart.go"] || cov.Files["internal/cart/cart.go"] || cov.Files["shop.go"] {
		t.Fatalf("files = %v", cov.Files)
	}
	if Lang.FileIDs {
		t.Fatal("Go names packages by import path, which needs no placing")
	}
	if got := scannedPath(nil, "x"); got != "" {
		t.Fatalf("no packages: %q", got)
	}
}

func TestExportedNeedsAnExportedNameAndForAMethodAnExportedType(t *testing.T) {
	for decls, want := range map[string]bool{
		"func Run() {}":                                true,
		"func run() {}":                                false,
		"type S struct{}\nfunc (S) Do() {}":            true,
		"type S struct{}\nfunc (S) do() {}":            false,
		"type s struct{}\nfunc (*s) Do() {}":           false,
		"type S[T any] struct{}\nfunc (*S[T]) Do() {}": true,
	} {
		if got := exported("p", parseFunc(t, decls)); got != want {
			t.Errorf("%q: exported = %v, want %v", decls, got, want)
		}
	}
	if exported("main", parseFunc(t, "func Run() {}")) {
		t.Fatal("a main package cannot be imported, so nothing in it is exported")
	}
	if !scanShop(t)["github.com/acme/shop"].Functions[0].Exported {
		t.Fatal("Run is not exported")
	}
}

func TestComplexityCountsEachDecisionPoint(t *testing.T) {
	for _, c := range []struct {
		body string
		want int
	}{
		{"", 1},
		{"if a {}", 2},
		{"if a && b {}", 3},
		{"if a || b {}", 3},
		{"if a != b {}", 2}, // only && and || are short-circuits
		{"for {}", 2},
		{"for range ch {}", 2},
		{"switch { case a: case b: default: }", 3}, // default is not a decision
		{"switch { default: }", 1},
		{"select { case <-ch: default: }", 2},
	} {
		fd := parseFunc(t, "func f(a, b bool, ch chan int) {"+c.body+"}")
		if got := complexity(fd); got != c.want {
			t.Errorf("%q: CC = %d, want %d", c.body, got, c.want)
		}
	}
}

func TestMethodNamesSeeThroughParenthesesAndNameNothingElse(t *testing.T) {
	fd := parseFunc(t, "type S struct{}\nfunc (s (*S)) A() {}")
	if got := funcName(fd); got != "S.A" {
		t.Fatalf("got %q", got)
	}
	if got := recvType(&ast.ArrayType{}); got != "?" {
		t.Fatalf("a receiver that is no type name is %q, want ?", got)
	}
}

func TestModulePathIsTheFirstPackagesModuleOrNothing(t *testing.T) {
	if got := modulePath(nil); got != "" {
		t.Fatalf("no packages: %q", got)
	}
	pkgs := []listed{
		{ImportPath: "a"},
		{ImportPath: "b", Module: &struct{ Path, Dir string }{}},
		{ImportPath: "c", Module: &struct{ Path, Dir string }{Path: "example.com/m"}},
		{ImportPath: "d", Module: &struct{ Path, Dir string }{Path: "example.com/other"}},
	}
	if got := modulePath(pkgs); got != "example.com/m" {
		t.Fatalf("got %q", got)
	}
}

// write puts the files, named by their paths from dir, in dir.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		full := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestAFileThatDoesNotParseIsLeftOutAndNotedAsUnread(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"bad.go": "package p\nfunc Lost() {}\nfunc (", "good.go": "package p\nfunc Good() {}\n"})
	fset := token.NewFileSet()
	p := parse(dir, fset, listed{Dir: dir, GoFiles: []string{"bad.go", "good.go"}, InvalidGoFiles: []string{"gone.go"}}, nil)
	// nothing of the file that does not parse is kept, not even what comes before the mistake
	if got := functions(fset, "p", p); len(got) != 1 || got[0].Name != "Good" || got[0].File != "good.go" {
		t.Fatalf("got %+v", got)
	}
	// it is noted with the parser's first complaint and its line; a file that is not there, with why it could not be
	// opened, less its path, which is not the repo's
	if len(p.unread) != 2 {
		t.Fatalf("unread = %+v", p.unread)
	}
	if bad := p.unread[0]; bad.File != "bad.go" || bad.Line != 3 || !strings.HasPrefix(bad.Why, "expected ") {
		t.Fatalf("bad = %+v", bad)
	}
	if gone := p.unread[1]; gone.File != "gone.go" || gone.Line != 0 || gone.Why == "" || strings.Contains(gone.Why, dir) {
		t.Fatalf("gone = %+v", gone)
	}
}

func TestScanSaysWhichFilesOfAPackageItCouldNotRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, map[string]string{
		"go.mod":          "module x\n\ngo 1.22\n",
		"report/sum.go":   "package report\n\nfunc Sum() {}\n",
		"report/daily.go": "package report\n\nfunc Daily() {}\n\nfunc broken( {\n",
		"whole/whole.go":  "package whole\n\nfunc Whole() {}\n",
		"lost/lost.go":    "packge lost\n\nfunc Lost() {}\n",
	})
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	report := byID["x/report"]
	if len(report.Functions) != 1 || report.Functions[0].Name != "Sum" {
		t.Fatalf("functions = %+v", report.Functions)
	}
	if len(report.Unread) != 1 || report.Unread[0].File != "report/daily.go" || report.Unread[0].Line != 5 || report.Unread[0].Why == "" {
		t.Fatalf("unread = %+v", report.Unread)
	}
	if whole := byID["x/whole"]; whole.Unread != nil || len(whole.Functions) != 1 {
		t.Fatalf("whole = %+v", whole)
	}
	// a package none of whose files say what it is called is still on the page, by its folder's name
	lost := byID["x/lost"]
	if lost.Name != "lost" || len(lost.Functions) != 0 || len(lost.Unread) != 1 || lost.Unread[0].File != "lost/lost.go" || lost.Unread[0].Line != 1 {
		t.Fatalf("lost = %+v", lost)
	}
}

// `go list` leaves a file it cannot read as far as the imports out of the
// package's files, with no word of it in them: the package is built without
// it, and so would be graded as if the file were not there.
func TestScanSaysWhichFilesTheGoToolWouldNotTake(t *testing.T) {
	root := t.TempDir()
	branching := "\n\nfunc Extra(n int) int {\n\tif n > 0 {\n\t\treturn 1\n\t}\n\treturn 0\n}\n"
	write(t, root, map[string]string{
		"go.mod":            "module x\n\ngo 1.22\n",
		"cart/cart.go":      "package cart\n\nfunc Add() {}\n",
		"cart/extra.go":     "//go:build linux &&\n\npackage cart" + branching,
		"cart/nul.go":       "\x00package cart\n",
		"cart/bad_test.go":  "//go:build linux &&\n\npackage cart\n",
		"cart/windows.go":   "//go:build windows\n\npackage cart\n\nfunc Windows() {}\n",
		"alone/alone.go":    "//go:build !\n\npackage alone\n\nfunc Alone() {}\n",
		"twice/twice.go":    "package twice\n\nfunc Twice() {}\n",
		"twice/a.go":        "//go:build linux &&\n\npackage twice\n",
		"twice/b.go":        "//go:build linux ||\n\npackage twice\n",
		"generated/gram.go": "package generated\n\nfunc Fine() {}\n\n//line gram.y:900\nfunc Bad( {\n",
	})
	if err := os.Symlink(filepath.Join(root, "nowhere.go"), filepath.Join(root, "cart", "dangling.go")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	// the files it took are read as ever; a test file and a file for another system are no part of this
	cart := byID["x/cart"]
	if len(cart.Functions) != 1 || cart.Functions[0].Name != "Add" {
		t.Fatalf("functions = %+v", cart.Functions)
	}
	want := []facts.Unread{
		{File: "cart/dangling.go", Why: "no such file or directory"},
		{File: "cart/extra.go"},
		{File: "cart/nul.go", Line: 1, Why: "illegal character NUL"},
	}
	if len(cart.Unread) != len(want) {
		t.Fatalf("unread = %+v", cart.Unread)
	}
	for i, w := range want {
		got := cart.Unread[i]
		if got.File != w.File || got.Line != w.Line || got.Why == "" || (w.Why != "" && got.Why != w.Why) {
			t.Errorf("unread[%d] = %+v, want %+v", i, got, w)
		}
		if strings.Contains(got.Why, root) {
			t.Errorf("unread[%d] gives a path that is not the repo's: %q", i, got.Why)
		}
	}
	// a package whose only file was refused is still on the page, by its folder's name, with what the tool said
	alone := byID["x/alone"]
	if alone.Name != "alone" || len(alone.Functions) != 0 || len(alone.Unread) != 1 || alone.Unread[0].File != "alone/alone.go" {
		t.Fatalf("alone = %+v", alone)
	}
	if why := alone.Unread[0].Why; !strings.Contains(why, "//go:build") || strings.Contains(why, "alone.go") {
		t.Fatalf("why = %q", why)
	}
	// the tool says what is wrong with one file of a package only: the other is still named
	twice := byID["x/twice"]
	if len(twice.Unread) != 2 || twice.Unread[0].File != "twice/a.go" || twice.Unread[1].File != "twice/b.go" || twice.Unread[1].Why == "" {
		t.Fatalf("twice = %+v", twice.Unread)
	}
	// a //line comment does not move the line the mistake is on
	if gen := byID["x/generated"].Unread; len(gen) != 1 || gen[0].File != "generated/gram.go" || gen[0].Line != 6 {
		t.Fatalf("generated = %+v", gen)
	}
}

func TestUnreadKeepsWhateverElseWentWrong(t *testing.T) {
	if got := unread("a.go", errors.New("out of luck")); got != (facts.Unread{File: "a.go", Why: "out of luck"}) {
		t.Fatalf("got %+v", got)
	}
}

func TestScanNamesAMissingGoToolchain(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	_, err := Scan(t.TempDir())
	var missing *facts.MissingToolError
	if !errors.As(err, &missing) || missing.Tool != "go" {
		t.Fatalf("err = %v", err)
	}
}

func TestScanReportsWhatGoListSaysWhenItFails(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module x\nbogus line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Scan(root)
	if err == nil || !strings.Contains(err.Error(), "go list") || !strings.Contains(err.Error(), "unknown directive") {
		t.Fatalf("err = %v", err)
	}
}

func TestScanRejectsGoListOutputItCannotRead(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "go"), []byte("#!/bin/sh\necho 'not json'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	if _, err := Scan(t.TempDir()); err == nil {
		t.Fatal("garbage from go list must be an error, not an empty scan")
	}
}

func TestRequiredModuleNamesTheModuleOnOneGoModLine(t *testing.T) {
	for _, c := range []struct {
		line    string
		inBlock bool
		want    string
	}{
		{"github.com/a/b v1.0.0", true, "github.com/a/b"},
		{"", true, ""},
		{"require github.com/a/b v1.0.0", false, "github.com/a/b"},
		{"require (", false, ""},
		{"require", false, ""},
		{"module github.com/a/b", false, ""},
		{"github.com/a/b v1.0.0", false, ""}, // a bare line means nothing outside a block
	} {
		if got := requiredModule(c.line, c.inBlock); got != c.want {
			t.Errorf("requiredModule(%q, %v) = %q, want %q", c.line, c.inBlock, got, c.want)
		}
	}
}

func TestWithoutCommentTrimsAndDropsTheComment(t *testing.T) {
	for in, want := range map[string]string{
		"  a b // indirect": "a b",
		"// only a comment": "",
		"  plain  ":         "plain",
	} {
		if got := withoutComment(in); got != want {
			t.Errorf("withoutComment(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestScanLeavesOutTheCopiesMutmutKeepsOfARepoWithPythonInIt(t *testing.T) {
	// mutmut copies all that is under the Python it mutates, and the
	// tests: Go that is among them is then there twice, and `go list`
	// lists both.
	root := t.TempDir()
	write(t, root, map[string]string{
		"go.mod":                          "module x\n\ngo 1.22\n",
		"src/shop/native/fast.go":         "package native\n\nfunc Fast() {}\n",
		"mutants/mutmut-stats.json":       "{}",
		"mutants/src/shop/native/fast.go": "package native\n\nfunc Fast() {}\n",
		"mutants/test/helpers/h.go":       "package helpers\n\nfunc H() {}\n",
		// a package of the repo's own that is only called mutants is its code
		"game/mutants/ooze.go": "package mutants\n\nfunc Ooze() {}\n",
	})
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range s.Modules {
		ids = append(ids, m.ID)
	}
	if want := []string{"x/game/mutants", "x/src/shop/native"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("modules = %v, want %v", ids, want)
	}
}
