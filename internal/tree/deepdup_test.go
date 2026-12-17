package tree

import (
	"reflect"
	"testing"
)

// TestDeepDupKeyOrder checks Hash#deep_dup's order, as Ruby 3.4.13 with
// ActiveSupport 8.0.5.2 prints it:
//
//	{1 => "i", "s" => 1, nil => 0, sym: {2.5 => 1, b: 2}}.deep_dup
//	# => {"s" => 1, sym: {b: 2, 2.5 => 1}, 1 => "i", nil => 0}
func TestDeepDupKeyOrder(t *testing.T) {
	in := mapOf(num(1), str("i"), str("s"), num(1), NewNull(syn()), num(0),
		sym("sym"), mapOf(NewFloat(2.5, syn()), num(1), sym("b"), num(2)))
	got := DeepDup(in)
	want := ErasedMap{
		{"s", int64(1)},
		{Symbol("sym"), ErasedMap{{Symbol("b"), int64(2)}, {2.5, int64(1)}}},
		{int64(1), "i"},
		{nil, int64(0)},
	}
	if e := Erase(got); !reflect.DeepEqual(e, want) {
		t.Fatalf("got %#v\nwant %#v", e, want)
	}
	if again := DeepDup(got); again != got {
		t.Error("DeepDup is not idempotent: a second pass rebuilt the tree")
	}
	if got.Derivation() != in.Derivation() {
		t.Error("the rebuilt map lost its derivation")
	}
}

func TestDeepDupSharesUnchanged(t *testing.T) {
	in := mapOf(sym("a"), seq(str("x"), mapOf(sym("k"), num(1))), str("b"), num(2), num(3), num(4))
	if got := DeepDup(in); got != in {
		t.Error("a hash whose moved keys are already last was rebuilt")
	}
	inner := mapOf(num(1), str("x"), sym("y"), str("z"))
	in = mapOf(sym("a"), seq(inner), sym("b"), mapOf(sym("c"), num(1)))
	got := DeepDup(in)
	if got == in {
		t.Fatal("a nested reorder did not rebuild its ancestors")
	}
	b, _ := got.Get("b")
	b0, _ := in.Get("b")
	if b != b0 {
		t.Error("an unchanged sibling was copied")
	}
	a, _ := got.Get("a")
	if e := Erase(a.Item(0)); !reflect.DeepEqual(e, ErasedMap{{Symbol("y"), "z"}, {int64(1), "x"}}) {
		t.Errorf("nested map: %#v", e)
	}
}
