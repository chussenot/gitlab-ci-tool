// Package inspect reproduces Ruby 3.4's #inspect for the values a tree.Node
// holds, byte for byte, so that GitLab messages built with `x.inspect` (for
// example `!reference [".a", "b"] could not be found`) can be rebuilt exactly.
//
// It assumes Encoding.default_external is UTF-8, as on a GitLab server: under
// another external encoding Ruby escapes every non-ASCII character as \uXXXX.
//
// The rendering lives below it, so that every package sees the same form:
// tree.Inspect walks the values and rubycompat/rstr writes Strings and
// Symbols. This package is the entry point named after Ruby's method.
//
// It is layer L0 (rubycompat/*): it imports tree, rubycompat/rstr and the
// standard library.
package inspect

import (
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Value returns n.inspect as Ruby 3.4 writes it: nil, true, 1, 1.0e+16, "s",
// :sym, [1, "a"], {a: 1, "b" => nil}. Hash keys follow Ruby 3.4: a Symbol key
// is written `key: value` (quoted as `"key": value` when it is not a plain
// label), any other key `key => value`.
//
// ok is false when n contains a value whose inspect Ruby writes with an object
// address and instance variables (a Ref: Ruby's Reference object), which
// therefore cannot be reproduced; the returned string then holds
// tree.ReferenceToS at that place. A Tmpl is a Ruby String and is written as
// one. See tree.Inspect.
func Value(n *tree.Node) (s string, ok bool) { return tree.Inspect(n) }

// String returns the inspect form of a UTF-8 String (rb_str_inspect).
func String(s string) string { return rstr.String(s) }

// Binary returns the inspect form of an ASCII-8BIT String: printable ASCII as
// is, other bytes as \xNN.
func Binary(b []byte) string { return rstr.Binary(b) }

// Symbol returns the inspect form of the Symbol named name: :name when name
// is a symbol Ruby can write bare, :"..." otherwise.
func Symbol(name string) string { return rstr.Symbol(name) }
