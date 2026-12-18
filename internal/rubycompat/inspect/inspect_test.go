package inspect

import (
	"math"
	"math/big"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The expected strings below were produced by Ruby 3.4.13 with
// LANG=C.UTF-8 (String#dump of #inspect).

func TestSymbol(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"foo bar", ":\"foo bar\""},
		{"foo?", ":foo?"},
		{"[]=", ":[]="},
		{"9a", ":\"9a\""},
		{"@@a", ":@@a"},
		{"$a", ":$a"},
		{"\u00E9", ":\u00E9"},
		{"A", ":A"},
		{"", ":\"\""},
		{"a-b", ":\"a-b\""},
		{"!", ":!"},
		{"a!", ":a!"},
		{"a?b", ":\"a?b\""},
		{"$1", ":$1"},
		{"$-w", ":$-w"},
		{"@1", ":\"@1\""},
		{"Foo?", ":Foo?"},
		{"Foo=", ":Foo="},
		{"@foo?", ":\"@foo?\""},
		{"a?=", ":\"a?=\""},
		{"$-ww", ":\"$-ww\""},
		{"$ab", ":$ab"},
		{"$~", ":$~"},
		{"@@1", ":\"@@1\""},
		{"a\n", ":\"a\\n\""},
		{"<=>", ":<=>"},
		{"!=", ":!="},
		{"=", ":\"=\""},
		{"==", ":=="},
		{"!@", ":\"!@\""},
		{"+@", ":+@"},
		{"&&", ":\"&&\""},
		{"..", ":\"..\""},
		{"_", ":_"},
		{"_1", ":_1"},
		{"a\u00A0", ":a\u00A0"},
		{"a\u2028", ":\"a\\u2028\""},
		{"$-", ":\"$-\""},
		{"$0", ":$0"},
		{"$12", ":$12"},
		{"$1a", ":\"$1a\""},
		{"$-1", ":$-1"},
		{"$:", ":$:"},
		{"@", ":\"@\""},
		{"@@", ":\"@@\""},
		{"$", ":\"$\""},
		{"`", ":`"},
		{"~", ":~"},
		{"!~", ":!~"},
		{"=~", ":=~"},
		{"===", ":==="},
		{"**", ":**"},
		{"-@", ":-@"},
		{"a=", ":a="},
		{"A=", ":A="},
		{"a!=", ":\"a!=\""},
		{"a?b?", ":\"a?b?\""},
		{"$01", ":\"$01\""},
		{"@a=", ":\"@a=\""},
		{"$a=", ":\"$a=\""},
	} {
		if got := Symbol(c.in); got != c.want {
			t.Errorf("Symbol(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestSymbolHashKey(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a", "{a: 1}"},
		{"c d", "{\"c d\": 1}"},
		{"+", "{\"+\": 1}"},
		{"a?", "{a?: 1}"},
		{"a=", "{\"a=\": 1}"},
		{"@x", "{\"@x\": 1}"},
		{"A", "{A: 1}"},
		{"\u00E9", "{\u00E9: 1}"},
		{"a!", "{a!: 1}"},
		{"[]", "{\"[]\": 1}"},
		{"9a", "{\"9a\": 1}"},
		{"a\n", "{\"a\\n\": 1}"},
		{"Foo?", "{Foo?: 1}"},
		{"_", "{_: 1}"},
		{"$a", "{\"$a\": 1}"},
		{"!=", "{\"!=\": 1}"},
		{"<=>", "{\"<=>\": 1}"},
		{"a\u2028", "{\"a\\u2028\": 1}"},
		{"a]", "{\"a]\": 1}"},
	} {
		n := mapOf(tree.NewSym(c.in, meta()), num(1))
		if got, ok := Value(n, true); got != c.want || !ok {
			t.Errorf("Value({%q: 1}) = %s, %v, want %s", c.in, got, ok, c.want)
		}
	}
}

func TestString(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"a\x00\x7F\x1b#{x}#$#@#a \u00E9 \u00A0\u200B\u2028\uFEFF\U0001F600\uE000\U0010FFFF\u0085\u00AD", "\"a\\u0000\\u007F\\e\\#{x}\\#$\\#@#a \u00E9 \u00A0\u200B\\u2028\uFEFF\U0001F600\uE000\\u{10FFFF}\\u0085\u00AD\""},
		{"\"\\\t\r\n\f\v\b\a", "\"\\\"\\\\\\t\\r\\n\\f\\v\\b\\a\""},
		{"#", "\"#\""},
		{"#", "\"#\""},
		{"\xff", `"\xFF"`},
	} {
		if got := String(c.in); got != c.want {
			t.Errorf("String(%q) = %s, want %s", c.in, got, c.want)
		}
	}
}

func TestBinary(t *testing.T) {
	if got, want := Binary([]byte("\x00\x7f\x1b\x80#{\"")), "\"\\x00\\x7F\\e\\x80\\#{\\\"\""; got != want {
		t.Errorf("Binary = %s, want %s", got, want)
	}
}

func meta() tree.Meta {
	return tree.Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "test"})}
}

func num(i int64) *tree.Node { return tree.NewInt(i, meta()) }

func mapOf(kv ...*tree.Node) *tree.Node {
	b := tree.NewMapBuilder(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		b.Set(kv[i], kv[i+1])
	}
	return b.Node(meta())
}

func TestValue(t *testing.T) {
	m := meta()
	big70, _ := new(big.Int).SetString("1180591620717411303424", 10)
	ref := tree.NewRef(tree.NewSeq([]*tree.Node{tree.NewStr("a", m)}, m), m)
	for _, c := range []struct {
		name string
		in   *tree.Node
		want string
		ok   bool
	}{
		{"nil", tree.NewNull(m), "nil", true},
		{"bools", tree.NewSeq([]*tree.Node{tree.NewBool(true, m), tree.NewBool(false, m)}, m), "[true, false]", true},
		{"ints", tree.NewSeq([]*tree.Node{num(-3), tree.NewBigInt(big70, m)}, m), "[-3, 1180591620717411303424]", true},
		{"floats", tree.NewSeq([]*tree.Node{
			tree.NewFloat(1, m), tree.NewFloat(1e20, m), tree.NewFloat(math.Copysign(0, -1), m), tree.NewFloat(math.NaN(), m),
			tree.NewFloat(1e15, m), tree.NewFloat(1e14, m), tree.NewFloat(1e-5, m), tree.NewFloat(math.Inf(-1), m),
		}, m), "[1.0, 1.0e+20, -0.0, NaN, 1.0e+15, 100000000000000.0, 1.0e-05, -Infinity]", true},
		{"empty", tree.NewSeq(nil, m), "[]", true},
		{"empty map", mapOf(), "{}", true},
		{"string keys", mapOf(tree.NewStr("job", m), tree.NewStr(".t", m), tree.NewStr("key", m), tree.NewStr("script", m)),
			`{"job" => ".t", "key" => "script"}`, true},
		{"mixed keys", mapOf(tree.NewSym("a", m), num(1), num(1), tree.NewNull(m), tree.NewNull(m), mapOf(), mapOf(), mapOf()),
			`{a: 1, 1 => nil, nil => {}, {} => {}}`, true},
		{"symbol and bytes", tree.NewSeq([]*tree.Node{tree.NewSym("foo bar", m), tree.NewBytes([]byte{0xc3, 0xa9}, m)}, m),
			`[:"foo bar", "\xC3\xA9"]`, true},
		{"reference", tree.NewSeq([]*tree.Node{ref}, m), "[" + tree.ReferenceToS + "]", false},
	} {
		got, ok := Value(c.in, true)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: Value = %s, %v, want %s, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

// Ruby 3.3's Hash#inspect, the default profile's (ADR-0011), as
// `p({a: 1, "a b": 2, "x"=>[{y: nil}], 1=>2.0, nil=>true})` prints it.
func TestValueRuby33(t *testing.T) {
	m := meta()
	in := mapOf(tree.NewSym("a", m), num(1), tree.NewSym("a b", m), num(2),
		tree.NewStr("x", m), tree.NewSeq([]*tree.Node{mapOf(tree.NewSym("y", m), tree.NewNull(m))}, m),
		num(1), tree.NewFloat(2, m), tree.NewNull(m), tree.NewBool(true, m))
	want33 := `{:a=>1, :"a b"=>2, "x"=>[{:y=>nil}], 1=>2.0, nil=>true}`
	want34 := `{a: 1, "a b": 2, "x" => [{y: nil}], 1 => 2.0, nil => true}`
	if got, ok := Value(in, false); got != want33 || !ok {
		t.Errorf("Ruby 3.3: %s, %v", got, ok)
	}
	if got, ok := Value(in, true); got != want34 || !ok {
		t.Errorf("Ruby 3.4: %s, %v", got, ok)
	}
}
