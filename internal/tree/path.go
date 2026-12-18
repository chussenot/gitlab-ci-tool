package tree

import (
	"math"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// KeyString returns the string form of a key, as Ruby's to_s writes it and as
// prov.Path key segments name it: a Sym's name, a Str's or Tmpl's text, a
// Bytes' content, an Int in decimal, a Float as Ruby's Float#to_s ("1.0",
// "1.0e+16", "Infinity", "NaN"), "true"/"false", "" for nil, the inspect form
// of the default Ruby (3.3, ADR-0011) for collections (see Inspect), and
// ReferenceToS for a Ref. A GitLab message that writes a key under another
// Ruby uses KeyStringRuby.
func KeyString(n *Node) string { return KeyStringRuby(n, false) }

// KeyStringRuby is KeyString with collections inspected as Ruby 3.4 does when
// ruby34 is set.
func KeyStringRuby(n *Node, ruby34 bool) string {
	v := n.val()
	switch v.kind {
	case KindNull:
		return ""
	case KindBool:
		return strconv.FormatBool(v.b)
	case KindInt:
		if v.big != nil {
			return v.big.String()
		}
		return strconv.FormatInt(v.i, 10)
	case KindFloat:
		return rubyFloat(v.f)
	case KindStr, KindSym, KindBytes, KindTmpl:
		return v.s
	case KindRef:
		return ReferenceToS
	}
	// Array#to_s and Hash#to_s are their inspect.
	s, _ := Inspect(v, ruby34)
	return s
}

// rubyFloat formats f as Ruby's Float#to_s does.
func rubyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		if math.Signbit(f) {
			return "-0.0"
		}
		return "0.0"
	}
	sign := ""
	if f < 0 {
		sign, f = "-", -f
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // d.ddde±XX
	mant, exp, _ := strings.Cut(e, "e")
	digits := strings.Replace(mant, ".", "", 1)
	x, _ := strconv.Atoi(exp)
	decpt := x + 1 // value = 0.digits × 10^decpt
	switch {
	case decpt > 0 && decpt < 16: // Ruby writes 1e15 as 1.0e+15
		if len(digits) <= decpt {
			return sign + digits + strings.Repeat("0", decpt-len(digits)) + ".0"
		}
		return sign + digits[:decpt] + "." + digits[decpt:]
	case decpt <= 0 && decpt > -4:
		return sign + "0." + strings.Repeat("0", -decpt) + digits
	}
	frac := digits[1:]
	if frac == "" {
		frac = "0"
	}
	es := strconv.Itoa(abs(decpt - 1))
	if len(es) < 2 {
		es = "0" + es
	}
	esign := "+"
	if decpt-1 < 0 {
		esign = "-"
	}
	return sign + digits[:1] + "." + frac + "e" + esign + es
}

func abs(i int) int {
	if i < 0 {
		return -i
	}
	return i
}

// Lookup returns the node at path p under root and true, or nil and false
// when a segment does not exist. An index segment selects a Seq item; a key
// segment selects a Map entry by name: the Sym key with that name if there is
// one, else the Str key, else the first key whose KeyString is the name (an
// Int key 1 for "1", a Bool key for "true"). Lookup therefore finds every
// path Walk reports; GitLab's own lookups are Sym-only (Map.Get). Aliases are
// followed transparently.
func Lookup(root *Node, p prov.Path) (*Node, bool) {
	n := root
	for i := range p.Len() {
		if n == nil {
			return nil, false
		}
		seg := p.At(i)
		if seg.IsIndex() {
			if n.Kind() != KindSeq || seg.Index() >= n.Len() {
				return nil, false
			}
			n = n.Item(seg.Index())
			continue
		}
		m := n.Map()
		if m == nil {
			return nil, false
		}
		v, ok := lookupName(m, seg.Key())
		if !ok {
			return nil, false
		}
		n = v
	}
	return n, n != nil
}

func lookupName(m *Map, name string) (*Node, bool) {
	if v, ok := m.Get(name); ok {
		return v, true
	}
	if v, ok := m.GetStr(name); ok {
		return v, true
	}
	for k, v := range m.All() {
		if KeyString(k) == name {
			return v, true
		}
	}
	return nil, false
}

// Walk visits root and every value below it in pre-order — a node, then the
// items of a Seq or the values of a Map in order — calling fn with each
// node's path from root (map keys named by KeyString). If fn returns false,
// the node's children are skipped. Map keys and Ref payloads are not visited.
// Aliases are followed, so a tree with many aliases of a large anchor is
// visited once per use, as Ruby would.
func Walk(root *Node, fn func(prov.Path, *Node) bool) {
	if root == nil {
		return
	}
	walk(prov.Path{}, root, fn)
}

func walk(p prov.Path, n *Node, fn func(prov.Path, *Node) bool) {
	if !fn(p, n) {
		return
	}
	v := n.val()
	switch v.kind {
	case KindSeq:
		for i, it := range v.items {
			walk(p.Index(i), it, fn)
		}
	case KindMap:
		for _, e := range v.m.entries {
			walk(p.Key(KeyString(e.key)), e.value, fn)
		}
	}
}

// Leaf is a node without children and its path.
type Leaf struct {
	Path prov.Path
	Node *Node
}

// Leaves returns, in Walk order, every node under root that has no children:
// scalars, Refs, and empty Seqs and Maps.
func Leaves(root *Node) []Leaf {
	var out []Leaf
	Walk(root, func(p prov.Path, n *Node) bool {
		if !n.Kind().IsCollection() || n.Len() == 0 {
			out = append(out, Leaf{p, n})
		}
		return true
	})
	return out
}
