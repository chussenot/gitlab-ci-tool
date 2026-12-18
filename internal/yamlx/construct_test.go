package yamlx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// aliasBomb is the billion-laughs document: levels of n aliases each.
func aliasBomb(levels, n int) string {
	var sb strings.Builder
	sb.WriteString("a0: &a0 [lol, lol, lol, lol, lol, lol, lol, lol, lol]\n")
	for i := 1; i <= levels; i++ {
		fmt.Fprintf(&sb, "a%d: &a%d [", i, i)
		for j := range n {
			if j > 0 {
				sb.WriteString(", ")
			}
			fmt.Fprintf(&sb, "*a%d", i-1)
		}
		sb.WriteString("]\n")
	}
	return sb.String()
}

func TestAliasBomb(t *testing.T) {
	start := time.Now()
	v, diags := LoadDocument([]byte(aliasBomb(9, 10)), Options{Doc: 1})
	if v != nil || len(diags) != 1 || diags[0].Code != diag.YAMLParsedSize || diags[0].GitLab != msgParsedTooBig || !diags[0].Certain {
		t.Fatalf("got %v, %v", v, diags)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Errorf("took %v", d)
	}
}

func BenchmarkAliasBomb(b *testing.B) {
	doc := []byte(aliasBomb(9, 10))
	for b.Loop() {
		LoadDocument(doc, Options{Doc: 1})
	}
}

func TestDocumentSpans(t *testing.T) {
	file := "a: 1\n---\n\uFEFFkey: [x, \"yz\"]\nnext: |\n  text\n"
	start := strings.Index(file, "\uFEFF")
	piece := []byte(file[start:])
	base := prov.PosOf(7, []byte(file), start)
	v, diags := LoadDocument(piece, Options{Doc: 7, Offset: int(base.Offset), Line: int(base.Line), Col: int(base.Col)})
	if v == nil {
		t.Fatal(diags)
	}
	checked := 0
	check := func(n *tree.Node, text string) {
		t.Helper()
		checked++
		off := strings.Index(file, text)
		want := prov.PosOf(7, []byte(file), off)
		if got := n.Span().Start; got != want {
			t.Errorf("%s at %v, want %v", n, got, want)
		}
		if l := n.Derivation(); l == nil || l.Check() != nil {
			t.Errorf("%s: bad derivation", n)
		}
	}
	m := v.Map()
	for k, x := range m.All() {
		switch k.String() {
		case ":key":
			check(k, "key:")
			check(x, "[x")
			check(x.Item(1), `"yz"`)
		case ":next":
			check(x, "|")
		}
	}
	if checked != 4 {
		t.Errorf("checked %d spans", checked)
	}
	lit, _ := m.Get("next")
	if lit == nil {
		t.Fatal("no next")
	}
	if d, _ := lit.Derivation().Detail().(prov.ParseDetail); d.Lexeme != "  text\n" {
		t.Errorf("lexeme %q", d.Lexeme)
	}
}

func TestDuplicateKeys(t *testing.T) {
	v, diags := LoadDocument([]byte("a: 1\nb: 2\na: 3\n\"c\": 4\n:c: 5\n"), Options{Doc: 1})
	if v == nil {
		t.Fatal(diags)
	}
	if got := v.String(); got != "{a: 3, b: 2, c: 5}" {
		t.Errorf("value %s", got)
	}
	var codes []string
	for _, d := range diags {
		codes = append(codes, string(d.Code))
		if d.Deriv == nil || d.Deriv.Check() != nil {
			t.Errorf("%s: derivation", d)
		}
	}
	if strings.Join(codes, ",") != "LINT001,LINT001" {
		t.Errorf("diagnostics %v", diags)
	}
	if a, _ := v.Map().Get("a"); a.Derivation().Op() != prov.OpDuplicateKey || a.Span().Start.Line != 3 {
		t.Errorf("a: %v at %v", a.Derivation().Op(), a.Span())
	}
}

func TestPlaceholderInReference(t *testing.T) {
	_, diags := LoadDocument([]byte("a: &x !reference [*x]\n"), Options{Doc: 1})
	t.Log(diags)
	_, diags = LoadDocument([]byte("a: !reference [&x {b: *x}]\n"), Options{Doc: 1})
	if len(diags) == 0 || diags[0].Code != diag.TOOLUnsupported || diags[0].Feature != "yaml.anchors" {
		t.Errorf("got %v", diags)
	}
}

func TestSelfAliasMergeKeyWarning(t *testing.T) {
	v, diags := LoadDocument([]byte("job: &j {<<: *j}\n"), Options{Doc: 1})
	if len(diags) != 1 || diags[0].Feature != "yaml.anchors" || strings.Contains(diags[0].Message, "!reference") {
		t.Fatalf("got %v", diags)
	}
	if !strings.Contains(diags[0].Message, "YAML alias cycle") || diags[0].Code != diag.TOOLUnsupported {
		t.Errorf("message %q", diags[0].Message)
	}
	if got := v.String(); got != "{job: {}}" {
		t.Errorf("value %s", got)
	}
}

func TestDepthLimitFromProfile(t *testing.T) {
	p := gitlabversion.DefaultProfile()
	p.MaxYAMLDepth = 3
	_, diags := LoadDocument([]byte("a: {b: {c: 1}}\n"), Options{Doc: 1, Profile: p})
	if len(diags) != 0 {
		t.Errorf("depth 3: %v", diags)
	}
	_, diags = LoadDocument([]byte("a: {b: {c: []}}\n"), Options{Doc: 1, Profile: p})
	if len(diags) != 1 || diags[0].Code != diag.YAMLDepth {
		t.Errorf("depth 4: %v", diags)
	}
}

func FuzzConstruct(f *testing.F) {
	for _, dir := range []string{filepath.Join("testdata", "docs"), filepath.Join("libyaml", "testdata", "psych")} {
		files, _ := filepath.Glob(filepath.Join(dir, "*.yml"))
		for _, file := range files {
			if b, err := os.ReadFile(file); err == nil && len(b) < 4096 {
				f.Add(b)
			}
		}
	}
	f.Add([]byte("a: &a [*a]\nb: {<<: [*a]}\n"))
	f.Add([]byte("? !!omap [{a: 1}]\n: !ruby/hash-with-ivars {elements: {x: 1}}\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		p := gitlabversion.DefaultProfile()
		p.MaxYAMLSizeBytes = 1 << 16
		d, diags := Construct(b, Options{Doc: 1, Offset: 3, Line: 2, Col: 4, Profile: p})
		for _, x := range diags {
			if x.Deriv != nil {
				if err := x.Deriv.Check(); err != nil {
					t.Fatalf("%s: %v", x, err)
				}
			}
		}
		if d == nil {
			return
		}
		raw, _ := d.LoadRaw()
		if raw == nil {
			return
		}
		cgCheckDerivs(t, "raw", raw)
		v, _ := d.Load()
		cgCheckDerivs(t, "loaded", v)
	})
}
