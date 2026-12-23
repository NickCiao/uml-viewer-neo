package rust

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"uml-viewer-neo/internal/facts"
)

// source is one file's tokens.
type source struct{ toks []token }

// is says whether token i is the mark or word text. No string, character
// or number is ever one: each is kept as it is written, quotes and all.
func (s *source) is(i int, text string) bool {
	return i >= 0 && i < len(s.toks) && s.toks[i].text == text
}

// word is token i when it is a name or keyword, and "" otherwise.
func (s *source) word(i int) string {
	if i >= 0 && i < len(s.toks) && s.toks[i].kind == word {
		return s.toks[i].text
	}
	return ""
}

// group is where the bracket that opens at i closes, and -1 when i opens none.
func (s *source) group(i int) int {
	if i < len(s.toks) && s.toks[i].to > i {
		return s.toks[i].to
	}
	return -1
}

// after is the token after i, past the whole of a bracket that opens there.
func (s *source) after(i int) int {
	if to := s.group(i); to >= 0 {
		return to + 1
	}
	return i + 1
}

// attrs is what an item's attributes say that the scanner acts on: the item
// is built only for tests, it is a Tauri command, or it is a module whose
// file is somewhere else. A #[cfg_attr(.., path = "..")] names the file
// only sometimes, so there may be several, and the usual place besides.
type attrs struct {
	test, command bool
	paths         []string
	sometimes     bool
}

// item is one declaration in a module, an impl or a trait. from is its
// first token, attributes included; lo is where the item itself starts and
// hi where the next begins. at is its keyword and body the brace its body
// opens with, or -1.
type item struct {
	attrs
	from, lo, hi int
	pub          bool
	kw, name     string
	at, body     int
}

// items cuts the tokens from lo to hi into declarations.
func (s *source) items(lo, hi int) []item {
	var out []item
	for i := lo; i < hi; {
		it := s.item(i, hi)
		out = append(out, it)
		i = it.hi
	}
	return out
}

func (s *source) item(i, hi int) item {
	it := item{from: i}
	it.lo = s.attributes(i, hi, &it.attrs)
	it.at = s.keyword(s.visibility(it.lo, &it))
	it.kw, it.name = s.word(it.at), s.word(it.at+1)
	it.hi, it.body = s.until(it.at, hi)
	return it
}

// attributes reads the #[...] at i into a and returns what follows them. A
// #![...] says something about what it is written in, not about the item
// after it, and is passed over.
func (s *source) attributes(i, hi int, a *attrs) int {
	for i < hi && s.is(i, "#") {
		open, about := i+1, a
		if s.is(open, "!") {
			open, about = open+1, &attrs{}
		}
		to := s.group(open)
		if !s.is(open, "[") || to < 0 {
			break
		}
		s.attribute(open+1, to, about)
		i = to + 1
	}
	return i
}

// The attributes that mark a function as one the test runner calls,
// whatever path they are written with: #[test], #[tokio::test], #[bench].
var forTests = map[string]bool{"test": true, "bench": true}

// attribute reads what is between one attribute's brackets.
func (s *source) attribute(lo, hi int, a *attrs) {
	name, _ := s.path(lo, hi)
	switch full := strings.Join(name, "::"); {
	case full == "":
	case full == "cfg":
		a.test = a.test || s.onlyInTests(lo+2, s.group(lo+1))
	case full == "cfg_attr":
		at := s.find(lo+2, s.group(lo+1), "path")
		if file := s.assigned(at+1, hi); at >= 0 && file != "" {
			a.paths, a.sometimes = append(a.paths, file), true
		}
	case forTests[name[len(name)-1]]:
		a.test = true
	case full == "path":
		a.paths = append(a.paths, s.assigned(lo+1, hi))
	case full == "tauri::command":
		a.command = true
	}
}

// onlyInTests is whether the cfg condition from lo to hi holds only when
// tests are built: `test` itself, an all() with such a part, or an any()
// of nothing but such parts. What a not() says is never that.
func (s *source) onlyInTests(lo, hi int) bool {
	parts := s.split(lo+2, s.group(lo+1))
	switch s.word(lo) {
	case "test":
		return hi == lo+1
	case "all":
		return s.count(parts) > 0
	case "any":
		return len(parts) > 0 && s.count(parts) == len(parts)
	}
	return false
}

// count is how many of the cfg conditions hold only when tests are built.
func (s *source) count(parts [][2]int) int {
	n := 0
	for _, p := range parts {
		if s.onlyInTests(p[0], p[1]) {
			n++
		}
	}
	return n
}

// split cuts the tokens from lo to hi at each comma outside brackets.
func (s *source) split(lo, hi int) [][2]int {
	var out [][2]int
	for i := lo; i < hi; i = s.after(i) {
		if s.is(i, ",") {
			out, lo = append(out, [2]int{lo, i}), i+1
		}
	}
	if lo < hi {
		out = append(out, [2]int{lo, hi})
	}
	return out
}

// assigned is the string after the `=` at i, or "" when there is none.
func (s *source) assigned(i, hi int) string {
	if !s.is(i, "=") || i+1 >= hi {
		return ""
	}
	text, _ := strconv.Unquote(s.toks[i+1].text)
	return text
}

// find is where the word first stands from lo to hi, or -1.
func (s *source) find(lo, hi int, w string) int {
	for i := lo; i < hi; i++ {
		if s.word(i) == w {
			return i
		}
	}
	return -1
}

// testsOnly is whether what starts at lo opens with a #![cfg(test)]: all
// of the file or module it is written in is then built only for tests.
func (s *source) testsOnly(lo, hi int) bool {
	var a attrs
	for i := lo; i < hi && s.is(i, "#") && s.is(i+1, "!"); {
		to := s.group(i + 2)
		if to < 0 {
			break
		}
		s.attribute(i+3, to, &a)
		i = to + 1
	}
	return a.test
}

// visibility reads a pub at i, with whatever narrows it, and returns what
// follows. Only pub(self) is no wider than private.
func (s *source) visibility(i int, it *item) int {
	if s.word(i) != "pub" {
		return i
	}
	it.pub = true
	to := s.group(i + 1)
	if !s.is(i+1, "(") || to < 0 {
		return i + 1
	}
	it.pub = !(to == i+3 && s.word(i+2) == "self")
	return to + 1
}

// The words that can stand before fn, impl, trait or mod.
var qualifiers = map[string]bool{"const": true, "async": true, "unsafe": true, "extern": true}

// The declarations the scanner looks into.
var opened = map[string]bool{"fn": true, "mod": true, "impl": true, "trait": true}

// keyword is where the item that starts at i has its keyword: past the
// qualifiers of a function, an impl, a trait or a module, and otherwise i
// itself (`const X`, `extern crate`, `struct`).
func (s *source) keyword(i int) int {
	j := i
	for qualifiers[s.word(j)] {
		j++
		if s.word(j-1) == "extern" && j < len(s.toks) && s.toks[j].kind == literal {
			j++
		}
	}
	if opened[s.word(j)] {
		return j
	}
	return i
}

// until finds where the item at i ends: after the first semicolon, or
// after the first brace group, which is then its body. Braces inside <...>
// are a number given to a type, as in `-> Buf<{ N + 1 }>`, and no body.
// Only a function's, a module's, an impl's and a trait's body is looked
// into, so it does no harm that the braces of `use a::{b, c};` or of a
// constant's value end the item early: what is left is an item that
// declares nothing.
func (s *source) until(i, hi int) (end, body int) {
	depth := 0
	for ; i < hi; i = s.after(i) {
		switch {
		case s.is(i, ";"):
			return i + 1, -1
		case s.is(i, "<"):
			depth++
		case s.is(i, ">"):
			depth--
		case depth == 0 && s.is(i, "{") && s.group(i) >= 0:
			return s.group(i) + 1, i
		}
	}
	return hi, -1
}

// inside is what an item holds that is itself a run of items: the brackets
// of a macro called where an item stands, like `cfg_unix! { mod a; }`, and
// the branches of the `if #[cfg(..)] { } else { }` that cfg_if! is given.
// A macro_rules! has its name before its brackets, and is not one: it is
// a definition, and holds patterns instead.
func (s *source) inside(it item) (lo, hi int, ok bool) {
	if (it.kw == "if" || it.kw == "else") && it.body >= 0 {
		return it.body + 1, s.group(it.body), true
	}
	names, bang := s.path(it.at, it.hi)
	if len(names) == 0 || !s.is(bang, "!") {
		return 0, 0, false
	}
	to := s.group(bang + 1)
	return bang + 2, to, to >= 0
}

// The marks and words that can stand before a path without being part of it.
var beforePath = map[string]bool{"::": true, "!": true, "?": true, "&": true, "&&": true, "*": true,
	"mut": true, "const": true, "dyn": true, "impl": true}

// path reads the names of a path like a::b::C at lo, past what may stand in
// front of it, and returns them with where the path ends.
func (s *source) path(lo, hi int) ([]string, int) {
	i := lo
	for i < hi && s.leads(i) {
		i++
	}
	var out []string
	for i < hi && s.word(i) != "" {
		out = append(out, s.word(i))
		i++
		if !s.is(i, "::") {
			break
		}
		i++
	}
	return out, i
}

// leads is whether token i can stand in front of a path: a mark or word
// like & or dyn, or a lifetime.
func (s *source) leads(i int) bool {
	t := s.toks[i]
	return t.kind == label || t.kind != literal && beforePath[t.text]
}

// generics is what follows the <...> at i, and i when there is none.
func (s *source) generics(i, hi int) int {
	if !s.is(i, "<") {
		return i
	}
	depth := 0
	for j := i; j < hi; j = s.after(j) {
		if s.is(j, "<") {
			depth++
		} else if s.is(j, ">") {
			depth--
		}
		if depth == 0 {
			return j + 1
		}
	}
	return hi
}

// outside finds, from lo to hi, the first token outside every <...> that
// passes, or -1.
func (s *source) outside(lo, hi int, pass func(i int) bool) int {
	depth := 0
	for i := lo; i < hi; i = s.after(i) {
		switch {
		case s.is(i, "<"):
			depth++
		case s.is(i, ">"):
			depth--
		case depth == 0 && pass(i):
			return i
		}
	}
	return -1
}

// typeName is the name a type goes by in a method's name: the last name of
// its path, or the type as written when it is a tuple or a slice.
func (s *source) typeName(lo, hi int) string {
	names, end := s.path(lo, hi)
	if len(names) > 0 {
		return names[len(names)-1]
	}
	to := s.group(end)
	if to < 0 || to >= hi {
		return "?"
	}
	return s.text(end, to+1)
}

// text is the tokens from lo to hi as they would be written, with a space
// only where two words meet.
func (s *source) text(lo, hi int) string {
	var b strings.Builder
	for i := lo; i < hi; i++ {
		if i > lo && s.toks[i].kind != punct && s.toks[i-1].kind != punct {
			b.WriteByte(' ')
		}
		b.WriteString(s.toks[i].text)
	}
	return b.String()
}

// use is a path a module names: in a `use`, or written out in its code.
// alias is the name a `use` brings in, glob says it brings in everything
// under the path, and kind says the path is a trait the module implements
// or builds a trait of its own on.
type use struct {
	path  []string
	alias string
	glob  bool
	decl  bool
	kind  string
}

// paths finds every path from lo to hi: each `use`, and each a::b in code.
func (s *source) paths(lo, hi int) []use {
	var out []use
	for i := lo; i < hi; {
		switch {
		case s.word(i) == "use":
			i = s.useTree(i+1, nil, &out)
		case s.word(i) != "" && s.is(i+1, "::"):
			names, end := s.path(i, hi)
			out = append(out, use{path: names})
			i = end
		default:
			i++
		}
	}
	return out
}

// useTree reads one tree of a `use` at i, with the path that led to it, and
// returns what follows the tree.
func (s *source) useTree(i int, prefix []string, out *[]use) int {
	if s.is(i, "::") {
		i++
	}
	if to := s.group(i); s.is(i, "{") && to >= 0 {
		for j := i + 1; j < to; {
			next := s.useTree(j, prefix, out)
			j = max(next, j+1)
		}
		return to + 1
	}
	if s.is(i, "*") {
		*out = append(*out, use{path: prefix, glob: true, decl: true})
		return i + 1
	}
	name := s.word(i)
	switch {
	case name == "":
		return i
	case s.is(i+1, "::"):
		return s.useTree(i+2, with(prefix, name), out)
	}
	return s.useLeaf(i, prefix, name, out)
}

// useLeaf reads the last name of one path of a `use`, at i: the name it
// brings in is that name, or the one after `as`. A `self` in braces stands
// for the path that led to it.
func (s *source) useLeaf(i int, prefix []string, name string, out *[]use) int {
	u := use{path: with(prefix, name), alias: name, decl: true}
	if name == "self" && len(prefix) > 0 {
		u.path, u.alias = prefix, prefix[len(prefix)-1]
	}
	end := i + 1
	if s.word(end) == "as" {
		u.alias, end = s.word(end+1), end+2
	}
	*out = append(*out, u)
	return end
}

// with is the path with one more name, in a slice of its own.
func with(path []string, name string) []string {
	return append(append(make([]string, 0, len(path)+1), path...), name)
}

// level is one module's worth of a file: the file's own, or a
// `mod name { }` written inside it. mods are the modules it declares that
// have files of their own.
// private are the names of the types and traits it declares without pub,
// and tests says all of it is built only for tests.
type level struct {
	name    string
	mods    []modDecl
	inline  []*level
	uses    []use
	private map[string]bool
	tests   bool
}

// modDecl is a `mod name;` and the places its file may be in: each path an
// attribute gives, and "" for where a module's file usually is.
type modDecl struct {
	name   string
	places []string
}

// reading is one file as the scanner reads it. full is the longer name of
// each method that implements a trait, by its place in funcs. unread says
// so when the file could not be read as code, and why: it then has no
// funcs, though what it declares and uses is kept as far as it was made out.
type reading struct {
	*source
	file   string
	top    *level
	funcs  []facts.Function
	full   map[int]string
	unread []facts.Unread
}

// read reads the Rust source text of the file named file. A text with a
// fault in it still tells which other files belong to the crate, so those
// stay on the page; its functions are not told, for some may be lost in
// the fault and the rest would pass for all of them.
func read(file, text string) *reading {
	text = strings.TrimPrefix(text, "\ufeff")
	toks, wrong := lex(text)
	r := &reading{source: &source{toks}, file: file, top: &level{private: map[string]bool{}}, full: map[int]string{}}
	r.module(0, len(r.toks), r.top, "", true)
	r.tellApart()
	if wrong.line > 0 {
		r.funcs, r.unread = nil, []facts.Unread{{File: file, Line: wrong.line, Why: wrong.why}}
		r.modsAnyhow(text)
	}
	return r
}

// modLine is a line that declares a module with a file of its own, after
// the lines of attributes written before it. pathAttr is an attribute that
// says where that file is.
var (
	modLine  = regexp.MustCompile(`(?m)^[ \t]*((?:#\[[^\n]*\]\s*)*)(?:pub(?:\([^)\n]*\))?\s+)?mod\s+((?:r#)?\w+)\s*;`)
	pathAttr = regexp.MustCompile(`\bpath\s*=\s*"([^"\n]+)"`)
)

// modsAnyhow gives the top level the modules that text, which has a fault,
// declares where the fault kept them from being read: a string that never
// ends takes the lines after it. They are found by the line, so one in a
// module written out here is looked for where the top level's files are,
// and one for tests is left out as ever.
func (r *reading) modsAnyhow(text string) {
	for _, m := range modLine.FindAllStringSubmatch(text, -1) {
		attrs, name := m[1], m[2]
		if strings.Contains(attrs, "test") || r.top.declares(name) {
			continue
		}
		place := ""
		if at := pathAttr.FindStringSubmatch(attrs); at != nil {
			place = at[1]
		}
		r.top.mods = append(r.top.mods, modDecl{name, []string{place}})
	}
}

// declares is whether lv, or a module written out in it, declares a module
// of the name that has a file of its own.
func (lv *level) declares(name string) bool {
	return slices.ContainsFunc(lv.mods, func(d modDecl) bool { return d.name == name }) ||
		slices.ContainsFunc(lv.inline, func(inner *level) bool { return inner.declares(name) })
}

// tellApart gives the methods of one name that a type has from two traits
// the names that say which is which: <Id as Display>::fmt.
func (r *reading) tellApart() {
	shared := map[string]int{}
	for _, f := range r.funcs {
		shared[f.Name]++
	}
	for i, full := range r.full {
		if shared[r.funcs[i].Name] > 1 {
			r.funcs[i].Name = full
		}
	}
}

// The declarations that name a type.
var types = map[string]bool{"struct": true, "enum": true, "union": true, "trait": true}

// module reads the declarations from lo to hi into lv. prefix is what goes
// before a function's name here, and open is whether code outside the file
// can reach in this far.
func (r *reading) module(lo, hi int, lv *level, prefix string, open bool) {
	if r.testsOnly(lo, hi) {
		lv.tests = true
		return
	}
	its := r.items(lo, hi)
	for _, it := range its {
		if types[it.kw] && !it.pub {
			lv.private[it.name] = true
		}
	}
	for _, it := range its {
		if !it.test {
			r.declaration(it, lv, prefix, open)
		}
	}
}

// declaration reads one item into lv: a module, what a macro call or a
// cfg_if holds, read like the code around it, or anything else, for the
// paths it names and whatever it defines.
func (r *reading) declaration(it item, lv *level, prefix string, open bool) {
	if it.kw == "mod" {
		r.mod(it, lv, prefix, open)
		return
	}
	if lo, hi, ok := r.inside(it); ok {
		lv.uses = append(lv.uses, r.paths(it.from, lo)...)
		r.module(lo, hi, lv, prefix, open)
		return
	}
	lv.uses = append(lv.uses, r.paths(it.from, it.hi)...)
	if it.body >= 0 {
		r.defined(it, lv, prefix, open)
	}
}

// defined reads what an item with a body defines: a function; an impl's
// methods, and the trait it implements; or a trait's methods, and the
// traits it extends.
func (r *reading) defined(it item, lv *level, prefix string, open bool) {
	switch it.kw {
	case "fn":
		r.function(it, prefix, open && (it.pub || it.command))
	case "impl":
		r.impl(it, lv, prefix, open)
	case "trait":
		lv.uses = append(lv.uses, r.supertraits(it.at+2, it.body)...)
		r.methods(it, prefix+it.name+"::", func(item) bool { return open && it.pub })
	}
}

// impl reads an impl's methods, each named after the type. Other files can
// call a method of a trait wherever they can reach the type, and one of
// the type's own when it is pub as well.
func (r *reading) impl(it item, lv *level, prefix string, open bool) {
	trait, written, end := r.implHeader(it.at+1, it.body)
	if len(trait) > 0 {
		lv.uses = append(lv.uses, use{path: trait, kind: facts.Implements})
	}
	name, first := r.typeName(end, it.body), len(r.funcs)
	reachable := open && !lv.private[name]
	r.methods(it, prefix+name+"::", func(m item) bool { return reachable && (len(trait) > 0 || m.pub) })
	for i := first; i < len(r.funcs) && len(trait) > 0; i++ {
		method := strings.TrimPrefix(r.funcs[i].Name, prefix+name)
		r.full[i] = prefix + "<" + name + " as " + written + ">" + method
	}
}

// mod reads a module: one written out here becomes a level of its own, and
// one in another file is noted for the scanner to find.
func (r *reading) mod(it item, lv *level, prefix string, open bool) {
	if it.body < 0 {
		places := it.paths
		if len(places) == 0 || it.sometimes {
			places = append(places, "")
		}
		lv.mods = append(lv.mods, modDecl{it.name, places})
		return
	}
	inner := &level{name: it.name, private: map[string]bool{}}
	lv.inline = append(lv.inline, inner)
	r.module(it.body+1, r.group(it.body), inner, prefix+it.name+"::", open && it.pub)
}

// implHeader reads what stands between `impl` and its body: the trait being
// implemented, if any, as a path and as it is written, and where the type
// it is implemented for starts.
func (s *source) implHeader(lo, hi int) (trait []string, written string, typeAt int) {
	lo = s.generics(lo, hi)
	split := s.outside(lo, hi, func(i int) bool { return s.word(i) == "for" && !s.is(i+1, "<") })
	if split < 0 {
		return nil, "", lo
	}
	trait, _ = s.path(lo, split)
	return trait, s.text(lo, split), split + 1
}

// supertraits reads the traits a trait is built on: `trait A: B + c::D`.
func (s *source) supertraits(lo, hi int) []use {
	i := s.generics(lo, hi)
	if !s.is(i, ":") {
		return nil
	}
	if where := s.outside(i, hi, func(i int) bool { return s.word(i) == "where" }); where >= 0 {
		hi = where
	}
	var out []use
	for start := i + 1; start < hi; {
		if names, _ := s.path(start, hi); len(names) > 0 {
			out = append(out, use{path: names, kind: facts.Inherits})
		}
		next := s.outside(start, hi, func(i int) bool { return s.is(i, "+") })
		if next < 0 {
			break
		}
		start = next + 1
	}
	return out
}

// methods records the functions with a body in an impl or a trait.
func (r *reading) methods(it item, prefix string, exported func(item) bool) {
	for _, m := range r.items(it.body+1, r.group(it.body)) {
		if m.kw == "fn" && m.body >= 0 && !m.test {
			r.function(m, prefix, exported(m))
		}
	}
}

func (r *reading) function(it item, prefix string, exported bool) {
	end := r.group(it.body)
	r.funcs = append(r.funcs, facts.Function{
		Name: prefix + it.name, File: r.file, Start: r.toks[it.lo].line, End: r.toks[end].line,
		CC: 1 + r.branches(it.body+1, end), Exported: exported,
	})
}
