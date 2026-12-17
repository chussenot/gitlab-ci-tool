// Package inspect reproduces Ruby 3.4's #inspect for the values a tree.Node
// holds, byte for byte, so that GitLab messages built with `x.inspect` (for
// example `!reference [".a", "b"] could not be found`) can be rebuilt exactly.
//
// It assumes Encoding.default_external is UTF-8, as on a GitLab server: under
// another external encoding Ruby escapes every non-ASCII character as \uXXXX.
// The printable-character test uses Go's unicode tables; it was checked
// against Ruby 3.4.13 over every code point with Go's Unicode 15.0.0 tables.
//
// It is layer L0 (rubycompat/*): it imports tree and the standard library.
package inspect

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Value returns n.inspect as Ruby 3.4 writes it: nil, true, 1, 1.0e+16, "s",
// :sym, [1, "a"], {a: 1, "b" => nil}. Hash keys follow Ruby 3.4: a Symbol key
// is written `key: value` (quoted as `"key": value` when it is not a plain
// label), any other key `key => value`.
//
// ok is false when n contains a value whose inspect Ruby writes with an object
// address (a Ref: Ruby's Reference object) and which therefore cannot be
// reproduced; the returned string then holds "#<Reference>" at that place. A
// Tmpl is a Ruby String and is written as one.
func Value(n *tree.Node) (s string, ok bool) {
	var sb strings.Builder
	ok = value(&sb, n)
	return sb.String(), ok
}

func value(sb *strings.Builder, n *tree.Node) bool {
	if n == nil {
		sb.WriteString("nil")
		return true
	}
	switch n.Kind() {
	case tree.KindNull:
		sb.WriteString("nil")
	case tree.KindBool, tree.KindInt, tree.KindFloat:
		// Integer#inspect and Float#inspect are their to_s.
		sb.WriteString(tree.KeyString(n))
	case tree.KindStr, tree.KindTmpl:
		s, _ := n.Text()
		sb.WriteString(String(s))
	case tree.KindBytes:
		b, _ := n.Bytes()
		sb.WriteString(Binary(b))
	case tree.KindSym:
		s, _ := n.Sym()
		sb.WriteString(Symbol(s))
	case tree.KindSeq:
		ok := true
		sb.WriteByte('[')
		for i, it := range n.Items() {
			if i > 0 {
				sb.WriteString(", ")
			}
			ok = value(sb, it) && ok
		}
		sb.WriteByte(']')
		return ok
	case tree.KindMap:
		ok := true
		sb.WriteByte('{')
		m := n.Map()
		for i := range m.Len() {
			e := m.At(i)
			if i > 0 {
				sb.WriteString(", ")
			}
			if name, isSym := e.Key.Sym(); isSym {
				if symbolKeyNeedsQuote(name) {
					sb.WriteString(String(name))
				} else {
					sb.WriteString(name)
				}
				sb.WriteString(": ")
			} else {
				ok = value(sb, e.Key) && ok
				sb.WriteString(" => ")
			}
			ok = value(sb, e.Value) && ok
		}
		sb.WriteByte('}')
		return ok
	default: // KindRef
		sb.WriteString("#<Reference>")
		return false
	}
	return true
}

// String returns the inspect form of a UTF-8 String (rb_str_inspect).
func String(s string) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && size == 1 {
			fmt.Fprintf(&sb, "\\x%02X", s[i])
			i++
			continue
		}
		next := byte(0)
		if i+size < len(s) {
			next = s[i+size]
		}
		if !special(&sb, r, next) {
			switch {
			case printable(r):
				sb.WriteString(s[i : i+size])
			case r < 0x10000:
				fmt.Fprintf(&sb, "\\u%04X", r)
			default:
				fmt.Fprintf(&sb, "\\u{%X}", r)
			}
		}
		i += size
	}
	sb.WriteByte('"')
	return sb.String()
}

// Binary returns the inspect form of an ASCII-8BIT String: printable ASCII as
// is, other bytes as \xNN.
func Binary(b []byte) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for i, c := range b {
		next := byte(0)
		if i+1 < len(b) {
			next = b[i+1]
		}
		if special(&sb, rune(c), next) {
			continue
		}
		if c >= 0x20 && c < 0x7F {
			sb.WriteByte(c)
		} else {
			fmt.Fprintf(&sb, "\\x%02X", c)
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

// special writes the escapes rb_str_inspect applies to every encoding and
// reports whether r was one of them. next is the byte after r (0 at the end).
func special(sb *strings.Builder, r rune, next byte) bool {
	switch r {
	case '"':
		sb.WriteString(`\"`)
	case '\\':
		sb.WriteString(`\\`)
	case '#':
		if next != '{' && next != '$' && next != '@' {
			return false
		}
		sb.WriteString(`\#`)
	case '\n':
		sb.WriteString(`\n`)
	case '\r':
		sb.WriteString(`\r`)
	case '\t':
		sb.WriteString(`\t`)
	case '\f':
		sb.WriteString(`\f`)
	case '\v':
		sb.WriteString(`\v`)
	case '\b':
		sb.WriteString(`\b`)
	case '\a':
		sb.WriteString(`\a`)
	case 0x1B:
		sb.WriteString(`\e`)
	default:
		return false
	}
	return true
}

// printable is Onigmo's [[:print:]] for Unicode: every assigned character
// except controls (Cc), line and paragraph separators (Zl, Zp) and surrogates.
func printable(r rune) bool {
	return unicode.In(r, unicode.L, unicode.M, unicode.N, unicode.P, unicode.S, unicode.Zs, unicode.Cf, unicode.Co)
}

// Symbol returns the inspect form of the Symbol named name: :name when name
// is a symbol Ruby can write bare (an identifier, optionally ending in ?, !
// or =, an instance, class or global variable name, or an operator), :"..."
// otherwise.
func Symbol(name string) string {
	if symname(name) {
		return ":" + name
	}
	return ":" + String(name)
}

// symbolKeyNeedsQuote is Ruby 3.4's symbol_key_needs_quote (hash.c): whether
// a Symbol hash key is written "name": rather than name:.
func symbolKeyNeedsQuote(name string) bool {
	if !symname(name) {
		return true
	}
	switch name[0] {
	case '@', '$', '!':
		return true
	}
	return strings.ContainsRune("+-*/`%^&|]<=>~@", rune(name[len(name)-1]))
}

// operators are the operator method names a Symbol may be written as bare.
var operators = map[string]bool{
	"[]": true, "[]=": true, "!": true, "!=": true, "!~": true, "%": true, "&": true, "*": true, "**": true,
	"+": true, "+@": true, "-": true, "-@": true, "/": true, "<": true, "<<": true, "<=": true, "<=>": true,
	"==": true, "===": true, "=~": true, ">": true, ">=": true, ">>": true, "^": true, "`": true, "|": true, "~": true,
}

// symname is rb_str_symname_p for a UTF-8 string: valid encoding, every
// character printable, and a symbol name (rb_enc_symname_type) with attribute
// setters allowed for local and constant names only.
func symname(s string) bool {
	if s == "" || !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !printable(r) {
			return false
		}
	}
	if operators[s] {
		return true
	}
	rest := s
	global := false
	switch {
	case strings.HasPrefix(s, "$"):
		rest, global = s[1:], true
		if specialGlobal(rest) {
			return true
		}
	case strings.HasPrefix(s, "@@"):
		rest = s[2:]
	case strings.HasPrefix(s, "@"):
		rest = s[1:]
	}
	plain := rest == s
	if rest == "" || !identStart(rest[0]) {
		return false
	}
	i := 0
	for i < len(rest) && identChar(rest[i]) {
		i++
	}
	if i == len(rest) {
		return true
	}
	if !plain || global {
		return false
	}
	// A local or constant name may end in one of ?, ! or =.
	return i == len(rest)-1 && (rest[i] == '?' || rest[i] == '!' || rest[i] == '=')
}

// specialGlobal reports whether s (after the $) is a special global name:
// one punctuation character, -x, or digits.
func specialGlobal(s string) bool {
	switch {
	case len(s) == 1 && strings.ContainsRune("~*$?!@/\\;,.=:<>\"&`'+0", rune(s[0])):
		return true
	case len(s) == 2 && s[0] == '-' && identChar(s[1]):
		return true
	case s != "" && s[0] >= '1' && s[0] <= '9':
		for _, c := range []byte(s) {
			if c < '0' || c > '9' {
				return false
			}
		}
		return true
	}
	return false
}

// identStart works on bytes: every byte of a multi-byte UTF-8 character is
// non-ASCII, and Ruby treats non-ASCII characters as identifier characters.
func identStart(c byte) bool { return c == '_' || isAlpha(c) || c >= 0x80 }

func identChar(c byte) bool { return identStart(c) || c >= '0' && c <= '9' }

func isAlpha(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
