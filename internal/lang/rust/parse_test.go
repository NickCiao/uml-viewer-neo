package rust

import (
	"reflect"
	"sort"
	"testing"

	"uml-viewer-neo/internal/facts"
)

// functionsOf reads src and returns its functions by name.
func functionsOf(src string) map[string]facts.Function {
	out := map[string]facts.Function{}
	for _, f := range read("f.rs", src).funcs {
		out[f.Name] = f
	}
	return out
}

func names(fns map[string]facts.Function, keep func(facts.Function) bool) []string {
	out := []string{}
	for name, f := range fns {
		if keep(f) {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

const shapes = `//! Shapes.
#![allow(dead_code)]

use std::fmt;

pub struct Circle { r: f64 }
struct Hidden;
pub(crate) enum Kind { Round, Square }
trait Quiet { fn hush(&self) {} }

/// Makes one.
#[inline]
#[must_use]
pub fn unit() -> Circle {
    Circle { r: 1.0 }
}

fn helper() {}
pub(crate) fn inside() {}
pub(super) fn above() {}
pub(in crate::shapes) fn scoped() {}
pub(self) fn mine() {}
pub const fn fixed() -> u8 { 1 }
pub async unsafe fn slow() {}
pub extern "C" fn exported() {}
pub unsafe extern "C" fn raw() {}

impl Circle {
    pub fn area(&self) -> f64 { 3.14 * self.r * self.r }
    fn secret(&self) {}
    pub(crate) const UNIT: f64 = 1.0;
}

impl fmt::Display for Circle {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result { Ok(()) }
}

impl Hidden {
    pub fn poke(&self) {}
}

impl Default for Hidden {
    fn default() -> Self { Hidden }
}

pub trait Shape: fmt::Debug {
    fn area(&self) -> f64;
    fn name(&self) -> String { String::new() }
}

impl<T: Clone> Shape for Wrapper<T> where T: fmt::Debug {
    fn area(&self) -> f64 { 0.0 }
}

impl<'a> Shape for &'a mut Circle {
    fn area(&self) -> f64 { 0.0 }
}

impl<A, B> From<(A, B)> for Pair<A, B> {
    fn from(p: (A, B)) -> Self { todo!() }
}

impl<F> Shape for F where F: for<'a> Fn(&'a str) {
    fn area(&self) -> f64 { 0.0 }
}

impl Shape for (u8, u8) {
    fn area(&self) -> f64 { 0.0 }
}

impl<T> Shape for [T] {
    fn area(&self) -> f64 { 0.0 }
}

unsafe impl Send for Circle {}

impl dyn Shape {
    pub fn boxed(self: Box<Self>) {}
}

pub mod outer {
    pub fn f() {}
    fn g() {}
    mod inner {
        pub fn deep() {}
        pub struct Deep;
        impl Deep { pub fn m(&self) {} }
    }
}

mod elsewhere;

extern "C" {
    fn puts(s: *const u8) -> i32;
}

macro_rules! make {
    ($name:ident) => { fn $name() {} };
}

const TABLE: [fn(); 1] = { fn entry() {} [entry] };

static HOOK: fn() = || { if true {} };

type Callback = fn(u8) -> u8;

#[tauri::command]
fn greet() {}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn works() {}
}

#[cfg(test)]
fn only_in_tests() {}

#[cfg(all(test, feature = "x"))]
fn also_only_in_tests() {}

#[cfg(not(test))]
fn outside_tests() {}

#[test]
fn a_test() {}

#[tokio::test]
async fn an_async_test() {}

#[bench]
fn a_bench(b: &mut Bencher) {}

#[cfg(feature = "extra")]
pub fn extra() {}
`

func TestReadNamesEachFunctionByItsModuleAndType(t *testing.T) {
	fns := functionsOf(shapes)
	got := names(fns, func(facts.Function) bool { return true })
	want := []string{"(u8,u8)::area", "Circle::area", "Circle::fmt", "Circle::secret", "F::area", "Hidden::default", "Hidden::poke",
		"Pair::from", "Quiet::hush", "Shape::boxed", "Shape::name", "Wrapper::area", "[T]::area", "above", "exported", "extra",
		"fixed", "greet", "helper", "inside", "mine", "outer::f", "outer::g", "outer::inner::Deep::m", "outer::inner::deep",
		"outside_tests", "raw", "scoped", "slow", "unit"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("functions\n got %v\nwant %v", got, want)
	}
	// a function runs from its own first word, not its attributes, to its closing brace
	if f := fns["unit"]; f.Start != 14 || f.End != 16 || f.File != "f.rs" {
		t.Errorf("unit = %+v", f)
	}
}

func TestReadNamesAMethodAfterItsTypeWhateverStandsAroundIt(t *testing.T) {
	for src, want := range map[string][]string{
		// a `for<'a>` is no `impl Trait for`
		"impl<F> Holder<F> where F: for<'a> Fn(&'a str) { fn call(&self) {} }": {"Holder::call"},
		"impl<F: for<'a> Fn(&'a str)> Run for Holder<F> { fn run(&self) {} }":  {"Holder::run"},
		"impl a::b::Trait for c::d::Type<u8> { fn m() {} }":                    {"Type::m"},
		// what is built only for tests is left out of an impl and a trait too
		"impl X { #[cfg(test)] fn fake(&self) {} #[test] fn check() {} fn real(&self) {} }": {"X::real"},
		"trait T { #[cfg(test)] fn fake(&self) {} fn real(&self) {} fn none(&self); }":      {"T::real"},
		// braces in a constant's value or a use do not hide what follows
		"const A: S = S { v: 1 }; use a::{b, c}; static B: u8 = { 1 }; fn after() {}": {"after"},
		// a raw name keeps its mark
		"fn r#match() {} mod r#mod { fn r#fn() {} }": {"r#match", "r#mod::r#fn"},
	} {
		if got := names(functionsOf(src), func(facts.Function) bool { return true }); !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n got %q\nwant %q", src, got, want)
		}
	}
}

func TestReadSaysWhichFunctionsOtherFilesCanCall(t *testing.T) {
	got := names(functionsOf(shapes), func(f facts.Function) bool { return f.Exported })
	// pub in any width but pub(self); a trait's methods when its type is not
	// private to the file; a Tauri command; and nothing inside a private
	// module or on a private type
	want := []string{"(u8,u8)::area", "Circle::area", "Circle::fmt", "F::area", "Pair::from", "Shape::boxed", "Shape::name",
		"Wrapper::area", "[T]::area", "above", "exported", "extra", "fixed", "greet", "inside", "outer::f", "raw", "scoped", "slow", "unit"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("exported\n got %v\nwant %v", got, want)
	}
}

func TestReadFindsTheModulesAFileDeclaresAndWhereTheirFilesAre(t *testing.T) {
	r := read("f.rs", `
mod plain;
pub mod open;
#[path = "odd/place.rs"]
mod moved;
#[cfg(test)]
mod tests;
mod inline {
    mod below;
    pub mod deeper { mod lowest; }
}
`)
	if want := []modDecl{{"plain", ""}, {"open", ""}, {"moved", "odd/place.rs"}}; !reflect.DeepEqual(r.top.mods, want) {
		t.Fatalf("mods = %v", r.top.mods)
	}
	inline := r.top.inline[0]
	if inline.name != "inline" || !reflect.DeepEqual(inline.mods, []modDecl{{"below", ""}}) {
		t.Fatalf("inline = %+v", inline)
	}
	if deeper := inline.inline[0]; deeper.name != "deeper" || deeper.mods[0].name != "lowest" {
		t.Fatalf("deeper = %+v", deeper)
	}
}

// pathsOf reads src and writes each path its top level names: a::b for
// one written in code, "use a::b as c" for a use, with "*" for a glob and
// the kind after it when it has one.
func pathsOf(src string) []string {
	out := []string{}
	for _, u := range read("f.rs", src).top.uses {
		s := ""
		for i, name := range u.path {
			if i > 0 {
				s += "::"
			}
			s += name
		}
		if u.glob {
			s += "::*"
		}
		if u.decl {
			s = "use " + s + " as " + u.alias
		}
		if u.kind != "" {
			s += " " + u.kind
		}
		out = append(out, s)
	}
	return out
}

func TestReadFindsEveryPathAFileNames(t *testing.T) {
	for src, want := range map[string][]string{
		"use a::b;":                   {"use a::b as b"},
		"use a::b as c;":              {"use a::b as c"},
		"use a::b as _;":              {"use a::b as _"},
		"pub(crate) use ::a::b::*;":   {"use a::b::* as "},
		"use a::{b, c::{d as e, *}};": {"use a::b as b", "use a::c::d as e", "use a::c::* as "},
		"use a::b::{self, c};":        {"use a::b as b", "use a::b::c as c"},
		"use a::{self as z};":         {"use a as z"},
		"use {a::b, c};":              {"use a::b as b", "use c as c"},
		"use a::{b,};":                {"use a::b as b"},
		"extern crate serde;":         {},
		// paths written out in code, attributes and signatures; the turbofish ends one
		"#[derive(serde::Serialize)] struct A;":                       {"serde::Serialize"},
		"fn f(x: crate::a::B) -> super::C { d::e() }":                 {"crate::a::B", "super::C", "d::e"},
		"fn f() { use x::y; let v = Vec::<u8>::new(); a::b::<T>(); }": {"use x::y as y", "Vec", "a::b"},
		"const X: u8 = ::core::u8::MAX;":                              {"core::u8::MAX"},
		// what a module is built only for tests names nothing
		"#[cfg(test)] use a::b; #[cfg(test)] mod t { use c::d; }": {},
		// a trait a type implements, and the traits a trait is built on
		"impl a::Shape for B { fn f() { c::d() } }":                   {"a::Shape", "c::d", "a::Shape implements"},
		"impl Shape for B {}":                                         {"Shape implements"},
		"impl<T: x::Y> !Send for B<T> {}":                             {"x::Y", "Send implements"},
		"impl B { }":                                                  {},
		"trait A: b::C + D<E> + ?Sized + 'static where Self: f::G {}": {"b::C", "f::G", "b::C inherits", "D inherits", "Sized inherits"},
		"trait A<T: h::I>: J {}":                                      {"h::I", "J inherits"},
		"trait A: B where Self: C + D {}":                             {"B inherits"},
		"trait A: where Self: C {}":                                   {},
		"trait A { fn f(); }":                                         {},
		// Rust 2024's `use<..>` brings nothing in
		"fn f() -> impl Sized + use<'a, T> { a::b() }": {"a::b"},
	} {
		if got := pathsOf(src); !reflect.DeepEqual(got, want) {
			t.Errorf("%s\n got %q\nwant %q", src, got, want)
		}
	}
}
