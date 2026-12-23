// Upstream: lib/gitlab/ci/build/rules/rule/clause.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/regexp_matcher.rb

// Package onigmo matches a path with a Ruby regular expression, for the
// patterns on which Ruby's engine (Onigmo) and Go's agree: `changes:regexp`
// and `exists:regexp`, which GitLab runs on Regexp and not on RE2.
//
// The patterns are those of a closed list (design D8 of the simulation):
// literal characters and escaped punctuation, `.`, `\d` and `\w` (ASCII in
// both), bracket classes of literals, ranges, `\d` and `\w`, `( )`, `(?: )`,
// `|`, `^` and `$` (line anchors in Ruby), `\A`, `\z`, and at most one
// quantifier per item among `*`, `+`, `?`, `{n}`, `{n,}`, `{n,m}` and the lazy
// forms of the ones that vary, on an item that holds no quantifier. What GitLab
// refuses on the text alone, before Ruby compiles it, is an *InvalidError with
// its message; everything else is an *UnsupportedError. testdata/recorded-<ruby>.json
// holds what the Rubies of the profile answer; TestRecorded compares.
//
// GitLab also stops a match after 50 ms and a clause after 2 s, and fails the
// rule. Go has no such limit, so a match that could take Ruby that long is not
// answered either: see cost.
package onigmo

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxRepeat is the largest bound of `{n}`, `{n,}` and `{n,m}` accepted.
const maxRepeat = 100

// UnsupportedError is a construct outside the list.
type UnsupportedError struct {
	// Construct names it.
	Construct string
	// Offset is its byte offset in the pattern.
	Offset int
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("%s (offset %d)", e.Construct, e.Offset)
}

// InvalidError is a pattern GitLab refuses: the RegexpError of
// Clause.compile_regexp.
type InvalidError struct{ Message string }

func (e *InvalidError) Error() string { return e.Message }

var (
	// subroutineCall is SUBROUTINE_CALL: `\g` whose backslash is not escaped.
	subroutineCall = regexp.MustCompile(`(?:^|[^\\])(?:\\\\)*\\g`)
	// repeatBound is REPEAT_BOUND, with the backslashes before the brace: Ruby
	// matches where they are even in number (Go has no look-behind). `\v` is a
	// space in Ruby's `\s` only.
	repeatBound = regexp.MustCompile(`(\\*)\{[\s\v]*(\d+)[\s\v]*(?:,[\s\v]*(\d+)?[\s\v]*)?\}`)
)

// refused is what compile_regexp raises before it compiles: it scans the text
// of the pattern, so a repeat in a character class counts.
func refused(pattern string) error {
	if subroutineCall.MatchString(pattern) {
		return &InvalidError{Message: `uses a subroutine call (\g), which is not allowed`}
	}
	for _, m := range repeatBound.FindAllStringSubmatch(pattern, -1) {
		if len(m[1])%2 != 0 {
			continue
		}
		for _, bound := range m[2:] {
			if n := strings.TrimLeft(bound, "0"); len(n) > 4 || len(n) == 4 && n > "1000" { // REPEAT_MAX
				return &InvalidError{Message: fmt.Sprintf("repeats %s times, over the 1000 limit: /%s/", bound, pattern)}
			}
		}
	}
	return nil
}

// Regexp is a pattern both engines read alike.
type Regexp struct {
	re   *regexp.Regexp
	cost cost
}

// Compile parses pattern. Its error is an *InvalidError when GitLab certainly
// refuses the pattern, an *UnsupportedError otherwise; whatever it accepts, Ruby
// and Clause.compile_regexp accept too.
func Compile(pattern string) (*Regexp, error) {
	p := parser{src: pattern}
	if !utf8.ValidString(pattern) {
		return nil, p.fail("invalid UTF-8")
	}
	if err := refused(pattern); err != nil {
		return nil, err
	}
	c, err := p.alternation()
	if err == nil && p.pos < len(p.src) {
		err = p.fail("an unmatched `)`")
	}
	if err != nil {
		return nil, err
	}
	re, cerr := regexp.Compile("(?m:" + pattern + ")")
	if cerr != nil { // Go's own limits on the size of a program
		return nil, &UnsupportedError{Construct: "a pattern Go does not compile"}
	}
	return &Regexp{re: re, cost: c}, nil
}

// MatchAny returns the indexes of the paths the pattern matches, nil and false
// when Ruby could answer otherwise: a path that is not UTF-8 or ends in a
// newline (where Ruby's `^` does not match), or a match GitLab could stop.
func (r *Regexp) MatchAny(paths []string) ([]int, bool) {
	var out []int
	total := 0.0
	for i, s := range paths {
		ns := r.cost.nanoseconds(s)
		total += ns
		if !utf8.ValidString(s) || strings.HasSuffix(s, "\n") || ns > maxMatch || total > maxTotal {
			return nil, false
		}
		if r.re.MatchString(s) {
			out = append(out, i)
		}
	}
	return out, true
}

// cost bounds the work of a backtracking match. Ruby remembers the positions
// it already failed at, which makes the work linear in branches, but not
// around a repeat whose count varies (`{n,}`, `{n,m}`), where it can try every
// way to match.
type cost struct {
	// size is the number of characters the program tests, repeats unrolled.
	size float64
	// branches is the number of choices in the program, repeats unrolled.
	branches float64
	// ways and stars bound the ways to match n characters: ways * n^stars.
	ways, stars float64
	// varies is set by a repeat whose count varies.
	varies bool
	// quantified is set by any quantifier.
	quantified bool
	// anchored is set when a match starts at the start of a line only.
	anchored bool
}

// The estimates, in nanoseconds, are above what Ruby 3.3.14 and 3.4.13 took
// on random patterns made to backtrack; the limits are half of GitLab's.
const (
	perBranch = 150
	perWay    = 20
	perChar   = 4
	maxMatch  = 25e6
	maxTotal  = 1e9
)

func (c cost) nanoseconds(path string) float64 {
	n := float64(len(path) + 1)
	if !c.varies {
		return (c.branches + 1) * n * (perBranch + perChar*c.size)
	}
	starts := n
	if c.anchored {
		starts = float64(strings.Count(path, "\n") + 1)
	}
	return starts * c.ways * math.Pow(n, c.stars) * (perWay + perChar*c.size)
}

// repeat is the cost of an item matched min to max times; max < 0 is no limit.
func (c cost) repeat(minimum, maximum int) cost {
	out := cost{quantified: true, size: c.size * float64(max(minimum, maximum, 1))}
	switch {
	case maximum < 0:
		out.branches = float64(minimum+1) * (c.branches + 1)
		out.ways, out.stars = 1, 1
		if c.ways > 1 {
			out.ways = math.Inf(1)
		}
	case minimum == maximum:
		out.branches = float64(maximum) * c.branches
		out.ways = math.Pow(c.ways, float64(maximum))
	default:
		out.branches = float64(maximum) * (c.branches + 1)
		out.ways = float64(maximum-minimum+1) * math.Pow(c.ways, float64(maximum))
	}
	return out
}

// parser is a recursive descent over the list of the package comment.
type parser struct {
	src string
	pos int
}

func (p *parser) fail(construct string) error {
	return &UnsupportedError{Construct: construct, Offset: p.pos}
}

func (p *parser) rest() string { return p.src[p.pos:] }

func (p *parser) alternation() (cost, error) {
	var out cost
	for branch := 0; ; branch++ {
		c, err := p.sequence()
		if err != nil {
			return out, err
		}
		if branch > 0 {
			out.branches++
		}
		out.size += c.size
		out.branches += c.branches
		out.ways += c.ways
		out.stars = max(out.stars, c.stars)
		out.varies = out.varies || c.varies
		out.quantified = out.quantified || c.quantified
		out.anchored = c.anchored && branch == 0
		if !strings.HasPrefix(p.rest(), "|") {
			return out, nil
		}
		p.pos++
	}
}

func (p *parser) sequence() (cost, error) {
	out := cost{ways: 1}
	from := p.pos
	for p.pos < len(p.src) && p.src[p.pos] != '|' && p.src[p.pos] != ')' {
		start := p.pos
		c, anchor, err := p.item()
		if err != nil {
			return out, err
		}
		item := p.src[start:p.pos]
		if c, err = p.quantifier(c, item, anchor); err != nil {
			return out, err
		}
		out.anchored = out.anchored || start == from && anchor && item != "$"
		out.size += c.size
		out.branches += c.branches
		out.ways *= c.ways
		out.stars += c.stars
		out.varies = out.varies || c.varies
		out.quantified = out.quantified || c.quantified
	}
	return out, nil
}

// item is one atom: a group, a class, an escape, an anchor or a character.
func (p *parser) item() (c cost, anchor bool, err error) {
	c = cost{ways: 1, size: 1}
	switch b := p.src[p.pos]; b {
	case '(':
		c, err = p.group()
		return c, false, err
	case '[':
		return c, false, p.class()
	case '\\':
		anchor, err = p.escape()
		return c, anchor, err
	case '^', '$':
		p.pos++
		return c, true, nil
	case '*', '+', '?':
		return c, false, p.fail("a quantifier `" + string(b) + "` with nothing to repeat")
	case '{':
		// `${DIR}`, before GitLab expands it: a brace that opens no repeat.
		if !strings.HasPrefix(p.rest()[1:], "_") && !letter(p.rest()[1:]) {
			return c, false, p.fail("a `{` that is not a repeat")
		}
	}
	return c, false, p.char()
}

// char is a literal character.
func (p *parser) char() error {
	r, n := utf8.DecodeRuneInString(p.rest())
	if r < 0x20 || r == 0x7f {
		return p.fail("a control character")
	}
	p.pos += n
	return nil
}

func letter(s string) bool {
	return s != "" && (s[0]|0x20 >= 'a' && s[0]|0x20 <= 'z')
}

func (p *parser) group() (cost, error) {
	if s := p.rest(); strings.HasPrefix(s, "(?") && !strings.HasPrefix(s, "(?:") {
		name := "the group `(?`"
		for _, g := range []struct{ open, name string }{
			{"(?=", "a look-ahead `(?=`"},
			{"(?!", "a look-ahead `(?!`"},
			{"(?<=", "a look-behind `(?<=`"},
			{"(?<!", "a look-behind `(?<!`"},
			{"(?>", "an atomic group `(?>`"},
			{"(?#", "a comment `(?#`"},
			{"(?~", "an absence operator `(?~`"},
			{"(?(", "a conditional `(?(`"},
			{"(?<", "a named group `(?<`"},
			{"(?'", "a named group `(?'`"},
		} {
			if strings.HasPrefix(s, g.open) {
				name = g.name
				break
			}
		}
		if len(s) > 2 && (s[2] == '-' || letter(s[2:])) {
			name = "inline flags `(?" + s[2:3] + "`"
		}
		return cost{}, p.fail(name)
	}
	open := p.pos
	p.pos++
	if strings.HasPrefix(p.rest(), "?:") {
		p.pos += 2
	}
	c, err := p.alternation()
	if err != nil {
		return c, err
	}
	if p.pos == len(p.src) {
		p.pos = open
		return c, p.fail("an unclosed `(`")
	}
	p.pos++
	return c, nil
}

// escape is `\` outside a class; anchor is set for `\A` and `\z`.
func (p *parser) escape() (anchor bool, err error) {
	s := p.rest()
	if len(s) > 1 {
		switch s[1] {
		case 'd', 'w':
			p.pos += 2
			return false, nil
		case 'A', 'z':
			p.pos += 2
			return true, nil
		}
	}
	return false, p.punctuation()
}

// punctuation is an escaped ASCII punctuation character.
func (p *parser) punctuation() error {
	s := p.rest()
	if len(s) == 1 {
		return p.fail("a trailing `\\`")
	}
	if s[1] <= ' ' || s[1] >= 0x7f || letter(s[1:]) || s[1] >= '0' && s[1] <= '9' {
		r, _ := utf8.DecodeRuneInString(s[1:])
		name := "the escape `\\" + string(r) + "`"
		switch {
		case r >= '1' && r <= '9' || r == 'k':
			name = "a back-reference `\\" + string(r) + "`"
		case r == 'p' || r == 'P':
			name = "a character property `\\" + string(r) + "`"
		case r < ' ' || r == 0x7f:
			name = "an escaped control character"
		}
		return p.fail(name)
	}
	p.pos += 2
	return nil
}

// class is a bracket expression of characters, ranges, `\d` and `\w`.
func (p *parser) class() error {
	open := p.pos
	p.pos++
	if strings.HasPrefix(p.rest(), "^") {
		p.pos++
	}
	for first := true; ; first = false {
		s := p.rest()
		switch {
		case s == "":
			p.pos = open
			return p.fail("an unclosed `[`")
		case s[0] == ']' && first:
			return p.fail("a `]` first in a character class")
		case s[0] == ']':
			p.pos++
			return nil
		case s[0] == '[':
			return p.fail("a class in a character class")
		case strings.HasPrefix(s, "&&"):
			return p.fail("a class intersection `&&`")
		case s[0] == '-' && !first && !strings.HasPrefix(s, "-]"):
			return p.fail("a `-` in the middle of a character class")
		case strings.HasPrefix(s, `\d`), strings.HasPrefix(s, `\w`):
			p.pos += 2
			continue
		}
		low, err := p.classChar()
		if err != nil {
			return err
		}
		if s = p.rest(); s == "" || s[0] != '-' || strings.HasPrefix(s, "-]") || low == '-' {
			continue
		}
		p.pos++
		if s = p.rest(); s == "" || s[0] == '[' || s[0] == '-' {
			return p.fail("a range without an end")
		}
		at := p.pos
		high, err := p.classChar()
		if err != nil {
			return err
		}
		if high < low {
			p.pos = at
			return p.fail("a range whose end is before its start")
		}
	}
}

func (p *parser) classChar() (rune, error) {
	at := p.pos
	if p.src[p.pos] == '\\' {
		if err := p.punctuation(); err != nil {
			return 0, err
		}
		return rune(p.src[at+1]), nil
	}
	r, _ := utf8.DecodeRuneInString(p.rest())
	return r, p.char()
}

// quantifier reads the quantifier after an item, if there is one, and the cost
// of the item repeated.
func (p *parser) quantifier(c cost, item string, anchor bool) (cost, error) {
	s := p.rest()
	if s == "" || !strings.ContainsRune("*+?{", rune(s[0])) || s[0] == '{' && (strings.HasPrefix(s, "{_") || letter(s[1:])) {
		return c, nil
	}
	if anchor {
		return c, p.fail("a quantifier on the anchor `" + item + "`")
	}
	if c.quantified {
		return c, p.fail("a quantifier on a group that holds one")
	}
	minimum, maximum := 0, -1
	n := 1
	switch s[0] {
	case '+':
		minimum = 1
	case '?':
		maximum = 1
	case '{':
		end := strings.IndexByte(s, '}')
		if end < 0 {
			return c, p.fail("a `{` that is not a repeat")
		}
		lower, upper, comma := strings.Cut(s[1:end], ",")
		var ok bool
		if minimum, ok = bound(lower); !ok {
			return c, p.fail("the repeat `" + s[:end+1] + "`")
		}
		switch {
		case !comma:
			maximum = minimum
		case upper != "":
			if maximum, ok = bound(upper); !ok || maximum < minimum {
				return c, p.fail("the repeat `" + s[:end+1] + "`")
			}
		}
		n = end + 1
	}
	c = c.repeat(minimum, maximum)
	c.varies = s[0] == '{' && minimum != maximum
	p.pos += n
	if s = p.rest(); strings.HasPrefix(s, "?") {
		if minimum == maximum {
			// In Ruby `a{2}?` is an optional `a{2}`, in Go a lazy one.
			return c, p.fail("a `?` after `{n}`")
		}
		p.pos++
		s = p.rest()
	} else if strings.HasPrefix(s, "+") {
		return c, p.fail("a possessive or stacked quantifier")
	}
	if s != "" && (strings.ContainsRune("*+?", rune(s[0])) || s[0] == '{' && !strings.HasPrefix(s, "{_") && !letter(s[1:])) {
		return c, p.fail("a stacked quantifier")
	}
	return c, nil
}

// bound is a repeat's bound: at most three digits, and at most maxRepeat. With
// a leading zero, Go reads the whole repeat as literal characters.
func bound(s string) (int, bool) {
	if len(s) == 0 || len(s) > 3 || strings.Trim(s, "0123456789") != "" || len(s) > 1 && s[0] == '0' {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil && n <= maxRepeat
}
