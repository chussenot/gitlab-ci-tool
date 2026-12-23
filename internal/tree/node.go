package tree

import (
	"fmt"
	"iter"
	"math/big"
	"slices"
	"sync/atomic"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// Kind is the Ruby type of a value. The zero value is KindNull.
type Kind uint8

// The kinds.
const (
	// KindNull is Ruby nil.
	KindNull Kind = iota
	// KindBool is true or false.
	KindBool
	// KindInt is an Integer: an int64, or a *big.Int when the value does not fit
	// (Ruby Bignum).
	KindInt
	// KindFloat is a Float (float64), including ±Inf and NaN.
	KindFloat
	// KindStr is a String.
	KindStr
	// KindSym is a Symbol. GitLab symbolises String keys after loading, so keys
	// written as strings are Sym in every stage after load.
	KindSym
	// KindBytes is a binary (ASCII-8BIT) String, produced by !!binary.
	KindBytes
	// KindSeq is an Array.
	KindSeq
	// KindMap is a Hash: insertion-ordered, with keys of any kind.
	KindMap
	// KindRef is an unresolved !reference tag. Its payload is the node written
	// after the tag: a Seq of path items for a valid reference, anything else
	// for an invalid one. Refs exist only before the reference stage, except
	// as map keys, which GitLab never resolves.
	KindRef
	// KindTmpl is a string containing $[[ ]] interpolation blocks. It exists only
	// inside the load stage.
	KindTmpl
)

var kindNames = [...]string{
	KindNull: "null", KindBool: "bool", KindInt: "int", KindFloat: "float", KindStr: "str", KindSym: "sym",
	KindBytes: "bytes", KindSeq: "seq", KindMap: "map", KindRef: "ref", KindTmpl: "tmpl",
}

// String returns the kind's name: "null", "bool", "int", "float", "str",
// "sym", "bytes", "seq", "map", "ref", "tmpl", or "kind(N)" for an unknown
// value.
func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", uint8(k))
}

// IsScalar reports whether k is a scalar kind: KindNull, KindBool, KindInt,
// KindFloat, KindStr, KindSym, KindBytes or KindTmpl.
func (k Kind) IsScalar() bool {
	return k != KindSeq && k != KindMap && k != KindRef && int(k) < len(kindNames)
}

// IsCollection reports whether k is Seq or Map.
func (k Kind) IsCollection() bool { return k == KindSeq || k == KindMap }

// Meta holds the attributes every node carries besides its value.
type Meta struct {
	// Span is where the value was written; the zero Span for a synthesised
	// value.
	Span prov.Span
	// Tag is the explicit tag as written in the source ("!reference",
	// "!!str", "!ruby/sym"), or "" when none was written. The resolved tag
	// is in the parse derivation's prov.ParseDetail.
	Tag string
	// Style is the YAML presentation style; prov.StyleNone for synthesised
	// values.
	Style prov.Style
	// Deriv is the value's derivation. Required: constructors panic on nil.
	Deriv *prov.Derivation
}

// Node is one immutable value with its provenance. The zero Node is not
// valid; build nodes with the New* constructors. All methods are safe on
// concurrent use. Value accessors see through aliases (see NewAlias).
type Node struct {
	kind   Kind
	b      bool
	i      int64
	big    *big.Int // Int beyond int64; never modified after construction
	f      float64
	s      string  // Str, Sym, Bytes, Tmpl
	bin    bool    // Sym: ASCII-8BIT, set only for non-ASCII content
	items  []*Node // Seq
	m      *Map    // Map
	ref    *Node   // Ref payload
	refID  uint64  // Ref identity
	target *Node   // alias: the anchored node (never itself an alias)
	span   prov.Span
	tag    string
	style  prov.Style
	deriv  *prov.Derivation
}

var refCounter atomic.Uint64

func newNode(k Kind, m Meta) *Node {
	if m.Deriv == nil {
		panic("tree: node without a derivation")
	}
	return &Node{kind: k, span: m.Span, tag: m.Tag, style: m.Style, deriv: m.Deriv}
}

// NewNull returns a Null node.
func NewNull(m Meta) *Node { return newNode(KindNull, m) }

// NewBool returns a Bool node.
func NewBool(v bool, m Meta) *Node {
	n := newNode(KindBool, m)
	n.b = v
	return n
}

// NewInt returns an Int node holding v.
func NewInt(v int64, m Meta) *Node {
	n := newNode(KindInt, m)
	n.i = v
	return n
}

// NewBigInt returns an Int node holding a copy of v. A value that fits in an
// int64 is stored as one, so NewBigInt(big.NewInt(1), m) and NewInt(1, m) are
// indistinguishable. It panics if v is nil.
func NewBigInt(v *big.Int, m Meta) *Node {
	n := newNode(KindInt, m)
	if v.IsInt64() {
		n.i = v.Int64()
	} else {
		n.big = new(big.Int).Set(v)
	}
	return n
}

// NewFloat returns a Float node. ±Inf and NaN are allowed.
func NewFloat(v float64, m Meta) *Node {
	n := newNode(KindFloat, m)
	n.f = v
	return n
}

// NewStr returns a Str node.
func NewStr(v string, m Meta) *Node {
	n := newNode(KindStr, m)
	n.s = v
	return n
}

// NewSym returns a Sym node named v (without the leading ":").
func NewSym(v string, m Meta) *Node {
	n := newNode(KindSym, m)
	n.s = v
	return n
}

// ToSym returns n.to_s.to_sym for a scalar n. The Symbol of a non-ASCII binary
// String keeps its encoding (IsBinary): it is another Symbol than the one of
// the UTF-8 String with the same bytes, as in Ruby.
func ToSym(n *Node, m Meta) *Node {
	s := NewSym(KeyString(n), m)
	s.bin = n.IsBinary() && !isASCII(s.s)
	return s
}

// ToStr returns n.to_s for a scalar n: a Bytes node when n IsBinary, else a
// Str.
func ToStr(n *Node, m Meta) *Node {
	if n.IsBinary() {
		return NewBytes([]byte(KeyString(n)), m)
	}
	return NewStr(KeyString(n), m)
}

// NewBytes returns a Bytes node holding a copy of v.
func NewBytes(v []byte, m Meta) *Node {
	n := newNode(KindBytes, m)
	n.s = string(v)
	return n
}

// NewTmpl returns a Tmpl node: the raw text of a string containing $[[ ]]
// blocks, before interpolation.
func NewTmpl(v string, m Meta) *Node {
	n := newNode(KindTmpl, m)
	n.s = v
	return n
}

// NewSeq returns a Seq node holding a copy of items. It panics if an item is
// nil.
func NewSeq(items []*Node, m Meta) *Node {
	n := newNode(KindSeq, m)
	n.items = cloneItems(items)
	return n
}

// NewMap returns a Map node holding mp. A nil mp is the empty map.
func NewMap(mp *Map, m Meta) *Node {
	n := newNode(KindMap, m)
	if mp == nil {
		mp = emptyMap
	}
	n.m = mp
	return n
}

// NewRef returns a Ref node, an unresolved !reference, whose payload is the
// node written after the tag (a Seq of path items when valid). Each Ref has
// its own identity, as each Ruby Reference object does (see Equal). It panics
// if payload is nil.
func NewRef(payload *Node, m Meta) *Node {
	if payload == nil {
		panic("tree: nil reference payload")
	}
	n := newNode(KindRef, m)
	n.ref = payload
	n.refID = refCounter.Add(1)
	return n
}

// NewAlias returns the node for a use of the alias *anchor at span, pointing
// at the anchored node target. The alias is transparent: Kind and every value
// accessor (scalar value, items, map, tag, style) answer for target, so
// expanding an alias costs one node. Span is the alias token's and the
// derivation is a new prov.OpAlias derivation whose input is target's
// derivation. IsAlias reports true and Target returns target. An alias of an
// alias points at the final anchored node, with the intermediate alias's
// derivation as input. It panics if target is nil.
func NewAlias(target *Node, span prov.Span, anchor string) *Node {
	if target == nil {
		panic("tree: alias of a nil node")
	}
	var pos *prov.Span
	if span.IsValid() {
		pos = &span
	}
	d := prov.New(prov.Spec{
		Op:     prov.OpAlias,
		Pos:    pos,
		Inputs: []*prov.Derivation{target.deriv},
		Detail: prov.AliasDetail{Anchor: anchor, Alias: span, Anchored: target.val().span},
	})
	return &Node{kind: target.kind, target: target.val(), span: span, deriv: d}
}

func cloneItems(items []*Node) []*Node {
	for _, it := range items {
		if it == nil {
			panic("tree: nil sequence item")
		}
	}
	if len(items) == 0 {
		return nil
	}
	return slices.Clone(items)
}

// val returns the node holding the value: the alias target, or n itself.
func (n *Node) val() *Node {
	if n.target != nil {
		return n.target
	}
	return n
}

// Kind returns the value's kind (the target's, for an alias).
func (n *Node) Kind() Kind { return n.kind }

// Span returns where the value was written: for an alias, the alias token.
// It is the zero Span for synthesised values.
func (n *Node) Span() prov.Span { return n.span }

// Tag returns the explicit tag as written ("" when none); an alias answers
// for its target.
func (n *Node) Tag() string { return n.val().tag }

// Style returns the YAML presentation style; an alias answers for its target.
func (n *Node) Style() prov.Style { return n.val().style }

// Derivation returns the node's derivation, never nil. An alias has its own.
func (n *Node) Derivation() *prov.Derivation { return n.deriv }

// IsAlias reports whether n is an alias use site (built by NewAlias, or a
// WithDerivation copy of one).
func (n *Node) IsAlias() bool { return n.target != nil }

// Target returns the anchored node an alias points at, or nil if n is not an
// alias.
func (n *Node) Target() *Node { return n.target }

// Resolve returns the node holding the value: the anchored node for an
// alias, n itself otherwise.
func (n *Node) Resolve() *Node { return n.val() }

// WithDerivation returns a shallow copy of n with derivation d: the copy
// shares n's children (items, map, payload, alias target) and keeps its span,
// tag and style. It panics if d is nil.
func (n *Node) WithDerivation(d *prov.Derivation) *Node {
	if d == nil {
		panic("tree: node without a derivation")
	}
	c := *n
	c.deriv = d
	return &c
}

// WithItems returns a copy of the Seq node n (an alias is resolved first)
// holding a copy of items, with n's span, tag, style and derivation. It panics
// if n is not a Seq.
func (n *Node) WithItems(items []*Node) *Node {
	v := n.val()
	if v.kind != KindSeq {
		panic("tree: WithItems on " + v.kind.String())
	}
	c := *v
	c.items = cloneItems(items)
	return &c
}

// WithMap returns a copy of the Map node n (an alias is resolved first)
// holding mp, with n's span, tag, style and derivation. It panics if n is not
// a Map.
func (n *Node) WithMap(mp *Map) *Node {
	v := n.val()
	if v.kind != KindMap {
		panic("tree: WithMap on " + v.kind.String())
	}
	if mp == nil {
		mp = emptyMap
	}
	c := *v
	c.m = mp
	return &c
}

// Bool returns the value of a Bool node and true, or false and false.
func (n *Node) Bool() (v, ok bool) {
	x := n.val()
	return x.b, x.kind == KindBool
}

// Int returns the value of an Int node that fits in an int64 and true;
// otherwise 0 and false (use BigInt for big values).
func (n *Node) Int() (int64, bool) {
	x := n.val()
	if x.kind != KindInt || x.big != nil {
		return 0, false
	}
	return x.i, true
}

// BigInt returns the value of any Int node as a new *big.Int and true, or nil
// and false for other kinds.
func (n *Node) BigInt() (*big.Int, bool) {
	x := n.val()
	if x.kind != KindInt {
		return nil, false
	}
	if x.big != nil {
		return new(big.Int).Set(x.big), true
	}
	return big.NewInt(x.i), true
}

// IsBig reports whether n is an Int that does not fit in an int64.
func (n *Node) IsBig() bool { return n.val().big != nil }

// Float returns the value of a Float node and true, or 0 and false.
func (n *Node) Float() (float64, bool) {
	x := n.val()
	return x.f, x.kind == KindFloat
}

// Str returns the value of a Str node and true, or "" and false.
func (n *Node) Str() (string, bool) { return n.text(KindStr) }

// Sym returns the name of a Sym node and true, or "" and false.
func (n *Node) Sym() (string, bool) { return n.text(KindSym) }

// IsBinary reports whether n is a binary (ASCII-8BIT) String, or the Symbol of
// a non-ASCII one.
func (n *Node) IsBinary() bool {
	x := n.val()
	return x.kind == KindBytes || x.bin
}

// Tmpl returns the raw text of a Tmpl node and true, or "" and false.
func (n *Node) Tmpl() (string, bool) { return n.text(KindTmpl) }

// Bytes returns a copy of the content of a Bytes node and true, or nil and
// false.
func (n *Node) Bytes() ([]byte, bool) {
	x := n.val()
	if x.kind != KindBytes {
		return nil, false
	}
	return []byte(x.s), true
}

// Text returns the string content of a Str, Sym, Tmpl or Bytes node and true,
// or "" and false for other kinds.
func (n *Node) Text() (string, bool) {
	x := n.val()
	switch x.kind {
	case KindStr, KindSym, KindTmpl, KindBytes:
		return x.s, true
	}
	return "", false
}

func (n *Node) text(k Kind) (string, bool) {
	x := n.val()
	if x.kind != k {
		return "", false
	}
	return x.s, true
}

// Len returns the number of items of a Seq or entries of a Map, 0 otherwise.
func (n *Node) Len() int {
	x := n.val()
	switch x.kind {
	case KindSeq:
		return len(x.items)
	case KindMap:
		return x.m.Len()
	}
	return 0
}

// Item returns item i of a Seq. It panics if n is not a Seq or i is out of
// range.
func (n *Node) Item(i int) *Node {
	x := n.val()
	if x.kind != KindSeq {
		panic("tree: Item on " + x.kind.String())
	}
	return x.items[i]
}

// Items iterates over the items of a Seq with their indexes; it yields
// nothing for other kinds.
func (n *Node) Items() iter.Seq2[int, *Node] {
	items := n.val().items
	return func(yield func(int, *Node) bool) {
		for i, it := range items {
			if !yield(i, it) {
				return
			}
		}
	}
}

// ItemSlice returns a new slice holding the items of a Seq (nil for other
// kinds); modifying it does not affect n.
func (n *Node) ItemSlice() []*Node { return slices.Clone(n.val().items) }

// Map returns the map of a Map node, or nil for other kinds.
func (n *Node) Map() *Map {
	x := n.val()
	if x.kind != KindMap {
		return nil
	}
	return x.m
}

// Get looks up the Sym key name in a Map node (see Map.Get). It returns nil
// and false when n is not a Map or has no such key.
func (n *Node) Get(name string) (*Node, bool) {
	m := n.Map()
	if m == nil {
		return nil, false
	}
	return m.Get(name)
}

// RefPayload returns the payload of a Ref node and true, or nil and false.
func (n *Node) RefPayload() (*Node, bool) {
	x := n.val()
	return x.ref, x.kind == KindRef
}

// RefPath returns the path items of a valid-looking Ref (one whose payload
// is a Seq) and true, or nil and false. The items are not checked: GitLab
// requires a non-empty sequence of strings, which the reference stage
// validates.
func (n *Node) RefPath() ([]*Node, bool) {
	p, ok := n.RefPayload()
	if !ok || p.Kind() != KindSeq {
		return nil, false
	}
	return p.ItemSlice(), true
}
