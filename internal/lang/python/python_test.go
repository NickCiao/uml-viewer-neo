package python

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

func TestScanShop(t *testing.T) {
	s, err := Scan("testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	if s.Lang != "python" || s.Prefix != "shop" || len(s.Notes) != 1 {
		t.Fatalf("scan = %+v", s)
	}
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	if len(byID) != 5 || byID["src/shop/__init__.py"].Path != "" || byID["src/shop/cart/basket.py"].Path != "cart/basket" {
		t.Fatalf("modules = %+v", s.Modules)
	}
	checkout := byID["src/shop/checkout.py"]
	var sawPricing, sawRequests bool
	for _, imp := range checkout.Imports {
		sawPricing = sawPricing || (imp.To == "src/shop/pricing.py" && imp.Project)
		sawRequests = sawRequests || (imp.Module == "requests" && !imp.Project && !imp.Std)
	}
	if !sawPricing || !sawRequests {
		t.Fatalf("imports = %+v", checkout.Imports)
	}
	run := checkout.Functions[0]
	if run.Name != "run" || run.Start != 15 || run.End != 20 || run.CoverStart != 16 || run.CC != 3 {
		t.Fatalf("run = %+v", run)
	}
}

func TestScanMarksWhatOtherModulesAreMeantToCall(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"pkg/__init__.py": "",
		"pkg/mod.py": "def run(): pass\ndef _helper(): pass\n" +
			"class Shop:\n    def __init__(self): pass\n    def add(self): pass\n" +
			"    def _check(self): pass\n    def __mangled(self): pass\n" +
			"class _Hidden:\n    def visible(self): pass\n",
		"pkg/listed.py": "__all__ = [\"kept\"]\ndef kept(): pass\ndef dropped(): pass\n",
		"pkg/grown.py": "__all__: list[str] = [\"a\"] + [\"b\"]\n__all__ += [\"c\"]\n__all__.extend((\"d\",))\n" +
			"__all__.append(\"e\")\ndef a(): pass\ndef b(): pass\ndef c(): pass\ndef d(): pass\ndef e(): pass\ndef f(): pass\n",
	}
	for name, src := range files {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, m := range s.Modules {
		for _, f := range m.Functions {
			got[f.Name] = f.Exported
		}
	}
	want := map[string]bool{"run": true, "_helper": false, "Shop.__init__": true, "Shop.add": true,
		"Shop._check": false, "Shop.__mangled": false, "_Hidden.visible": false, "kept": true, "dropped": false,
		"a": true, "b": true, "c": true, "d": true, "e": true, "f": false}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exported = %v", got)
	}
}

func TestScanLeavesOutOtherLanguagesVendoredCodeAndTestData(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"pkg/__init__.py", "pkg/mod.py", "pkg/testdata/sample.py", "third_party/lib/__init__.py",
		"vendor/dep/__init__.py", "docs/_build/conf.py", "pkg/tests/helper.py"} {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		os.WriteFile(filepath.Join(root, name), []byte("def f(): pass\n"), 0o644)
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, m := range s.Modules {
		ids = append(ids, m.ID)
	}
	if !reflect.DeepEqual(ids, []string{"pkg/__init__.py", "pkg/mod.py"}) {
		t.Fatalf("modules = %v", ids)
	}
	if !Lang.FileIDs {
		t.Fatal("Python names modules by file, so a source in a sub-folder must place them")
	}
}

func TestScanSaysWhichImportsAClassInheritsFromOrImplements(t *testing.T) {
	files := map[string]string{
		"zoo/__init__.py": "",
		"zoo/animals.py": "from typing import Protocol\nfrom abc import ABC, ABCMeta\nimport abc\n" +
			"class Animal: pass\nclass Walker(Protocol): pass\nclass Swimmer(ABC): pass\n" +
			"class Flyer(metaclass=ABCMeta): pass\nclass Runner(abc.ABC): pass\n",
		"zoo/generic.py": "from typing import Generic, TypeVar\nT = TypeVar('T')\nclass Box(Generic[T]): pass\n",
		// a plain base, by name
		"zoo/dog.py": "from zoo.animals import Animal\nclass Dog(Animal): pass\n",
		// a protocol, under another name
		"zoo/duck.py": "from .animals import Walker as W\nclass Duck(W): pass\n",
		// through the module, an ABC, and a nested class
		"zoo/fish.py": "from zoo import animals\nclass Tank:\n    class Fish(animals.Swimmer): pass\n",
		// through a dotted import, a metaclass ABC
		"zoo/bird.py": "import zoo.animals\nclass Bird(zoo.animals.Flyer): pass\n",
		// through an alias of the module, abc.ABC
		"zoo/hare.py": "import zoo.animals as a\nclass Hare(a.Runner): pass\n",
		// both to one module: inherits wins
		"zoo/both.py": "from zoo.animals import Animal, Walker\nclass A(Walker): pass\nclass B(Animal): pass\nclass C(Walker): pass\n",
		// a subscripted base
		"zoo/crate.py": "from zoo.generic import Box\nclass Crate(Box[int]): pass\n",
		// only an import: no kind; an outside base and a base in the same file: no kind either
		"zoo/keeper.py": "from zoo.animals import Animal\nimport enum\nclass Role(enum.Enum): pass\nclass Base: pass\nclass Keeper(Base): pass\n",
		// a module by itself is no base
		"zoo/odd.py": "from zoo import animals\nclass Odd(animals): pass\n",
	}
	got := kindsOf(t, files)
	want := map[string]string{
		"zoo/dog.py -> zoo/animals.py":    facts.Inherits,
		"zoo/duck.py -> zoo/animals.py":   facts.Implements,
		"zoo/fish.py -> zoo/animals.py":   facts.Implements,
		"zoo/bird.py -> zoo/animals.py":   facts.Implements,
		"zoo/hare.py -> zoo/animals.py":   facts.Implements,
		"zoo/both.py -> zoo/animals.py":   facts.Inherits,
		"zoo/crate.py -> zoo/generic.py":  facts.Inherits,
		"zoo/keeper.py -> zoo/animals.py": "",
		"zoo/odd.py -> zoo/animals.py":    "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v", got)
	}
}

// kindsOf scans the files as a project and gives "module -> import": kind
// for every import of a project module.
func kindsOf(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	root := t.TempDir()
	for name, src := range files {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, m := range s.Modules {
		for _, imp := range m.Imports {
			if imp.Project {
				got[m.ID+" -> "+imp.To] = imp.Kind
			}
		}
	}
	return got
}

func TestScanTellsARealInterfaceFromALookalike(t *testing.T) {
	got := kindsOf(t, map[string]string{
		"net/__init__.py": "",
		// Protocol and ABC count only when they are typing's and abc's own
		"net/wire.py": "from asyncio import Protocol\nclass Wire(Protocol): pass\n" +
			"class ABC: pass\nclass Frame(ABC): pass\n",
		"net/ports.py": "from typing import Protocol as P\nimport typing as t\nimport typing_extensions\nimport abc\n" +
			"class Port(P): pass\nclass Plug(t.Protocol): pass\nclass Jack(typing_extensions.Protocol): pass\n" +
			"class Meta(metaclass=abc.ABCMeta): pass\n" +
			// a nested class is judged by itself, not by a top-level class of its name
			"class Outer:\n    class Inner(P): pass\nclass Inner: pass\n",
		// the usual fallback for an old Python keeps the name a marker
		"net/compat.py": "try:\n    from typing import Protocol\nexcept ImportError:\n    Protocol = object\n" +
			"class Old(Protocol): pass\n",
		"net/a.py": "from net.wire import Wire\nclass A(Wire): pass\n",
		"net/b.py": "from net.wire import Frame\nclass B(Frame): pass\n",
		"net/c.py": "from net.ports import Port\nclass C(Port): pass\n",
		"net/d.py": "from net.ports import Plug\nclass D(Plug): pass\n",
		"net/e.py": "from net.ports import Jack\nclass E(Jack): pass\n",
		"net/f.py": "from net.ports import Meta\nclass F(Meta): pass\n",
		"net/g.py": "from net.ports import Outer\nclass G(Outer.Inner): pass\n",
		"net/h.py": "from net.ports import Inner\nclass H(Inner): pass\n",
		"net/i.py": "from net.compat import Old\nclass I(Old): pass\n",
		// a class that takes the marker's name over is no marker
		"net/mine.py": "from typing import Protocol\nclass Protocol: pass\nclass Mine(Protocol): pass\n",
		"net/l.py":    "from net.mine import Mine\nclass L(Mine): pass\n",
		// a module of the project's own called typing is not the standard one
		"net/typing.py": "class Protocol: pass\n",
		"net/rel.py":    "from .typing import Protocol\nclass Rel(Protocol): pass\n",
		"net/k.py":      "from net.rel import Rel\nclass K(Rel): pass\n",
		// an interface that extends an interface inherits, as in TypeScript
		"net/j.py": "from typing import Protocol\nfrom net.ports import Port\nclass J(Port, Protocol): pass\n",
	})
	want := map[string]string{
		"net/a.py -> net/wire.py":     facts.Inherits,
		"net/b.py -> net/wire.py":     facts.Inherits,
		"net/c.py -> net/ports.py":    facts.Implements,
		"net/d.py -> net/ports.py":    facts.Implements,
		"net/e.py -> net/ports.py":    facts.Implements,
		"net/f.py -> net/ports.py":    facts.Implements,
		"net/g.py -> net/ports.py":    facts.Implements,
		"net/h.py -> net/ports.py":    facts.Inherits,
		"net/i.py -> net/compat.py":   facts.Implements,
		"net/j.py -> net/ports.py":    facts.Inherits,
		"net/l.py -> net/mine.py":     facts.Inherits,
		"net/rel.py -> net/typing.py": facts.Inherits,
		"net/k.py -> net/rel.py":      facts.Inherits,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v", got)
	}
}

func TestScanFollowsABaseToTheModuleThatDefinesIt(t *testing.T) {
	got := kindsOf(t, map[string]string{
		"ports/__init__.py": "from .repo import Repo\nfrom .repo import Plain as Simple\nfrom . import loop\n",
		"ports/repo.py":     "from abc import ABC\nclass Repo(ABC): pass\nclass Plain: pass\n",
		// two modules that hand each other a name end the search, not hang it
		"ports/loop.py":   "from ports.back import Ring\n",
		"ports/back.py":   "from ports.loop import Ring\n",
		"app/__init__.py": "",
		// the arrow still goes to the module imported from
		"app/store.py": "from ports import Repo\nclass Store(Repo): pass\n",
		"app/plain.py": "from ports import Simple\nclass Mine(Simple): pass\n",
		"app/ring.py":  "from ports.loop import Ring\nclass Band(Ring): pass\n",
		// a class reached through a package with no import of its module gets an arrow of its own
		"app/deep.py": "import ports\nclass Deep(ports.repo.Repo): pass\n",
		// the second of two dotted imports, and a kind on an import that is not the first
		"app/two.py": "import ports.back\nimport ports.repo\nclass Two(ports.repo.Plain): pass\n",
	})
	want := map[string]string{
		"ports/__init__.py -> ports/repo.py": "",
		"ports/__init__.py -> ports/loop.py": "",
		"ports/loop.py -> ports/back.py":     "",
		"ports/back.py -> ports/loop.py":     "",
		"app/store.py -> ports/__init__.py":  facts.Implements,
		"app/plain.py -> ports/__init__.py":  facts.Inherits,
		"app/ring.py -> ports/loop.py":       facts.Inherits,
		"app/deep.py -> ports/__init__.py":   "",
		"app/deep.py -> ports/repo.py":       facts.Implements,
		"app/two.py -> ports/back.py":        "",
		"app/two.py -> ports/repo.py":        facts.Inherits,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v", got)
	}
}

func TestScanReadsABaseByTheNamesInScopeAtItsClass(t *testing.T) {
	got := kindsOf(t, map[string]string{
		"zoo/__init__.py": "",
		"zoo/animals.py":  "class Animal: pass\n",
		"zoo/fast.py":     "class Base: pass\n",
		"zoo/slow.py":     "class Base: pass\n",
		// a class or an assignment that takes the name over ends the import's hold on it
		"zoo/own.py":   "from zoo.animals import Animal\nclass Animal: pass\nclass Dog(Animal): pass\n",
		"zoo/given.py": "from zoo.animals import Animal\nAnimal = object\nclass Dog(Animal): pass\n",
		// but the class that takes it over may itself be built on the import
		"zoo/wrap.py": "from zoo.animals import Animal\nclass Animal(Animal): pass\n",
		// an import inside a function binds nothing a class outside it sees
		"zoo/local.py": "def f():\n    from zoo.animals import Animal\nclass Animal: pass\nclass Dog(Animal): pass\n",
		// nor is a class inside a function read: its bases may be the function's own
		"zoo/inner.py": "from zoo.animals import Animal\ndef make(Animal):\n    class Dog(Animal): pass\n",
		// either import of a try/except pair may be the base
		"zoo/pair.py": "try:\n    from zoo.fast import Base\nexcept ImportError:\n    from zoo.slow import Base\nclass X(Base): pass\n",
		// an import under an if binds, and storing on a module does not take its name over
		"zoo/cond.py": "import sys\nimport zoo.animals as a\nif sys.platform:\n    from zoo.fast import Base\n" +
			"a.flag = 1\nclass X(Base): pass\nclass Y(a.Animal): pass\n",
		// a base reached through the module's own name is no import of itself
		"zoo/selfish.py": "import zoo.selfish\nclass A: pass\nclass B(zoo.selfish.A): pass\n",
		// bases that are not names are passed over
		"zoo/odd.py": "from zoo.animals import Animal\nbases = [Animal]\nclass A(*bases): pass\nclass B(type('C', (), {})): pass\n",
	})
	want := map[string]string{
		"zoo/own.py -> zoo/animals.py":   "",
		"zoo/given.py -> zoo/animals.py": "",
		"zoo/wrap.py -> zoo/animals.py":  facts.Inherits,
		"zoo/local.py -> zoo/animals.py": "",
		"zoo/inner.py -> zoo/animals.py": "",
		"zoo/pair.py -> zoo/fast.py":     facts.Inherits,
		"zoo/pair.py -> zoo/slow.py":     facts.Inherits,
		"zoo/cond.py -> zoo/fast.py":     facts.Inherits,
		"zoo/cond.py -> zoo/animals.py":  facts.Inherits,
		"zoo/odd.py -> zoo/animals.py":   "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v", got)
	}
}

func TestLangIsRecognisedByPyproject(t *testing.T) {
	if Lang.Name != "python" || Lang.Markers[0] != "pyproject.toml" || Lang.Markers[1] != "setup.py" {
		t.Fatalf("Lang = %+v", Lang)
	}
}

// A file that Python runs is read: one that starts with a byte order mark,
// one in another encoding that says so, and one with a sum or a chain of
// elifs longer than the scanner could once go down.
func TestScanReadsWhatPythonRuns(t *testing.T) {
	root := t.TempDir()
	elifs := "if 0 == 1:\n    pass\n"
	for i := 1; i < 1500; i++ {
		elifs += fmt.Sprintf("elif 0 == %d:\n    pass\n", i)
	}
	files := map[string]string{
		"pkg/__init__.py": "",
		"pkg/bom.py":      "\xef\xbb\xbfdef bom():\n    return 1\n",
		"pkg/latin.py":    "# -*- coding: latin-1 -*-\ndef caf\xe9():\n    return 1\n",
		"pkg/sums.py": "def total():\n    return 'a'" + strings.Repeat(" + 'a'", 5000) +
			"\n\ndef after(x):\n    if x:\n        return 1\n    return 2\n",
		"pkg/chain.py": elifs + "\ndef after():\n    return 2\n",
	}
	for name, src := range files {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string][]string{
		"pkg/__init__.py": nil, "pkg/bom.py": {"bom 1"}, "pkg/latin.py": {"café 1"},
		"pkg/sums.py": {"total 1", "after 2"}, "pkg/chain.py": {"after 1"},
	}
	for _, m := range s.Modules {
		var got []string
		for _, f := range m.Functions {
			got = append(got, fmt.Sprintf("%s %d", f.Name, f.CC))
		}
		if m.Unread != nil || !reflect.DeepEqual(got, want[m.ID]) {
			t.Errorf("%s: functions %q, unread %+v", m.ID, got, m.Unread)
		}
	}
	if len(s.Modules) != len(want) {
		t.Errorf("%d modules", len(s.Modules))
	}
}

func TestScanKeepsAFileItCouldNotReadAsAnEmptyModuleAndSaysWhy(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"pkg/__init__.py": "",
		"pkg/daily.py":    "def daily():\n    pass\n\ndef broken(:\n",
		"pkg/old.py":      "print \"python 2\"\n",
		"pkg/deep.py":     "x = 1" + strings.Repeat(" + 1", 200000) + "\n",
		"pkg/whole.py":    "from pkg import daily\nfrom . import old\n\ndef whole():\n    pass\n",
	}
	for name, src := range files {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "nowhere.py"), filepath.Join(root, "pkg", "gone.py")); err != nil {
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
	// the file is still a module, with none of its functions: not even the one before the mistake
	daily := byID["pkg/daily.py"]
	if daily.Name != "daily" || len(daily.Functions) != 0 || len(daily.Imports) != 0 {
		t.Fatalf("daily = %+v", daily)
	}
	// it is noted with the line the parser stopped on and what it says of it, in whatever words this Python has
	if u := daily.Unread; len(u) != 1 || u[0].File != "pkg/daily.py" || u[0].Line != 4 || u[0].Why == "" {
		t.Fatalf("unread = %+v", u)
	}
	if old := byID["pkg/old.py"].Unread; len(old) != 1 || old[0].File != "pkg/old.py" || old[0].Line != 1 || old[0].Why == "" {
		t.Fatalf("old = %+v", old)
	}
	// code that nests deeper than the parser goes is unread too, where it once stopped the scan
	if deep := byID["pkg/deep.py"].Unread; len(deep) != 1 || deep[0].Line != 0 || deep[0].Why == "" {
		t.Fatalf("deep = %+v", deep)
	}
	// a link that leads nowhere is a file that cannot be opened, said without a path that is not the repo's
	if gone := byID["pkg/gone.py"].Unread; len(gone) != 1 || gone[0].Line != 0 || !strings.EqualFold(gone[0].Why, "no such file or directory") {
		t.Fatalf("gone = %+v", gone)
	}
	// what imports an unread module still finds it, and a module that was read has nothing noted
	whole := byID["pkg/whole.py"]
	var to []string
	for _, imp := range whole.Imports {
		if imp.Project {
			to = append(to, imp.To)
		}
	}
	if whole.Unread != nil || len(whole.Functions) != 1 || !reflect.DeepEqual(to, []string{"pkg/daily.py", "pkg/old.py"}) {
		t.Fatalf("whole = %+v", whole)
	}
}
