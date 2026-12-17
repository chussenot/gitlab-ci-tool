package tree

import (
	"math/big"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// Symbol is the erased form of a Sym node.
type Symbol string

// Template is the erased form of a Tmpl node.
type Template string

// ErasedEntry is one entry of an ErasedMap.
type ErasedEntry struct {
	Key, Value any
}

// ErasedMap is the erased form of a Map node: its entries in order.
type ErasedMap []ErasedEntry

// ErasedRef is the erased form of a Ref node: its erased payload.
type ErasedRef struct {
	Payload any
}

// Erase converts n to plain Go values with provenance, spans, tags, styles
// and aliasing stripped, keeping order and Ruby types:
//
//	Null → nil              Bool → bool          Int → int64 or *big.Int
//	Float → float64         Str → string         Sym → Symbol
//	Bytes → []byte          Tmpl → Template      Seq → []any
//	Map → ErasedMap         Ref → ErasedRef      nil node → nil
//
// Results compare with reflect.DeepEqual (except NaN, which never equals
// itself there). An empty Seq erases to an empty, non-nil []any.
func Erase(n *Node) any {
	if n == nil {
		return nil
	}
	v := n.val()
	switch v.kind {
	case KindBool:
		return v.b
	case KindInt:
		if v.big != nil {
			return new(big.Int).Set(v.big)
		}
		return v.i
	case KindFloat:
		return v.f
	case KindStr:
		return v.s
	case KindSym:
		return Symbol(v.s)
	case KindBytes:
		return []byte(v.s)
	case KindTmpl:
		return Template(v.s)
	case KindSeq:
		out := make([]any, len(v.items))
		for i, it := range v.items {
			out[i] = Erase(it)
		}
		return out
	case KindMap:
		out := make(ErasedMap, 0, v.m.Len())
		for _, e := range v.m.entries {
			out = append(out, ErasedEntry{Erase(e.key), Erase(e.value)})
		}
		return out
	case KindRef:
		return ErasedRef{Erase(v.ref)}
	}
	return nil
}

// String returns a one-line rendering of the value for debugging: Ruby 3.4's
// inspect (see Inspect: nil, true, 1, 1.5, "s", :sym, [1, "a"],
// {a: 1, "b" => nil}), except that a Ref is written !reference [".x", "y"]
// and a Tmpl $[[tmpl text]]. Provenance is not shown; aliases render as their
// target.
func (n *Node) String() string {
	var sb strings.Builder
	n.inspect(&sb)
	return sb.String()
}

func (n *Node) inspect(sb *strings.Builder) {
	v := n.val()
	switch v.kind {
	case KindNull:
		sb.WriteString("nil")
	case KindStr:
		sb.WriteString(rstr.String(v.s))
	case KindBytes:
		sb.WriteString(rstr.Binary([]byte(v.s)))
	case KindSym:
		sb.WriteString(rstr.Symbol(v.s))
	case KindTmpl:
		sb.WriteString("$[[")
		sb.WriteString(v.s)
		sb.WriteString("]]")
	case KindSeq:
		sb.WriteByte('[')
		for i, it := range v.items {
			if i > 0 {
				sb.WriteString(", ")
			}
			it.inspect(sb)
		}
		sb.WriteByte(']')
	case KindMap:
		sb.WriteByte('{')
		for i, e := range v.m.entries {
			if i > 0 {
				sb.WriteString(", ")
			}
			if k := e.key.val(); k.kind == KindSym {
				sb.WriteString(rstr.HashKey(k.s))
				sb.WriteByte(' ')
			} else {
				e.key.inspect(sb)
				sb.WriteString(" => ")
			}
			e.value.inspect(sb)
		}
		sb.WriteByte('}')
	case KindRef:
		sb.WriteString("!reference ")
		v.ref.inspect(sb)
	default:
		sb.WriteString(KeyString(v))
	}
}
