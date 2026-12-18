package tree

import (
	"fmt"
	"math/rand/v2"
	"reflect"
	"strconv"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

var includeOpts = MergeOptions{Stage: prov.StageIncluded, Cause: prov.OpIncludeMerge, Edge: 2}

func TestDeepMergeTable(t *testing.T) {
	cases := []struct {
		name       string
		base, over *Node
		want       any
	}{
		{
			"new keys append in over order, shared keys keep first position",
			mapOf(sym("a"), num(1), sym("b"), num(2)),
			mapOf(sym("c"), num(3), sym("a"), num(10), sym("d"), num(4)),
			ErasedMap{{Symbol("a"), int64(10)}, {Symbol("b"), int64(2)}, {Symbol("c"), int64(3)}, {Symbol("d"), int64(4)}},
		},
		{
			"maps merge recursively",
			mapOf(sym("job"), mapOf(sym("image"), str("a"), sym("variables"), mapOf(sym("X"), str("1")))),
			mapOf(sym("job"), mapOf(sym("variables"), mapOf(sym("Y"), str("2")), sym("stage"), str("test"))),
			ErasedMap{{Symbol("job"), ErasedMap{
				{Symbol("image"), "a"},
				{Symbol("variables"), ErasedMap{{Symbol("X"), "1"}, {Symbol("Y"), "2"}}},
				{Symbol("stage"), "test"},
			}}},
		},
		{
			"arrays are replaced, never concatenated",
			mapOf(sym("script"), seq(str("a"), str("b"))),
			mapOf(sym("script"), seq(str("c"))),
			ErasedMap{{Symbol("script"), []any{"c"}}},
		},
		{
			"explicit nil wins",
			mapOf(sym("image"), str("a")),
			mapOf(sym("image"), NewNull(syn())),
			ErasedMap{{Symbol("image"), nil}},
		},
		{
			"a scalar replaces a map and a map replaces a scalar",
			mapOf(sym("a"), mapOf(sym("x"), num(1)), sym("b"), num(2)),
			mapOf(sym("a"), str("s"), sym("b"), mapOf(sym("y"), num(3))),
			ErasedMap{{Symbol("a"), "s"}, {Symbol("b"), ErasedMap{{Symbol("y"), int64(3)}}}},
		},
		{
			"typed keys do not collide",
			mapOf(num(1), str("int"), str("1"), str("str")),
			mapOf(sym("1"), str("sym"), num(1), str("int2")),
			ErasedMap{{int64(1), "int2"}, {"1", "str"}, {Symbol("1"), "sym"}},
		},
		{
			"top-level non-map replaces",
			seq(num(1)),
			mapOf(sym("a"), num(1)),
			ErasedMap{{Symbol("a"), int64(1)}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := DeepMerge(c.base, c.over, includeOpts)
			if e := Erase(got); !reflect.DeepEqual(e, c.want) {
				t.Fatalf("got  %#v\nwant %#v", e, c.want)
			}
			checkAll(t, got)
		})
	}
}

func TestDeepMergeProvenance(t *testing.T) {
	loser := NewStr("ruby:3.2", at(1, 3, 10))
	winner := NewStr("ruby:3.4", at(0, 7, 10))
	kept := NewSeq([]*Node{NewStr("echo", at(1, 4, 5))}, at(1, 4, 3))
	added := NewStr("deploy", at(0, 8, 10))
	overKey := NewSym("job", at(0, 6, 1))
	base := mapOf(NewSym("job", at(1, 2, 1)), mapOf(sym("image"), loser, sym("script"), kept))
	over := mapOf(overKey, mapOf(sym("image"), winner, sym("stage"), added))

	got := DeepMerge(base, over, includeOpts)
	checkAll(t, got)
	if got.Map().At(0).Key != overKey {
		t.Fatal("shared key must take the winning side's key node")
	}
	job, _ := got.Get("job")
	if s, _ := job.Get("script"); s != kept {
		t.Fatal("base-only value not shared by pointer")
	}
	if s, _ := job.Get("stage"); s != added {
		t.Fatal("over-only value not shared by pointer")
	}
	img, _ := job.Get("image")
	if img == winner || !Equal(img, winner) || img.Span() != winner.Span() {
		t.Fatal("override must copy the winner with a new derivation")
	}
	d := img.Derivation()
	if d.Op() != prov.OpOverride || d.Stage() != prov.StageIncluded {
		t.Fatalf("derivation %v", d)
	}
	if d.Inputs()[0] != winner.Derivation() || d.Shadowed()[0] != loser.Derivation() {
		t.Fatal("inputs/shadowed")
	}
	det := d.Detail().(prov.OverrideDetail)
	if det.Cause != prov.OpIncludeMerge || det.Winner != 0 || len(det.Losers) != 1 || det.Losers[0] != 1 || det.Edge != 2 {
		t.Fatalf("detail %+v", det)
	}
	if pos, ok := d.Pos(); !ok || pos != winner.Span() {
		t.Fatal("override position")
	}
	// The merged job map takes over's derivation by default.
	overJob, _ := over.Get("job")
	if job.Derivation() != overJob.Derivation() {
		t.Fatal("merged map derivation")
	}
	// The inputs are untouched.
	if v, _ := base.Get("job"); v.Len() != 2 {
		t.Fatal("base modified")
	}
}

func TestDeepMergeNestedShadowing(t *testing.T) {
	v1 := NewStr("1", at(1, 1, 1))
	v2 := NewStr("2", at(2, 1, 1))
	v3 := NewStr("3", at(0, 1, 1))
	m := DeepMerge(mapOf(sym("k"), v1), mapOf(sym("k"), v2), includeOpts)
	m = DeepMerge(m, mapOf(sym("k"), v3), includeOpts)
	checkAll(t, m)
	k, _ := m.Get("k")
	d := k.Derivation()
	if d.Inputs()[0] != v3.Derivation() {
		t.Fatal("winner")
	}
	mid := d.Shadowed()[0]
	if mid.Op() != prov.OpOverride || mid.Inputs()[0] != v2.Derivation() || mid.Shadowed()[0] != v1.Derivation() {
		t.Fatalf("nested shadowing lost: %v", mid)
	}
	if got := len(d.Leaves()); got != 3 {
		t.Fatalf("leaves = %d, want 3", got)
	}
	if got := len(d.Origins()); got != 1 {
		t.Fatalf("origins = %d, want 1", got)
	}
}

func TestMergeOptionsHooks(t *testing.T) {
	var calls int
	opts := MergeOptions{
		Stage: prov.StageExtended, Cause: prov.OpExtends, Edge: -1,
		DocOf: func(*Node) prov.DocID { return 7 },
		MapDerivation: func(base, _ *Node) *prov.Derivation {
			calls++
			return prov.New(prov.Spec{Op: prov.OpExtends, Inputs: []*prov.Derivation{base.Derivation()},
				Detail: prov.ExtendsDetail{Chain: []prov.ExtendsLink{{Name: "job"}, {Name: ".base"}}}})
		},
	}
	got := DeepMerge(mapOf(sym("a"), num(1)), mapOf(sym("a"), num(2)), opts)
	checkAll(t, got)
	if calls != 1 || got.Derivation().Op() != prov.OpExtends {
		t.Fatal("MapDerivation not used")
	}
	a, _ := got.Get("a")
	det := a.Derivation().Detail().(prov.OverrideDetail)
	if det.Winner != 7 || det.Losers[0] != 7 || det.Edge != -1 || a.Derivation().Stage() != prov.StageExtended {
		t.Fatalf("detail %+v", det)
	}
}

func TestDeepMergeEdgeCases(t *testing.T) {
	m := mapOf(sym("a"), num(1))
	if DeepMerge(nil, m, includeOpts) != m || DeepMerge(m, nil, includeOpts) != m {
		t.Fatal("nil sides")
	}
	v := num(1)
	got := DeepMerge(mapOf(sym("a"), v), mapOf(sym("a"), v), includeOpts)
	if x, _ := got.Get("a"); x != v {
		t.Fatal("replacing a value by itself must record nothing")
	}
	// Aliases of maps merge as maps.
	anchored := mapOf(sym("x"), num(1))
	al := NewAlias(anchored, at(0, 2, 2).Span, "a")
	got = DeepMerge(mapOf(sym("k"), al), mapOf(sym("k"), mapOf(sym("y"), num(2))), includeOpts)
	checkAll(t, got)
	want := ErasedMap{{Symbol("k"), ErasedMap{{Symbol("x"), int64(1)}, {Symbol("y"), int64(2)}}}}
	if e := Erase(got); !reflect.DeepEqual(e, want) {
		t.Fatalf("got %#v", e)
	}
}

func TestMergeShallow(t *testing.T) {
	yamlOpts := MergeOptions{Stage: prov.StageLoaded, Cause: prov.OpYAMLMerge, Edge: -1}
	explicit := mapOf(sym("b"), num(2), sym("v"), mapOf(sym("x"), num(1)))
	merged := mapOf(sym("b"), num(1), sym("v"), mapOf(sym("y"), num(2)), sym("c"), num(3))
	got := Merge(explicit, merged, yamlOpts)
	checkAll(t, got)
	want := ErasedMap{{Symbol("b"), int64(1)}, {Symbol("v"), ErasedMap{{Symbol("y"), int64(2)}}}, {Symbol("c"), int64(3)}}
	if e := Erase(got); !reflect.DeepEqual(e, want) {
		t.Fatalf("got %#v", e)
	}
	v, _ := got.Get("v")
	if v.Derivation().Op() != prov.OpOverride || v.Derivation().Stage() != prov.StageLoaded {
		t.Fatal("shallow override derivation")
	}
}

// --- property test --------------------------------------------------------

// refMerge is a direct transcription of ActiveSupport's deep_merge over
// erased values.
func refMerge(base, over any) any {
	bm, ok1 := base.(ErasedMap)
	om, ok2 := over.(ErasedMap)
	if !ok1 || !ok2 {
		return over
	}
	out := append(ErasedMap{}, bm...)
	for _, e := range om {
		found := false
		for i := range out {
			if erasedKey(out[i].Key) == erasedKey(e.Key) {
				out[i].Value = refMerge(out[i].Value, e.Value)
				found = true
				break
			}
		}
		if !found {
			out = append(out, e)
		}
	}
	return out
}

func erasedKey(v any) string { return fmt.Sprintf("%T:%v", v, v) }

func randScalar(r *rand.Rand, doc prov.DocID) *Node {
	m := at(doc, int32(r.IntN(50)+1), int32(r.IntN(20)+1))
	switch r.IntN(6) {
	case 0:
		return NewNull(m)
	case 1:
		return NewBool(r.IntN(2) == 0, m)
	case 2:
		return NewInt(int64(r.IntN(3)), m)
	case 3:
		return NewFloat(float64(r.IntN(3))+0.5, m)
	case 4:
		return NewStr(strconv.Itoa(r.IntN(3)), m)
	}
	return NewSym("s"+strconv.Itoa(r.IntN(3)), m)
}

func randKey(r *rand.Rand, doc prov.DocID) *Node {
	m := at(doc, int32(r.IntN(50)+1), 1)
	switch r.IntN(8) {
	case 0:
		return NewInt(int64(r.IntN(3)), m)
	case 1:
		return NewStr("k"+strconv.Itoa(r.IntN(4)), m)
	}
	return NewSym("k"+strconv.Itoa(r.IntN(4)), m)
}

func randTree(r *rand.Rand, doc prov.DocID, depth int) *Node {
	if depth == 0 || r.IntN(4) == 0 {
		return randScalar(r, doc)
	}
	m := at(doc, int32(r.IntN(50)+1), 1)
	if r.IntN(5) == 0 {
		items := make([]*Node, r.IntN(3))
		for i := range items {
			items[i] = randTree(r, doc, depth-1)
		}
		return NewSeq(items, m)
	}
	b := NewMapBuilder(0)
	for range r.IntN(6) {
		b.Set(randKey(r, doc), randTree(r, doc, depth-1))
	}
	return b.Node(m)
}

func TestDeepMergeProperty(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for i := range 2000 {
		base, over := randTree(r, 1, 4), randTree(r, 2, 4)
		eb, eo := Erase(base), Erase(over)
		got := DeepMerge(base, over, includeOpts)
		if want := refMerge(eb, eo); !reflect.DeepEqual(Erase(got), want) {
			t.Fatalf("case %d:\nbase %v\nover %v\ngot  %v\nwant %#v", i, base, over, got, want)
		}
		if !reflect.DeepEqual(Erase(base), eb) || !reflect.DeepEqual(Erase(over), eo) {
			t.Fatalf("case %d: inputs modified", i)
		}
		checkAll(t, got)
		// Shallow merge against Hash#merge.
		sh := Merge(base, over, includeOpts)
		if want := refShallow(eb, eo); !reflect.DeepEqual(Erase(sh), want) {
			t.Fatalf("case %d shallow:\ngot  %v\nwant %#v", i, sh, want)
		}
		checkAll(t, sh)
	}
}

func refShallow(base, over any) any {
	bm, ok1 := base.(ErasedMap)
	om, ok2 := over.(ErasedMap)
	if !ok1 || !ok2 {
		return over
	}
	out := append(ErasedMap{}, bm...)
	for _, e := range om {
		found := false
		for i := range out {
			if erasedKey(out[i].Key) == erasedKey(e.Key) {
				out[i].Value = e.Value
				found = true
				break
			}
		}
		if !found {
			out = append(out, e)
		}
	}
	return out
}

// --- benchmarks -----------------------------------------------------------

func bigMap(doc prov.DocID, n int, val func(i int) *Node) *Node {
	b := NewMapBuilder(n)
	for i := range n {
		b.Set(NewSym("key"+strconv.Itoa(i), at(doc, int32(i+1), 1)), val(i))
	}
	return b.Node(at(doc, 1, 1))
}

func BenchmarkDeepMerge1000(b *testing.B) {
	base := bigMap(1, 1000, func(int) *Node {
		return mapOf(sym("image"), str("a"), sym("script"), seq(str("x")))
	})
	over := bigMap(0, 1000, func(i int) *Node {
		if i%2 == 0 {
			return mapOf(sym("image"), str("b"))
		}
		return str("scalar")
	})
	b.ReportAllocs()
	for b.Loop() {
		DeepMerge(base, over, includeOpts)
	}
}

func BenchmarkBuilderCopy1000(b *testing.B) {
	m := bigMap(0, 1000, func(i int) *Node { return num(int64(i)) }).Map()
	k, v := sym("key500"), num(-1)
	b.ReportAllocs()
	for b.Loop() {
		bd := m.Builder()
		bd.Set(k, v)
		bd.Freeze()
	}
}

// One written value reaching a key by two routes overrides nothing.
func TestMergeSameOriginsRecordsNoOverride(t *testing.T) {
	v := NewStr("alpine", at(0, 2, 10))
	again := v.WithDerivation(prov.Override(prov.StageLoaded, nil, v.Derivation(), nil, prov.OverrideDetail{Cause: prov.OpYAMLMerge}))
	got := DeepMerge(mapOf(sym("image"), v), mapOf(sym("image"), again), includeOpts)
	if img, _ := got.Get("image"); img != again {
		t.Fatalf("recorded an override between one value and itself: %v", img.Derivation())
	}
}

// One written value reaching a key by two routes keeps both routes under a
// join, and shadows nothing (ADR-0010 rule 2).
func TestMergeSameOriginsJoinsRoutes(t *testing.T) {
	v := NewStr("alpine", at(0, 2, 10))
	route := func(line int32) *Node {
		sp := at(0, line, 3).Span
		return v.WithDerivation(prov.New(prov.Spec{Op: prov.OpYAMLMerge, Pos: &sp, Inputs: []*prov.Derivation{v.Derivation()},
			Detail: prov.YAMLMergeDetail{Key: sp}}))
	}
	base, over := route(4), route(5)
	opts := MergeOptions{Stage: prov.StageLoaded, Cause: prov.OpYAMLMerge, Edge: -1}
	img, _ := Merge(mapOf(sym("image"), base), mapOf(sym("image"), over), opts).Get("image")
	d := img.Derivation()
	if !d.IsJoin() || d.Op() != prov.OpYAMLMerge || len(d.Shadowed()) != 0 {
		t.Fatalf("want a yaml-merge join shadowing nothing, got %v", d)
	}
	if in := d.Inputs(); len(in) != 2 || in[0] != over.Derivation() || in[1] != base.Derivation() {
		t.Fatalf("join inputs = %v, want [winner, loser]", in)
	}
	if o := d.Origins(); len(o) != 1 || o[0] != v.Derivation() {
		t.Fatalf("origins = %v, want the one parse", o)
	}
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
}
