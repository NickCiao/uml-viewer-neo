package rust

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
)

// write puts the files under a new folder and returns it.
func write(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, src := range files {
		os.MkdirAll(filepath.Join(root, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// manifest is a Cargo.toml for a package with the dependencies given, each
// a line of its own.
func manifest(name string, deps ...string) string {
	return "[package]\nname = \"" + name + "\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\n" + strings.Join(deps, "\n") + "\n"
}

func scanDir(t *testing.T, root string) (map[string]facts.Module, facts.Scan) {
	t.Helper()
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	return byID, s
}

// arrows writes a module's imports: a project module by its file, a
// library as "lib:name", the standard library as "std", each with its kind
// after it when it has one.
func arrows(m facts.Module) []string {
	out := []string{}
	for _, imp := range m.Imports {
		s := imp.To
		if imp.Std {
			s = "std"
		} else if !imp.Project {
			s = "lib:" + s
		}
		if imp.Kind != "" {
			s += " " + imp.Kind
		}
		out = append(out, s)
	}
	return out
}

func places(s facts.Scan) map[string]string {
	out := map[string]string{}
	for _, m := range s.Modules {
		out[m.ID] = m.Path + " (" + m.Name + ")"
	}
	return out
}

func TestScanShop(t *testing.T) {
	mods, s := scanDir(t, "testdata/shop")
	if s.Lang != "rust" || len(s.Notes) != 0 {
		t.Fatalf("scan = %+v", s)
	}
	// one module for each file a crate is built from; tests/ is no part of one
	wantPlaces := map[string]string{
		"src/lib.rs": " (shop)", "src/main.rs": "main (main)", "src/cli.rs": "cli (cli)", "src/money.rs": "money (money)",
		"src/pricing.rs": "pricing (pricing)", "src/checkout.rs": "checkout (checkout)", "src/cart/mod.rs": "cart (cart)",
		"src/cart/basket.rs": "cart/basket (basket)",
	}
	if got := places(s); !reflect.DeepEqual(got, wantPlaces) {
		t.Fatalf("places = %v", got)
	}
	wantArrows := map[string][]string{
		"src/lib.rs":         {"src/cart/basket.rs", "src/checkout.rs"},
		"src/main.rs":        {"src/cli.rs", "src/lib.rs"},
		"src/cli.rs":         {},
		"src/money.rs":       {"lib:serde", "std"},
		"src/pricing.rs":     {"src/money.rs"},
		"src/checkout.rs":    {"lib:serde_json", "src/cart/basket.rs", "src/cart/mod.rs", "src/pricing.rs"},
		"src/cart/mod.rs":    {},
		"src/cart/basket.rs": {"src/cart/mod.rs", "src/money.rs", "src/pricing.rs implements", "std"},
	}
	for id, want := range wantArrows {
		if got := arrows(mods[id]); !reflect.DeepEqual(got, want) {
			t.Errorf("%s imports %v, want %v", id, got, want)
		}
	}
	add := mods["src/cart/basket.rs"].Functions[0]
	if add.Name != "Basket::add" || add.File != "src/cart/basket.rs" || add.Start != 10 || add.End != 22 || add.CC != 5 || !add.Exported || add.CoverStart != 0 {
		t.Fatalf("add = %+v", add)
	}
	if got := mods["src/pricing.rs"].Functions[2]; got.Name != "discount" || got.CC != 5 {
		t.Fatalf("discount = %+v", got)
	}
	if mods["src/cli.rs"].Imports == nil {
		t.Fatal("a module that imports nothing must list nothing, not null")
	}
}

func TestScanFindsEachModulesFileTheWayRustDoes(t *testing.T) {
	root := write(t, map[string]string{
		"Cargo.toml": manifest("app"),
		"src/lib.rs": "mod a;\nmod gone;\n#[path = \"sys/unix.rs\"]\nmod sys;\nmod outer { mod inner; }\n" +
			"#[cfg(test)]\nmod only_tests;\n#[path = \"lib.rs\"]\nmod again;\nmod r#type;\nmod foo;\n#[path = \"foo/mod.rs\"]\nmod other;\n" +
			"#[cfg_attr(unix, path = \"os/a.rs\")]\n#[cfg_attr(windows, path = \"os/b.rs\")]\nmod os;\n#[cfg_attr(unix, path = \"no/such.rs\")]\nmod usual;\n" +
			"mod all_tests;\nmod app;\ncfg_unix! { mod in_macro; }\n",
		"src/os/a.rs":        "",
		"src/os/b.rs":        "",
		"src/usual.rs":       "",
		"src/all_tests.rs":   "#![cfg(test)]\nmod no_file_for_this;\nfn check() {}\n",
		"src/app.rs":         "",
		"src/in_macro.rs":    "",
		"src/a.rs":           "mod b;\nmod x { #[path = \"odd.rs\"] mod y; mod z; }\n",
		"src/a/b.rs":         "mod c;\n#[path = \"side/e.rs\"]\nmod e;\n",
		"src/a/side/e.rs":    "",
		"src/type.rs":        "mod lib;\n",
		"src/type/lib.rs":    "",
		"src/foo.rs":         "",
		"src/foo/mod.rs":     "",
		"src/a/b/c/mod.rs":   "mod d;\n",
		"src/a/b/c/d.rs":     "",
		"src/a/x/odd.rs":     "",
		"src/a/x/z.rs":       "",
		"src/sys/unix.rs":    "mod helper;\n",
		"src/sys/helper.rs":  "",
		"src/outer/inner.rs": "",
		"src/only_tests.rs":  "",
		"src/unused.rs":      "",
	})
	_, s := scanDir(t, root)
	want := map[string]string{
		"src/lib.rs": " (app)", "src/a.rs": "a (a)", "src/a/b.rs": "a/b (b)", "src/a/b/c/mod.rs": "a/b/c (c)", "src/a/b/c/d.rs": "a/b/c/d (d)",
		"src/a/x/odd.rs": "a/x/odd (odd)", "src/a/x/z.rs": "a/x/z (z)", "src/sys/unix.rs": "sys/unix (unix)",
		"src/sys/helper.rs": "sys/helper (helper)", "src/outer/inner.rs": "outer/inner (inner)",
		// a path is from the folder of the file it is written in; only the crate's own lib.rs stands for a folder
		"src/a/side/e.rs": "a/side/e (e)", "src/type.rs": "type (type)", "src/type/lib.rs": "type/lib (lib)",
		// two files on one place both say so, and so does one named like the package, whose own file
		// goes by the package's name: who keeps the place is settled when the scans are merged
		"src/foo.rs": "foo (foo)", "src/foo/mod.rs": "foo (foo)", "src/app.rs": "app (app)",
		// a file for each cfg is each read, and the usual place is looked in when none is sure; a file that is
		// all tests is no module; a module a macro is given is one
		"src/os/a.rs": "os/a (a)", "src/os/b.rs": "os/b (b)", "src/usual.rs": "usual (usual)", "src/in_macro.rs": "in_macro (in_macro)",
	}
	if got := places(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("places = %v", got)
	}
	if want := []string{"Left out mod gone of src/lib.rs: no file for it was found."}; !reflect.DeepEqual(s.Notes, want) {
		t.Fatalf("notes = %q", s.Notes)
	}
}

func TestScanSaysWhyItLeftAModuleOut(t *testing.T) {
	root := write(t, map[string]string{
		"shared.rs":      "",
		"app/Cargo.toml": manifest("app"),
		"app/src/lib.rs": "#[path = \"../../shared.rs\"]\nmod shared;\nmod gone;\n#[cfg_attr(unix, path = \"../../shared.rs\")]\nmod either;\n" +
			"#[cfg_attr(unix, path = \"inner.rs\")]\n#[cfg_attr(windows, path = \"../../shared.rs\")]\nmod both;\n",
		"app/src/inner.rs": "",
	})
	_, s := scanDir(t, filepath.Join(root, "app"))
	// a module found in one of its places is not left out, wherever the others are
	want := []string{"Left out mod shared of src/lib.rs: its file is outside the folder scanned.", "Left out mod gone of src/lib.rs: no file for it was found.",
		"Left out mod either of src/lib.rs: its file is outside the folder scanned."}
	if !reflect.DeepEqual(s.Notes, want) || len(s.Modules) != 2 {
		t.Fatalf("notes = %q, modules = %+v", s.Notes, s.Modules)
	}
	// a workspace of no packages is nothing to scan, and nothing to say
	if _, s := scanDir(t, write(t, map[string]string{"Cargo.toml": "[workspace]\nmembers = []\n"})); len(s.Modules) != 0 || len(s.Notes) != 0 {
		t.Fatalf("scan = %+v", s)
	}
}

// A file half typed at the top of a crate is the usual one to be saved
// with a fault. The files it declares stay on the page, each with its
// functions, and only the file itself is said to be unread.
func TestScanKeepsTheFilesDeclaredAfterAFaultInTheirCratesRoot(t *testing.T) {
	root := write(t, map[string]string{
		"Cargo.toml": manifest("shop"),
		"src/lib.rs": "fn half() {\n    let s = \"oops;\n}\n\nmod cart;\npub mod money;\nmod gone;\n" +
			"pub mod orders {\n    pub mod good;\n}\n\npub fn label() -> &'static str { \"shop\" }\n",
		"src/cart.rs":        "mod basket;\npub fn add() {}\n",
		"src/cart/basket.rs": "pub fn weigh() {}\n",
		"src/money.rs":       "pub fn round() {}\n",
		"src/orders/good.rs": "pub fn ok() {}\n",
	})
	byID, s := scanDir(t, root)
	want := map[string][]string{"src/lib.rs": nil, "src/cart.rs": {"add"}, "src/cart/basket.rs": {"weigh"}, "src/money.rs": {"round"}}
	for id, fns := range want {
		m, found := byID[id]
		var got []string
		for _, f := range m.Functions {
			got = append(got, f.Name)
		}
		if !found || !reflect.DeepEqual(got, fns) {
			t.Errorf("%s: found %v with functions %q, want %q", id, found, got, fns)
		}
	}
	if len(s.Modules) != len(want) {
		t.Errorf("%d modules, want %d", len(s.Modules), len(want))
	}
	// the quote left open on line 2 is closed by the next one in the file, on line 12, which leaves that one's other half open
	if unread := byID["src/lib.rs"].Unread; len(unread) != 1 || unread[0].Line != 12 || unread[0].Why != "a string is never closed" {
		t.Errorf("unread = %+v", unread)
	}
	// what such a file declares is a guess: a module with no file is not held against it, and one declared inside a
	// module written out in the file, as good is, is looked for beside the others and not found
	if len(s.Notes) != 0 {
		t.Errorf("notes = %q", s.Notes)
	}
}

func TestScanFromInsideAPackageSaysWhereThePackageStarts(t *testing.T) {
	shop, _ := filepath.Abs("testdata/shop")
	_, s := scanDir(t, filepath.Join(shop, "src"))
	if want := []string{"No package starts in this folder: the nearest is shop, in " + shop + ". Scan that folder."}; len(s.Modules) != 0 || !reflect.DeepEqual(s.Notes, want) {
		t.Fatalf("notes = %q, modules = %+v", s.Notes, s.Modules)
	}
}

func TestScanReadsAFolderReachedThroughALink(t *testing.T) {
	shop, _ := filepath.Abs("testdata/shop")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(shop, link); err != nil {
		t.Skip(err)
	}
	if _, s := scanDir(t, link); len(s.Modules) != 8 || len(s.Notes) != 0 {
		t.Fatalf("scan = %+v", s)
	}
}

func TestALibraryIsATargetOtherCodeCanBeBuiltOn(t *testing.T) {
	for kind, want := range map[string]bool{"lib": true, "rlib": true, "dylib": true, "cdylib": true, "staticlib": true, "proc-macro": true,
		"bin": false, "test": false, "bench": false, "example": false, "custom-build": false} {
		if got := (cargoTarget{Kind: []string{kind}}).library(); got != want {
			t.Errorf("%s: library = %v", kind, got)
		}
	}
	if (cargoTarget{}).library() || (cargoTarget{}).program() || !(cargoTarget{Kind: []string{"bin"}}).program() {
		t.Error("a target of no kind is neither")
	}
}

func TestAScanTellsRustupNotToInstallAToolchain(t *testing.T) {
	cmd := metadataCommand("some/where")
	if got := strings.Join(cmd.Args, " "); got != "cargo metadata --no-deps --format-version 1" || cmd.Dir != "some/where" {
		t.Fatalf("command = %q in %q", got, cmd.Dir)
	}
	if last := cmd.Env[len(cmd.Env)-1]; last != "RUSTUP_AUTO_INSTALL=0" || len(cmd.Env) != len(os.Environ())+1 {
		t.Fatalf("environment ends with %q", last)
	}
}

func TestScanFollowsPathsToTheModuleTheyLeadTo(t *testing.T) {
	root := write(t, map[string]string{
		"Cargo.toml": manifest("app", `serde = "1"`, `tokio-util = "0.7"`, `js = { package = "serde_json", version = "1" }`) +
			"\n[dev-dependencies]\nproptest = \"1\"\n\n[build-dependencies]\ncc = \"1\"\n",
		"src/lib.rs": "pub mod db;\npub mod shapes;\npub mod old;\npub mod deep;\nmod user;\nmod chain;\npub enum Direction { Up }\n" +
			"#[path = \"shared.rs\"]\nmod one;\n#[path = \"shared.rs\"]\nmod two;\nmod fmt;\nmod writer;\nmod heap;\n" +
			"#[cfg(unix)]\n#[path = \"imp/one.rs\"]\nmod imp;\n#[cfg(windows)]\n#[path = \"imp/two.rs\"]\nmod imp;\n" +
			"#[cfg(unix)]\nmod twin { fn f() { crate::deep::nest::far(); } }\n#[cfg(windows)]\nmod twin { fn f() { crate::shapes::dot::x(); } }\n",
		// a name a use brings in from outside the project is not a module of the project by that name
		"src/fmt.rs":    "",
		"src/writer.rs": "use std::fmt;\nuse fmt::Write;\nuse serde::de;\nfn f() { de::fmt::x(); }\n",
		"src/heap.rs":   "extern crate alloc;\nuse alloc::vec::Vec;\n",
		// two modules by one name, each under its own cfg: both are read, and the name leads to the first
		"src/imp/one.rs":      "pub fn f() { crate::db::open(); }\n",
		"src/imp/two.rs":      "pub fn f() { crate::db::open(); crate::imp::f(); }\n",
		"src/db.rs":           "pub mod query;\npub fn open() {}\n",
		"src/db/query/sub.rs": "pub fn f() {}\n",
		"src/shapes/dot.rs":   "",
		"src/shared.rs":       "pub struct Thing;\n",
		// a use that builds on an earlier one; a name from a module is not the module, whatever is called on it;
		// a file two modules name is found under both; what only tests can use is no library of the module's
		"src/chain.rs": "use crate::db as store;\nuse store::query as q;\nuse crate::shapes::Shape;\nuse crate::two::Thing;\n" +
			"#[cfg_attr(test, derive(proptest::Arbitrary))]\nstruct P;\nfn g() { q::sub::f(); Shape::dot(); cc::Build::new(); }\n",
		// crate, self and super; a name in a module and a module itself; a module from another file's inline module
		"src/db/query.rs": "use crate::shapes::{self, Shape};\nuse super::open;\nuse self::helpers::h;\nuse crate::deep::nest::far;\n" +
			"mod helpers { pub fn h() { super::super::open(); } }\npub mod sub;\npub fn run() { crate::Direction::Up; }\n",
		"src/deep.rs": "pub mod nest { pub fn far() {} }\n",
		// a trait to implement, and one to build on: the import says which, and building on wins
		"src/shapes.rs": "pub mod dot;\npub trait Shape {}\npub trait Solid {}\npub struct Dot;\n",
		"src/user.rs": "use crate::shapes::Shape;\nuse crate::shapes as sh;\nuse crate::db;\nuse serde::Serialize;\nuse Direction::*;\n" +
			"struct A;\nimpl Shape for A {}\nimpl sh::Solid for A {}\nimpl Serialize for A {}\nimpl std::fmt::Debug for A {}\n" +
			"fn f() { db::query::run(); tokio_util::sync::x(); js::to_string(); Vec::new(); unknown::thing(); let _ = sh::Dot; }\n",
		// the 2015 edition's `use` starts at the crate's root; only a use does
		"src/old.rs": "use shapes::Dot;\nuse db::query;\nfn f() { deep::nest::far(); }\ntrait Round: crate::shapes::Shape {}\n" +
			"struct B;\nimpl crate::shapes::Solid for B {}\n",
	})
	mods, _ := scanDir(t, root)
	want := map[string][]string{
		"src/lib.rs":      {"src/deep.rs", "src/shapes/dot.rs"},
		"src/writer.rs":   {"lib:serde", "std"},
		"src/heap.rs":     {"std"},
		"src/imp/one.rs":  {"src/db.rs"},
		"src/imp/two.rs":  {"src/db.rs", "src/imp/one.rs"},
		"src/db.rs":       {},
		"src/db/query.rs": {"src/db.rs", "src/deep.rs", "src/lib.rs", "src/shapes.rs"},
		"src/user.rs":     {"lib:serde", "lib:serde_json", "src/db.rs", "src/db/query.rs", "src/shapes.rs implements", "std", "lib:tokio-util"},
		"src/old.rs":      {"src/db/query.rs", "src/shapes.rs inherits"},
		"src/chain.rs":    {"src/db.rs", "src/db/query.rs", "src/db/query/sub.rs", "src/shapes.rs", "src/shared.rs"},
	}
	for id, w := range want {
		if got := arrows(mods[id]); !reflect.DeepEqual(got, w) {
			t.Errorf("%s imports %v, want %v", id, got, w)
		}
	}
}

func TestScanReadsEveryPackageOfAWorkspace(t *testing.T) {
	files := map[string]string{
		"Cargo.toml":                 "[workspace]\nmembers = [\"crates/*\"]\nresolver = \"2\"\n",
		"crates/core/Cargo.toml":     manifest("shop-core"),
		"crates/core/src/lib.rs":     "pub mod model;\n",
		"crates/core/src/model.rs":   "pub struct Item;\n",
		"crates/util/Cargo.toml":     manifest("shop-util") + "\n[lib]\nname = \"helpers\"\npath = \"lib/root.rs\"\n",
		"crates/util/lib/root.rs":    "pub mod text;\n",
		"crates/util/lib/text.rs":    "pub fn trim() {}\n",
		"crates/cli/Cargo.toml":      manifest("shop-cli", `engine = { package = "shop-core", path = "../core" }`, `shop-util = { path = "../util" }`),
		"crates/cli/src/main.rs":     "mod shared;\nuse engine::model::Item;\nfn main() { helpers::text::trim(); shop_cli::run(); }\n",
		"crates/cli/src/lib.rs":      "mod shared;\npub fn run() {}\n",
		"crates/cli/src/shared.rs":   "pub fn both() {}\n",
		"crates/cli/src/bin/tool.rs": "fn main() { engine::model::Item; }\n",
		"crates/cli/build.rs":        "fn main() {}\n",
		"crates/cli/benches/b.rs":    "fn main() {}\n",
		"crates/cli/examples/e.rs":   "fn main() {}\n",
	}
	root := write(t, files)
	mods, s := scanDir(t, root)
	// a package's folder stands for its library; a file two crates share is one module
	wantPlaces := map[string]string{
		"crates/core/src/lib.rs": "crates/core (core)", "crates/core/src/model.rs": "crates/core/model (model)",
		"crates/util/lib/root.rs": "crates/util/root (root)", "crates/util/lib/text.rs": "crates/util/text (text)",
		"crates/cli/src/lib.rs": "crates/cli (cli)", "crates/cli/src/main.rs": "crates/cli/main (main)",
		"crates/cli/src/shared.rs": "crates/cli/shared (shared)", "crates/cli/src/bin/tool.rs": "crates/cli/bin/tool (tool)",
	}
	if got := places(s); !reflect.DeepEqual(got, wantPlaces) {
		t.Fatalf("places = %v", got)
	}
	// a dependency by another name, a library by its own name, and the package's own library
	if got, want := arrows(mods["crates/cli/src/main.rs"]), []string{"crates/cli/src/lib.rs", "crates/core/src/model.rs", "crates/util/lib/text.rs"}; !reflect.DeepEqual(got, want) {
		t.Errorf("main imports %v, want %v", got, want)
	}
	if got, want := arrows(mods["crates/cli/src/bin/tool.rs"]), []string{"crates/core/src/model.rs"}; !reflect.DeepEqual(got, want) {
		t.Errorf("tool imports %v, want %v", got, want)
	}
	// scanned by itself, one package of the workspace sees the others as libraries
	mods, s = scanDir(t, filepath.Join(root, "crates", "cli"))
	if len(s.Modules) != 4 || s.Modules[0].ID != "src/bin/tool.rs" || s.Modules[1].Path != "" || s.Modules[1].Name != "shop-cli" {
		t.Fatalf("modules = %+v", s.Modules)
	}
	if got, want := arrows(mods["src/main.rs"]), []string{"lib:shop-core", "lib:shop-util", "src/lib.rs"}; !reflect.DeepEqual(got, want) {
		t.Errorf("main alone imports %v, want %v", got, want)
	}
}

func TestScanKeepsAFileOutOfTheFolderOfAnotherPackage(t *testing.T) {
	// The top package's files lose their "src", which would bring src/util.rs to "util" and what is
	// in src/base to "base": the folders two other packages of the workspace are in, and theirs.
	root := write(t, map[string]string{
		"Cargo.toml":       manifest("app") + "\n[workspace]\nmembers = [\"util\", \"util/deep\", \"base\", \"checks\", \"tools/make\"]\n",
		"src/lib.rs":       "pub mod util;\npub mod base;\npub mod utility;\npub mod checks;\npub mod tools;\n",
		"src/util.rs":      "pub fn a() {}\n",
		"src/base/mod.rs":  "pub mod deep;\n",
		"src/base/deep.rs": "pub fn b() {}\n",
		"src/utility.rs":   "pub fn c() {}\n",
		"src/checks.rs":    "pub fn f() {}\n",
		"src/tools.rs":     "pub mod fmt;\n",
		"src/tools/fmt.rs": "pub fn g() {}\n",
		"util/Cargo.toml":  manifest("util"),
		"util/src/lib.rs":  "pub mod text;\npub mod deep;\npub mod base;\n",
		"util/src/base.rs": "pub fn k() {}\n",
		"util/src/text.rs": "pub fn d() {}\n",
		"util/src/deep.rs": "pub fn h() {}\n",
		"base/Cargo.toml":  manifest("base"),
		"base/src/lib.rs":  "pub fn e() {}\n",

		"util/deep/Cargo.toml":  manifest("deep"),
		"util/deep/src/lib.rs":  "pub fn i() {}\n",
		"checks/Cargo.toml":     manifest("checks"),
		"checks/src/lib.rs":     "#![cfg(test)]\nfn check() {}\n",
		"tools/make/Cargo.toml": manifest("make"),
		"tools/make/src/lib.rs": "pub fn j() {}\n",
	})
	_, s := scanDir(t, root)
	want := map[string]string{
		// such a file keeps its whole path, and mod.rs its folder's; one only named alike loses its "src"
		"src/lib.rs": " (app)", "src/util.rs": "src/util (util)", "src/utility.rs": "utility (utility)",
		"src/base/mod.rs": "src/base (base)", "src/base/deep.rs": "src/base/deep (deep)",
		// and each of the other packages has its folder to itself
		"util/src/lib.rs": "util (util)", "util/src/text.rs": "util/text (text)", "base/src/lib.rs": "base (base)",
		// a package in another's folder has its own there as well, and one beside it has none there
		"util/src/deep.rs": "util/src/deep (deep)", "util/deep/src/lib.rs": "util/deep (deep)", "util/src/base.rs": "util/base (base)",
		// the folder is the other package's though all in it is tests, and none of it a module
		"src/checks.rs": "src/checks (checks)",
		// and a folder is kept out of whole when the other package is deeper in it, not split in two
		"src/tools.rs": "src/tools (tools)", "src/tools/fmt.rs": "src/tools/fmt (fmt)", "tools/make/src/lib.rs": "tools/make (make)",
	}
	if got := places(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("places = %v", got)
	}
}

func TestScanSaysWhenCargoIsMissingOrCannotReadTheProject(t *testing.T) {
	root := write(t, map[string]string{"Cargo.toml": "[package\n"})
	if _, err := Scan(root); err == nil || !strings.Contains(err.Error(), "cargo metadata failed") {
		t.Fatalf("err = %v", err)
	}
	if got := said("error: toolchain 'x' is not installed\nhelp: install it\n\nStack backtrace:\n   0: main\n"); got != "error: toolchain 'x' is not installed\nhelp: install it" {
		t.Fatalf("said %q", got)
	}
	t.Setenv("PATH", "")
	var missing *facts.MissingToolError
	if _, err := Scan(root); !errors.As(err, &missing) || missing.Tool != "cargo" {
		t.Fatalf("err = %v", err)
	}
}
