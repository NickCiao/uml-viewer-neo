package rust

import (
	"strings"
	"unicode/utf8"
)

// What a token is.
const (
	word    = iota // a name or a keyword
	label          // a lifetime or a loop label: 'a
	literal        // a string, a character or a number
	punct          // anything else, one mark or a few that read as one
)

// token is one piece of Rust source. to is where its other half is, for a
// bracket that has one, and -1 otherwise.
type token struct {
	kind      int
	text      string
	line, col int
	to        int
}

// lexer walks Rust source text a byte at a time.
type lexer struct {
	src       string
	at        int
	line, col int
	out       []token
}

// lex cuts src into tokens, leaving out comments and white space, and pairs
// up its brackets.
func lex(src string) []token {
	l := &lexer{src: src, line: 1, col: 1}
	if strings.HasPrefix(src, "#!") && !strings.HasPrefix(src, "#![") {
		l.through(func(c byte) bool { return c != '\n' })
	}
	for l.at < len(l.src) {
		l.next()
	}
	pair(l.out)
	return l.out
}

// step moves on n bytes, keeping count of lines and columns.
func (l *lexer) step(n int) {
	for ; n > 0 && l.at < len(l.src); n-- {
		if l.src[l.at] == '\n' {
			l.line, l.col = l.line+1, 0
		}
		l.at, l.col = l.at+1, l.col+1
	}
}

// through moves on while the byte it is at passes.
func (l *lexer) through(pass func(byte) bool) {
	for l.at < len(l.src) && pass(l.src[l.at]) {
		l.step(1)
	}
}

func (l *lexer) peek(ahead int) byte {
	if l.at+ahead < len(l.src) {
		return l.src[l.at+ahead]
	}
	return 0
}

func (l *lexer) rest() string { return l.src[l.at:] }

// emit records a token that started at the byte from, on line and col.
func (l *lexer) emit(kind, from, line, col int) {
	l.out = append(l.out, token{kind: kind, text: l.src[from:l.at], line: line, col: col, to: -1})
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' || c == '\n' || c == '\r' }

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// nameByte is whether c can be part of a name. Every byte of a character
// outside ASCII counts: Rust's marks are all ASCII.
func nameByte(c byte) bool {
	return c == '_' || isDigit(c) || isLetter(c) || c >= utf8.RuneSelf
}

// next reads one token, or passes over one comment or run of white space.
func (l *lexer) next() {
	c, from, line, col := l.src[l.at], l.at, l.line, l.col
	switch {
	case isSpace(c):
		l.through(isSpace)
	case strings.HasPrefix(l.rest(), "//"):
		l.through(func(c byte) bool { return c != '\n' })
	case strings.HasPrefix(l.rest(), "/*"):
		l.comment()
	case l.quoted():
		l.emit(literal, from, line, col)
	case c == '\'':
		l.emit(l.tick(), from, line, col)
	case isDigit(c):
		l.number()
		l.emit(literal, from, line, col)
	case nameByte(c):
		l.name(from, line, col)
	default:
		l.step(len(mark(l.rest())))
		l.emit(punct, from, line, col)
	}
}

// comment passes over a block comment, which can hold others.
func (l *lexer) comment() {
	depth := 0
	for l.at < len(l.src) {
		switch {
		case strings.HasPrefix(l.rest(), "/*"):
			depth++
			l.step(2)
		case strings.HasPrefix(l.rest(), "*/"):
			depth--
			l.step(2)
			if depth == 0 {
				return
			}
		default:
			l.step(1)
		}
	}
}

// The letters that can stand before a string's opening quote.
var stringPrefixes = []string{"br", "cr", "b", "c", "r", ""}

// quoted reads a string of any kind (plain, byte, C or raw) if one starts
// here, and says whether it did.
func (l *lexer) quoted() bool {
	for _, p := range stringPrefixes {
		if !strings.HasPrefix(l.rest(), p) {
			continue
		}
		after := l.rest()[len(p):]
		hashes := 0
		if strings.HasSuffix(p, "r") {
			hashes = len(after) - len(strings.TrimLeft(after, "#"))
		}
		if !strings.HasPrefix(after[hashes:], `"`) {
			continue
		}
		l.step(len(p) + hashes + 1)
		if strings.HasSuffix(p, "r") {
			l.rawString(hashes)
		} else {
			l.plainString()
		}
		return true
	}
	return false
}

// plainString reads to the closing quote, minding escapes.
func (l *lexer) plainString() {
	for l.at < len(l.src) && l.src[l.at] != '"' {
		if l.src[l.at] == '\\' {
			l.step(1)
		}
		l.step(1)
	}
	l.step(1)
}

// rawString reads to a quote followed by as many hashes as opened it.
func (l *lexer) rawString(hashes int) {
	end := `"` + strings.Repeat("#", hashes)
	if i := strings.Index(l.rest(), end); i >= 0 {
		l.step(i + len(end))
		return
	}
	l.step(len(l.rest()))
}

// tick reads what a single quote starts: a character like 'x' or '\n', or
// else a lifetime or label like 'a.
func (l *lexer) tick() int {
	if l.peek(1) == '\\' {
		l.step(2) // the quote and the backslash
		l.step(1) // what is escaped, which may be a quote
		l.through(func(c byte) bool { return c != '\'' && c != '\n' })
		l.step(1)
		return literal
	}
	_, size := utf8.DecodeRuneInString(l.src[l.at+1:])
	if l.peek(1+size) == '\'' {
		l.step(size + 2)
		return literal
	}
	l.step(1)
	l.through(nameByte)
	return label
}

// number reads a number with whatever suffix it has. A dot belongs to it
// only before a digit, so 1..2 and 1.max(2) are left alone.
func (l *lexer) number() {
	l.through(nameByte)
	if l.peek(0) == '.' && isDigit(l.peek(1)) {
		l.step(1)
		l.through(nameByte)
	}
}

// name reads a name or keyword. A raw name keeps its mark, so that r#match
// is never read as the keyword. b'x' is a byte, not the name b.
func (l *lexer) name(from, line, col int) {
	if l.src[l.at] == 'b' && l.peek(1) == '\'' {
		l.step(1)
		l.tick()
		l.emit(literal, from, line, col)
		return
	}
	if strings.HasPrefix(l.rest(), "r#") && nameByte(l.peek(2)) {
		l.step(2)
	}
	l.through(nameByte)
	l.emit(word, from, line, col)
}

// The marks of more than one character that the scanner reads as one.
var marks = []string{"..=", "...", "::", "->", "=>", "&&", "||", ".."}

// mark is the punctuation at the start of s.
func mark(s string) string {
	for _, m := range marks {
		if strings.HasPrefix(s, m) {
			return m
		}
	}
	return s[:1]
}

var closes = map[string]string{")": "(", "]": "[", "}": "{"}

// pair points each bracket at its other half. A closing bracket with no
// opener, or the wrong one, is left alone, as is an opener never closed:
// code that does not compile should still scan.
func pair(toks []token) {
	var open []int
	waiting := map[string]int{}
	for i, t := range toks {
		if t.kind != punct {
			continue
		}
		if t.text == "(" || t.text == "[" || t.text == "{" {
			open, waiting[t.text] = append(open, i), waiting[t.text]+1
			continue
		}
		opener := closes[t.text]
		if waiting[opener] == 0 {
			continue
		}
		j := len(open) - 1
		for ; toks[open[j]].text != opener; j-- {
			waiting[toks[open[j]].text]--
		}
		toks[open[j]].to, toks[i].to = i, open[j]
		open, waiting[opener] = open[:j], waiting[opener]-1
	}
}
