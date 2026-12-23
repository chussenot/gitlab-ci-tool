package tree

import (
	"errors"
	"math"
	"math/big"
	"reflect"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

func TestScalarAccessors(t *testing.T) {
	huge, _ := new(big.Int).SetString("12345678901234567890", 10)
	if n := NewBigInt(huge, syn()); !n.IsBig() || n.Kind() != KindInt {
		t.Fatalf("big int: %v", n)
	} else if _, ok := n.Int(); ok {
		t.Fatal("Int() succeeded on a big value")
	} else if b, _ := n.BigInt(); b.Cmp(huge) != 0 {
		t.Fatalf("BigInt = %v", b)
	}
	small := NewBigInt(big.NewInt(7), syn())
	if v, ok := small.Int(); !ok || v != 7 || small.IsBig() {
		t.Fatalf("small big int not normalised: %v %v", v, ok)
	}
	if !Equal(small, num(7)) {
		t.Fatal("NewBigInt(7) != NewInt(7)")
	}
	if v, ok := NewBool(true, syn()).Bool(); !v || !ok {
		t.Fatal("Bool")
	}
	if v, ok := NewFloat(math.Inf(-1), syn()).Float(); !ok || !math.IsInf(v, -1) {
		t.Fatal("Float")
	}
	if v, ok := str("a").Str(); !ok || v != "a" {
		t.Fatal("Str")
	}
	if _, ok := str("a").Sym(); ok {
		t.Fatal("Sym on a Str")
	}
	if v, ok := sym("a").Text(); !ok || v != "a" {
		t.Fatal("Text on Sym")
	}
	if v, ok := NewTmpl("$[[ inputs.x ]]", syn()).Tmpl(); !ok || v != "$[[ inputs.x ]]" {
		t.Fatal("Tmpl")
	}
	if NewNull(syn()).Kind() != KindNull {
		t.Fatal("Null")
	}
}

func TestConstructorRequiresDerivation(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("no panic for a nil derivation")
		}
	}()
	NewStr("x", Meta{})
}

func TestImmutability(t *testing.T) {
	raw := []byte("ab")
	b := NewBytes(raw, syn())
	raw[0] = 'z'
	if got, _ := b.Bytes(); string(got) != "ab" {
		t.Fatalf("NewBytes aliases its input: %q", got)
	}
	got, _ := b.Bytes()
	got[0] = 'z'
	if again, _ := b.Bytes(); string(again) != "ab" {
		t.Fatal("Bytes exposes storage")
	}

	items := []*Node{num(1), num(2)}
	s := NewSeq(items, syn())
	items[0] = num(9)
	if v, _ := s.Item(0).Int(); v != 1 {
		t.Fatal("NewSeq aliases its input")
	}
	out := s.ItemSlice()
	out[1] = num(9)
	if v, _ := s.Item(1).Int(); v != 2 {
		t.Fatal("ItemSlice exposes storage")
	}

	mb := NewMapBuilder(1)
	mb.Set(sym("a"), num(1))
	mb.Freeze()
	defer func() {
		if recover() == nil {
			t.Fatal("no panic when modifying a frozen builder")
		}
	}()
	mb.Set(sym("b"), num(2))
}

func TestWithDerivationSharesChildren(t *testing.T) {
	child := num(1)
	m := mapOf(sym("a"), child)
	d := prov.Inject(prov.StageComposed, prov.InjectDetail{Reason: "x"})
	c := m.WithDerivation(d)
	if c == m || c.Derivation() != d || m.Derivation() == d {
		t.Fatal("WithDerivation must return a new node and leave the original alone")
	}
	if c.Map() != m.Map() {
		t.Fatal("WithDerivation copied the map")
	}
	if v, _ := c.Get("a"); v != child {
		t.Fatal("child not shared by pointer")
	}
	s := seq(child)
	if s.WithDerivation(d).Item(0) != child {
		t.Fatal("seq item not shared")
	}
}

func TestBuilderSharing(t *testing.T) {
	a, b, c := num(1), mapOf(sym("x"), num(2)), seq(num(3))
	orig := mapOf(sym("a"), a, sym("b"), b, sym("c"), c)

	// An unmodified builder shares storage.
	same := orig.Map().Builder().Freeze()
	if len(same.entries) > 0 && &same.entries[0] != &orig.Map().entries[0] {
		t.Fatal("unmodified builder copied the entries")
	}

	bd := orig.Map().Builder()
	bd.Set(sym("b"), num(20))
	bd.Set(sym("d"), num(4))
	if !bd.Delete(sym("a")) {
		t.Fatal("Delete a")
	}
	got := bd.Freeze()
	// The original is untouched.
	if orig.Len() != 3 {
		t.Fatal("original changed length")
	}
	if v, _ := orig.Get("b"); v != b {
		t.Fatal("original value changed")
	}
	// Unchanged values are shared by pointer.
	if v, _ := got.Get("c"); v != c {
		t.Fatal("unchanged value not shared")
	}
	if got.At(0).Key != orig.Map().At(1).Key {
		t.Fatal("unchanged key not shared")
	}
	want := ErasedMap{{Symbol("b"), int64(20)}, {Symbol("c"), []any{int64(3)}}, {Symbol("d"), int64(4)}}
	if e := Erase(NewMap(got, syn())); !reflect.DeepEqual(e, want) {
		t.Fatalf("got %#v", e)
	}
}

func TestBuilderLargeIndex(t *testing.T) {
	b := NewMapBuilder(0)
	for i := range 40 {
		b.Set(num(int64(i)), num(int64(i)))
	}
	b.Delete(num(3))
	m := b.Freeze()
	if m.index == nil {
		t.Fatal("no index on a large map")
	}
	for i := range 40 {
		v, ok := m.Lookup(num(int64(i)))
		if i == 3 {
			if ok {
				t.Fatal("deleted key found")
			}
			continue
		}
		if x, _ := v.Int(); !ok || x != int64(i) {
			t.Fatalf("key %d: %v %v", i, v, ok)
		}
	}
	if m.IndexOf(num(4)) != 3 {
		t.Fatal("positions not shifted after delete")
	}
	// Copy on write of an indexed map.
	b2 := m.Builder()
	b2.Set(sym("new"), num(1))
	if _, ok := m.Get("new"); ok {
		t.Fatal("builder wrote through to a frozen map's index")
	}
	if _, ok := b2.Freeze().Get("new"); !ok {
		t.Fatal("new key lost")
	}
}

func TestRenameReplace(t *testing.T) {
	m := mapOf(str("a"), num(1), sym("b"), num(2), str("c"), num(3))
	b := m.Map().Builder()
	if err := b.Rename(str("a"), sym("a")); err != nil {
		t.Fatal(err)
	}
	if err := b.Rename(str("c"), sym("b")); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("rename onto an existing key: %v", err)
	}
	if err := b.Rename(str("zz"), sym("zz")); !errors.Is(err, ErrNoKey) {
		t.Fatalf("rename of a missing key: %v", err)
	}
	if err := b.Replace(str("c"), sym("c"), num(30)); err != nil {
		t.Fatal(err)
	}
	k := sym("b")
	if err := b.Rename(sym("b"), k); err != nil { // same identity, new key node
		t.Fatal(err)
	}
	got := b.Freeze()
	want := ErasedMap{{Symbol("a"), int64(1)}, {Symbol("b"), int64(2)}, {Symbol("c"), int64(30)}}
	if e := Erase(NewMap(got, syn())); !reflect.DeepEqual(e, want) {
		t.Fatalf("got %#v", e)
	}
	if got.At(1).Key != k {
		t.Fatal("key node not replaced")
	}
}

func TestSetKeepsFirstKeyNode(t *testing.T) {
	k1 := NewSym("a", at(0, 1, 1))
	k2 := NewSym("a", at(0, 5, 1))
	b := NewMapBuilder(0)
	b.Set(k1, num(1))
	b.Set(k2, num(2))
	m := b.Freeze()
	if m.Len() != 1 || m.At(0).Key != k1 {
		t.Fatal("Set replaced the key node or appended")
	}
	if v, _ := m.Get("a"); !Equal(v, num(2)) {
		t.Fatal("last value does not win")
	}
}

func TestTypedKeys(t *testing.T) {
	keys := []*Node{
		num(1), str("1"), sym("1"), NewFloat(1, syn()), NewBool(true, syn()), str("true"),
		NewNull(syn()), str(""), seq(str("a")), mapOf(sym("a"), num(1)), NewTmpl("1", syn()),
	}
	b := NewMapBuilder(0)
	for i, k := range keys {
		b.Set(k, num(int64(i)))
	}
	m := b.Freeze()
	if m.Len() != len(keys) {
		t.Fatalf("%d distinct keys collapsed to %d", len(keys), m.Len())
	}
	for i, k := range keys {
		if v, ok := m.Lookup(k); !ok || !Equal(v, num(int64(i))) {
			t.Fatalf("key %v: %v", k, v)
		}
	}
	if v, ok := m.Get("1"); !ok || !Equal(v, num(2)) {
		t.Fatal("Get must find the Sym key")
	}
	if v, ok := m.GetStr("1"); !ok || !Equal(v, num(1)) {
		t.Fatal("GetStr must find the Str key")
	}
	if _, ok := m.Get("true"); ok {
		t.Fatal("Get found a non-Sym key")
	}
	// Same keys under Ruby eql?.
	same := [][2]*Node{
		{NewFloat(0, syn()), NewFloat(math.Copysign(0, -1), syn())},
		{NewFloat(math.NaN(), syn()), NewFloat(math.NaN(), syn())},
		{NewBytes([]byte("a"), syn()), str("a")},
		{mapOf(sym("a"), num(1), sym("b"), num(2)), mapOf(sym("b"), num(2), sym("a"), num(1))},
	}
	for _, p := range same {
		if KeyOf(p[0]) != KeyOf(p[1]) || !Equal(p[0], p[1]) {
			t.Errorf("%v and %v should be the same key", p[0], p[1])
		}
	}
	if KeyOf(NewBytes([]byte("é"), syn())) == KeyOf(str("é")) {
		t.Error("non-ASCII binary string must differ from the UTF-8 string")
	}
}

func TestEqual(t *testing.T) {
	huge, _ := new(big.Int).SetString("99999999999999999999", 10)
	r := NewRef(seq(str(".a"), str("b")), syn())
	cases := []struct {
		a, b *Node
		want bool
	}{
		{num(1), NewFloat(1, syn()), false},
		{str("a"), sym("a"), false},
		{NewNull(syn()), NewBool(false, syn()), false},
		{NewStr("x", at(0, 1, 1)), NewStr("x", at(3, 9, 9)), true},
		{NewBigInt(huge, syn()), NewBigInt(huge, syn()), true},
		{NewBigInt(huge, syn()), num(1), false},
		{seq(num(1), num(2)), seq(num(2), num(1)), false},
		{seq(num(1), num(2)), seq(num(1), num(2)), true},
		{mapOf(sym("a"), num(1)), mapOf(sym("a"), num(1), sym("b"), num(2)), false},
		{mapOf(sym("a"), num(1)), mapOf(sym("a"), NewFloat(1, syn())), false},
		{r, r.WithDerivation(prov.Inject(prov.StageMerged, prov.InjectDetail{})), true},
		{r, NewRef(seq(str(".a"), str("b")), syn()), false},
		{nil, nil, true},
		{nil, num(1), false},
	}
	for _, c := range cases {
		if got := Equal(c.a, c.b); got != c.want {
			t.Errorf("Equal(%v, %v) = %v", c.a, c.b, got)
		}
		if c.a != nil && c.b != nil && (KeyOf(c.a) == KeyOf(c.b)) != c.want {
			t.Errorf("KeyOf disagrees with Equal for %v, %v", c.a, c.b)
		}
	}
}

func TestAlias(t *testing.T) {
	anchored := NewMap(mapOf(sym("image"), str("ruby")).Map(), at(0, 1, 6))
	sp := at(0, 4, 8).Span
	a := NewAlias(anchored, sp, "base")
	if !a.IsAlias() || a.Target() != anchored || a.Resolve() != anchored {
		t.Fatal("alias structure")
	}
	if a.Kind() != KindMap || a.Map() != anchored.Map() || a.Span() != sp {
		t.Fatal("alias not transparent")
	}
	if v, ok := a.Get("image"); !ok || !Equal(v, str("ruby")) {
		t.Fatal("alias lookup")
	}
	if !Equal(a, anchored) || KeyOf(a) != KeyOf(anchored) {
		t.Fatal("alias not equal to its target")
	}
	d := a.Derivation()
	if d.Op() != prov.OpAlias || len(d.Inputs()) != 1 || d.Inputs()[0] != anchored.Derivation() {
		t.Fatalf("alias derivation %v", d)
	}
	if det := d.Detail().(prov.AliasDetail); det.Anchor != "base" || det.Anchored != anchored.Span() {
		t.Fatalf("detail %v", det)
	}
	checkAll(t, a)
	// Alias of an alias points at the final target.
	aa := NewAlias(a, sp, "again")
	if aa.Target() != anchored || aa.Derivation().Inputs()[0] != d {
		t.Fatal("alias of alias")
	}
}

func TestAliasBombIsCheap(t *testing.T) {
	// Ten levels of ten aliases each: 10^10 logical leaves, 100 nodes.
	cur := str("lol")
	for range 10 {
		items := make([]*Node, 10)
		for i := range items {
			items[i] = NewAlias(cur, at(0, 1, 1).Span, "a")
		}
		cur = NewSeq(items, syn())
	}
	if cur.Len() != 10 || cur.Item(0).Item(0).Len() != 10 {
		t.Fatal("bomb shape")
	}
	checkAll(t, cur.Item(0).Item(0).Item(0).Item(0).Item(0).Item(0).Item(0).Item(0).Item(0))
}

func TestRef(t *testing.T) {
	r := NewRef(seq(str(".setup"), str("script")), Meta{Tag: "!reference", Deriv: syn().Deriv})
	p, ok := r.RefPath()
	if !ok || len(p) != 2 || r.Tag() != "!reference" {
		t.Fatal("RefPath")
	}
	if _, ok := NewRef(str("x"), syn()).RefPath(); ok {
		t.Fatal("scalar payload has no path")
	}
	if got := r.String(); got != `!reference [".setup", "script"]` {
		t.Fatalf("String = %s", got)
	}
}

func TestKindString(t *testing.T) {
	if KindMap.String() != "map" || Kind(99).String() != "kind(99)" {
		t.Fatal("Kind.String")
	}
	if !KindTmpl.IsScalar() || KindRef.IsScalar() || !KindSeq.IsCollection() {
		t.Fatal("kind predicates")
	}
}

// TestBinarySymbol: as recorded in testdata/compat/yaml/binary-key-*.
func TestBinarySymbol(t *testing.T) {
	bin := ToSym(NewBytes([]byte("é"), syn()), syn())
	text := NewSym("é", syn())
	if Equal(bin, text) || KeyOf(bin) == KeyOf(text) || !Equal(bin, ToSym(bin, syn())) {
		t.Error("the binary Symbol and the UTF-8 one are not told apart")
	}
	if ascii := ToSym(NewBytes([]byte("a"), syn()), syn()); !Equal(ascii, NewSym("a", syn())) {
		t.Error("an ASCII binary String gives another Symbol")
	}
	if _, ok := mapOf(bin, num(1)).Map().Get("é"); ok {
		t.Error("the binary key is found by its text")
	}
	n := mapOf(bin, num(1), text, num(2))
	for ruby34, want := range map[bool]string{false: `{:"\xC3\xA9"=>1, :é=>2}`, true: `{"\xC3\xA9": 1, é: 2}`} {
		if got, _ := Inspect(n, ruby34); got != want {
			t.Errorf("Inspect = %s, want %s", got, want)
		}
	}
}
