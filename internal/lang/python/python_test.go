package python

import (
	"os"
	"path/filepath"
	"reflect"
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
	root := t.TempDir()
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

func TestLangIsRecognisedByPyproject(t *testing.T) {
	if Lang.Name != "python" || Lang.Markers[0] != "pyproject.toml" || Lang.Markers[1] != "setup.py" {
		t.Fatalf("Lang = %+v", Lang)
	}
}
