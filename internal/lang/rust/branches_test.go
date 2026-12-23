package rust

import (
	"testing"

	"uml-viewer-neo/internal/facts"
)

func TestEachDecisionAddsOneToAFunctionsComplexity(t *testing.T) {
	for body, want := range map[string]int{
		"":                                      1,
		"a + b":                                 1,
		"if a { b }":                            2,
		"if a { b } else { c }":                 2,
		"if a { b } else if c { d } else { e }": 3,
		"if let Some(x) = y { x }":              2,
		"while a { b }":                         2,
		"while let Some(x) = it.next() { x }":   2,
		"for x in xs { y }":                     2,
		"loop { break }":                        2,
		"'outer: loop { for x in xs { continue 'outer; } }": 3,
		// each arm of a match after the first; a guard is an if
		"match x { A => 1, B => 2, C => 3 }":                  3,
		"match x { A => 1, _ => 2 }":                          2,
		"match x { v => v }":                                  1,
		"match x { A | B => 1, C if c => 2, _ => 3 }":         4,
		"match x { A => { if a { 1 } else { 2 } } B => 3 }":   3,
		"match f(|v| { v }) { A => 1, B => 2 }":               2,
		"match x { A => match y { C => 1, D => 2 }, B => 3 }": 3,
		"let v = matches!(x, A | B);":                         1,
		"match x {}":                                          1,
		// braces before the arms are part of what is matched; a macro's are no arms
		"match unsafe { f() } { A => 1, B => 2, C => 3 }":                3,
		"match { match a { X => 1, Y => 2 } } { P => 1, Q => 2 }":        3,
		"let v = match x { A => 1, B => 2 }; select! { a => 1, b => 2 }": 2,
		"if let Foo { a } = match x { A => 1, B => 2 } { a } else { 0 }": 3,
		// && and || between two values, but not a closure's bars or two references
		"a && b || c":                             3,
		"f(a) && g[b] || h? && 1 == 2":            5,
		"let f = || 1; let g = move || 2;":        1,
		"xs.iter().map(|x| x + 1).any(|&&x| x)":   1,
		"let r: &&str = &&s; for x in &&xs {}":    2,
		"spawn(|| { a || b })":                    2,
		"return || x":                             1,
		"call(&mut || a, async || b)":             1,
		"for &&x in xs { } if &&a == b { }":       3,
		"while &&a == b { } match &&x { v => v }": 2,
		"match x { A => || 1, _ => || 2 }":        2,
		// ? leaves early; ?Sized is a bound
		"let a = f()?; g(a)?.h()?":      4,
		"fn inner<T: ?Sized>(t: &T) {}": 1,
		// the else of a let is a branch of its own; the else of an if is the if's
		"let Some(x) = y else { return };":                        2,
		"let x = if a { 1 } else { 2 };":                          2,
		"let Foo { a, b } = c else { return; };":                  2,
		"if let Foo { a, b } = c { a } else { b }":                2,
		"if let Foo { a } = c { a } else if d { 1 } else { 2 }":   3,
		"if let A { x } = a { } let B { y } = b else { return };": 3,
		"if a { } ; let Some(x) = y else { return };":             3,
		"if unsafe { a } { b } else { c }":                        2,
		"if a { } let Some(x) = f(y) else { return };":            3,
		// `for` in an impl's header or a higher-ranked bound is no loop
		"struct S; impl Trait for S { fn m(&self) { for x in y {} } }": 2,
		"let f: Box<dyn for<'a> Fn(&'a str)> = g;":                     1,
		"impl<T> From<T> for S where T: Copy { } for x in y {}":        2,
		"impl<'a, T, U> Tr<U> for S<'a, T> { } for x in y {}":          2,
		// what a string or a comment says is not code
		`let s = "if a && b || c { loop {} }"; // if x {}`: 1,
		"let c = '?'; /* while x {} */":                    1,
		// a raw name is a name, whatever keyword it spells
		"label.r#for(a).r#loop(b).r#match(c).r#if(d)": 1,
		// closures, blocks and macros are part of the function
		"let f = |x| if x { 1 } else { 2 }; unsafe { if a {} }":     3,
		"assert!(a && b); println!(\"{}\", if c { 1 } else { 2 });": 3,
		"async move { if a { b.await?; } }":                         3,
		"x.await && y":                                              2,
		"if a { }\n&&b;":                                            2,
	} {
		fns := functionsOf("fn f() {\n" + body + "\n}")
		if got := fns["f"].CC; got != want {
			t.Errorf("%s\n complexity %d, want %d", body, got, want)
		}
	}
}

func TestCodeThatDoesNotCompileStillScans(t *testing.T) {
	for _, src := range []string{
		"fn f() { if a { ", "fn f() { ) } fn g() {}", "fn", "impl", "impl for", "mod", "use", "use a::{", "trait A:", "pub(",
		"#[", "#", "fn f(", "fn f() -> ", "} fn g() {}", "'", "\"", "r#\"", "b'", "/*", "use ::;", "use a as;", "impl<", "trait T<",
		"#[path =] mod a;", "#[path = 5] mod a;", "pub", "pub(crate)", "extern", "extern \"C\"", "unsafe", "match", "fn f() { match }",
		"fn f() { let } ", "fn f() { else }", "#[cfg(test)]", "#![cfg(test)] fn real() {}", "\x00\xff\xfe", "fn f() { a::<", "::", "a::",
		"#!", "#![", "#[cfg(", "#[cfg(all(", "#[cfg_attr(", "#[cfg_attr(a, path", "#[cfg_attr(a, path =", "a!", "a! {", "a::! { }", "if", "else {",
		"fn f() -> A<{", "impl A<", "] ] ) ( ( [ }", "= #[cfg_attr(x, y)] mod a;",
	} {
		r := read("f.rs", src)
		_ = r.top
	}
	// an attribute about the file is not about the item after it
	if fns := functionsOf("#![allow(test)] fn real() {}"); fns["real"].CC != 1 {
		t.Errorf("functions = %v", fns)
	}
}

func TestAFileWithAFaultKeepsWhatItDeclaresAndTellsNoFunctions(t *testing.T) {
	// a module declared before a brace that is never closed is still found, so its file stays on the page
	r := read("src/lib.rs", "mod cart;\nfn whole() {}\nfn open() {\n")
	if len(r.top.mods) != 1 || r.top.mods[0].name != "cart" {
		t.Errorf("mods = %+v", r.top.mods)
	}
	// none of the file's functions is told, not even one that reads well: others may be lost in the fault
	if want := (facts.Unread{File: "src/lib.rs", Line: 3, Why: "'{' is never closed"}); len(r.funcs) != 0 || len(r.unread) != 1 || r.unread[0] != want {
		t.Errorf("funcs = %+v, unread = %+v", r.funcs, r.unread)
	}
	// so is it after a stray closing brace
	if r := read("f.rs", "} ; fn g() { if a {} }"); len(r.funcs) != 0 || len(r.unread) != 1 || r.unread[0].Why != "'}' closes nothing" {
		t.Errorf("funcs = %+v, unread = %+v", r.funcs, r.unread)
	}
	// a file with no fault has nothing noted
	if r := read("f.rs", "fn g() { if a {} }"); len(r.funcs) != 1 || r.unread != nil {
		t.Errorf("funcs = %+v, unread = %+v", r.funcs, r.unread)
	}
}
