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
		if got := spell(lex(src)); got != want {
			t.Errorf("lex(%q)\n got %s\nwant %s", src, got, want)
		}
	}
}

func TestLexCountsLinesAndColumnsThroughStringsAndComments(t *testing.T) {
	toks := lex("a \"two\nlines\" b\n/* one\ntwo */ c\n  d")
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
	toks := lex("( [ { } ] ) } ( ] {")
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
	if toks := lex("{ ( }"); toks[0].to != 2 || toks[1].to != -1 {
		t.Fatalf("got %d and %d", toks[0].to, toks[1].to)
	}
	// and the openers it passed are no longer waiting for theirs
	if toks := lex("{ ( [ } ) ] { ( ) }"); toks[1].to != -1 || toks[2].to != -1 || toks[4].to != -1 || toks[5].to != -1 || toks[6].to != 9 || toks[7].to != 8 {
		t.Fatalf("tokens = %+v", toks)
	}
}
