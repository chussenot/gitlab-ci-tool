package tree

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// ReferenceToS is what Ruby's Object#to_s writes for GitLab's !reference
// object (Gitlab::Ci::Config::Yaml::Tags::Reference), with the object address
// normalised as the compatibility oracle normalises it
// (docs/reference/fixture-format.md): the real address changes on every run.
// GitLab prints it when a !reference is used as a hash key.
const ReferenceToS = "#<Gitlab::Ci::Config::Yaml::Tags::Reference:0xXXXXXXXX>"

// Inspect returns n.inspect as Ruby 3.4 writes it: nil, true, 1, 1.0e+16,
// "s", :sym, [1, "a"], {a: 1, "b" => nil}. A Symbol hash key is written
// `key: value` (quoted as `"key": value` when it is not a plain label), any
// other key `key => value`. A Tmpl is a Ruby String and is written as one.
//
// ok is false when n contains a Ref: Ruby's inspect of the Reference object
// shows its address and instance variables, which cannot be reproduced; the
// string then holds ReferenceToS at that place.
func Inspect(n *Node) (s string, ok bool) {
	var sb strings.Builder
	ok = inspectRuby(&sb, n)
	return sb.String(), ok
}

func inspectRuby(sb *strings.Builder, n *Node) bool {
	if n == nil {
		sb.WriteString("nil")
		return true
	}
	v := n.val()
	switch v.kind {
	case KindNull:
		sb.WriteString("nil")
	case KindBool, KindInt, KindFloat:
		// Integer#inspect and Float#inspect are their to_s.
		sb.WriteString(KeyString(v))
	case KindStr, KindTmpl:
		sb.WriteString(rstr.String(v.s))
	case KindBytes:
		sb.WriteString(rstr.Binary([]byte(v.s)))
	case KindSym:
		sb.WriteString(rstr.Symbol(v.s))
	case KindSeq:
		ok := true
		sb.WriteByte('[')
		for i, it := range v.items {
			if i > 0 {
				sb.WriteString(", ")
			}
			ok = inspectRuby(sb, it) && ok
		}
		sb.WriteByte(']')
		return ok
	case KindMap:
		ok := true
		sb.WriteByte('{')
		for i, e := range v.m.entries {
			if i > 0 {
				sb.WriteString(", ")
			}
			if k := e.key.val(); k.kind == KindSym {
				sb.WriteString(rstr.HashKey(k.s))
				sb.WriteByte(' ')
			} else {
				ok = inspectRuby(sb, e.key) && ok
				sb.WriteString(" => ")
			}
			ok = inspectRuby(sb, e.value) && ok
		}
		sb.WriteByte('}')
		return ok
	default: // KindRef
		sb.WriteString(ReferenceToS)
		return false
	}
	return true
}
