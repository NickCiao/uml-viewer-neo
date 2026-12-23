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

// fault is what shows that a text is not Rust as it stands: a bracket with
// no other half, a string or comment that never ends, or the marks a merge
// leaves. It is on line, and line 0 means there is none. What is read past
// one is a guess: the rest of the file may be inside it.
type fault struct {
	line int
	why  string
}

// first is whichever of f and g is on the earlier line, and f when they
// are on the same one.
func (f fault) first(g fault) fault {
	if g.line > 0 && (f.line == 0 || g.line < f.line) {
		return g
	}
	return f
}

// lexer walks Rust source text a byte at a time. fault is the first thing
// it found that brackets do not show: a string or comment that never ends,
// or the mark of a merge. cut is whether the text ended inside a string or
// comment, which then took the rest of it.
type lexer struct {
	src       string
	at        int
	line, col int
	out       []token
	fault     fault
	cut       bool
}

// lex cuts src into tokens, leaving out comments and white space, and pairs
// up its brackets. It returns the fault nearest the top of src as well. A
// bracket comes before a string or comment on its line that never ends.
func lex(src string) ([]token, fault) {
	l := &lexer{src: src, line: 1, col: 1}
	if shebang(src) {
		l.through(notNewline)
	}
	for l.at < len(l.src) {
		l.next()
	}
	return l.out, pair(l.out, l.cut).first(l.fault)
}

// shebang is whether src starts with a line for the shell and not with an
// attribute of the whole file, which may have blanks after its #!.
func shebang(src string) bool {
	return strings.HasPrefix(src, "#!") && !strings.HasPrefix(strings.TrimLeft(src[2:], " \t\r\n"), "[")
}

func notNewline(c byte) bool { return c != '\n' }

// unended notes that what started on line never ends, unless it does.
func (l *lexer) unended(ended bool, line int, what string) {
	if !ended {
		l.fault, l.cut = l.fault.first(fault{line, what + " is never closed"}), true
	}
}

// merging is whether rest, which starts a line, starts with a mark that a
// merge leaves where it could not settle: seven of <, |, = or >, and then
// a blank or the end of the line. No Rust has that.
func merging(rest string) bool {
	if len(rest) < 7 || !strings.Contains("<|=>", rest[:1]) || strings.Trim(rest[:7], rest[:1]) != "" {
		return false
	}
	return len(rest) == 7 || isSpace(rest[7])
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
	case col == 1 && merging(l.rest()):
		l.fault = l.fault.first(fault{line, "the marks of a merge are left in it"})
		l.through(notNewline)
	case strings.HasPrefix(l.rest(), "//"):
		l.through(notNewline)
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
	line := l.line
	l.unended(l.commentEnds(), line, "a comment")
}

// commentEnds passes over a block comment and says whether it ends.
func (l *lexer) commentEnds() bool {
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
				return true
			}
		default:
			l.step(1)
		}
	}
	return false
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
		line := l.line
		l.step(len(p) + hashes + 1)
		if strings.HasSuffix(p, "r") {
			l.unended(l.rawString(hashes), line, "a string")
		} else {
			l.unended(l.plainString(), line, "a string")
		}
		return true
	}
	return false
}

// plainString reads to the closing quote, minding escapes, and says
// whether there is one.
func (l *lexer) plainString() bool {
	for l.at < len(l.src) && l.src[l.at] != '"' {
		if l.src[l.at] == '\\' {
			l.step(1)
		}
		l.step(1)
	}
	closed := l.at < len(l.src)
	l.step(1)
	return closed
}

// rawString reads to a quote followed by as many hashes as opened it, and
// says whether there is one.
func (l *lexer) rawString(hashes int) bool {
	end := `"` + strings.Repeat("#", hashes)
	if i := strings.Index(l.rest(), end); i >= 0 {
		l.step(i + len(end))
		return true
	}
	l.step(len(l.rest()))
	return false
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

// pairing is the brackets still open as pair goes through the tokens, how
// many of each kind, and the bracket nearest the top with no other half.
type pairing struct {
	toks    []token
	open    []int
	waiting map[string]int
	first   fault
}

// alone notes that the bracket at i has no other half.
func (p *pairing) alone(i int, why string) {
	p.first = p.first.first(fault{p.toks[i].line, "'" + p.toks[i].text + "' " + why})
}

// close points the closing bracket at i and the nearest opener of its kind
// at each other. The openers it passes on the way are never closed.
func (p *pairing) close(i int, opener string) {
	if p.waiting[opener] == 0 {
		p.alone(i, "closes nothing")
		return
	}
	j := len(p.open) - 1
	for ; p.toks[p.open[j]].text != opener; j-- {
		p.waiting[p.toks[p.open[j]].text]--
		p.alone(p.open[j], "is never closed")
	}
	p.toks[p.open[j]].to, p.toks[i].to = i, p.open[j]
	p.open, p.waiting[opener] = p.open[:j], p.waiting[opener]-1
}

// pair points each bracket at its other half. A closing bracket with no
// opener, or the wrong one, is left alone, as is an opener never closed:
// code that does not compile should still scan. The one nearest the top is
// returned as a fault, for there is none in Rust that compiles, not even
// in what a macro is given. In a text that was cut, a bracket still open
// at the end is no fault of its own: what closes it may be in what was
// cut off.
func pair(toks []token, cut bool) fault {
	p := &pairing{toks: toks, waiting: map[string]int{}}
	for i, t := range toks {
		opener, closer := closes[t.text]
		switch {
		case t.kind != punct:
		case closer:
			p.close(i, opener)
		case t.text == "(" || t.text == "[" || t.text == "{":
			p.open, p.waiting[t.text] = append(p.open, i), p.waiting[t.text]+1
		}
	}
	if len(p.open) > 0 && !cut {
		p.alone(p.open[0], "is never closed")
	}
	return p.first
}
