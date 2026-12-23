package rust

import (
	"strings"
	"testing"
)

// spell writes tokens one after another, each with a letter for its kind:
// w for a word, t for a label, l for a literal and p for a mark.
func spell(toks []token) string {
	var out []string
	for _, t := range toks {
		out = append(out, string("wtlp"[t.kind])+":"+t.text)
	}
	return strings.Join(out, " ")
}

func TestLexTellsWordsLiteralsLabelsAndMarksApart(t *testing.T) {
	for src, want := range map[string]string{
		"fn r#type(x: u8) -> u8":           "w:fn w:r#type p:( w:x p:: w:u8 p:) p:-> w:u8",
		"a::b => c && d || e":              "w:a p::: w:b p:=> w:c p:&& w:d p:|| w:e",
		"0..=9 1..2 x... 1.5e3 1.max(2)":   "l:0 p:..= l:9 l:1 p:.. l:2 w:x p:... l:1.5e3 l:1 p:. w:max p:( l:2 p:)",
		"0xFFu8 1_000 t.0":                 "l:0xFFu8 l:1_000 w:t p:. l:0",
		`"a \" b" x`:                       `l:"a \" b" w:x`,
		`b"bytes" c"cstr" br"raw" cr#"x"#`: `l:b"bytes" l:c"cstr" l:br"raw" l:cr#"x"#`,
		`r#"a "quoted" b"# r##"x"# y"## z`: `l:r#"a "quoted" b"# l:r##"x"# y"## w:z`,
		`r"never closed`:                   `l:r"never closed`,
		`'a' 'a '\'' '\n' '\u{1F600}' 'é'`: `l:'a' t:'a l:'\'' l:'\n' l:'\u{1F600}' l:'é'`,
		"b'x' b'\\'' bar 'static":          "l:b'x' l:b'\\'' w:bar t:'static",
		"&'a mut T<'_>":                    "p:& t:'a w:mut w:T p:< t:'_ p:>",
		"a // rest\nb /* c /* d */ e */ f": "w:a w:b w:f",
		"a /* never closed":                "w:a",
		"x /// doc\n//! inner\ny":          "w:x w:y",
		"#!/usr/bin/env run\nfn":           "w:fn",
		"#![allow(x)]":                     "p:# p:! p:[ w:allow p:( w:x p:) p:]",
		"größe = 1":                        "w:größe p:= l:1",
		"":                                 "",
	} {
		toks, _ := lex(src)
		if got := spell(toks); got != want {
			t.Errorf("lex(%q)\n got %s\nwant %s", src, got, want)
		}
	}
}

func TestLexCountsLinesAndColumnsThroughStringsAndComments(t *testing.T) {
	toks, _ := lex("a \"two\nlines\" b\n/* one\ntwo */ c\n  d")
	at := map[string][2]int{}
	for _, tok := range toks {
		at[tok.text] = [2]int{tok.line, tok.col}
	}
	want := map[string][2]int{"a": {1, 1}, "\"two\nlines\"": {1, 3}, "b": {2, 8}, "c": {4, 8}, "d": {5, 3}}
	for text, pos := range want {
		if at[text] != pos {
			t.Errorf("%q at %v, want %v", text, at[text], pos)
		}
	}
}

func TestLexPairsBracketsAndLeavesStrayOnesAlone(t *testing.T) {
	toks, _ := lex("( [ { } ] ) } ( ] {")
	var to []int
	for _, tok := range toks {
		to = append(to, tok.to)
	}
	// the closing brace at 6 has no opener; the ( at 7 and { at 9 are never closed, and the ] at 8 has no [
	want := []int{5, 4, 3, 2, 1, 0, -1, -1, -1, -1}
	for i := range want {
		if to[i] != want[i] {
			t.Fatalf("pairs = %v, want %v", to, want)
		}
	}
	// a closer reaches past openers that were never closed to its own
	if toks, _ := lex("{ ( }"); toks[0].to != 2 || toks[1].to != -1 {
		t.Fatalf("got %d and %d", toks[0].to, toks[1].to)
	}
	// and the openers it passed are no longer waiting for theirs
	if toks, _ := lex("{ ( [ } ) ] { ( ) }"); toks[1].to != -1 || toks[2].to != -1 || toks[4].to != -1 || toks[5].to != -1 || toks[6].to != 9 || toks[7].to != 8 {
		t.Fatalf("tokens = %+v", toks)
	}
}

func TestLexSaysWhatShowsATextIsNotRustAsItStands(t *testing.T) {
	for src, want := range map[string]fault{
		// brackets in strings, characters, comments and lifetimes are not brackets
		"fn a() { let s = \"}\"; let c = '{'; let b = b'('; /* ] */ } // )": {},
		"fn a<'a>(x: &'a [u8]) -> Vec<(u8, [u8; 2])> { m!{ [(1)] } }":       {},
		"r#\"a \" { b\"# 'x' '\\'' \"\\\"\"":                                {},
		"":                                                                  {},
		"fn a() {\n  if x {\n}\nfn b() {}\n":                                {1, "'{' is never closed"},
		"fn a() {}\n}\nfn b() {}":                                           {2, "'}' closes nothing"},
		"fn a(\n  x: [u8; 2)\n{}":                                           {2, "'[' is never closed"},
		"fn a() {}\nfn broken( {\n":                                         {2, "'(' is never closed"},
		"fn a() {}\n\nconst S: &str = \"abc;\nfn b() {}\n":                  {3, "a string is never closed"},
		"fn a() {}\nconst S: &str = r#\"abc\";\nfn b() {}\n":                {2, "a string is never closed"},
		"fn a() {}\n/* one /* two */\nfn b() {}\n":                          {2, "a comment is never closed"},
		// the first thing wrong is the one told: what a string that never ends swallows is not counted against it
		"fn a() {\n  let s = \"abc;\n}\n": {2, "a string is never closed"},
		"fn a() { ) }\nfn b() {":          {1, "')' closes nothing"},
		// but a bracket that is wrong before the string starts is the first thing wrong
		"fn a() { ) }\nfn b() {}\nfn c() { let s = \"abc; }": {1, "')' closes nothing"},
		"fn a() { ) } const S: &str = \"abc;":                {1, "')' closes nothing"},
		"fn a(x: [u8; 2) {\n  /* never closed\n}":            {1, "'[' is never closed"},
		// the marks of a merge that left both sides in, though every bracket has its other half
		"fn a() {}\n<<<<<<< HEAD\nfn b() { 1 }\n=======\nfn b() { 2 }\n>>>>>>> theirs\nfn c() {}\n": {2, "the marks of a merge are left in it"},
		"fn a() {}\n||||||| base\nfn b() {}\n":                                                      {2, "the marks of a merge are left in it"},
		"fn a() {}\n=======":                                                                        {2, "the marks of a merge are left in it"},
		"fn a() {\n=======\n":                                                                       {1, "'{' is never closed"},
		// which are no such marks inside a string or a comment, or with fewer or more of them, or not at the start
		"const S: &str = \"\n=======\n\";\n/*\n<<<<<<< HEAD\n*/\nfn a() { let b = 1\n   ======= 2; }": {},
		"fn a() -> bool {\n1\n<<\n2\n==\n4\n}\nconst X: u8 = 1\n<<<<<<<< 2;":                          {},
		// a line for the shell at the top is no code, and an attribute of the file is, blanks and all
		"#!/usr/bin/env run-cargo-script\nfn a() {}":                {},
		"#! [cfg_attr(\n  feature = \"x\",\n  allow(dead_code)\n)]": {},
		"#![allow(dead_code)]\nfn a() { ) }":                        {2, "')' closes nothing"},
	} {
		if _, got := lex(src); got != want {
			t.Errorf("lex(%q) says %+v, want %+v", src, got, want)
		}
	}
}
