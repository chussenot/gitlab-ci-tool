package tree

import (
	"math"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

func sample() *Node {
	return mapOf(
		sym("build"), mapOf(
			sym("script"), seq(str("make"), str("test")),
			sym("rules"), seq(mapOf(sym("if"), str("$CI"))),
		),
		num(1), str("int key"),
		str("1"), str("str key"),
		sym("empty"), seq(),
	)
}

func TestLookup(t *testing.T) {
	root := sample()
	cases := []struct {
		path string
		want any
		ok   bool
	}{
		{"", nil, true},
		{"build.script[1]", "test", true},
		{"build.rules[0].if", "$CI", true},
		{"1", "str key", true}, // Str "1" before the Int key 1
		{"build.script[2]", nil, false},
		{"build.nope", nil, false},
		{"build.script.x", nil, false},
		{"[0]", nil, false},
	}
	for _, c := range cases {
		p, err := prov.ParsePath(c.path)
		if err != nil {
			t.Fatal(err)
		}
		n, ok := Lookup(root, p)
		if ok != c.ok {
			t.Errorf("%q: ok = %v", c.path, ok)
			continue
		}
		if ok && c.path != "" && !reflect.DeepEqual(Erase(n), c.want) {
			t.Errorf("%q = %v", c.path, n)
		}
	}
	if n, ok := Lookup(root, prov.Path{}); !ok || n != root {
		t.Error("root path")
	}
	// The Int key is reachable by its string form when no Sym/Str shadows it.
	m := mapOf(num(7), str("seven"), NewBool(true, syn()), str("yes"))
	if n, ok := Lookup(m, prov.KeyPath("7")); !ok || !Equal(n, str("seven")) {
		t.Error("int key by name")
	}
	if n, ok := Lookup(m, prov.KeyPath("true")); !ok || !Equal(n, str("yes")) {
		t.Error("bool key by name")
	}
}

func TestWalkAndLeaves(t *testing.T) {
	root := sample()
	var paths []string
	Walk(root, func(p prov.Path, _ *Node) bool {
		paths = append(paths, p.Dotted())
		return p.Dotted() != "build.rules"
	})
	want := []string{"", "build", "build.script", "build.script[0]", "build.script[1]", "build.rules", "1", "1", "empty"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("walk = %q", paths)
	}
	var leaves []string
	for _, l := range Leaves(root) {
		leaves = append(leaves, l.Path.Dotted()+"="+l.Node.String())
		if got, ok := Lookup(root, l.Path); !ok || (got != l.Node && l.Path.Dotted() != "1") {
			t.Errorf("leaf %s not found by Lookup", l.Path)
		}
	}
	wantLeaves := []string{`build.script[0]="make"`, `build.script[1]="test"`, `build.rules[0].if="$CI"`, `1="int key"`, `1="str key"`, "empty=[]"}
	if !reflect.DeepEqual(leaves, wantLeaves) {
		t.Fatalf("leaves = %q", leaves)
	}
}

func TestKeyString(t *testing.T) {
	huge, _ := new(big.Int).SetString("12345678901234567890", 10)
	cases := []struct {
		n    *Node
		want string
	}{
		{NewNull(syn()), ""},
		{NewBool(false, syn()), "false"},
		{num(-3), "-3"},
		{NewBigInt(huge, syn()), "12345678901234567890"},
		{sym("job"), "job"},
		{NewBytes([]byte("b"), syn()), "b"},
		{seq(str("a"), num(1)), `["a", 1]`},
		// Ruby 3.3, the default: {a: nil}.to_s, {"x" => 1}.to_s, and a
		// !reference key's to_s.
		{mapOf(sym("a"), NewNull(syn())), "{:a=>nil}"},
		{mapOf(str("x"), num(1)), `{"x"=>1}`},
		{mapOf(sym("a b"), num(1)), `{:"a b"=>1}`},
		{NewRef(seq(str(".x")), syn()), ReferenceToS},
	}
	for _, c := range cases {
		if got := KeyString(c.n); got != c.want {
			t.Errorf("KeyString(%v) = %q, want %q", c.n, got, c.want)
		}
	}
	// Ruby 3.4.
	for n, want := range map[*Node]string{
		mapOf(sym("a"), NewNull(syn())): "{a: nil}", mapOf(str("x"), num(1)): `{"x" => 1}`, mapOf(sym("a b"), num(1)): `{"a b": 1}`,
	} {
		if got := KeyStringRuby(n, true); got != want {
			t.Errorf("KeyStringRuby(%v, true) = %q, want %q", n, got, want)
		}
	}
}

func TestRubyFloat(t *testing.T) {
	cases := map[float64]string{
		1:                    "1.0",
		1.5:                  "1.5",
		1.1:                  "1.1",
		100:                  "100.0",
		0.5:                  "0.5",
		0.0001:               "0.0001",
		0.00001:              "1.0e-05",
		1.5e-5:               "1.5e-05",
		1e15:                 "1.0e+15", // Ruby 3.4.13: p 1e15
		1e14:                 "100000000000000.0",
		999999999999999.9:    "999999999999999.9",
		1234567890123456:     "1.234567890123456e+15",
		1e16:                 "1.0e+16",
		1.25e20:              "1.25e+20",
		-2.5:                 "-2.5",
		math.Inf(1):          "Infinity",
		math.Inf(-1):         "-Infinity",
		math.NaN():           "NaN",
		math.Copysign(0, -1): "-0.0",
		0:                    "0.0",
		123456789.123:        "123456789.123",
	}
	for f, want := range cases {
		if got := rubyFloat(f); got != want {
			t.Errorf("rubyFloat(%v) = %q, want %q", f, got, want)
		}
	}
}

func TestEraseAndString(t *testing.T) {
	n := mapOf(
		sym("a"), NewTmpl("x-$[[ inputs.y ]]", syn()),
		str("b"), NewBytes([]byte{0}, syn()),
		sym("r"), NewRef(seq(str(".x")), syn()),
		sym("f"), NewFloat(2, syn()),
	)
	want := ErasedMap{
		{Symbol("a"), Template("x-$[[ inputs.y ]]")},
		{"b", []byte{0}},
		{Symbol("r"), ErasedRef{[]any{".x"}}},
		{Symbol("f"), 2.0},
	}
	if got := Erase(n); !reflect.DeepEqual(got, want) {
		t.Fatalf("Erase = %#v", got)
	}
	s := n.String()
	for _, part := range []string{`a: $[[x-$[[ inputs.y ]]]]`, `"b" => "\x00"`, `r: !reference [".x"]`, `f: 2.0`} {
		if !strings.Contains(s, part) {
			t.Errorf("String() = %s, missing %s", s, part)
		}
	}
	if Erase(nil) != nil {
		t.Error("Erase(nil)")
	}
}
