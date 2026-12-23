package typescript

import (
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"uml-viewer-neo/internal/facts"
	"uml-viewer-neo/internal/lang"
)

func names(fs []facts.Function) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Name)
	}
	return out
}

func TestScanShopWithoutNodeModules(t *testing.T) {
	if _, err := os.Stat("testdata/shop/node_modules"); err == nil {
		t.Fatal("the sample repo must not have node_modules")
	}
	s, err := Scan("testdata/shop")
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	if len(byID) != 5 || byID["src/index.ts"].Path != "" || byID["src/cart/index.ts"].Path != "cart" {
		t.Fatalf("modules = %+v", s.Modules)
	}
	checkout := byID["src/checkout.ts"]
	var sawAlias, sawStd, sawLib bool
	for _, imp := range checkout.Imports {
		sawAlias = sawAlias || (imp.To == "src/pricing.ts" && imp.Project) // via the @/ path alias
		sawStd = sawStd || (imp.To == "node:fs" && imp.Std)
		sawLib = sawLib || (imp.Module == "zod" && !imp.Std && !imp.Project)
	}
	if !sawAlias || !sawStd || !sawLib {
		t.Fatalf("imports = %+v", checkout.Imports)
	}
	if got := names(byID["src/pricing.ts"].Functions); len(got) != 3 || got[1] != "discounts.half" || got[2] != "discounts.none" {
		t.Fatalf("pricing functions = %v", got)
	}
	if got := names(byID["src/index.ts"].Functions); len(got) != 1 || got[0] != "default.fetch" {
		t.Fatalf("index functions = %v", got)
	}
	total := byID["src/pricing.ts"].Functions[0]
	if total.Start != 3 || total.CoverStart != 3 || total.CoverCol != 46 {
		t.Fatalf("total = %+v", total)
	}
}

func TestScanMarksWhatOtherModulesCanCall(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"a.ts": `export function pub() {}
function priv() {}
export const arrow = () => 1;
const inner = () => 2;
function named() {}
const alsoNamed = () => 3;
export { named, alsoNamed as renamed };
export class Shop {
  constructor() {}
  add() {}
  private check() {}
  protected guard() {}
  #secret() {}
  static make() { return new Shop(); }
  static {}
  [key: string]: unknown;
}
class Hidden { open() {} }
export const api = { get() {}, ...{} };
const local = { put() {} };
export default function () {}
`,
		"b.js": "function one() {}\nfunction two() {}\nconst three = () => 3;\nfunction four() {}\n" +
			"module.exports = { one, alias: two };\nexports.three = three;\n",
		"c.ts": "function main() {}\nexport default main;\n",
		"d.js": "module.exports = class Exported { m() {} static s() {} };\nmodule.exports.Helper = class { h() {} };\n",
		"e.ts": "export const Foo = class { m() {} private p() {} };\nconst Bar = class { m() {} };\n" +
			"export default (class Named { n() {} });\nregister(class Arg { a() {} });\n",
		"n.ts": `export namespace Open { export function a() {} function b() {}
  export const k = () => 1; export const o = { m() {} }; export const C = class { m() {} }; }
namespace Closed { export function c() {} export class K { k() {} }
  export const k = () => 1; export const o = { m() {} }; export const C = class { m() {} }; }
export namespace Outer.Inner { export function d() {} }
namespace Hidden.Inner { export function e() {} }
export namespace Shell { export namespace Kept { export function g() {} } namespace Dropped { export function h() {} } }
namespace Named { export function i() {} }
export { Named };
declare module "ambient" { export function j(): void; }
`,
		"eq.ts":   "namespace Eq { export function q() {} function r() {} }\nexport = Eq;\n",
		"dflt.ts": "namespace D { export function q() {} }\nexport default D;\n",
		"alias.ts": `namespace Internal { export function f() {} export namespace Deep { export function g() {} } }
namespace Unused { export function u() {} }
export import Pub = Internal;
export import PubDeep = Internal.Deep;
export namespace Outer { namespace Hidden { export function h() {} } export import H = Hidden; }
`,
		// no import or export: a script, whose top-level namespaces are global
		"script.ts": `namespace App { export function start() {} function hidden() {}
  export namespace Util { export function fmt() {} } namespace Inner { export function no() {} } }
`,
	}
	for name, src := range files {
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
			got[m.ID+" "+f.Name] = f.Exported
		}
	}
	want := map[string]bool{
		"a.ts pub": true, "a.ts priv": false, "a.ts arrow": true, "a.ts inner": false,
		"a.ts named": true, "a.ts alsoNamed": true, "a.ts Shop.constructor": true, "a.ts Shop.add": true,
		"a.ts Shop.check": false, "a.ts Shop.guard": false, "a.ts Shop.#secret": false, "a.ts Shop.make": true,
		"a.ts Hidden.open": false, "a.ts api.get": true, "a.ts local.put": false, "a.ts default": true,
		"b.js one": true, "b.js two": true, "b.js three": true, "b.js four": false,
		"c.ts main":       true,
		"d.js Exported.m": true, "d.js Exported.s": true, "d.js default.h": true,
		"e.ts Foo.m": true, "e.ts Foo.p": false, "e.ts Bar.m": false, "e.ts Named.n": true, "e.ts Arg.a": false,
		"n.ts Open.a": true, "n.ts Open.b": false, "n.ts Closed.c": false, "n.ts Closed.K.k": false,
		"n.ts Outer.Inner.d": true, "n.ts Hidden.Inner.e": false, "n.ts Shell.Kept.g": true,
		"n.ts Shell.Dropped.h": false, "n.ts Named.i": true,
		"n.ts Open.k": true, "n.ts Open.o.m": true, "n.ts Open.C.m": true,
		"n.ts Closed.k": false, "n.ts Closed.o.m": false, "n.ts Closed.C.m": false,
		"eq.ts Eq.q": true, "eq.ts Eq.r": false, "dflt.ts D.q": true,
		"alias.ts Internal.f": true, "alias.ts Internal.Deep.g": true, "alias.ts Unused.u": false,
		"alias.ts Outer.Hidden.h": true,
		"script.ts App.start":     true, "script.ts App.hidden": false, "script.ts App.Util.fmt": true,
		"script.ts App.Inner.no": false,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exported = %v", got)
	}
}

func TestScanReportsItsPackageNamesAndImportsThatLeaveTheFolder(t *testing.T) {
	repo := t.TempDir()
	files := map[string]string{
		"apps/web/package.json":              `{"name": "@acme/web"}`,
		"apps/web/src/main.ts":               "import { other } from '../../../packages/ui/src/other';\nimport { gone } from '../../../packages/ui/src/gone';\nexport const main = () => [other, gone];\n",
		"apps/web/packages/kit/package.json": `{"name": "@acme/kit"}`,
		"apps/web/packages/kit/index.ts":     "export const kit = () => 1;\n",
		"packages/ui/src/other.ts":           "export const other = () => 2;\n",
		// not this project's code, whatever language put it there
		"apps/web/testdata/fixture.ts":             "export const f = () => 1;\n",
		"apps/web/venv/lib/x.js":                   "export const v = () => 1;\n",
		"apps/web/site-packages/y.js":              "export const s = () => 1;\n",
		"apps/web/htmlcov/coverage_html.js":        "export const h = () => 1;\n",
		"apps/web/docs/_build/html/searchtools.js": "export const d = () => 1;\n",
		"apps/web/third_party/lib.js":              "export const t = () => 1;\n",
	}
	for name, src := range files {
		os.MkdirAll(filepath.Join(repo, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(repo, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Scan(filepath.Join(repo, "apps/web"))
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"@acme/web": "", "@acme/kit": "packages/kit"}; !reflect.DeepEqual(s.Packages, want) {
		t.Fatalf("packages = %v", s.Packages)
	}
	var ids []string
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		ids = append(ids, m.ID)
		byID[m.ID] = m
	}
	if !reflect.DeepEqual(ids, []string{"packages/kit/index.ts", "src/main.ts"}) {
		t.Fatalf("modules = %v", ids)
	}
	// the sibling project's file is named as it lies from here; the one that does not exist is not
	if imps := byID["src/main.ts"].Imports; len(imps) != 1 || imps[0].To != "../../packages/ui/src/other.ts" || !imps[0].Project {
		t.Fatalf("imports = %+v", imps)
	}
	if !Lang.FileIDs {
		t.Fatal("TypeScript names modules by file, so a source in a sub-folder must place them")
	}
}

func TestScanSaysWhichImportsAClassExtendsOrImplements(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"shapes.ts": "export class Shape {}\nexport interface Drawable { draw(): void }\nexport interface Named { name: string }\nexport default class Base {}\n",
		"circle.ts": "import { Shape } from './shapes';\nexport class Circle extends Shape {}\n",
		"pen.ts":    "import type { Drawable as D } from './shapes';\nexport class Pen implements D { draw() {} }\n",
		"label.ts":  "import { Named } from './shapes';\nexport interface Label extends Named { text: string }\n",
		"ns.ts":     "import * as s from './shapes';\nexport class Square extends s.Shape {}\n",
		"dflt.ts":   "import Base from './shapes';\nexport const Mixed = class extends Base {};\n",
		"both.ts":   "import { Shape, Drawable } from './shapes';\nclass A implements Drawable { draw() {} }\nexport class B extends Shape implements Drawable { draw() {} }\n",
		// only an import; a base from outside the project; a base in the same file; a mixin call
		"plain.ts": "import { Shape } from './shapes';\nimport { EventEmitter } from 'node:events';\nimport { mix } from './mix';\n" +
			"class Local {}\nexport class One extends Local {}\nexport class Two extends EventEmitter {}\nexport class Three extends mix(Shape) {}\n",
		"mix.ts": "export const mix = (c: any) => c;\n",
	}
	for name, src := range files {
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
		"circle.ts -> shapes.ts": facts.Inherits, "pen.ts -> shapes.ts": facts.Implements,
		"label.ts -> shapes.ts": facts.Inherits, "ns.ts -> shapes.ts": facts.Inherits,
		"dflt.ts -> shapes.ts": facts.Inherits, "both.ts -> shapes.ts": facts.Inherits,
		"plain.ts -> shapes.ts": "", "plain.ts -> mix.ts": "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v", got)
	}
}

// kindsOf scans the files as a project and gives "module -> import": kind
// for every import, of a project module or of a package.
// scanOf scans a folder that holds the files.
func scanOf(t *testing.T, files map[string]string) facts.Scan {
	t.Helper()
	root := t.TempDir()
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// kindsOf is the kind of each import a scan of the files finds.
func kindsOf(t *testing.T, files map[string]string) map[string]string {
	t.Helper()
	got := map[string]string{}
	for _, m := range scanOf(t, files).Modules {
		for _, imp := range m.Imports {
			got[m.ID+" -> "+imp.To] = imp.Kind
		}
	}
	return got
}

func TestScanReadsABaseByTheNamesInScopeAndThroughWrappers(t *testing.T) {
	const shape = "import { Shape } from './shapes';\n"
	got := kindsOf(t, map[string]string{
		"package.json": `{"name": "shapes"}`,
		"shapes.ts":    "export class Shape {}\nexport interface Drawable {}\n",
		"other.ts":     "export interface Named {}\n",
		// a parameter, a type parameter, a local or a namespace's own declaration takes the name over
		"param.ts":     shape + "export const mixin = (Shape: any) => class extends Shape {};\n",
		"typeparam.ts": "import { Drawable } from './shapes';\nexport function f<Drawable>() { return class implements Drawable {}; }\n",
		"local.ts":     shape + "export function f() { class Shape {}\n return class extends Shape {}; }\n",
		"taken.ts":     shape + "export function f() { const { Shape } = { Shape: Object };\n return class extends Shape {}; }\n",
		"space.ts":     shape + "namespace N { export class Shape {}\n export class X extends Shape {} }\n",
		// a function around the class that leaves the name alone does not
		"inner.ts": shape + "export function f(other: number) { const x = other;\n return class extends Shape {}; }\n",
		// brackets, a `!` and casts all lead to the name
		"paren.ts": shape + "export class P extends (Shape) {}\n",
		"bang.ts":  shape + "export class P extends Shape! {}\n",
		"cast.ts":  shape + "export class P extends (Shape as any) {}\n",
		"angle.ts": shape + "export class P extends (<any>Shape) {}\n",
		// each name after `implements` counts
		"two.ts": "import { Drawable } from './shapes';\nimport { Named } from './other';\nexport class T implements Drawable, Named {}\n",
		// a package may be another source of the repo, so what is built on it is kept
		"pkg.ts": "import { Component } from 'ui-kit';\nimport { Port } from '@acme/ports/deep';\nimport { help } from 'tools';\n" +
			"import { EventEmitter } from 'node:events';\n" +
			"export class Btn extends Component implements Port {}\nexport class Bus extends EventEmitter {}\nhelp();\n",
	})
	want := map[string]string{
		"param.ts -> shapes.ts": "", "typeparam.ts -> shapes.ts": "", "local.ts -> shapes.ts": "",
		"taken.ts -> shapes.ts": "", "space.ts -> shapes.ts": "",
		"inner.ts -> shapes.ts": facts.Inherits, "paren.ts -> shapes.ts": facts.Inherits,
		"bang.ts -> shapes.ts": facts.Inherits, "cast.ts -> shapes.ts": facts.Inherits, "angle.ts -> shapes.ts": facts.Inherits,
		"two.ts -> shapes.ts": facts.Implements, "two.ts -> other.ts": facts.Implements,
		"pkg.ts -> ui-kit": facts.Inherits, "pkg.ts -> @acme/ports": facts.Implements,
		"pkg.ts -> tools": "", "pkg.ts -> node:events": "",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("kinds = %v", got)
	}
}

func TestScanGivesUpOnlyTheFunctionsOfAFileNestedTooDeep(t *testing.T) {
	s := scanOf(t, map[string]string{
		"shapes.ts": "export class Shape {}\n",
		"deep.ts": "import { Shape } from './shapes';\nexport const s = 'a'" + strings.Repeat(" + 'a'", 20000) +
			";\nexport function lost() {}\nexport class Deep extends Shape {}\n",
	})
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	deep := byID["deep.ts"]
	if len(deep.Imports) != 1 || deep.Imports[0].To != "shapes.ts" || deep.Imports[0].Kind != facts.Inherits {
		t.Fatalf("imports = %+v", deep.Imports)
	}
	// the file is noted as unread, which leaves its module without a grade: it has functions the scan does not
	if want := []facts.Unread{{File: "deep.ts", Why: "its code nests too deep to read"}}; len(deep.Functions) != 0 || !reflect.DeepEqual(deep.Unread, want) {
		t.Fatalf("deep = %+v", deep)
	}
	if len(s.Notes) != 0 || byID["shapes.ts"].Unread != nil {
		t.Fatalf("notes = %q, shapes = %+v", s.Notes, byID["shapes.ts"])
	}
}

func TestScanLeavesOutTheFunctionsOfAFileWithAMistakeAndSaysWhere(t *testing.T) {
	s := scanOf(t, map[string]string{
		"shapes.ts": "export class Shape {}\n",
		// the parser makes a tree of anything: here it would lose daily in a text that never ends
		"daily.ts":  "import { Shape } from './shapes';\nexport function first() {}\nconst t = `never closed\nexport function daily() {}\n",
		"brace.ts":  "export function early() { if (1) { }\nexport function late() {}\n",
		"merge.ts":  "export function a() {}\n<<<<<<< HEAD\nexport function b() {}\n=======\n>>>>>>> theirs\n",
		"whole.ts":  "import { first } from './daily';\nexport function whole() { return first; }\n",
		"script.js": "const red = '\\033[31m';\nconst mode = 0755;\nconst odd = '\\8';\nfunction old() { return red + mode + odd; }\n",
		"dates.js":  "function september() { return new Date(2020, 08, 09); }\nfunction half() { return 09.5 + {08: 1}[8]; }\n",
		"arrow.jsx": "export function Arrow() { return <p>a => b, a } b</p>; }\nexport function After() { return 1; }\n",
		"arrow.tsx": "export function Arrow() { return <p>a -> b</p>; }\nexport function After(): number { return 1; }\n",
	})
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[m.ID] = m
	}
	// the line is where the parser gave up: for a text never closed, the end of the file
	for id, line := range map[string]int{"daily.ts": 5, "brace.ts": 3, "merge.ts": 2} {
		m := byID[id]
		if len(m.Functions) != 0 || len(m.Unread) != 1 || m.Unread[0].File != id || m.Unread[0].Line != line || m.Unread[0].Why == "" {
			t.Errorf("%s = %+v", id, m)
		}
	}
	// its imports are still read, and what imports it still finds it
	if imps := byID["daily.ts"].Imports; len(imps) != 1 || imps[0].To != "shapes.ts" {
		t.Errorf("imports of daily = %+v", imps)
	}
	whole := byID["whole.ts"]
	if whole.Unread != nil || !reflect.DeepEqual(names(whole.Functions), []string{"whole"}) || len(whole.Imports) != 1 || whole.Imports[0].To != "daily.ts" {
		t.Errorf("whole = %+v", whole)
	}
	// an old script's octal numbers and escapes are no mistake: it runs, and it is read
	if script := byID["script.js"]; script.Unread != nil || !reflect.DeepEqual(names(script.Functions), []string{"old"}) {
		t.Errorf("script = %+v", script)
	}
	// nor is a number that starts with a zero, nor a > or } in the text of JSX
	for id, want := range map[string][]string{"dates.js": {"september", "half"}, "arrow.jsx": {"Arrow", "After"}, "arrow.tsx": {"Arrow", "After"}} {
		if m := byID[id]; m.Unread != nil || !reflect.DeepEqual(names(m.Functions), want) {
			t.Errorf("%s = %+v", id, m)
		}
	}
}

// The parser goes down one call for each level of brackets, so a generated
// file can nest deeper than it goes; and a link that leads nowhere is a
// file by its name that cannot be opened. Neither stops the scan.
func TestScanNotesAFileItCouldNotReadAtAllAndReadsTheRest(t *testing.T) {
	root := t.TempDir()
	files := map[string]string{
		"shapes.ts": "export class Shape {}\n",
		"table.js":  "import './shapes';\nvar x = " + strings.Repeat("[", 6000) + strings.Repeat("]", 6000) + ";\nfunction lost() {}\n",
	}
	for name, src := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "nowhere.ts"), filepath.Join(root, "dangling.ts")); err != nil {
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
	want := map[string]facts.Unread{
		"table.js":    {File: "table.js", Why: "its code nests too deep to read"},
		"dangling.ts": {File: "dangling.ts", Why: "no such file or directory"},
	}
	for id, unread := range want {
		if m := byID[id]; len(m.Functions) != 0 || !reflect.DeepEqual(m.Unread, []facts.Unread{unread}) {
			t.Errorf("%s = %+v", id, m)
		}
	}
	if shapes := byID["shapes.ts"]; shapes.Unread != nil || len(s.Modules) != 3 {
		t.Errorf("shapes = %+v of %d modules", shapes, len(s.Modules))
	}
}

func TestModuleDetectionForceMakesEveryFileAModule(t *testing.T) {
	root := t.TempDir()
	for name, src := range map[string]string{
		"tsconfig.json": `{"compilerOptions": {"moduleDetection": "force"}}`,
		"app.ts":        "namespace App { export function start() {} }\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	if f := s.Modules[0].Functions[0]; f.Name != "App.start" || f.Exported {
		t.Fatalf("in a module, an unexported namespace hides its members: %+v", f)
	}
}

func TestTheEmbeddedCompilerIsPinned(t *testing.T) {
	gz, err := gzip.NewReader(bytes.NewReader(compilerGz))
	if err != nil {
		t.Fatal(err)
	}
	probe := []byte(`process.stdout.write(JSON.stringify({lang: ts.version, prefix: "", modules: []}))`)
	s, err := lang.RunScript("node", program(gz, probe), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if s.Lang != "5.9.3" {
		t.Fatalf("TypeScript %s", s.Lang)
	}
}

func TestScanSaysWhichLinesOfAFunctionHoldNoCode(t *testing.T) {
	root := project(t, map[string]string{
		"package.json": "{}",
		"a.ts": strings.Join([]string{
			"/** Before the function, and so not one of its lines. */", // 1
			"export function f(a: number) {",
			"  // a comment",
			"",
			"  /* a comment", // 5
			"     of two lines */",
			"  const s = `a",
			"// the text of a template is code",
			"",
			"${a} /* and so is this */`; // a comment after code", // 10
			"  /** @type {number} */",
			"  const b = a; /* after code */",
			"  /** A doc comment on what spans lines. */",
			"  /* before code */ const g = () => {",
			"    // inside a function inside", // 15
			"    return b;",
			"  };",
			"  if (b)",
			"  {",
			"    return s;", // 20
			"  }",
			"  else",
			"  {",
			"    return g();",
			"  }", // 25
			"}",
			"export const none = () => 1;",
			"export class K {",
			"  // in no method",
			"  m() {", // 30
			"    return 1;",
			"\t ",
			"  }",
			"}",
		}, "\n"),
		// CRLF line ends
		"b.js": "export function g() {\r\n  // one\r\n  return 1;\r\n}\r\n",
		// a token that ends alone on a line; an empty line after a function is not one of its lines
		"d.js": strings.Join([]string{
			"export function t() {", // 1
			"  // a comment",
			"  const s = `a",
			"b",
			"`", // 5
			"  const c = \"x\\",
			"y\"",
			"  return s + c",
			"}",
			"", // 10
			"export function u() {",
			"",
			"  return 1;",
			"}",
		}, "\n"),
		// the text between tags is code on each of its lines
		"e.jsx": strings.Join([]string{
			"export function V() {", // 1
			"  return (",
			"    <p>",
			"      some text",
			"      and more", // 5
			"    </p>",
			"  );",
			"}",
		}, "\n"),
		// a line end that a report by LF does not count: the lines after it have other numbers there
		"f.js": "const sep = \"a\u2028b\";\nexport function p() {\n  // a comment\n  return 1;\n}\n",
		"g.js": "// one\r// two\nexport function q() {\n  // a comment\n  return 1;\n}\n",
		"h.js": "/* \u2029 */\nexport function r() {\n\n  return 1;\n}\n",
	})
	scan, err := Scan(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string][]int{}
	for _, m := range scan.Modules {
		for _, f := range m.Functions {
			got[f.Name] = f.Blank
		}
	}
	want := map[string][]int{
		"f": {3, 4, 5, 6, 11, 13, 15}, "none": nil, "K.m": {32}, "g": {2},
		"t": {2}, "u": {12}, "V": nil, "p": nil, "q": nil, "r": nil,
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("blank = %v, want %v", got, want)
	}
}
