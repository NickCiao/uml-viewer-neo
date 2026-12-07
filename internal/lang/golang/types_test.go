package golang

import (
	"fmt"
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

// scanFiles scans the files as the module example.com/zoo.
func scanFiles(t *testing.T, files map[string]string) map[string]facts.Module {
	t.Helper()
	root := t.TempDir()
	files["go.mod"] = "module example.com/zoo\n\ngo 1.21\n"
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
	byID := map[string]facts.Module{}
	for _, m := range s.Modules {
		byID[strings.TrimPrefix(strings.TrimPrefix(m.ID, "example.com/zoo"), "/")] = m
	}
	return byID
}

// short writes refs as "package.Type" or "package.Type kind", the module's
// path cut down to what follows example.com/zoo/.
func short(refs []facts.TypeRef) []string {
	out := []string{}
	for _, r := range refs {
		s := strings.TrimPrefix(r.Module, "example.com/zoo/") + "." + r.Type
		if r.Kind != "" {
			s += " " + r.Kind
		}
		out = append(out, s)
	}
	return out
}

func typeOf(t *testing.T, m facts.Module, name string) facts.Type {
	t.Helper()
	for _, ty := range m.Types {
		if ty.Name == name {
			return ty
		}
	}
	t.Fatalf("no type %s among %+v", name, m.Types)
	return facts.Type{}
}

func TestScanListsAPackagesTypesAndWhatEachNames(t *testing.T) {
	mods := scanFiles(t, map[string]string{
		"money/money.go": "package money\n\ntype Amount int\n\ntype Rate float64\n\nfunc Zero() Amount { return 0 }\n",
		"store/item.go": `package store

import (
	"example.com/zoo/money"
)

// Item names a type of an import, one of its own package inside a slice, and itself.
type Item struct {
	Price money.Amount
	Tags  []Tag
	next  *Item
}

type Tag string

type Label string

type _ struct{}

type (
	Reader interface {
		Read(Tag) (Item, error)
	}
)
`,
		"store/shelf.go": `package store

import m "example.com/zoo/money"

// E is a type of the package and, below, the name of a type still to be chosen.
type E int

type Shelf[E any] struct {
	items []E
	Label string
}

// A method is read in its own file, with that file's names for imports.
func (s *Shelf[E]) Add(e E, tax m.Rate) Tag {
	var total m.Amount
	_ = total
	return ""
}

func (s *Shelf[E]) label() string {
	box := Shelf[int]{Label: "a"}
	return box.Label
}

func (i Item) Total() int {
	Label := 1
Label2:
	for {
		break Label2
	}
	return Label
}
`,
		"store/funcs.go": `package store

import "example.com/zoo/money"

func Load(name string) (Item, error) {
	money := name
	_ = money
	return Item{}, nil
}

func Price[Tag any](t Tag) money.Amount {
	for _, Rate := range []int{1} {
		_ = Rate
	}
	return money.Zero()
}

func (missing) Lost() Label { return "" }
`,
	})
	store := mods["store"]
	var names []string
	for _, ty := range store.Types {
		names = append(names, ty.Name)
	}
	if !reflect.DeepEqual(names, []string{"E", "Item", "Label", "Reader", "Shelf", "Tag"}) {
		t.Fatalf("types = %v", names)
	}
	item := typeOf(t, store, "Item")
	if item.File != "store/item.go" || item.Line != 8 || item.Interface || !typeOf(t, store, "Reader").Interface {
		t.Fatalf("Item = %+v, Reader = %+v", item, typeOf(t, store, "Reader"))
	}
	want := map[string][]string{
		// a local called Label is not the type, and nor is a label
		"Item": {"money.Amount", "store.Tag"},
		// its own type parameter E is not the package's E; the key and the field Label are no type
		"Shelf":  {"money.Amount", "money.Rate", "store.Tag"},
		"Reader": {"store.Item", "store.Tag"},
		"Tag":    {}, "Label": {}, "E": {},
	}
	for name, uses := range want {
		if got := short(typeOf(t, store, name).Uses); !reflect.DeepEqual(got, uses) {
			t.Errorf("%s uses %v, want %v", name, got, uses)
		}
	}
	// the functions on no type: a local called money hides the import in Load, a type
	// parameter called Tag hides the type in Price, and a method on no type of the package counts here
	if got := short(store.FuncUses); !reflect.DeepEqual(got, []string{"money.Amount", "store.Item", "store.Label"}) {
		t.Errorf("functions use %v", got)
	}
	// a type that names nothing has no uses at all, and a function's result counts
	money := mods["money"]
	if len(money.Types) != 2 || money.Types[0].Uses != nil || !reflect.DeepEqual(short(money.FuncUses), []string{"money.Amount"}) {
		t.Errorf("money = %+v", money)
	}
}

const ports = `package ports

import (
	"io"

	"example.com/zoo/money"
)

type Repo interface {
	Get(id string) (money.Amount, error)
	Put(id, note string, a money.Amount) error
}

type Named interface{ Name() string }

type Both interface {
	Repo
	Named
}

type Failing interface {
	error
	Code() int
}

type Loose interface {
	any
	Name() string
}

// None of these can be matched from the project's own code.
type Outside interface {
	io.Reader
	Name() string
}

type Generic[T any] interface{ Name() T }

type Number interface{ ~int | ~float64 }

type Limited interface {
	comparable
	Name() string
}

type Empty interface{}

type Wide interface {
	Generic[int]
	Name() string
}

// Tagged asks for nothing its parameter decides, and is left alone all the same.
type Tagged[T any] interface{ Name() string }

type Count int

// Counted lists a type that is no interface: a use, and nothing to inherit.
type Counted interface{ Count }

type Item struct{}

type Taker interface{ Take(i Item) }

type Real struct{}

func (Real) Take(i Item) {}

// Gen takes whatever type it is given, which it happens to call Item.
type Gen[Item any] struct{}

func (Gen[Item]) Take(i Item) {}
`

const sqlStore = `package sql

import (
	"example.com/zoo/money"
	"example.com/zoo/ports"
)

type base struct{}

func (base) Name() string { return "" }

// Store has Name from the type it embeds, and spells Put its own way.
type Store struct {
	*base
	hits int
}

func (s *Store) Get(key string) (money.Amount, error) { return 0, nil }

func (s *Store) Put(id string, note string, a money.Amount) error { return nil }

var _ ports.Repo = (*Store)(nil)

// Wrong takes a number where Repo takes a string.
type Wrong struct{}

func (Wrong) Get(id int) (money.Amount, error) { return 0, nil }

func (Wrong) Put(id, note string, a money.Amount) error { return nil }

// Short lacks Put.
type Short struct{}

func (Short) Get(id string) (money.Amount, error) { return 0, nil }

type Err struct{}

func (Err) Error() string { return "" }

func (Err) Code() int { return 0 }

// Holder has the methods of the interface it embeds.
type Holder struct{ ports.Repo }

// Keeper has a Store, which is not being one.
type Keeper struct{ s Store }

// NoErr has Code and is no error.
type NoErr struct{}

func (NoErr) Code() int { return 0 }

type Bare struct{}
`

func TestScanFindsWhoImplementsAnInterfaceAndWhichInterfacesEmbedOne(t *testing.T) {
	mods := scanFiles(t, map[string]string{
		"money/money.go": "package money\n\ntype Amount int\n",
		"ports/ports.go": ports,
		"sql/sql.go":     sqlStore,
		// mem never imports ports, and knows money by another name: it implements Repo all the same
		"mem/mem.go": "package mem\n\nimport m \"example.com/zoo/money\"\n\ntype Store struct{}\n\n" +
			"func (Store) Get(id string) (m.Amount, error) { return 0, nil }\n\n" +
			"func (Store) Put(id, note string, a m.Amount) error { return nil }\n",
		// an interface that embeds one from another package inherits from it, and that wins for the package
		"ext/ext.go": "package ext\n\nimport \"example.com/zoo/ports\"\n\ntype Wide interface {\n\tports.Named\n\tExtra()\n}\n\n" +
			"type Thing struct{}\n\nfunc (Thing) Name() string { return \"\" }\n\n" +
			"type Yak struct{}\n\nfunc (Yak) Name() string { return \"\" }\n",
	})
	want := map[string][]string{
		"sql.Store":     {"money.Amount", "ports.Both implements", "ports.Loose implements", "ports.Named implements", "ports.Repo implements", "sql.base"},
		"sql.Wrong":     {"money.Amount"},
		"sql.Short":     {"money.Amount"},
		"sql.Err":       {"ports.Failing implements"},
		"sql.Holder":    {"ports.Repo implements"},
		"sql.Keeper":    {"sql.Store"},
		"sql.NoErr":     {},
		"sql.Bare":      {},
		"sql.base":      {"ports.Loose implements", "ports.Named implements"},
		"mem.Store":     {"money.Amount", "ports.Repo implements"},
		"ext.Wide":      {"ports.Named inherits"},
		"ext.Thing":     {"ports.Loose implements", "ports.Named implements"},
		"ext.Yak":       {"ports.Loose implements", "ports.Named implements"},
		"ports.Counted": {"ports.Count"},
		"ports.Real":    {"ports.Item", "ports.Taker implements"},
		"ports.Gen":     {},
		"ports.Both":    {"ports.Named inherits", "ports.Repo inherits"},
		"ports.Wide":    {"ports.Generic inherits"},
		"ports.Repo":    {"money.Amount"},
	}
	for name, uses := range want {
		pkg, ty, _ := strings.Cut(name, ".")
		if got := short(typeOf(t, mods[pkg], ty).Uses); !reflect.DeepEqual(got, uses) {
			t.Errorf("%s uses %v, want %v", name, got, uses)
		}
	}
	// between packages, an import says what more than an import it is; where
	// there is no import there is nothing to say it on
	kinds := map[string]string{}
	for name, m := range mods {
		for _, imp := range m.Imports {
			if imp.Project {
				kinds[name+" -> "+strings.TrimPrefix(imp.To, "example.com/zoo/")] = imp.Kind
			}
		}
	}
	wantKinds := map[string]string{"ports -> money": "", "sql -> money": "", "sql -> ports": facts.Implements,
		"mem -> money": "", "ext -> ports": facts.Inherits}
	if !reflect.DeepEqual(kinds, wantKinds) {
		t.Errorf("kinds = %v", kinds)
	}
}

func TestMethodsMatchBySpelledOutTypesWhateverTheFileCallsThem(t *testing.T) {
	mods := scanFiles(t, map[string]string{
		"kit/kit.go": "package kit\n\ntype Item struct{}\n\ntype Box[T any] struct{}\n",
		"want/want.go": `package want

import (
	"context"

	"example.com/zoo/kit"
)

type Local struct{}

type Shapes interface {
	Ptr(*kit.Item) *Local
	Slice([]kit.Item, [4]byte) map[string]kit.Item
	Chans(<-chan int, chan<- int, chan int)
	Func(func(kit.Item) error) func()
	Many(ctx context.Context, rest ...kit.Item)
	Open(any) interface{}
	Boxed(kit.Box[int]) (kit.Box[kit.Item])
}
`,
		"have/have.go": `package have

import (
	c "context"

	k "example.com/zoo/kit"
	"example.com/zoo/want"
)

type Good struct{}

func (Good) Ptr(i *k.Item) *want.Local                         { return nil }
func (Good) Slice(a []k.Item, b [4]byte) map[string]k.Item     { return nil }
func (Good) Chans(a <-chan int, b chan<- int, c chan int)       {}
func (Good) Func(f func(k.Item) error) func()                  { return nil }
func (Good) Many(ctx c.Context, rest ...k.Item)                {}
func (Good) Open(v interface{}) any                            { return nil }
func (Good) Boxed(b k.Box[int]) k.Box[k.Item]                  { return b2 }

var b2 k.Box[k.Item]

// Each of these differs from Shapes in one method.
type NoPtr struct{ Good }

func (NoPtr) Ptr(i k.Item) *want.Local { return nil }

type OtherArray struct{ Good }

func (OtherArray) Slice(a []k.Item, b [8]byte) map[string]k.Item { return nil }

type OtherChan struct{ Good }

func (OtherChan) Chans(a chan int, b chan<- int, c chan int) {}

type OtherSend struct{ Good }

func (OtherSend) Chans(a <-chan int, b chan int, c chan int) {}

type OtherFunc struct{ Good }

func (OtherFunc) Func(f func(k.Item)) func() { return nil }

type NotVariadic struct{ Good }

func (NotVariadic) Many(ctx c.Context, rest []k.Item) {}

type OtherBox struct{ Good }

func (OtherBox) Boxed(b k.Box[string]) k.Box[k.Item] { return b2 }

type OtherResult struct{ Good }

func (OtherResult) Open(v any) (any, error) { return nil, nil }

// A generic type's own parameter is no match for a named type.
type Generic[Item any] struct{ Good }

func (Generic[Item]) Ptr(i *Item) *want.Local { return nil }
`,
	})
	for name, implements := range map[string]bool{"Good": true, "NoPtr": false, "OtherArray": false, "OtherChan": false,
		"OtherSend": false, "OtherFunc": false, "NotVariadic": false, "OtherBox": false, "OtherResult": false, "Generic": false} {
		got := false
		for _, u := range typeOf(t, mods["have"], name).Uses {
			got = got || (u.Type == "Shapes" && u.Kind == facts.Implements)
		}
		if got != implements {
			t.Errorf("%s implements Shapes: %v, want %v (uses %v)", name, got, implements, short(typeOf(t, mods["have"], name).Uses))
		}
	}
}

func parseFile(t *testing.T, src string) *ast.File {
	t.Helper()
	f, err := parser.ParseFile(token.NewFileSet(), "p.go", src, parser.ImportsOnly)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestAnImportIsKnownByItsOwnNameAGivenOneOrAGuess(t *testing.T) {
	names := map[string]string{"example.com/zoo/go-kit": "kit"}
	file := parseFile(t, `package p

import (
	"example.com/zoo/go-kit"
	renamed "example.com/zoo/other"
	_ "example.com/zoo/blank"
	. "example.com/zoo/dot"
	"example.com/lib/v2"
	"gopkg.in/yaml.v3"
	"strings"
)
`)
	got := map[string]string{}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		got[path] = importName(spec, path, names)
	}
	want := map[string]string{"example.com/zoo/go-kit": "kit", "example.com/zoo/other": "renamed", "example.com/zoo/blank": "",
		"example.com/zoo/dot": "", "example.com/lib/v2": "lib", "gopkg.in/yaml.v3": "yaml", "strings": "strings"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("names = %v", got)
	}
	// a path ends in a version only from v2 on: the packages of an API are often called v1
	for path, name := range map[string]string{"v2": "v2", "example.com/v": "v", "example.com/vault": "vault", "a/b.c": "b.c",
		"k8s.io/api/core/v1": "v1", "example.com/api/v0": "v0", "example.com/kit/v10": "kit", "gopkg.in/check.v1": "check"} {
		if got := guessName(path); got != name {
			t.Errorf("guessName(%q) = %q, want %q", path, got, name)
		}
	}
}

func TestAPromotedMethodCountsOnlyWhereGoWouldPickIt(t *testing.T) {
	mods := scanFiles(t, map[string]string{
		"pick/pick.go": `package pick

type Stringer interface{ String() string }
type IntM interface{ M(int) }
type PlainM interface{ M() }
type Closer interface{ Close() error }
type Mider interface{ Mid() }

type S1 struct{}
func (S1) String() string { return "" }
type S2 struct{}
func (S2) String() string { return "" }
type Amb struct { S1; S2 }

type Core struct{}
func (Core) String() string { return "" }
type Left struct{ Core }
type Right struct{ Core }
type Both struct { Left; Right }
type Deep struct{ Both }
type Own struct { Left; Right }
func (Own) String() string { return "" }
type Again struct { Core; Left }

type E struct{}
func (E) M(int) {}
type C struct{ E }
type B struct{}
func (B) M() {}
type D struct { C; B }

type Base struct{}
func (Base) Close() error { return nil }
type F struct { Base; Close int }

type Inner struct{}
func (Inner) Mid() {}
type Mid struct{ Inner }
type Outer struct{ Mid }
type Far struct{ *other.Mid; Inner }
`,
	})
	want := map[string][]string{
		// two of a name at one depth are nobody's, and so is one method reached two ways
		"Amb":  {"pick.S1", "pick.S2"},
		"Both": {"pick.Left", "pick.Right"},
		"Deep": {"pick.Both"},
		// a method of the type's own settles it; a type met higher up is not met again below
		"Own":   {"pick.Left", "pick.Right", "pick.Stringer implements"},
		"Again": {"pick.Core", "pick.Left", "pick.Stringer implements"},
		"Left":  {"pick.Core", "pick.Stringer implements"},
		// the shallowest of a name wins, whatever is deeper
		"C": {"pick.E", "pick.IntM implements"},
		"D": {"pick.B", "pick.C", "pick.PlainM implements"},
		// a field takes its name, and an embedded one goes by its type's
		"F":     {"pick.Base"},
		"Mid":   {"pick.Inner", "pick.Mider implements"},
		"Outer": {"pick.Mid"},
		"Far":   {"pick.Inner"},
	}
	for name, uses := range want {
		if got := short(typeOf(t, mods["pick"], name).Uses); !reflect.DeepEqual(got, uses) {
			t.Errorf("%s uses %v, want %v", name, got, uses)
		}
	}
}

func TestAMethodThatIsNotExportedIsItsOwnPackagesAlone(t *testing.T) {
	mods := scanFiles(t, map[string]string{
		"seal/seal.go": "package seal\n\ntype Sealed interface {\n\thidden()\n\tPub()\n}\n\ntype Mine struct{}\n\n" +
			"func (Mine) hidden() {}\n\nfunc (Mine) Pub() {}\n\ntype Shut struct {\n\tMine\n\thidden int\n}\n",
		// spelled the same in another package it is another method; handed up from seal's own type it is seal's
		"out/out.go": "package out\n\nimport \"example.com/zoo/seal\"\n\ntype Theirs struct{}\n\nfunc (Theirs) hidden() {}\n\n" +
			"func (Theirs) Pub() {}\n\ntype Wrap struct{ seal.Mine }\n\ntype Wider interface {\n\tseal.Sealed\n\tMore()\n}\n\n" +
			"type Most struct{ seal.Mine }\n\nfunc (Most) More() {}\n\ntype Field struct {\n\tseal.Mine\n\thidden int\n}\n",
		// a method with type parameters of its own is not the method an interface asks for
		"gen/gen.go": "package gen\n\ntype Doer interface{ Do() error }\n\ntype G struct{}\n\nfunc (G) Do[T any]() error { return nil }\n\n" +
			"type Plain struct{}\n\nfunc (Plain) Do() error { return nil }\n",
	})
	want := map[string][]string{
		"seal.Mine":  {"seal.Sealed implements"},
		"seal.Shut":  {"seal.Mine"},
		"out.Theirs": {},
		"out.Wrap":   {"seal.Mine", "seal.Sealed implements"},
		"out.Most":   {"out.Wider implements", "seal.Mine", "seal.Sealed implements"},
		// a field of seal's own takes the name; a field of out's is no member of seal's, and takes nothing
		"out.Field": {"seal.Mine", "seal.Sealed implements"},
		"gen.G":     {},
		"gen.Plain": {"gen.Doer implements"},
	}
	for name, uses := range want {
		pkg, ty, _ := strings.Cut(name, ".")
		if got := short(typeOf(t, mods[pkg], ty).Uses); !reflect.DeepEqual(got, uses) {
			t.Errorf("%s uses %v, want %v", name, got, uses)
		}
	}
}

// A lattice of types, each embedding the two below it, is 2^40 paths deep:
// an interface has to be worked out once, and a struct met once at a depth
// however many ways lead to it.
func TestATypeManyEmbedIsWorkedOutOnce(t *testing.T) {
	src := "package lat\n\ntype A0 interface{ Name() string }\n\ntype B0 interface{ Name() string }\n\n" +
		"type C0 struct{}\n\nfunc (C0) Name() string { return \"\" }\n\ntype D0 struct{}\n\n"
	for i := 1; i <= 40; i++ {
		src += fmt.Sprintf("type A%d interface {\n\tA%d\n\tB%d\n}\n\ntype B%d interface {\n\tA%d\n\tB%d\n}\n\n", i, i-1, i-1, i, i-1, i-1)
		src += fmt.Sprintf("type C%d struct {\n\tC%d\n\tD%d\n}\n\ntype D%d struct {\n\tC%d\n\tD%d\n}\n\n", i, i-1, i-1, i, i-1, i-1)
	}
	mods := scanFiles(t, map[string]string{"lat/lat.go": src})
	if got := short(typeOf(t, mods["lat"], "C0").Uses); len(got) != 82 || got[0] != "lat.A0 implements" {
		t.Errorf("C0 uses %v", got)
	}
	// one way down to C0 is its method handed up; from two on it is nobody's
	if got := short(typeOf(t, mods["lat"], "C1").Uses); len(got) != 84 || got[0] != "lat.A0 implements" {
		t.Errorf("C1 uses %v", got)
	}
	if got := short(typeOf(t, mods["lat"], "C40").Uses); !reflect.DeepEqual(got, []string{"lat.C39", "lat.D39"}) {
		t.Errorf("C40 uses %v", got)
	}
}

func TestAnEmbeddingThatGoesInACircleEnds(t *testing.T) {
	// neither compiles, and neither may hang the scan
	mods := scanFiles(t, map[string]string{
		"loop/loop.go": "package loop\n\ntype A interface {\n\tB\n\tName() string\n}\n\ntype B interface{ A }\n\n" +
			"type S struct{ T }\n\ntype T struct{ S }\n\nfunc (T) Name() string { return \"\" }\n\n" +
			"type Diamond interface {\n\tLeft\n\tRight\n}\n\ntype Left interface{ Top }\n\ntype Right interface{ Top }\n\n" +
			"type Top interface{ Name() string }\n",
	})
	loop := mods["loop"]
	if got := short(typeOf(t, loop, "A").Uses); !reflect.DeepEqual(got, []string{"loop.B inherits"}) {
		t.Errorf("A uses %v", got)
	}
	// an interface reached twice is asked for once, not taken for a circle;
	// what it hands up to a struct that embeds it comes with it
	if got := short(typeOf(t, loop, "S").Uses); !reflect.DeepEqual(got, []string{"loop.Diamond implements", "loop.Left implements",
		"loop.Right implements", "loop.T", "loop.Top implements"}) {
		t.Errorf("S uses %v", got)
	}
}

func TestANameAFunctionDeclaresForItselfIsNotThePackagesType(t *testing.T) {
	mods := scanFiles(t, map[string]string{
		"money/money.go": "package money\n\ntype Amount int\n\ntype Rate int\n",
		"shop/shop.go": `package shop

import "example.com/zoo/money"

type Cart struct{}

type Loop struct{}

type Self struct{}

type Res int

type Key int

type Val int

type Count int

type Limit int

type Row struct{}

type Arg int

type Out int

type Seen struct{}

type Kept struct{}

func Hidden(list map[string]int) int {
	Cart := 1
	for Key, Val := range list {
		_, _ = Key, Val
	}
	var Count = 2
	const Limit = 3
	type Row struct{ n int }
	f := func(Arg int) (Out int) { return Arg }
	Cart, Seen = 4, Kept{}
	return Cart + Count + Limit + f(Row{}.n)
}

func Plain(list []Kept) {
	for range list {
	}
	var k Key
	_ = k
}

// A label, a named result and a receiver are names of the function's own too.
func Jump() (Res int) {
Loop:
	for {
		break Loop
	}
	Res = 1
	return
}

func (Self Cart) Empty() bool { return Self == Cart{} }

func Real() money.Amount { return 0 }

// Here money is a parameter, and Rate one of its fields.
func Shadow(money struct{ Rate int }) int { return money.Rate }
`,
	})
	got := short(mods["shop"].FuncUses)
	want := []string{"money.Amount", "shop.Kept", "shop.Key", "shop.Seen"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("functions name %v, want %v", got, want)
	}
	if got := short(typeOf(t, mods["shop"], "Cart").Uses); len(got) != 0 {
		t.Fatalf("Cart names %v, want nothing", got)
	}
}
