// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexer.rb
// Upstream: gems/gitlab-ci-config/lib/gitlab/ci/pipeline/expression/lexeme/base.rb

package expr

import (
	"fmt"
	"regexp"
	"unicode/utf8"
)

// class is a lexeme's type (Lexeme::*.type).
type class uint8

const (
	classValue class = iota
	classLogical
	classUnary
	classOpen
	classClose
)

// lexeme is one Lexeme class: its PATTERN, anchored as StringScanner#scan
// anchors it, its type and its precedence (lower binds tighter).
type lexeme struct {
	name  string
	re    *regexp.Regexp
	class class
	prec  int
}

// space is Ruby's \s: unlike Go's, it holds \v.
const space = `[ \t\n\v\f\r]`

// lexemes is Lexer::LEXEMES, in order: the first that matches wins, which is
// not the longest match. Ruby's \w is ASCII, as Go's is; its \b is not, but no
// lexeme starts with the letter that makes the difference.
var lexemes = []*lexeme{
	{"parenthesis_open", regexp.MustCompile(`\A\(`), classOpen, 901},
	{"parenthesis_close", regexp.MustCompile(`\A\)`), classClose, 900},
	{"input", regexp.MustCompile(`\A\$\[\[` + space + `*inputs\.([\w-]+)` + space + `*\]\]`), classValue, 0},
	{"variable", regexp.MustCompile(`\A\$(\w+)`), classValue, 0},
	{"string", regexp.MustCompile(`\A(?:"(.*?)"|'(.*?)')`), classValue, 0},
	{"pattern", regexp.MustCompile(`\A/(?:(?:[^/]|\\/)+[^\\]|[^/\\])/[ismU]*`), classValue, 0},
	{"null", regexp.MustCompile(`\Anull`), classValue, 0},
	{"boolean", regexp.MustCompile(`\A\b(?:true|false)\b`), classValue, 0},
	{"equals", regexp.MustCompile(`\A==`), classLogical, 10},
	{"matches", regexp.MustCompile(`\A=~`), classLogical, 10},
	{"not_equals", regexp.MustCompile(`\A!=`), classLogical, 10},
	{"not_matches", regexp.MustCompile(`\A!~`), classLogical, 10},
	{"and", regexp.MustCompile(`\A&&`), classLogical, 11},
	{"or", regexp.MustCompile(`\A\|\|`), classLogical, 12},
	{"not", regexp.MustCompile(`\A!`), classUnary, 1},
}

var skipSpace = regexp.MustCompile(`\A` + space + `+`)

// maxTokens is Lexer::MAX_TOKENS. The loop scans at most that many tokens and
// then fails, so 99 tokens lex and 100 do not.
const maxTokens = 100

// token is one scanned lexeme: its text and where it starts.
type token struct {
	lx    *lexeme
	text  string
	group string // the name of a variable or input, the body of a string
	off   int
}

// consume is Lexeme::Base.consume?: whether lx pops top off the operator
// stack.
func (lx *lexeme) consume(top *token) bool {
	return top != nil && lx.prec >= top.lx.prec
}

// tokenize is Lexer#tokenize.
func tokenize(src string) ([]token, error) {
	if i := invalidUTF8(src); i >= 0 {
		// StringScanner raises ArgumentError on a broken string.
		return nil, &UnsupportedError{Construct: "a statement that is not valid UTF-8", Offset: i}
	}
	var toks []token
	pos := 0
	for range maxTokens {
		pos += len(skipSpace.FindString(src[pos:]))
		if pos == len(src) {
			return toks, nil
		}
		found := false
		for _, lx := range lexemes {
			m := lx.re.FindStringSubmatchIndex(src[pos:])
			if m == nil {
				continue
			}
			t := token{lx: lx, text: src[pos : pos+m[1]], off: pos}
			for g := 2; g+1 < len(m); g += 2 {
				if m[g] >= 0 {
					t.group = src[pos+m[g] : pos+m[g+1]]
				}
			}
			toks = append(toks, t)
			pos += m[1]
			found = true
			break
		}
		if !found {
			return nil, &SyntaxError{Msg: "Unknown lexeme found!"}
		}
	}
	return nil, &SyntaxError{Msg: "Too many tokens!"}
}

// invalidUTF8 is the offset of the first byte of s that is not valid UTF-8,
// or -1.
func invalidUTF8(s string) int {
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			return i
		}
		i += n
	}
	return -1
}

// SyntaxError is an Expression::ExpressionError raised while lexing or
// parsing: GitLab treats the statement as invalid ("Invalid expression
// syntax") and its value as false. Msg is GitLab's message.
type SyntaxError struct{ Msg string }

func (e *SyntaxError) Error() string { return e.Msg }

// UnsupportedError is a construct whose behaviour the tool does not reproduce:
// a regular expression whose RE2 verdict it cannot decide, an operation that
// raises a non-expression error in Ruby (NoMethodError, ArgumentError), or a
// value whose Ruby form is not deterministic. The caller reports it as not
// checked (a TOOL diagnostic); it is never a guess at GitLab's answer.
type UnsupportedError struct {
	Construct string // what is not reproduced
	Offset    int    // byte offset in the statement of the token it was met at
}

func (e *UnsupportedError) Error() string {
	return fmt.Sprintf("expression construct not supported at offset %d: %s", e.Offset, e.Construct)
}
