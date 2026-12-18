package yamlx

// The constructor against GitLab itself: testdata/golden/*.jsonl, written by
// testdata/record.rb from Ruby 3.4.13 / Psych 5.2.2 running GitLab's
// Gitlab::Config::Loader::Yaml. These tests need no Ruby.

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// cgRecord is one recorded load (record.rb's `record`).
type cgRecord struct {
	New     *cgErr          `json:"new"`
	Raw     json.RawMessage `json:"raw"`
	Blank   bool            `json:"blank"`
	Memsize int64           `json:"memsize"`
	Load    json.RawMessage `json:"load"`
}

type cgErr struct {
	Class   string `json:"class"`
	Message string `json:"message"`
}

// cgCase is one input with what GitLab made of it.
type cgCase struct {
	name string
	text []byte
	rec  cgRecord
}

func cgReadGolden(t *testing.T, file string) []map[string]json.RawMessage {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", "golden", file))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	var out []map[string]json.RawMessage
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 64<<20)
	for sc.Scan() {
		var m map[string]json.RawMessage
		if err := json.Unmarshal(sc.Bytes(), &m); err != nil {
			t.Fatal(err)
		}
		if _, ok := m["stamp"]; ok {
			continue
		}
		out = append(out, m)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func cgDecode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// cgDocCases reads a golden of whole files (psych, docs).
func cgDocCases(t *testing.T, golden, dir string) []cgCase {
	var out []cgCase
	for _, m := range cgReadGolden(t, golden) {
		name := cgDecode[string](t, m["name"])
		text, err := os.ReadFile(filepath.Join(dir, name+".yml"))
		if err != nil {
			t.Fatal(err)
		}
		var rec cgRecord
		b, _ := json.Marshal(m)
		if err := json.Unmarshal(b, &rec); err != nil {
			t.Fatal(err)
		}
		out = append(out, cgCase{name: name, text: text, rec: rec})
	}
	return out
}

// cgScalarCases reads a scalar golden: each line as a value and as a key.
func cgScalarCases(t *testing.T, golden string) []cgCase {
	var out []cgCase
	for _, m := range cgReadGolden(t, golden) {
		in := cgDecode[string](t, m["in"])
		v := cgDecode[cgRecord](t, m["value"])
		k := cgDecode[cgRecord](t, m["key"])
		out = append(out,
			cgCase{name: "v: " + in, text: []byte("v: " + in + "\n"), rec: v},
			cgCase{name: in + ": v", text: []byte(in + ": v\n"), rec: k})
	}
	return out
}

// cgSettings reads `# settings: name=value ...` from a docs input.
func cgSettings(text []byte) gitlabversion.Profile {
	// Recorded under Ruby 3.4.13 (record.rb); Ruby 3.3's scalar rules are
	// checked by TestTokenizeRuby33 and the compatibility corpus.
	p, _ := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingRuby, "3.4.13")
	line, _, _ := strings.Cut(string(text), "\n")
	rest, ok := strings.CutPrefix(line, "# settings:")
	if !ok {
		return p
	}
	for _, kv := range strings.Fields(rest) {
		k, v, _ := strings.Cut(kv, "=")
		n, _ := strconv.ParseInt(v, 10, 64)
		switch k {
		case gitlabversion.SettingMaxYAMLSizeBytes:
			p.MaxYAMLSizeBytes = n
		case gitlabversion.SettingMaxYAMLDepth:
			p.MaxYAMLDepth = int(n)
		}
	}
	return p
}

// ---- the recorder's tagged JSON, from a tree ----

const cgMaxNodes = 200_000

type cgEncoder struct {
	placeholders map[*tree.Node]*progress
	stack        map[*tree.Node]bool
	budget       int
	cycle        bool
}

var errHuge = fmt.Errorf("huge")

func (e *cgEncoder) value(n *tree.Node) any {
	e.budget--
	if e.budget < 0 {
		panic(errHuge)
	}
	if p, ok := e.placeholders[n]; ok && p.final != nil {
		n = p.final
	}
	v := n.Resolve()
	switch v.Kind() {
	case tree.KindNull:
		return nil
	case tree.KindBool:
		b, _ := v.Bool()
		return b
	case tree.KindInt:
		if i, ok := v.Int(); ok {
			return map[string]any{"int": strconv.FormatInt(i, 10)}
		}
		b, _ := v.BigInt()
		return map[string]any{"int": b.String()}
	case tree.KindFloat:
		f, _ := v.Float()
		return map[string]any{"float": fmt.Sprintf("%016x", math.Float64bits(f))}
	case tree.KindStr:
		s, _ := v.Str()
		return map[string]any{"str": s}
	case tree.KindBytes:
		b, _ := v.Bytes()
		return map[string]any{"bytes": base64.StdEncoding.EncodeToString(b)}
	case tree.KindSym:
		s, _ := v.Sym()
		if !utf8.ValidString(s) {
			return map[string]any{"symbytes": base64.StdEncoding.EncodeToString([]byte(s))}
		}
		return map[string]any{"sym": s}
	case tree.KindSeq, tree.KindMap:
		if e.stack[v] {
			e.cycle = true
			return map[string]any{"cycle": true}
		}
		e.stack[v] = true
		defer delete(e.stack, v)
		if v.Kind() == tree.KindSeq {
			out := []any{}
			for _, it := range v.ItemSlice() {
				out = append(out, e.value(it))
			}
			return map[string]any{"seq": out}
		}
		out := []any{}
		for k, x := range v.Map().All() {
			kk := e.value(k)
			out = append(out, []any{kk, e.value(x)})
		}
		return map[string]any{"map": out}
	case tree.KindRef:
		p, _ := v.RefPayload()
		out := map[string]any{}
		switch p.Kind() {
		case tree.KindSeq:
			if p.Len() > 0 {
				out["seq"] = e.value(p)
			}
		case tree.KindMap:
			if p.Len() > 0 {
				out["map"] = e.value(p)
			}
		default:
			out["scalar"] = e.value(p)
		}
		return map[string]any{"ref": out}
	}
	return map[string]any{"other": v.Kind().String()}
}

func cgEncode(n *tree.Node, placeholders map[*tree.Node]*progress) (v any, cycle bool) {
	e := &cgEncoder{placeholders: placeholders, stack: map[*tree.Node]bool{}, budget: cgMaxNodes}
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(error); !ok || !errors.Is(e, errHuge) {
				panic(r)
			}
			v = map[string]any{"huge": true}
		}
	}()
	return e.value(n), e.cycle
}

// cgErased encodes tree.Erase's output the same way, to check that the
// erased form carries everything the recorder sees.
func cgErased(v any) any {
	switch x := v.(type) {
	case nil, bool:
		return x
	case int64:
		return map[string]any{"int": strconv.FormatInt(x, 10)}
	case *big.Int:
		return map[string]any{"int": x.String()}
	case float64:
		return map[string]any{"float": fmt.Sprintf("%016x", math.Float64bits(x))}
	case string:
		return map[string]any{"str": x}
	case []byte:
		return map[string]any{"bytes": base64.StdEncoding.EncodeToString(x)}
	case tree.Symbol:
		if !utf8.ValidString(string(x)) {
			return map[string]any{"symbytes": base64.StdEncoding.EncodeToString([]byte(x))}
		}
		return map[string]any{"sym": string(x)}
	case []any:
		out := []any{}
		for _, it := range x {
			out = append(out, cgErased(it))
		}
		return map[string]any{"seq": out}
	case tree.ErasedMap:
		out := []any{}
		for _, e := range x {
			out = append(out, []any{cgErased(e.Key), cgErased(e.Value)})
		}
		return map[string]any{"map": out}
	case tree.ErasedRef:
		out := map[string]any{}
		switch p := x.Payload.(type) {
		case []any:
			if len(p) > 0 {
				out["seq"] = cgErased(p)
			}
		case tree.ErasedMap:
			if len(p) > 0 {
				out["map"] = cgErased(p)
			}
		default:
			out["scalar"] = cgErased(p)
		}
		return map[string]any{"ref": out}
	}
	return map[string]any{"other": fmt.Sprintf("%T", v)}
}

// cgNorm drops the recorder's Float#to_s ("s") and canonicalises JSON.
func cgNorm(t *testing.T, v any) string {
	t.Helper()
	var walk func(any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if _, ok := x["float"]; ok {
				delete(x, "s")
			}
			for k, y := range x {
				x[k] = walk(y)
			}
		case []any:
			for i, y := range x {
				x[i] = walk(y)
			}
		}
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var g any
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(walk(g))
	return string(out)
}

func cgHasOther(raw json.RawMessage) bool { return strings.Contains(string(raw), `{"other":`) }

// ---- the comparison ----

type cgStats struct {
	cases, memsizeChecked, memsizeOff int
	worst                             float64
	worstName                         string
}

func cgCheck(t *testing.T, c cgCase, st *cgStats) {
	t.Helper()
	st.cases++
	opts := Options{Doc: 1, Profile: cgSettings(c.text)}
	d, diags := Construct(c.text, opts)
	for _, x := range diags {
		if x.Code != diag.LINTDuplicateKey {
			if d != nil {
				t.Errorf("%s: unexpected diagnostic with a document: %s", c.name, x)
			}
		}
		if x.Deriv != nil {
			if err := x.Deriv.Check(); err != nil {
				t.Errorf("%s: diagnostic derivation: %v", c.name, err)
			}
		}
	}
	if c.rec.New != nil {
		cgCheckNew(t, c, d, diags)
		return
	}
	if cgHasOther(c.rec.Raw) {
		if d != nil || len(diags) != 1 || diags[0].Code != diag.TOOLUnsupported {
			t.Errorf("%s: GitLab built a Ruby object the tool does not model (%s); want TOOL001, got %v", c.name, c.rec.Raw, diags)
		}
		return
	}
	if d == nil {
		t.Errorf("%s: GitLab loads it (%s), the tool says %v", c.name, c.rec.Raw, diags)
		return
	}
	cgCheckDerivs(t, c.name, d.Raw())
	got, cycle := cgEncode(d.Raw(), d.sizer.placeholders)
	want := cgDecode[any](t, c.rec.Raw)
	if g, w := cgNorm(t, got), cgNorm(t, want); g != w {
		t.Errorf("%s: raw value\n got %s\nwant %s", c.name, cgShort(g), cgShort(w))
	} else if !cycle && !strings.Contains(w, `"huge"`) {
		if e := cgNorm(t, cgErased(tree.Erase(d.Raw()))); e != w {
			t.Errorf("%s: erased raw value\n got %s\nwant %s", c.name, cgShort(e), cgShort(w))
		}
	}
	if got := d.Blank(); got != c.rec.Blank {
		t.Errorf("%s: blank? = %v, GitLab %v", c.name, got, c.rec.Blank)
	}
	if !cycle && !strings.Contains(cgNorm(t, want), `"huge"`) {
		est := d.sizer.total(d.Raw()).size
		low := (&deepSizer{placeholders: d.sizer.placeholders, bytesCap: d.sizer.bytesCap, staticSyms: true,
			memo: map[*tree.Node]subtotal{}, onStack: map[*tree.Node]bool{}}).total(d.Raw()).size
		st.memsizeChecked++
		if c.rec.Memsize >= low && c.rec.Memsize <= est {
			est = c.rec.Memsize // within what unknown Symbols leave open
		}
		if est != c.rec.Memsize {
			st.memsizeOff++
			if os.Getenv("CG_MEMSIZE") != "" {
				t.Logf("memsize %s: %d vs %d", c.name, est, c.rec.Memsize)
			}
			r := math.Abs(float64(est-c.rec.Memsize)) / float64(max(c.rec.Memsize, 1))
			if r > st.worst {
				st.worst, st.worstName = r, fmt.Sprintf("%s (%d vs %d)", c.name, est, c.rec.Memsize)
			}
		}
	}
	cgCheckLoad(t, c, d)
}

func cgShort(s string) string {
	if len(s) > 600 {
		return s[:600] + "…"
	}
	return s
}

func cgCheckNew(t *testing.T, c cgCase, d *Document, diags []diag.Diagnostic) {
	t.Helper()
	if d != nil || len(diags) == 0 {
		t.Errorf("%s: GitLab raises %s: %q; the tool constructs it", c.name, c.rec.New.Class, c.rec.New.Message)
		return
	}
	x := diags[len(diags)-1]
	switch c.rec.New.Class {
	case "Gitlab::Config::Loader::FormatError", "Gitlab::Config::Loader::Yaml::DataTooLargeError":
		if x.GitLab != c.rec.New.Message {
			t.Errorf("%s: GitLab says %q, the tool %s %q (%s)", c.name, c.rec.New.Message, x.Code, x.GitLab, x.Message)
		}
	case "ArgumentError":
		if x.Code != diag.YAMLInvalidUTF8 {
			t.Errorf("%s: GitLab raises ArgumentError %q; want YAML010, got %s", c.name, c.rec.New.Message, x)
		}
	default:
		want := c.rec.New.Class + ": " + c.rec.New.Message
		if x.Code != diag.TOOLInternal || !strings.Contains(x.Message, want) {
			t.Errorf("%s: GitLab raises %s; want TOOL002 naming it, got %s", c.name, want, x)
		}
	}
}

func cgCheckLoad(t *testing.T, c cgCase, d *Document) {
	t.Helper()
	var load map[string]json.RawMessage
	if err := json.Unmarshal(c.rec.Load, &load); err != nil {
		t.Fatal(err)
	}
	v, diags := d.Load()
	var fatal *diag.Diagnostic
	for i := range diags {
		if diags[i].IsError() {
			fatal = &diags[i]
		}
	}
	if raw, ok := load["value"]; ok {
		if fatal != nil {
			t.Errorf("%s: load! succeeds in GitLab; the tool says %s", c.name, fatal)
			return
		}
		cgCheckDerivs(t, c.name, v)
		got, _ := cgEncode(v, d.sizer.placeholders)
		if g, w := cgNorm(t, got), cgNorm(t, cgDecode[any](t, raw)); g != w {
			t.Errorf("%s: load! value\n got %s\nwant %s", c.name, cgShort(g), cgShort(w))
		}
		return
	}
	e := cgDecode[cgErr](t, json.RawMessage(mustJSON(load)))
	if fatal == nil {
		t.Errorf("%s: load! raises %s %q; the tool loads it", c.name, e.Class, e.Message)
		return
	}
	if fatal.GitLab != e.Message {
		t.Errorf("%s: load! raises %q; the tool says %s %q", c.name, e.Message, fatal.Code, fatal.GitLab)
	}
	if !fatal.Certain {
		t.Logf("%s: %s is uncertain (%s)", c.name, fatal.Code, fatal.Message)
	}
}

func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// cgCheckDerivs checks the derivation of every node of n (each node once).
func cgCheckDerivs(t *testing.T, name string, n *tree.Node) {
	t.Helper()
	seen := map[*tree.Node]bool{}
	var walk func(n *tree.Node)
	errs := 0
	walk = func(n *tree.Node) {
		if seen[n] || errs > 3 {
			return
		}
		seen[n] = true
		if n.Derivation() == nil {
			t.Errorf("%s: node %s has no derivation", name, n)
			errs++
			return
		}
		if err := n.Derivation().Check(); err != nil {
			t.Errorf("%s: node %s: %v", name, n, err)
			errs++
		}
		if !n.Span().IsValid() && n.Span() != (prov.Span{}) {
			t.Errorf("%s: node %s: invalid span %v", name, n, n.Span())
			errs++
		}
		v := n.Resolve()
		if v != n {
			walk(v)
			return
		}
		switch n.Kind() {
		case tree.KindSeq:
			for _, it := range n.ItemSlice() {
				walk(it)
			}
		case tree.KindMap:
			for k, x := range n.Map().All() {
				walk(k)
				walk(x)
			}
		case tree.KindRef:
			p, _ := n.RefPayload()
			walk(p)
		}
	}
	walk(n)
}

func cgRun(t *testing.T, cases []cgCase) {
	st := &cgStats{}
	for _, c := range cases {
		cgCheck(t, c, st)
	}
	t.Logf("%d cases; memsize estimate differs on %d of %d (worst %.1f%%: %s)",
		st.cases, st.memsizeOff, st.memsizeChecked, 100*st.worst, st.worstName)
	if st.worst > sizeMargin {
		t.Errorf("memsize estimate off by more than the %.0f%% margin: %s", 100*sizeMargin, st.worstName)
	}
}

func TestConstructPsychGolden(t *testing.T) {
	cgRun(t, cgDocCases(t, "psych.jsonl", filepath.Join("libyaml", "testdata", "psych")))
}

func TestConstructDocsGolden(t *testing.T) {
	cgRun(t, cgDocCases(t, "docs.jsonl", filepath.Join("testdata", "docs")))
}

func TestConstructScalarsGolden(t *testing.T) {
	for _, name := range []string{"plain", "quoted", "tagged"} {
		t.Run(name, func(t *testing.T) {
			cgRun(t, cgScalarCases(t, "scalars-"+name+".jsonl"))
		})
	}
}
