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

// Inspect returns n.inspect as Ruby writes it: nil, true, 1, 1.0e+16, "s",
// :sym, [1, "a"], and a Hash as Ruby 3.4 writes it when ruby34 is set,
// {a: 1, "b" => nil} (a Symbol key `key: value`, quoted as `"key": value`
// when it is not a plain label, any other key `key => value`), else as Ruby
// 3.3 does, {:a=>1, "b"=>nil}. A Tmpl is a Ruby String and is written as one.
//
// ok is false when n contains a Ref: Ruby's inspect of the Reference object
// shows its address and instance variables, which cannot be reproduced; the
// string then holds ReferenceToS at that place.
func Inspect(n *Node, ruby34 bool) (s string, ok bool) {
	var sb strings.Builder
	ok = inspectRuby(&sb, n, ruby34)
	return sb.String(), ok
}

// inspectSym is Symbol#inspect.
func inspectSym(v *Node) string {
	if v.bin {
		return ":" + rstr.Binary([]byte(v.s))
	}
	return rstr.Symbol(v.s)
}

// inspectSymKey is how Ruby 3.4's Hash#inspect writes a Symbol key.
func inspectSymKey(v *Node) string {
	if v.bin {
		return rstr.Binary([]byte(v.s)) + ":"
	}
	return rstr.HashKey(v.s)
}

func inspectRuby(sb *strings.Builder, n *Node, ruby34 bool) bool {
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
		sb.WriteString(inspectSym(v))
	case KindSeq:
		ok := true
		sb.WriteByte('[')
		for i, it := range v.items {
			if i > 0 {
				sb.WriteString(", ")
			}
			ok = inspectRuby(sb, it, ruby34) && ok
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
			switch k := e.key.val(); {
			case ruby34 && k.kind == KindSym:
				sb.WriteString(inspectSymKey(k))
				sb.WriteByte(' ')
			case ruby34:
				ok = inspectRuby(sb, e.key, ruby34) && ok
				sb.WriteString(" => ")
			default:
				ok = inspectRuby(sb, e.key, ruby34) && ok
				sb.WriteString("=>")
			}
			ok = inspectRuby(sb, e.value, ruby34) && ok
		}
		sb.WriteByte('}')
		return ok
	default: // KindRef
		sb.WriteString(ReferenceToS)
		return false
	}
	return true
}

// ReferenceObject is Reference#as_json, the object's instance variables: @data
// as Base#init_with fills it from Psych's Coder (seq, scalar or map by the
// form written, the others at the Coder's defaults, style always its BLOCK).
func ReferenceObject(n *Node) *Node {
	m := Meta{Deriv: n.Derivation()}
	seq, scalar, mp := NewSeq(nil, m), NewNull(m), NewMap(nil, m)
	p, _ := n.RefPayload()
	switch p.Kind() {
	case KindSeq:
		seq = p
	case KindMap:
		mp = p
	default:
		scalar = p
	}
	hash := func(kv ...any) *Node {
		b := NewMapBuilder(len(kv) / 2)
		for i := 0; i < len(kv); i += 2 {
			b.Set(NewStr(kv[i].(string), m), kv[i+1].(*Node))
		}
		return b.Node(m)
	}
	return hash("data", hash("tag", NewStr("!reference", m), "style", NewInt(1, m), "seq", seq, "scalar", scalar, "map", mp))
}
