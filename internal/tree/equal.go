package tree

import (
	"math"
	"slices"
	"strconv"
	"strings"
)

// KeyID is the identity of a value used as a Map key: two keys are the same
// key exactly when their KeyIDs are equal, which is exactly when they are
// Equal. KeyIDs are opaque; compare them, do not parse them.
type KeyID string

// KeyOf returns the identity of n as a Map key (Ruby's hash/eql? contract).
// The rules are those of Equal: the kind matters (1, 1.0, "1" and :"1" are
// four keys), 0.0 and -0.0 are one key, all NaNs are one key, a Bytes key
// with ASCII-only content is the same key as the Str with that content, the
// Symbol of a non-ASCII binary String is not the UTF-8 one (ToSym), maps
// are identified without regard to order, and each Ref is its own key.
func KeyOf(n *Node) KeyID {
	var sb strings.Builder
	writeKey(&sb, n.val())
	return KeyID(sb.String())
}

func textID(k Kind, s string) KeyID {
	var sb strings.Builder
	writeKey(&sb, &Node{kind: k, s: s})
	return KeyID(sb.String())
}

func writeKey(sb *strings.Builder, n *Node) {
	switch n.kind {
	case KindNull:
		sb.WriteByte('n')
	case KindBool:
		if n.b {
			sb.WriteString("b1")
		} else {
			sb.WriteString("b0")
		}
	case KindInt:
		sb.WriteByte('i')
		if n.big != nil {
			sb.WriteString(n.big.String())
		} else {
			sb.WriteString(strconv.FormatInt(n.i, 10))
		}
	case KindFloat:
		sb.WriteByte('f')
		switch {
		case math.IsNaN(n.f):
			sb.WriteString("nan")
		case n.f == 0:
			sb.WriteByte('0')
		default:
			sb.WriteString(strconv.FormatFloat(n.f, 'g', -1, 64))
		}
	case KindStr:
		sb.WriteByte('s')
		sb.WriteString(n.s)
	case KindBytes:
		if isASCII(n.s) {
			sb.WriteByte('s')
		} else {
			sb.WriteByte('x')
		}
		sb.WriteString(n.s)
	case KindSym:
		if n.bin {
			sb.WriteByte('z')
		} else {
			sb.WriteByte('y')
		}
		sb.WriteString(n.s)
	case KindTmpl:
		sb.WriteByte('t')
		sb.WriteString(n.s)
	case KindRef:
		sb.WriteByte('r')
		sb.WriteString(strconv.FormatUint(n.refID, 10))
	case KindSeq:
		sb.WriteByte('[')
		for _, it := range n.items {
			writeChild(sb, string(KeyOf(it)))
		}
		sb.WriteByte(']')
	case KindMap:
		pairs := make([]string, 0, n.m.Len())
		for _, e := range n.m.entries {
			var p strings.Builder
			writeChild(&p, string(e.id))
			writeChild(&p, string(KeyOf(e.value)))
			pairs = append(pairs, p.String())
		}
		slices.Sort(pairs)
		sb.WriteByte('{')
		for _, p := range pairs {
			sb.WriteString(p)
		}
		sb.WriteByte('}')
	}
}

// writeChild writes s length-prefixed, so nested identities are unambiguous.
func writeChild(sb *strings.Builder, s string) {
	sb.WriteString(strconv.Itoa(len(s)))
	sb.WriteByte(':')
	sb.WriteString(s)
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

// Equal reports whether a and b hold the same value, ignoring provenance,
// spans, tags, styles and aliasing. It follows Ruby's eql?, the equality of
// Hash keys and Array#uniq:
//
//   - kinds must match: 1 and 1.0 differ, "a" and :a differ, nil differs
//     from false; the one exception is a Bytes value with ASCII-only content,
//     which equals the Str with the same content (as "a".b.eql?("a"));
//   - Int values compare by value whatever their size;
//   - 0.0 equals -0.0; NaN equals NaN (Psych yields the shared Float::NAN, so
//     Ruby sees one object);
//   - sequences compare item by item, in order;
//   - maps compare without regard to order: same keys (by KeyOf), Equal
//     values;
//   - a Ref equals only itself, its aliases and its WithDerivation copies
//     (Ruby Reference objects compare by identity); compare payloads with
//     Erase to compare references structurally;
//   - two nil nodes are equal; nil differs from every node.
func Equal(a, b *Node) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	a, b = a.val(), b.val()
	if a == b {
		return true
	}
	if a.kind != b.kind {
		if (a.kind == KindStr && b.kind == KindBytes || a.kind == KindBytes && b.kind == KindStr) && a.s == b.s && isASCII(a.s) {
			return true
		}
		return false
	}
	switch a.kind {
	case KindNull:
		return true
	case KindBool:
		return a.b == b.b
	case KindInt:
		switch {
		case a.big == nil && b.big == nil:
			return a.i == b.i
		case a.big != nil && b.big != nil:
			return a.big.Cmp(b.big) == 0
		}
		return false // big values never fit in an int64
	case KindFloat:
		return a.f == b.f || math.IsNaN(a.f) && math.IsNaN(b.f)
	case KindStr, KindSym, KindBytes, KindTmpl:
		return a.s == b.s && a.bin == b.bin
	case KindRef:
		return a.refID == b.refID
	case KindSeq:
		return slices.EqualFunc(a.items, b.items, Equal)
	case KindMap:
		if a.m.Len() != b.m.Len() {
			return false
		}
		for _, e := range a.m.entries {
			i := find(b.m.entries, b.m.index, e.id)
			if i < 0 || !Equal(e.value, b.m.entries[i].value) {
				return false
			}
		}
		return true
	}
	return false
}
