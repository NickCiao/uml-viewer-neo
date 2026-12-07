package rust

// The words that cannot end an expression, so that a && or || after one is
// not joining two: `return || x` is a closure, `in &&xs` two references.
var notOperands = map[string]bool{
	"as": true, "break": true, "const": true, "continue": true, "else": true, "for": true, "if": true, "in": true,
	"let": true, "loop": true, "match": true, "move": true, "mut": true, "ref": true, "return": true, "static": true,
	"unsafe": true, "where": true, "while": true, "async": true, "dyn": true, "yield": true,
}

// operand is whether an expression can end with t.
func operand(t token) bool {
	switch t.kind {
	case literal:
		return true
	case word:
		return !notOperands[t.text]
	}
	return t.kind == punct && (t.text == ")" || t.text == "]" || t.text == "?")
}

// counter counts the decision points in one run of tokens between brackets.
// What it has to remember is small: whether the token before could end an
// expression; whether a `match` is waiting for its arms; and whether an
// `impl ... for` header is open, whose `for` is no loop.
type counter struct {
	*source
	n                  int
	operand            bool
	matching, inHeader bool
}

// branches counts the decision points from lo to hi, brackets inside
// included: each if, loop, match arm after the first, `else` of a let, &&
// and ||, and ?.
func (s *source) branches(lo, hi int) int {
	c := &counter{source: s}
	for i := lo; i < hi; i++ {
		if to := s.group(i); to >= 0 {
			c.block(i, to)
			i = to
			continue
		}
		c.token(i)
	}
	return c.n
}

// block counts what is inside the brackets from i to to. Braces end an
// impl's header, and are a waiting match's arms when they hold any: braces
// before those are part of what is matched, as in `match unsafe { f() } {`.
func (c *counter) block(i, to int) {
	c.n += c.branches(i+1, to)
	c.operand = !c.is(i, "{")
	if c.operand {
		return
	}
	c.inHeader = false
	if arms := c.arms(i+1, to); c.matching && arms > 0 {
		c.n, c.matching = c.n+arms-1, false
	}
}

// arms counts the arms of a match from lo to hi. Each after the first is a
// decision, since the arms between them cover every case.
func (s *source) arms(lo, hi int) int {
	n := 0
	for i := lo; i < hi; i = s.after(i) {
		if s.is(i, "=>") {
			n++
		}
	}
	return n
}

// What each word or mark that matters does to the count, and to what the
// counter remembers.
var onMark = map[string]func(c *counter, i int){
	"if": (*counter).add, "while": (*counter).add, "loop": (*counter).add, "for": (*counter).onFor,
	"match": (*counter).onMatch, "impl": (*counter).onImpl, "else": (*counter).onElse,
	"&&": (*counter).onJoin, "||": (*counter).onJoin, "?": (*counter).onQuestion,
}

func (c *counter) token(i int) {
	t := c.toks[i]
	if do := onMark[t.text]; do != nil {
		do(c, i)
	}
	c.operand = operand(t)
}

func (c *counter) add(int) { c.n++ }

// A for is a loop unless it is the `for` of `impl A for B` or `for<'a>`.
func (c *counter) onFor(i int) {
	if !c.inHeader && !c.is(i+1, "<") {
		c.n++
	}
}

func (c *counter) onMatch(int) { c.matching = true }

func (c *counter) onImpl(int) { c.inHeader = true }

// An else after a closing brace is an if's own. Any other is the else of a
// let, whose value cannot end with a brace.
func (c *counter) onElse(i int) {
	if !c.is(i-1, "}") {
		c.n++
	}
}

// && and || are branches between two values, not in front of one.
func (c *counter) onJoin(int) {
	if c.operand {
		c.n++
	}
}

// ? leaves the function early, except in the bound ?Sized.
func (c *counter) onQuestion(i int) {
	if c.word(i+1) != "Sized" {
		c.n++
	}
}
