package render_test

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// golden compares got with testdata/<name>; UPDATE_GOLDEN=1 rewrites it.
func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if os.Getenv("UPDATE_GOLDEN") != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (UPDATE_GOLDEN=1 creates it)", err)
	}
	if string(want) != got {
		t.Errorf("%s differs\n--- want\n%s\n--- got\n%s", name, want, got)
	}
}

// at is a position in document doc.
func at(doc prov.DocID, line, col int) prov.Pos {
	return prov.Pos{Doc: doc, Line: int32(line), Col: int32(col), Offset: int32(line*100 + col)}
}

// parsed is the Meta of a value written at doc:line:col.
func parsed(doc prov.DocID, line, col int) tree.Meta {
	sp := prov.SpanOf(at(doc, line, col), at(doc, line, col+3))
	return tree.Meta{Span: sp, Deriv: prov.Parse(sp, prov.ParseDetail{Lexeme: "x", Style: prov.StylePlain, Tag: "!!str"})}
}

func str(s string, doc prov.DocID, line int) *tree.Node { return tree.NewStr(s, parsed(doc, line, 3)) }
func sym(s string, doc prov.DocID, line int) *tree.Node { return tree.NewSym(s, parsed(doc, line, 1)) }

func mapOf(doc prov.DocID, line int, kv ...*tree.Node) *tree.Node {
	b := tree.NewMapBuilder(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		b.Set(kv[i], kv[i+1])
	}
	return b.Node(parsed(doc, line, 1))
}

func seqOf(doc prov.DocID, line int, items ...*tree.Node) *tree.Node {
	return tree.NewSeq(items, parsed(doc, line, 1))
}

func ref(doc prov.DocID, line int, path ...string) *tree.Node {
	items := make([]*tree.Node, len(path))
	for i, p := range path {
		items[i] = str(p, doc, line)
	}
	return tree.NewRef(seqOf(doc, line, items...), parsed(doc, line, 3))
}

// loadedTree is what the load stage can produce, with the awkward cases.
func loadedTree() *tree.Node {
	root := mapOf(0, 1,
		sym(".setup", 0, 1), mapOf(0, 2,
			sym("script", 0, 2), seqOf(0, 3, str("echo setup", 0, 3), str("echo, [two]", 0, 4))),
		sym("build", 0, 5), mapOf(0, 6,
			sym("script", 0, 6), seqOf(0, 7,
				ref(0, 7, ".setup", "script"),
				tree.NewTmpl("echo $[[ inputs.who | expand_vars ]]", parsed(0, 8, 5))),
			sym("image", 0, 9), tree.NewNull(parsed(0, 9, 8)),
			sym("variables", 0, 10), tree.NewRef(mapOf(0, 10, sym("k", 0, 10), str("v", 0, 10)), parsed(0, 10, 3)),
			sym("when", 0, 11), tree.NewRef(str("on_success", 0, 11), parsed(0, 11, 3)),
			sym("tags", 0, 12), ref(0, 12, "a", "b with, comma", "", "on"),
			sym("empty", 0, 13), seqOf(0, 13),
		),
		tree.NewInt(1, parsed(0, 14, 1)), str("int key", 0, 14),
		sym("1", 0, 15), str("symbol key one", 0, 15),
		sym("on", 0, 16), tree.NewSym("sym-value", parsed(0, 16, 6)),
		tree.NewStr("string key", parsed(0, 17, 1)), tree.NewBool(true, parsed(0, 17, 14)),
		tree.NewNull(parsed(0, 18, 1)), tree.NewFloat(1.5, parsed(0, 18, 4)),
		tree.NewBytes([]byte("bin"), parsed(0, 19, 1)), str("binary key", 0, 19),
		seqOf(0, 20, str("a", 0, 20), str("b", 0, 20)), str("sequence key", 0, 20),
		sym("long", 0, 21), str(strings.Repeat("word ", 30)+"end", 0, 21),
		sym("lit", 0, 22), str("line one\nline two\n", 0, 22),
	)
	return root
}

func TestStageYAMLGolden(t *testing.T) {
	root := loadedTree()
	if err := root.Derivation().Check(); err != nil {
		t.Fatal(err)
	}
	golden(t, "stage/loaded.yaml", render.StageYAML(root))
}

func TestStageYAMLProvenanceGolden(t *testing.T) {
	root := loadedTree()
	names := func(id prov.DocID) string { return []string{"ci.yml"}[id] }
	out := render.StageYAMLProvenance(root, names)
	golden(t, "stage/loaded.prov.yaml", out)
	if got := stripComments(out); got != render.StageYAML(root) {
		t.Errorf("removing the comments does not give StageYAML:\n%s", got)
	}
}

// stripComments removes the " # …" this package appends, leaving everything else.
func stripComments(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		if j := strings.LastIndex(l, " # "); j >= 0 && !strings.ContainsAny(l[j:], "'\"") {
			lines[i] = l[:j]
		}
	}
	return strings.Join(lines, "\n")
}

// events parses text with libyaml and returns a compact trace of the nodes.
func events(t testing.TB, text string) []string {
	t.Helper()
	p := libyaml.NewParser([]byte(text))
	var out []string
	for {
		ev, err := p.Next()
		if err != nil {
			t.Fatalf("libyaml rejects the output: %v\n%s", err, text)
		}
		switch ev.Type {
		case libyaml.StreamEnd:
			return out
		case libyaml.SequenceStart:
			out = append(out, "seq"+tagOf(ev)+flow(ev))
		case libyaml.MappingStart:
			out = append(out, "map"+tagOf(ev)+flow(ev))
		case libyaml.Scalar:
			out = append(out, "scalar"+tagOf(ev)+"="+ev.Value)
		}
	}
}

func tagOf(ev libyaml.Event) string {
	if ev.Tag == "" {
		return ""
	}
	if rest, ok := strings.CutPrefix(ev.Tag, "tag:yaml.org,2002:"); ok {
		return "!" + rest // !str, !binary: the "!!" handle
	}
	return ev.Tag
}

func flow(ev libyaml.Event) string {
	if ev.CollectionStyle == libyaml.FlowStyle {
		return "[flow]"
	}
	return ""
}

// TestStageYAMLShape checks the output with libyaml's parser: the reference
// tags come back as flow sequences with the tag, keys keep their kind.
func TestStageYAMLShape(t *testing.T) {
	out := render.StageYAML(loadedTree())
	ev := strings.Join(events(t, out), "\n")
	for _, want := range []string{
		"seq!reference[flow]\nscalar=.setup\nscalar=script",
		"scalar=echo $[[ inputs.who | expand_vars ]]",
		"map!reference\nscalar=k\nscalar=v",
		"scalar!reference=on_success",
		"seq!reference[flow]\nscalar=a\nscalar=b with, comma\nscalar=\nscalar=on",
		"scalar!str=string key",
		"scalar!binary=Ymlu",
		"scalar=null\nscalar=1.5",
	} {
		if !strings.Contains(ev, want) {
			t.Errorf("events lack %q\n%s\n%s", want, ev, out)
		}
	}
	for _, want := range []string{
		`- !reference [".setup", script]`,
		"tags: !reference [a, 'b with, comma', '', 'on']",
		"variables: !reference\n",
		"when: !reference on_success",
		"'1': symbol key one",
		"\n1: int key\n",
		"'on': :sym-value",
		"!!str string key: true",
		"null: 1.5",
		"!!binary Ymlu: binary key",
		"? - a\n  - b\n: sequence key",
		"- echo $[[ inputs.who | expand_vars ]]",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q\n%s", want, out)
		}
	}
}

func TestStageYAMLTotal(t *testing.T) {
	// Never an error, never a panic: invalid UTF-8, nil payloads, empty things.
	bad := string([]byte{0xff, 'a'})
	n := mapOf(0, 1,
		tree.NewStr(bad, parsed(0, 1, 1)), tree.NewSym(bad, parsed(0, 1, 5)),
		tree.NewSym("", parsed(0, 2, 1)), tree.NewStr("", parsed(0, 2, 5)),
		tree.NewRef(tree.NewNull(parsed(0, 3, 1)), parsed(0, 3, 1)), tree.NewRef(tree.NewSeq(nil, parsed(0, 3, 5)), parsed(0, 3, 6)),
		mapOf(0, 4), tree.NewTmpl("$[[ a ]]", parsed(0, 4, 1)),
	)
	out := render.StageYAML(n)
	events(t, out)
	if render.StageYAML(nil) != "--- null\n" {
		t.Errorf("nil root: %q", render.StageYAML(nil))
	}
}

// mergedTree has an override, an extends and a synthesised value.
func mergedTree() (*tree.Node, render.DocTable) {
	winner := tree.NewStr("b-image", parsed(1, 3, 10))
	loser := tree.NewStr("a-image", parsed(0, 2, 10))
	sp := winner.Span()
	ov := prov.Override(prov.StageIncluded, &sp, winner.Derivation(), []*prov.Derivation{loser.Derivation()},
		prov.OverrideDetail{Cause: prov.OpIncludeMerge, Winner: 1, Losers: []prov.DocID{0}, Edge: 0})
	image := winner.WithDerivation(ov)
	syn := tree.NewSeq([]*tree.Node{tree.NewStr(".pre", tree.Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "edge stage .pre"})}), str("build", 1, 5)},
		tree.Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "stages"})})
	root := mapOf(0, 1,
		sym("stages", 0, 1), syn,
		sym("build", 0, 2), mapOf(0, 2,
			sym("image", 0, 2), image,
			sym("script", 0, 3), seqOf(0, 3, str("make", 0, 3), str("multi\nline text\n", 0, 4)),
			sym("retry", 0, 5), tree.NewInt(2, parsed(0, 5, 8)),
			sym("variables", 0, 6), mapOf(0, 6),
			sym("when", 0, 7), tree.NewNull(parsed(0, 7, 8)),
		),
	)
	return root, docTable{
		{ID: 0, Kind: "root", Display: ".gitlab-ci.yml", Digest: sha256.Sum256([]byte("root"))},
		{ID: 1, Kind: "local", Display: "ci/b.yml", Digest: sha256.Sum256([]byte("b")),
			IncludedBy: &render.DocEdge{Parent: 0, Entry: prov.SpanOf(at(0, 1, 3), at(0, 1, 12)), Index: 0}},
	}
}

type docTable []render.DocInfo

func (d docTable) DocInfos() []render.DocInfo { return d }

func TestProvenanceYAMLGolden(t *testing.T) {
	root, docs := mergedTree()
	out, err := render.ProvenanceYAML(root, render.DocNames(docs))
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "provenance/merged.prov.yaml", out)
	plain, err := render.MergedYAML(root, gitlabversion.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	if got := stripComments(out); got != plain {
		t.Errorf("removing the comments does not give MergedYAML:\n--- want\n%s\n--- got\n%s", plain, got)
	}
	// The override's origin is the winner: ci/b.yml line 3.
	if !strings.Contains(out, "image: b-image # ci/b.yml:3\n") {
		t.Errorf("no origin of the overriding value:\n%s", out)
	}
	if !strings.Contains(out, "# (synthesised)") {
		t.Errorf("no mark for a synthesised value:\n%s", out)
	}
}

// TestProvenanceYAMLKeepsBytes: over the recorded merged_yaml corpus the
// annotated text is the plain text plus comments, and every leaf is annotated
// exactly once.
func TestProvenanceYAMLKeepsBytes(t *testing.T) {
	for _, c := range recordedCases(t) {
		root := fromValue(t, c.merged)
		plain, err := render.MergedYAML(root, gitlabversion.Profile{})
		if err != nil {
			continue
		}
		out, err := render.ProvenanceYAML(root, nil)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if plain != c.yaml {
			t.Fatalf("%s: MergedYAML changed", c.name)
		}
		leaves := len(tree.Leaves(root))
		if got := strings.Count(out, " # (synthesised)"); got != leaves {
			t.Errorf("%s: %d comments for %d leaves", c.name, got, leaves)
		}
		if got := stripCommentsAll(out); got != plain {
			t.Errorf("%s: bytes changed\n--- want\n%s\n--- got\n%s", c.name, plain, got)
		}
		events(t, out) // still valid YAML
	}
}

func stripCommentsAll(s string) string { return strings.ReplaceAll(s, " # (synthesised)", "") }

func TestProvenanceJSONGolden(t *testing.T) {
	root, docs := mergedTree()
	data, err := render.ProvenanceJSON(root, docs)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "provenance/merged.prov.json", string(data))
	checkProvenanceJSON(t, data)
	// A stage tree: references, templates, typed keys.
	data, err = render.ProvenanceJSON(loadedTree(), docs)
	if err != nil {
		t.Fatal(err)
	}
	golden(t, "provenance/loaded.prov.json", string(data))
	checkProvenanceJSON(t, data)
}

// checkProvenanceJSON parses data and checks that every "$prov" in the tree
// is a key of the derivation table, that the table has no unused entry and
// that each entry's inputs and shadowed are keys.
func checkProvenanceJSON(t *testing.T, data []byte) {
	t.Helper()
	v, err := compat.ParseValue(data)
	if err != nil {
		t.Fatalf("not JSON: %v\n%s", err, data)
	}
	tr, _ := v.Get("tree")
	pv, _ := v.Get("$prov")
	table, _ := pv.Get("derivations")
	if table.Kind != compat.Object || len(table.Members) == 0 {
		t.Fatalf("no derivation table: %s", data)
	}
	have := map[string]bool{}
	for i, m := range table.Members {
		if m.Key != strconv.Itoa(i+1) {
			t.Errorf("table key %q at position %d: ids are not dense and ascending", m.Key, i)
		}
		have[m.Key] = true
	}
	used := map[string]bool{}
	var walk func(compat.Value)
	walk = func(n compat.Value) {
		id, ok := n.Get("$prov")
		if !ok {
			t.Fatalf("a value without $prov: %+v", n)
		}
		used[id.Str] = true
		if !have[id.Str] {
			t.Errorf("$prov %s is not in the table", id.Str)
		}
		if items, ok := n.Get("items"); ok {
			for _, it := range items.Items {
				walk(it)
			}
		}
		if es, ok := n.Get("entries"); ok {
			for _, e := range es.Items {
				k, _ := e.Get("key")
				val, _ := e.Get("value")
				walk(k)
				walk(val)
			}
		}
		if r, ok := n.Get("ref"); ok && r.Kind == compat.Object {
			walk(r)
		}
	}
	walk(tr)
	for _, m := range table.Members {
		for _, f := range []string{"inputs", "shadowed"} {
			l, _ := m.Value.Get(f)
			for _, id := range l.Items {
				if !have[id.Str] {
					t.Errorf("derivation %s: %s %s is not in the table", m.Key, f, id.Str)
				}
				used[id.Str] = true
			}
		}
	}
	for k := range have {
		if !used[k] {
			t.Errorf("derivation %s is in the table but nothing refers to it", k)
		}
	}
}

// TestProvenanceJSONBinaryKeys: a binary key is not printed as the text key
// with the same bytes, and need not be valid UTF-8.
func TestProvenanceJSONBinaryKeys(t *testing.T) {
	b := tree.NewMapBuilder(4)
	for _, k := range []*tree.Node{
		tree.NewStr("é", syn()), tree.NewBytes([]byte("é"), syn()),
		tree.ToSym(tree.NewBytes([]byte("\xff"), syn()), syn()), tree.NewBytes([]byte("a"), syn()),
	} {
		b.Set(k, tree.NewNull(syn()))
	}
	data, err := render.ProvenanceJSON(b.Node(syn()), nil)
	if err != nil {
		t.Fatal(err)
	}
	checkProvenanceJSON(t, data)
	for _, want := range []string{`"value": "é"}`, `"value": {"$bytes": "w6k="}}`, `"value": {"$sym": "$bytes:/w=="}}`, `"value": "a"}`} {
		if strings.Count(string(data), want) != 1 {
			t.Errorf("want %s once in\n%s", want, data)
		}
	}
}

func TestProvenanceJSONShared(t *testing.T) {
	// The same derivation under two values is emitted once.
	shared := tree.NewStr("x", parsed(0, 1, 1))
	root := seqOf(0, 1, shared, shared, shared)
	data, err := render.ProvenanceJSON(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	v, _ := compat.ParseValue(data)
	pv, _ := v.Get("$prov")
	table, _ := pv.Get("derivations")
	if len(table.Members) != 2 { // the seq and the string
		t.Errorf("%d derivations, want 2:\n%s", len(table.Members), data)
	}
	if _, err := render.ProvenanceJSON(nil, nil); !errors.Is(err, render.ErrUnrepresentable) {
		t.Errorf("nil root: %v", err)
	}
}

func testDiags() []diag.Diagnostic {
	var l diag.List
	sp := prov.SpanOf(at(0, 3, 8), at(0, 3, 12))
	l.Add(diag.New(diag.EXTCircular, prov.KeyPath("build", "extends"), &sp).
		WithGitLab("build: circular dependency detected in `extends`").
		WithMessage("build extends itself through .base").
		WithRelated(
			diag.Related{Label: "first definition", Span: prov.SpanOf(at(0, 1, 1), at(0, 1, 6)), Path: prov.KeyPath(".base")},
			diag.Related{Label: "extended by test", Span: prov.SpanOf(at(1, 7, 3), at(1, 7, 9))}))
	l.Add(diag.New(diag.LINTDuplicateKey, prov.KeyPath("a\"b", "script").Index(0), nil).WithStage(prov.StageLoaded).WithMessage("key repeated: \u00e9\x00\xff"))
	l.Add(diag.Unsupported("include.remote", prov.StageIncluded, prov.KeyPath("include"), &sp))
	return l.All()
}

func TestDiagnosticsText(t *testing.T) {
	docs := docTable{{ID: 0, Display: "a.yml"}, {ID: 1, Display: "ci/b.yml"}}
	out := render.Diagnostics(testDiags(), render.DocNames(docs))
	golden(t, "diagnostics/list.txt", out)
	first := strings.SplitN(out, "\n", 2)[0]
	if !strings.HasPrefix(first, "a.yml:3:8: error EXT004: build extends itself") {
		t.Errorf("first line: %q", first)
	}
	if render.Diagnostics(nil, nil) != "" {
		t.Error("no diagnostics must give no text")
	}
}

func TestJSONEnvelopeGolden(t *testing.T) {
	root, docs := mergedTree()
	names := render.DocNames(docs)
	merged, err := render.MergedJSON(root, gitlabversion.Profile{})
	if err != nil {
		t.Fatal(err)
	}
	out := render.JSONEnvelope("dump", merged, testDiags(), names)
	golden(t, "envelope/dump.json", string(out))
	v, err := compat.ParseValue(out)
	if err != nil {
		t.Fatalf("envelope is not JSON: %v\n%s", err, out)
	}
	if s, _ := v.Get("schema"); s.Str != "gitlab-ci-tool/v1" || v.Members[0].Key != "schema" {
		t.Errorf("schema is not the first member: %s", out)
	}
	if got, _ := v.Get("diagnostics"); len(got.Items) != 3 {
		t.Errorf("%d diagnostics", len(got.Items))
	}
	// Empty and nil.
	empty := render.JSONEnvelope("check", nil, nil, nil)
	golden(t, "envelope/empty.json", string(empty))
	if _, err := compat.ParseValue(empty); err != nil {
		t.Fatal(err)
	}
	// Provenance data nests too.
	pd, _ := render.ProvenanceJSON(root, docs)
	if _, err := compat.ParseValue(render.JSONEnvelope("dump", pd, nil, names)); err != nil {
		t.Fatal(err)
	}
}

// TestOutputsDeterministic renders everything repeatedly, from several
// goroutines and with GOMAXPROCS=1, and requires identical bytes.
func TestOutputsDeterministic(t *testing.T) {
	all := func() string {
		root, docs := mergedTree()
		names := render.DocNames(docs)
		var sb strings.Builder
		my, _ := render.MergedYAML(root, gitlabversion.Profile{})
		pj, _ := render.ProvenanceJSON(root, docs)
		mj, _ := render.MergedJSON(root, gitlabversion.Profile{})
		py, _ := render.ProvenanceYAML(root, names)
		lt := loadedTree()
		sb.WriteString(my)
		sb.Write(pj)
		sb.Write(render.JSONEnvelope("dump", mj, testDiags(), names))
		sb.WriteString(py)
		sb.WriteString(render.StageYAML(lt))
		sb.WriteString(render.StageYAMLProvenance(lt, names))
		sb.WriteString(render.Diagnostics(testDiags(), names))
		sb.WriteString(render.Derivation(root.Derivation(), names))
		return sb.String()
	}
	want := all()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if all() != want {
					t.Error("output differs between runs")
					return
				}
			}
		}()
	}
	wg.Wait()
	old := runtime.GOMAXPROCS(1)
	defer runtime.GOMAXPROCS(old)
	if all() != want {
		t.Error("output differs with GOMAXPROCS=1")
	}
	if bytes.Contains([]byte(want), []byte("0x")) {
		t.Error("output contains a pointer")
	}
}

// FuzzStageRender: StageYAML never fails or panics, is deterministic, and its
// output is always valid YAML; the provenance outputs are deterministic too.
func FuzzStageRender(f *testing.F) {
	for _, s := range []string{"", "\x0a\x03\x04abc\x04\xff\x00", "\x0b\x02\x04hello world\n\x05  x", "\x0b\x03\x0a\x02\x01\x02\x04a:b", "\x0d\x0b\x03\x04a\x04b"} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) { checkStage(t, data) })
}

func TestStageProperties(t *testing.T) {
	x := uint32(7)
	for i := range 3000 {
		data := make([]byte, 8+i%80)
		for j := range data {
			x = x*1664525 + 1013904223
			data[j] = byte(x >> 24)
		}
		checkStage(t, data)
	}
}

// stageNode extends the fuzz decoder with !reference and template nodes.
func stageNode(d *decoder, depth int) *tree.Node {
	switch k := d.next() % 16; {
	case k == 12 && depth < 5:
		return tree.NewRef(stageNode(d, depth+1), syn())
	case k == 13:
		return tree.NewTmpl("$[[ "+d.str()+" ]]", syn())
	case k == 14 && depth < 5:
		n := int(d.next() % 4)
		items := make([]*tree.Node, n)
		for i := range items {
			items[i] = stageNode(d, depth+1)
		}
		return tree.NewSeq(items, syn())
	case k == 15 && depth < 5:
		n := int(d.next() % 4)
		b := tree.NewMapBuilder(n)
		for range n {
			b.Set(stageNode(d, 5), stageNode(d, depth+1))
		}
		return b.Node(syn())
	}
	return d.node(depth)
}

func checkStage(t testing.TB, data []byte) {
	root := stageNode(&decoder{data: data}, 0)
	y := render.StageYAML(root)
	if y != render.StageYAML(root) {
		t.Fatalf("StageYAML is not deterministic for %x", data)
	}
	p := libyaml.NewParser([]byte(y))
	for {
		ev, err := p.Next()
		if err != nil {
			t.Fatalf("invalid YAML for %x: %v\n%s", data, err, y)
		}
		if ev.Type == libyaml.StreamEnd {
			break
		}
	}
	a := render.StageYAMLProvenance(root, nil)
	if a != render.StageYAMLProvenance(root, nil) {
		t.Fatalf("StageYAMLProvenance is not deterministic for %x", data)
	}
	if got := strings.ReplaceAll(a, " # (synthesised)", ""); got != y {
		t.Fatalf("annotation changed bytes for %x:\n--- want\n%s\n--- got\n%s", data, y, got)
	}
	j1, e1 := render.ProvenanceJSON(root, nil)
	j2, e2 := render.ProvenanceJSON(root, nil)
	if string(j1) != string(j2) || (e1 == nil) != (e2 == nil) {
		t.Fatalf("ProvenanceJSON is not deterministic for %x", data)
	}
	if e1 == nil {
		if _, err := compat.ParseValue(j1); err != nil && !strings.Contains(string(j1), `"$`) {
			t.Fatalf("ProvenanceJSON does not parse for %x: %v", data, err)
		}
	}
}
