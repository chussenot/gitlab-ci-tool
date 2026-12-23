package tree

import (
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// RubyString is a Ruby String as a comparable value: a non-ASCII !!binary
// String (ASCII-8BIT) and the UTF-8 one with the same bytes are two different
// Strings, and two different Hash keys. Use it, never a Go string, wherever
// GitLab compares names or looks one up.
type RubyString struct {
	text string
	// binary is set only for a non-ASCII binary String: an ASCII-only one
	// equals its text form.
	binary bool
}

// Text returns the UTF-8 String s.
func Text(s string) RubyString { return RubyString{text: s} }

// TextIn returns the String of the bytes s, which is ASCII-8BIT when binary is
// set: the encoding of a String whose bytes were kept apart from it.
func TextIn(s string, binary bool) RubyString {
	return RubyString{text: s, binary: binary && !isASCII(s)}
}

// TextOf returns n.to_s, written for Ruby 3.4 when ruby34 is set (see
// KeyStringRuby); "" for a nil n.
func TextOf(n *Node, ruby34 bool) RubyString {
	if n == nil {
		return RubyString{}
	}
	s := KeyStringRuby(n, ruby34)
	return TextIn(s, n.IsBinary())
}

// String returns the bytes of s, whatever its encoding.
func (s RubyString) String() string { return s.text }

// IsBinary reports whether s is a non-ASCII binary String.
func (s RubyString) IsBinary() bool { return s.binary }

// ValidEncoding is String#valid_encoding?: the bytes of a !!binary String that
// Ruby marks as UTF-8 may not be valid.
func (s RubyString) ValidEncoding() bool { return s.binary || utf8.ValidString(s.text) }

// WithText returns the String of the bytes text in the encoding of s.
func (s RubyString) WithText(text string) RubyString {
	return TextIn(text, s.binary)
}

// Len is String#length: the bytes of a binary String, else the characters.
func (s RubyString) Len() int {
	if s.binary {
		return len(s.text)
	}
	return utf8.RuneCountInString(s.text)
}

// Inspect is String#inspect.
func (s RubyString) Inspect() string {
	if s.binary {
		return rstr.Binary([]byte(s.text))
	}
	return rstr.String(s.text)
}

// Str returns s as a String node.
func (s RubyString) Str(m Meta) *Node {
	if s.binary {
		return NewBytes([]byte(s.text), m)
	}
	return NewStr(s.text, m)
}

// Sym returns s.to_sym as a node.
func (s RubyString) Sym(m Meta) *Node {
	n := NewSym(s.text, m)
	n.bin = s.binary
	return n
}

// Join is Array#join, and an interpolation when sep is "". ok is false where
// Ruby raises Encoding::CompatibilityError: a non-ASCII binary String meets a
// non-ASCII UTF-8 one. The String returned then holds the bytes joined, for
// the tool's own messages.
func Join(parts []RubyString, sep string) (joined RubyString, ok bool) {
	texts := make([]string, len(parts))
	utf8Text := !isASCII(sep)
	for i, p := range parts {
		texts[i] = p.text
		joined.binary = joined.binary || p.binary
		utf8Text = utf8Text || !p.binary && !isASCII(p.text)
	}
	joined.text = strings.Join(texts, sep)
	return joined, !joined.binary || !utf8Text
}
