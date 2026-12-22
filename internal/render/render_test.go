package render_test

import (
	"errors"
	"math"
	"math/big"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func TestMergedJSONRecorded(t *testing.T) {
	for _, c := range recordedCases(t) {
		out, err := render.MergedJSON(fromValue(t, c.merged), gitlabversion.Profile{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		got, err := compat.ParseValue(out)
		if err != nil {
			t.Errorf("%s: output does not parse: %v", c.name, err)
			continue
		}
		if d := compat.Diff(c.merged, got); d != "" {
			t.Errorf("%s: %s", c.name, d)
		}
		if !strings.HasSuffix(string(out), "}\n") {
			t.Errorf("%s: no trailing newline", c.name)
		}
	}
}

func TestMergedJSONTags(t *testing.T) {
	b := tree.NewMapBuilder(0)
	add := func(k string, v *tree.Node) { b.Set(tree.NewStr(k, syn()), v) }
	add("sym", tree.NewSym("x", syn()))
	add("inf", tree.NewFloat(math.Inf(-1), syn()))
	add("nan", tree.NewFloat(math.NaN(), syn()))
	add("f", tree.NewFloat(1e20, syn()))
	add("bytes", tree.NewBytes([]byte{0xff, 0}, syn()))
	add("utf8bytes", tree.NewBytes([]byte("abc"), syn()))
	add("textbytes", tree.NewBytes([]byte("é"), syn()))
	add("symbytes", tree.ToSym(tree.NewBytes([]byte("é"), syn()), syn()))
	add("big", tree.NewBigInt(new(big.Int).Lsh(big.NewInt(1), 70), syn()))
	add("esc", tree.NewStr("a\"b\\c\n\x01é", syn()))
	add("empty", tree.NewSeq(nil, syn()))
	b.Set(tree.NewInt(1, syn()), tree.NewNull(syn()))
	b.Set(tree.NewSym("1", syn()), tree.NewBool(true, syn())) // same stringified key: last value wins, first position
	out, err := render.MergedJSON(b.Node(syn()), gitlabversion.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	want := `{
  "sym": {"$sym": "x"},
  "inf": {"$float": "-inf"},
  "nan": {"$float": "nan"},
  "f": 1.0e+20,
  "bytes": {"$bytes": "/wA="},
  "utf8bytes": "abc",
  "textbytes": {"$bytes": "w6k="},
  "symbytes": {"$sym": "$bytes:w6k="},
  "big": {"$bigint": "1180591620717411303424"},
  "esc": "a\"b\\c\n\u0001é",
  "empty": [],
  "1": true
}
`
	if string(out) != want {
		t.Errorf("got\n%s\nwant\n%s", out, want)
	}
}

func TestMergedYAMLKeysAndErrors(t *testing.T) {
	b := tree.NewMapBuilder(0)
	b.Set(tree.NewInt(1, syn()), tree.NewStr("a", syn()))
	b.Set(tree.NewSym("1", syn()), tree.NewStr("b", syn()))
	b.Set(tree.NewNull(syn()), tree.NewInt(2, syn()))
	b.Set(tree.NewFloat(1.5, syn()), tree.NewInt(3, syn()))
	got, err := render.MergedYAML(b.Node(syn()), gitlabversion.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\n'1': b\n'': 2\n'1.5': 3\n"; got != want {
		t.Errorf("got %q want %q", got, want)
	}
	for name, n := range map[string]*tree.Node{
		"bad utf8":                 tree.NewStr("\xff", syn()),
		"seq key with a reference": keyed(tree.NewSeq([]*tree.Node{tree.NewRef(tree.NewSeq([]*tree.Node{tree.NewStr(".x", syn())}, syn()), syn())}, syn())),
		"bad sym":                  tree.NewSym("\xff", syn()),
	} {
		if _, err := render.MergedYAML(n, gitlabversion.Profile{}); !errors.Is(err, render.ErrUnrepresentable) {
			t.Errorf("%s: err = %v", name, err)
		}
		if _, err := render.MergedJSON(n, gitlabversion.Profile{}); name == "bad utf8" && !errors.Is(err, render.ErrUnrepresentable) {
			t.Errorf("%s json: err = %v", name, err)
		}
	}
	if _, err := render.MergedYAML(nil, gitlabversion.Profile{}); err == nil {
		t.Error("nil root")
	}
}

// TestCollectionAndReferenceKeys: deep_stringify_keys writes a Seq or Map key
// with the profile's Ruby's inspect and a !reference key with Object#to_s, as
// recorded in testdata/compat/yaml/div-11-nonstring-keys (both Rubies) and
// div-34-reference-key.
func TestCollectionAndReferenceKeys(t *testing.T) {
	b := tree.NewMapBuilder(0)
	b.Set(tree.NewSeq([]*tree.Node{tree.NewStr("a", syn()), tree.NewStr("b", syn())}, syn()), tree.NewStr("seq_key", syn()))
	b.Set(keyed(tree.NewStr("x", syn())), tree.NewStr("map_key", syn()))
	b.Set(tree.NewRef(tree.NewSeq([]*tree.Node{tree.NewStr("a", syn())}, syn()), syn()), tree.NewStr("v", syn()))
	root := b.Node(syn())
	ruby34, _ := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingRuby, "3.4.13")
	for _, c := range []struct {
		prof gitlabversion.Profile
		hash string
	}{{gitlabversion.DefaultProfile(), `{\"x\"=>1}`}, {ruby34, `{\"x\" => 1}`}} {
		got, err := render.MergedYAML(root, c.prof)
		if err != nil {
			t.Fatal(err)
		}
		want := "---\n'[\"a\", \"b\"]': seq_key\n'" + strings.ReplaceAll(c.hash, `\"`, `"`) + "': map_key\n\"#<Gitlab::Ci::Config::Yaml::Tags::Reference:0xXXXXXXXX>\": v\n"
		if got != want {
			t.Errorf("merged_yaml\n got %q\nwant %q", got, want)
		}
		js, err := render.MergedJSON(root, c.prof)
		if err != nil {
			t.Fatal(err)
		}
		wantJS := `{
  "[\"a\", \"b\"]": "seq_key",
  "` + c.hash + `": "map_key",
  "#<Gitlab::Ci::Config::Yaml::Tags::Reference:0xXXXXXXXX>": "v"
}
`
		if string(js) != wantJS {
			t.Errorf("merged JSON\n got %s\nwant %s", js, wantJS)
		}
	}
}

func keyed(k *tree.Node) *tree.Node {
	b := tree.NewMapBuilder(1)
	b.Set(k, tree.NewInt(1, syn()))
	return b.Node(syn())
}

func TestDerivationText(t *testing.T) {
	doc := func(id prov.DocID) string { return [...]string{"a.yml", "b.yml"}[id] }
	sp := func(d prov.DocID, l, c int32) prov.Span {
		return prov.SpanOf(prov.Pos{Doc: d, Line: l, Col: c, Offset: l*10 + c}, prov.Pos{Doc: d, Line: l, Col: c + 3, Offset: l*10 + c + 3})
	}
	loser := prov.Parse(sp(0, 2, 8), prov.ParseDetail{Lexeme: "ruby", Style: prov.StylePlain})
	winner := prov.Parse(sp(1, 3, 8), prov.ParseDetail{Lexeme: "go", Style: prov.StylePlain})
	over := prov.Override(prov.StageIncluded, ptr(sp(1, 3, 8)), winner, []*prov.Derivation{loser}, prov.OverrideDetail{Cause: prov.OpIncludeMerge, Edge: 0})
	inj := prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "edge stage .pre"})
	if err := over.Check(); err != nil {
		t.Fatal(err)
	}
	got := render.Derivation(over, doc)
	want := `included override b.yml:3:8-3:11 {` + over.Detail().String() + `}
  loaded parse b.yml:3:8-3:11 {` + winner.Detail().String() + `}
  overrides:
    loaded parse a.yml:2:8-2:11 {` + loser.Detail().String() + `}
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
	if g := render.Derivation(inj, nil); g != "merged inject {edge stage .pre}\n" {
		t.Errorf("inject: %q", g)
	}
	if g := render.Derivation(loser, nil); !strings.HasPrefix(g, "loaded parse doc0:2:8-2:11 {") {
		t.Errorf("default names: %q", g)
	}
	if render.Derivation(nil, nil) == "" {
		t.Error("nil")
	}
	// A derivation shared by two inputs is expanded once.
	shared := prov.Override(prov.StageExtended, ptr(sp(1, 3, 8)), winner, []*prov.Derivation{winner}, prov.OverrideDetail{Cause: prov.OpExtends, Edge: -1})
	out := render.Derivation(shared, nil)
	if strings.Count(out, "loaded parse") != 1 || !strings.Contains(out, "#1 loaded parse") || !strings.Contains(out, "-> #1") {
		t.Errorf("shared:\n%s", out)
	}
}

func ptr[T any](v T) *T { return &v }

// decode builds a tree from fuzz bytes: every byte string maps to a tree.
type decoder struct {
	data []byte
	pos  int
}

func (d *decoder) next() byte {
	if d.pos >= len(d.data) {
		return 0
	}
	b := d.data[d.pos]
	d.pos++
	return b
}

func (d *decoder) str() string {
	n := int(d.next() % 12)
	end := min(d.pos+n, len(d.data))
	s := string(d.data[d.pos:end])
	d.pos = end
	return s
}

func (d *decoder) node(depth int) *tree.Node {
	k := d.next() % 12
	if depth > 4 && k >= 9 {
		k = 0
	}
	switch k {
	case 0:
		return tree.NewNull(syn())
	case 1:
		return tree.NewBool(d.next()&1 == 1, syn())
	case 2:
		return tree.NewInt(int64(int8(d.next()))*int64(d.next()), syn())
	case 3:
		return tree.NewFloat([...]float64{0, 1.5, -2e30, math.Inf(1), math.NaN(), 1e-7}[d.next()%6], syn())
	case 4, 5:
		return tree.NewStr(d.str(), syn())
	case 6:
		return tree.NewSym(d.str(), syn())
	case 7:
		return tree.NewBytes([]byte(d.str()), syn())
	case 8:
		return tree.NewBigInt(new(big.Int).Lsh(big.NewInt(int64(d.next())+1), 70), syn())
	case 9, 10:
		n := int(d.next() % 4)
		items := make([]*tree.Node, n)
		for i := range items {
			items[i] = d.node(depth + 1)
		}
		return tree.NewSeq(items, syn())
	}
	n := int(d.next() % 4)
	b := tree.NewMapBuilder(n)
	for range n {
		b.Set(d.node(5), d.node(depth+1)) // scalar-ish keys: depth 5 stops collections
	}
	return b.Node(syn())
}

func checkRender(t testing.TB, data []byte) {
	root := (&decoder{data: data}).node(0)
	y1, e1 := render.MergedYAML(root, gitlabversion.Profile{})
	y2, e2 := render.MergedYAML(root, gitlabversion.Profile{})
	if y1 != y2 || (e1 == nil) != (e2 == nil) {
		t.Fatalf("YAML is not deterministic for %x", data)
	}
	j1, f1 := render.MergedJSON(root, gitlabversion.Profile{})
	j2, f2 := render.MergedJSON(root, gitlabversion.Profile{})
	if string(j1) != string(j2) || (f1 == nil) != (f2 == nil) {
		t.Fatalf("JSON is not deterministic for %x", data)
	}
	if f1 == nil {
		if _, err := compat.ParseValue(j1); err != nil {
			// A map with the single key "$sym" etc. is the documented ambiguity.
			if !strings.Contains(string(j1), `"$`) {
				t.Fatalf("JSON does not parse: %v\n%s", err, j1)
			}
		}
	}
	if e1 == nil && !strings.HasPrefix(y1, "---") {
		t.Fatalf("YAML without document start: %q", y1)
	}
}

func FuzzRender(f *testing.F) {
	for _, s := range []string{"", "\x0a\x03\x04abc\x04\xff\x00", "\x0b\x02\x04hello world\n\x05  x", "\x0b\x03\x0a\x02\x01\x02\x04a:b"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) { checkRender(t, data) })
}

// TestRenderProperties runs the fuzz property on a fixed pseudo-random corpus
// so it is part of every `go test`.
func TestRenderProperties(t *testing.T) {
	x := uint32(1)
	for i := range 3000 {
		data := make([]byte, 8+i%80)
		for j := range data {
			x = x*1664525 + 1013904223
			data[j] = byte(x >> 24)
		}
		checkRender(t, data)
	}
}
