package reference

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// ---- builders --------------------------------------------------------------

// line hands out a fresh source line per node, so every node has its own
// position and parse derivation.
var line int32

func meta() tree.Meta {
	line++
	sp := prov.SpanOf(prov.Pos{Doc: 1, Line: line, Col: 1, Offset: line * 100},
		prov.Pos{Doc: 1, Line: line, Col: 2, Offset: line*100 + 1})
	return tree.Meta{Span: sp, Style: prov.StylePlain, Deriv: prov.Parse(sp, prov.ParseDetail{Style: prov.StylePlain})}
}

func str(s string) *tree.Node { return tree.NewStr(s, meta()) }
func num(i int64) *tree.Node  { return tree.NewInt(i, meta()) }
func null() *tree.Node        { return tree.NewNull(meta()) }

// seq builds a sequence; string items become Str nodes.
func seq(items ...any) *tree.Node {
	ns := make([]*tree.Node, len(items))
	for i, it := range items {
		ns[i] = node(it)
	}
	return tree.NewSeq(ns, meta())
}

func node(v any) *tree.Node {
	switch v := v.(type) {
	case *tree.Node:
		return v
	case string:
		return str(v)
	case bool:
		return tree.NewBool(v, meta())
	case int:
		return num(int64(v))
	}
	panic(fmt.Sprintf("node(%T)", v))
}

// m builds a symbolised map from alternating names and values.
func m(kv ...any) *tree.Node {
	b := tree.NewMapBuilder(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		k, ok := kv[i].(*tree.Node)
		if !ok {
			k = tree.NewSym(kv[i].(string), meta())
		}
		b.Set(k, node(kv[i+1]))
	}
	return b.Node(meta())
}

// ref builds !reference [segs...]; string segments become Str nodes.
func ref(segs ...any) *tree.Node { return refOf(seq(segs...)) }

func refOf(payload *tree.Node) *tree.Node {
	mt := meta()
	mt.Tag = "!reference"
	return tree.NewRef(payload, mt)
}

// ---- fixtures --------------------------------------------------------------

// fixtureInputs are the trees GitLab hands the Resolver for each case of
// testdata/compat/reference: after includes and extends, keys symbolised.
var fixtureInputs = map[string]func() *tree.Node{
	"array-index.txtar": func() *tree.Node {
		return m(".t", m("script", seq("zero", "one")), "job", m("script", seq(ref(".t", "script", 1))))
	},
	"array-into-script-flattened.txtar": func() *tree.Node {
		return m(".t", m("script", seq("one", "two")), "job", m("script", seq("first", ref(".t", "script"), "last")))
	},
	"array-replaces-whole-key.txtar": func() *tree.Node {
		return m(".t", m("script", seq("one", "two")), "job", m("script", ref(".t", "script")))
	},
	"circular-self.txtar": func() *tree.Node {
		return m("job", m("script", seq(ref("job", "script"))))
	},
	"circular-two.txtar": func() *tree.Node {
		return m(".a", m("script", seq(ref(".b", "script"))), ".b", m("script", seq(ref(".a", "script"))),
			"job", m("script", seq(ref(".a", "script"))))
	},
	"false-value.txtar": func() *tree.Node {
		return m(".t", m("allow_failure", false), "job", m("allow_failure", ref(".t", "allow_failure"), "script", "echo"))
	},
	"hidden-job-in-included-file.txtar": func() *tree.Node {
		return m(".t", m("script", seq("from-include")), "job", m("script", seq(ref(".t", "script"))))
	},
	"included-file-references-root.txtar": func() *tree.Node {
		return m("job", m("script", seq(ref(".t", "script"))), ".t", m("script", seq("from-root")))
	},
	"into-before-script.txtar": func() *tree.Node {
		return m(".t", m("before_script", seq("prep1", "prep2")),
			"job", m("before_script", seq(ref(".t", "before_script"), "prep3"), "script", "echo"))
	},
	"into-default.txtar": func() *tree.Node {
		return m(".t", m("script", seq("prep")), "default", m("before_script", seq(ref(".t", "script"))),
			"job", m("script", "echo"))
	},
	"into-rules.txtar": func() *tree.Node {
		return m(".r", m("rules", seq(m("if", "$CI_COMMIT_BRANCH == 'main'"), m("when", "never"))),
			"job", m("script", "echo", "rules", seq(ref(".r", "rules"))))
	},
	"into-variables.txtar": func() *tree.Node {
		return m(".v", m("variables", m("A", "1", "B", "2")), "job", m("script", "echo", "variables", ref(".v", "variables")))
	},
	"invalid-empty-sequence.txtar": func() *tree.Node {
		return m("job", m("script", seq(ref())))
	},
	"invalid-number-elements.txtar": func() *tree.Node {
		return m("job", m("script", seq(ref(1, 2))))
	},
	"invalid-one-element.txtar": func() *tree.Node {
		return m(".t", m("script", seq("a")), "job", m("script", seq(ref(".t"))))
	},
	"invalid-scalar-form.txtar": func() *tree.Node {
		return m(".t", m("script", seq("a")), "job", m("script", seq(refOf(str(".t")))))
	},
	"invalid-scalar-nbsp.txtar": func() *tree.Node {
		return m("job", m("script", refOf(str("\u00a0"))))
	},
	"invalid-scalar-null-byte.txtar": func() *tree.Node {
		return m("job", m("script", refOf(str("\x00"))))
	},
	"missing-job.txtar": func() *tree.Node {
		return m("job", m("script", seq(ref(".absent", "script"))))
	},
	"missing-key.txtar": func() *tree.Node {
		return m(".t", m("script", seq("a")), "job", m("script", seq(ref(".t", "nope"))))
	},
	"nested-reference-chain.txtar": func() *tree.Node {
		return m(".a", m("script", seq("a")), ".b", m("script", seq(ref(".a", "script"), "b")),
			"job", m("script", seq(ref(".b", "script"), "job")))
	},
	"null-value.txtar": func() *tree.Node {
		return m(".t", m("image", null()), "job", m("image", ref(".t", "image"), "script", "echo"))
	},
	// extends merged .base into job before the Resolver runs: job keeps its
	// own script, the base's reference stays in .base and is still resolved.
	"reference-in-extended-base-overridden.txtar": func() *tree.Node {
		return m(".t", m("script", seq("t")), ".base", m("script", seq(ref(".t", "script"))),
			"job", m("script", seq("own"), "extends", ".base"))
	},
	"reference-script-and-variables.txtar": func() *tree.Node {
		return m(".setup", m("script", seq("echo setup", "echo more")), ".vars", m("variables", m("A", "1", "B", "2")),
			"job", m("variables", m("A", ref(".vars", "variables", "A"), "C", "3"), "script", seq(ref(".setup", "script"), "make")))
	},
	"scalar-value.txtar": func() *tree.Node {
		return m(".t", m("image", "alpine"), "job", m("image", ref(".t", "image"), "script", "echo"))
	},
	"with-extends-resolution-order.txtar": func() *tree.Node {
		return m(".base", m("script", seq("base"), "image", "base"),
			"job", m("script", seq(ref(".base", "script"), "own"), "image", "base", "extends", ".base"))
	},
}

type expected struct {
	Valid  bool            `json:"valid"`
	Errors []string        `json:"errors"`
	Merged json.RawMessage `json:"merged"`
}

func loadExpected(t *testing.T, file string) expected {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	const marker = "\n-- expected/gitlab-src@v19.7.0-ee.json --\n"
	_, body, ok := strings.Cut(string(b), marker)
	if !ok {
		t.Fatalf("%s: no %q section", file, strings.TrimSpace(marker))
	}
	if i := strings.Index(body, "\n-- "); i >= 0 {
		body = body[:i]
	}
	var e expected
	if err := json.Unmarshal([]byte(body), &e); err != nil {
		t.Fatalf("%s: %v", file, err)
	}
	return e
}

func TestFixtures(t *testing.T) {
	files, err := filepath.Glob("../../testdata/compat/reference/*.txtar")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, file := range files {
		name := filepath.Base(file)
		t.Run(strings.TrimSuffix(name, ".txtar"), func(t *testing.T) {
			build, ok := fixtureInputs[name]
			if !ok {
				t.Fatalf("no input tree for %s: add it to fixtureInputs", name)
			}
			exp := loadExpected(t, file)
			in := build()
			out, ds := Resolve(in, gitlabversion.Profile{})
			var l diag.List
			l.AddAll(ds...)
			view := l.GitLabView()
			checkTree(t, out)

			ours := len(exp.Errors) > 0 && strings.HasPrefix(exp.Errors[0], "!reference ")
			if ours {
				if len(view) == 0 || view[0].GitLab != exp.Errors[0] {
					t.Fatalf("GitLab view = %v, want first error %q", view, exp.Errors[0])
				}
				if len(view) != 1 {
					t.Errorf("GitLab view has %d diagnostics, want 1: %v", len(view), view)
				}
				return
			}
			if len(ds) != 0 {
				t.Fatalf("diagnostics = %v, want none", ds)
			}
			if got, want := toJSON(out), normJSON(t, exp.Merged); got != want {
				t.Errorf("merged\n got %s\nwant %s", got, want)
			}
		})
	}
}

// checkTree asserts that no Ref value is left and every value has a valid
// derivation.
func checkTree(t *testing.T, root *tree.Node) {
	t.Helper()
	tree.Walk(root, func(p prov.Path, n *tree.Node) bool {
		if n.Kind() == tree.KindRef {
			t.Errorf("%s: unresolved reference %v", p, n)
		}
		if err := n.Derivation().Check(); err != nil {
			t.Errorf("%s: %v", p, err)
		}
		return true
	})
}

// toJSON writes n as compact JSON in key order (Sym and Str both as strings).
func toJSON(n *tree.Node) string {
	var b bytes.Buffer
	writeJSON(&b, n)
	return b.String()
}

func writeJSON(b *bytes.Buffer, n *tree.Node) {
	switch n.Kind() {
	case tree.KindNull:
		b.WriteString("null")
	case tree.KindSeq:
		b.WriteByte('[')
		for i, it := range n.Items() {
			if i > 0 {
				b.WriteByte(',')
			}
			writeJSON(b, it)
		}
		b.WriteByte(']')
	case tree.KindMap:
		b.WriteByte('{')
		for i := range n.Map().Len() {
			e := n.Map().At(i)
			if i > 0 {
				b.WriteByte(',')
			}
			b.WriteString(strconv.Quote(tree.KeyString(e.Key)))
			b.WriteByte(':')
			writeJSON(b, e.Value)
		}
		b.WriteByte('}')
	case tree.KindStr, tree.KindSym:
		s, _ := n.Text()
		b.WriteString(strconv.Quote(s))
	default:
		b.WriteString(tree.KeyString(n))
	}
}

// normJSON rewrites raw JSON in toJSON's form, keeping key order.
func normJSON(t *testing.T, raw json.RawMessage) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var b bytes.Buffer
	var walk func() error
	walk = func() error {
		tok, err := dec.Token()
		if err != nil {
			return err
		}
		switch v := tok.(type) {
		case json.Delim:
			open, closer := byte(v), byte(']')
			if v == '{' {
				closer = '}'
			}
			b.WriteByte(open)
			for i := 0; dec.More(); i++ {
				if i > 0 {
					b.WriteByte(',')
				}
				if v == '{' {
					k, err := dec.Token()
					if err != nil {
						return err
					}
					b.WriteString(strconv.Quote(k.(string)) + ":")
				}
				if err := walk(); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil {
				return err
			}
			b.WriteByte(closer)
		case string:
			b.WriteString(strconv.Quote(v))
		case nil:
			b.WriteString("null")
		default:
			fmt.Fprint(&b, v)
		}
		return nil
	}
	if err := walk(); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// ---- unit cases ------------------------------------------------------------

// run resolves root and returns the output, the diagnostics as recorded by a
// List, and the GitLab view's messages.
func run(t *testing.T, root *tree.Node) (*tree.Node, []diag.Diagnostic, []string) {
	t.Helper()
	out, ds := Resolve(root, gitlabversion.Profile{})
	checkTree(t, out)
	var l diag.List
	l.AddAll(ds...)
	var msgs []string
	for _, d := range l.GitLabView() {
		msgs = append(msgs, d.GitLab)
	}
	return out, l.All(), msgs
}

func TestErrors(t *testing.T) {
	for _, c := range []struct {
		name string
		in   *tree.Node
		code diag.Code
		want string // GitLab message; "" for none
	}{
		{"map payload", m("job", m("script", refOf(m(str("job"), str(".t"), str("key"), str("script"))))),
			diag.REFInvalid, `!reference {"job"=>".t", "key"=>"script"} is not valid`},
		{"empty map payload", m("job", m("script", refOf(m()))), diag.REFInvalid, `!reference [] is not valid`},
		{"bare tag", m("job", m("script", refOf(str("")))), diag.REFInvalid, `!reference [] is not valid`},
		{"blank scalar", m("job", m("script", refOf(str(" \t\x00")))), diag.REFInvalid, `!reference [] is not valid`},
		{"null payload", m("job", m("script", refOf(null()))), diag.REFInvalid, `!reference [] is not valid`},
		{"nested sequence item", m("job", m("script", ref(seq("x")))), diag.REFInvalid, `!reference [["x"]] is not valid`},
		{"mixed items", m("job", m("script", ref(".a", "s", 0))), diag.REFInvalid, `!reference [".a", "s", 0] is not valid`},
		{"escaped path", m("job", m("script", ref("a\"#{b}", "é\n"))), diag.REFNotFound,
			`!reference ["a\"\#{b}", "é\n"] could not be found`},
		{"through a scalar", m(".a", m("s", "x"), "job", ref(".a", "s", "t")), diag.REFNotFound,
			`!reference [".a", "s", "t"] could not be found`},
		{"through null", m(".a", null(), "job", ref(".a", "s")), diag.REFNotFound, `!reference [".a", "s"] could not be found`},
		{"through a sequence", m(".a", m("s", seq(m("x", 1))), "job", ref(".a", "s", "0")), diag.REFNotFound,
			`!reference [".a", "s", "0"] could not be found`},
		// Hash#dig fails on the Reference object itself.
		{"through a reference", m(".a", ref(".b"), ".b", m("s", 1), "job", ref(".a", "s")), diag.REFNotFound,
			`!reference [".a", "s"] could not be found`},
		// Keys are Symbols: an Integer key 1 is not :"1".
		{"integer key", m(".a", m(num(1), "x"), "job", ref(".a", "1")), diag.REFNotFound,
			`!reference [".a", "1"] could not be found`},
		{"string key not symbolised", m(".a", m(str("k"), "x"), "job", ref(".a", "k")), diag.REFNotFound,
			`!reference [".a", "k"] could not be found`},
		{"ancestor", m("job", m("script", ref("job"))), diag.REFCircular, `!reference ["job"] is part of a circular chain`},
		{"reference in payload", m("job", ref(ref("a"))), diag.TOOLUnsupported, ""},
		{"non-ASCII binary segment", m("job", ref(tree.NewBytes([]byte{0xc3, 0xa9}, meta())), "é", 1), diag.REFNotFound,
			`!reference ["\xC3\xA9"] could not be found`},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, ds, msgs := run(t, c.in)
			if len(ds) != 1 || ds[0].Code != c.code {
				t.Fatalf("diagnostics = %v, want one %s", ds, c.code)
			}
			got := ""
			if len(msgs) > 0 {
				got = msgs[0]
			}
			if got != c.want {
				t.Errorf("GitLab view = %q, want %q", got, c.want)
			}
		})
	}
}

func TestValues(t *testing.T) {
	big := m("a", 1)
	for _, c := range []struct {
		name string
		in   *tree.Node
		want string
	}{
		{"reference to a reference", m(".a", m("s", "x"), ".b", ref(".a", "s"), "job", ref(".b")),
			`{".a":{"s":"x"},".b":"x","job":"x"}`},
		{"reference before its target", m("job", ref(".b", "v"), ".b", m("v", ref(".a")), ".a", seq(1)),
			`{"job":[1],".b":{"v":[1]},".a":[1]}`},
		{"map holding references", m(".a", m("x", ref(".c"), "y", 2), ".c", 3, "job", ref(".a")),
			`{".a":{"x":3,"y":2},".c":3,"job":{"x":3,"y":2}}`},
		{"quoted numeric key", m(".a", m(tree.NewSym("1", meta()), "one"), "job", ref(".a", "1")),
			`{".a":{"1":"one"},"job":"one"}`},
		{"ASCII binary segment", m(".a", 1, "job", ref(tree.NewBytes([]byte(".a"), meta()))), `{".a":1,"job":1}`},
		{"no flattening", m(".s", seq(seq("a"), "b"), "job", seq(ref(".s"), "c")), `{".s":[["a"],"b"],"job":[[["a"],"b"],"c"]}`},
		{"empty collections are values", m(".a", m(), ".b", seq(), "job", seq(ref(".a"), ref(".b"))),
			`{".a":{},".b":[],"job":[{},[]]}`},
		{"alias of a container holding a reference", m(".a", 1, "x", big, "j1", seq(ref(".a")), "j2", tree.NewAlias(m("k", ref(".a")), prov.Span{}, "anc")),
			`{".a":1,"x":{"a":1},"j1":[1],"j2":{"k":1}}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			out, ds, _ := run(t, c.in)
			if len(ds) != 0 {
				t.Fatalf("diagnostics = %v", ds)
			}
			if got := toJSON(out); got != c.want {
				t.Errorf("got %s, want %s", got, c.want)
			}
		})
	}
}

// A reference used as a map key is never resolved.
func TestKeyNotResolved(t *testing.T) {
	k := ref(".a")
	in := m(".a", 1, "job", m(k, 2))
	out, ds := Resolve(in, gitlabversion.Profile{})
	if len(ds) != 0 {
		t.Fatalf("diagnostics = %v", ds)
	}
	job, _ := out.Get("job")
	if got := job.Map().At(0).Key; got != k {
		t.Errorf("key = %v, want the original reference", got)
	}
}

func TestProvenance(t *testing.T) {
	target := seq("echo a")
	r := ref(".setup", "script")
	in := m(".setup", m("script", target), "job", m("script", r, "other", seq("x")))
	out, _ := Resolve(in, gitlabversion.Profile{})
	job, _ := out.Get("job")
	got, _ := job.Get("script")
	d := got.Derivation()
	if d.Op() != prov.OpReference || d.Stage() != prov.StageReferenced {
		t.Fatalf("derivation = %v", d)
	}
	if len(d.Inputs()) != 2 || d.Inputs()[0] != target.Derivation() || d.Inputs()[1] != r.Derivation() {
		t.Errorf("inputs = %v, want the referenced value's derivation, then the tag's", d.Inputs())
	}
	if pos, ok := d.Pos(); !ok || pos != r.Span() {
		t.Errorf("pos = %v, %v, want the tag site %v", pos, ok, r.Span())
	}
	det, _ := d.Detail().(prov.ReferenceDetail)
	if !det.Target.Equal(prov.KeyPath(".setup", "script")) || det.Tag != r.Span() {
		t.Errorf("detail = %+v", det)
	}
	if got.Span() != target.Span() {
		t.Errorf("span = %v, want the referenced value's %v", got.Span(), target.Span())
	}
	// Unchanged subtrees are shared; the input is untouched.
	setup, _ := in.Get(".setup")
	if s, _ := out.Get(".setup"); s != setup {
		t.Error(".setup was copied")
	}
	other, _ := job.Get("other")
	inJob, _ := in.Get("job")
	if o, _ := inJob.Get("other"); o != other {
		t.Error("job.other was copied")
	}
	if s, _ := inJob.Get("script"); s != r {
		t.Error("input modified")
	}

	// A chain: the outer derivation's input is the inner reference's.
	in = m(".a", m("s", "x"), ".b", ref(".a", "s"), "job", ref(".b"))
	out, _ = Resolve(in, gitlabversion.Profile{})
	b, _ := out.Get(".b")
	j, _ := out.Get("job")
	if in := j.Derivation().Inputs(); len(in) != 2 || in[0] != b.Derivation() {
		t.Errorf("chain inputs = %v, want .b's derivation", in)
	}
}

// Recovery: GitLab stops at the first error; the tool replaces each failed
// reference with null and reports the rest in the extended view only.
func TestRecovery(t *testing.T) {
	r1, r2 := ref(".a", "missing"), ref(".b")
	in := m("j1", m("script", r1), "j2", m("script", seq(r2, "ok")), "j3", m("script", ref("j1", "script")))
	out, ds, msgs := run(t, in)
	if len(ds) != 2 {
		t.Fatalf("diagnostics = %v, want 2", ds)
	}
	if len(msgs) != 1 || msgs[0] != `!reference [".a", "missing"] could not be found` {
		t.Errorf("GitLab view = %q", msgs)
	}
	if ds[1].Reported || ds[1].GitLab != `!reference [".b"] could not be found` {
		t.Errorf("second = %+v, want unreported", ds[1])
	}
	if got := toJSON(out); got != `{"j1":{"script":null},"j2":{"script":[null,"ok"]},"j3":{"script":null}}` {
		t.Errorf("got %s", got)
	}
	j1, _ := out.Get("j1")
	n, _ := j1.Get("script")
	if d := n.Derivation(); d.Op() != prov.OpReference || d.Inputs()[0] != r1.Derivation() {
		t.Errorf("null derivation = %v", d)
	}
}

// The first error is the innermost one, in GitLab's traversal order.
func TestDependentFailsSilently(t *testing.T) {
	_, ds, msgs := run(t, m("a", ref("b"), "b", ref("missing")))
	if len(ds) != 1 || msgs[0] != `!reference ["missing"] could not be found` {
		t.Errorf("diagnostics = %v", ds)
	}
}

func TestCircularChain(t *testing.T) {
	ra := ref(".b", "s")
	rb := ref(".a", "s")
	_, ds, msgs := run(t, m(".a", m("s", ra), ".b", m("s", rb), "job", "x"))
	if len(ds) != 1 || msgs[0] != `!reference [".b", "s"] is part of a circular chain` {
		t.Fatalf("diagnostics = %v", ds)
	}
	rel := ds[0].Related
	if len(rel) != 2 || rel[0].Span != ra.Span() || rel[1].Span != rb.Span() {
		t.Errorf("related = %+v", rel)
	}
	if !ds[0].Path.Equal(prov.KeyPath(".a", "s")) {
		t.Errorf("path = %v", ds[0].Path)
	}
}

func TestTooDeep(t *testing.T) {
	kv := []any{}
	for i := range MaxChain + 1 {
		kv = append(kv, "j"+strconv.Itoa(i), ref("j"+strconv.Itoa(i+1)))
	}
	kv = append(kv, "j"+strconv.Itoa(MaxChain+1), 1)
	_, ds, msgs := run(t, m(kv...))
	if len(ds) != 1 || ds[0].Code != diag.REFTooDeep || len(msgs) != 0 {
		t.Fatalf("diagnostics = %v", ds)
	}

	kv = kv[:0]
	for i := range MaxChain {
		kv = append(kv, "j"+strconv.Itoa(i), ref("j"+strconv.Itoa(i+1)))
	}
	kv = append(kv, "j"+strconv.Itoa(MaxChain), 1)
	if _, ds, _ := run(t, m(kv...)); len(ds) != 0 {
		t.Fatalf("diagnostics at the limit = %v", ds)
	}
}

func TestNil(t *testing.T) {
	if out, ds := Resolve(nil, gitlabversion.Profile{}); out != nil || ds != nil {
		t.Error("Resolve(nil, gitlabversion.Profile{}) is not nil")
	}
}

// The message inspects the payload as the profile's Ruby does (ADR-0011).
func TestInvalidMapRuby34(t *testing.T) {
	prof, err := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingRuby, "3.4.13")
	if err != nil {
		t.Fatal(err)
	}
	_, ds := Resolve(m("job", m("script", refOf(m(str("b"), str("c"))))), prof)
	if len(ds) != 1 || ds[0].GitLab != `!reference {"b" => "c"} is not valid` {
		t.Fatalf("diagnostics = %v", ds)
	}
}
