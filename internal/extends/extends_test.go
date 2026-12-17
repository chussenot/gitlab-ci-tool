package extends

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func TestProvenanceIncludeChain(t *testing.T) {
	b := &builder{}
	root := b.fromJSON(t, `{
		".base-template": {"image": "alpine", "tags": ["docker"], "script": ["make"]},
		".go-template": {"extends": ".base-template"},
		"build": {"extends": ".go-template", "image": "golang:1.25"}}`)
	out, l := run(t, root)
	if l.Len() != 0 {
		t.Fatalf("diagnostics: %v", l.All())
	}
	goName := get(t, root, "build/extends")
	baseName := get(t, root, ".go-template/extends")
	if get(t, out, ".base-template") != get(t, root, ".base-template") {
		t.Error(".base-template was copied")
	}
	for _, p := range []string{"build/tags", "build/tags/0", "build/script"} {
		c := chainOf(t, get(t, out, p))
		if got, want := names(c), []string{"build", ".go-template", ".base-template"}; !slices.Equal(got, want) {
			t.Errorf("%s chain %v, want %v", p, got, want)
		}
		if c[0].Pos != (prov.Span{}) || c[1].Pos != goName.Span() || c[2].Pos != baseName.Span() {
			t.Errorf("%s chain positions %+v", p, c)
		}
		src := get(t, root, ".base-template"+strings.TrimPrefix(p, "build"))
		if o := get(t, out, p).Derivation().Origins(); len(o) != 1 || o[0] != src.Derivation() {
			t.Errorf("%s origins %v", p, o)
		}
	}
	img := get(t, out, "build/image").Derivation()
	if img.Op() != prov.OpOverride || img.Detail().(prov.OverrideDetail).Cause != prov.OpExtends {
		t.Fatalf("build.image derivation %v", img)
	}
	if sh := img.Shadowed(); len(sh) != 1 || sh[0].Op() != prov.OpExtends {
		t.Fatalf("build.image shadowed %v", sh)
	}
	if got := names(chainOf(t, get(t, out, ".go-template/image"))); !slices.Equal(got, []string{".go-template", ".base-template"}) {
		t.Errorf(".go-template.image chain %v", got)
	}
}

func TestProvenanceNestedMaps(t *testing.T) {
	b := &builder{}
	out, _ := run(t, b.fromJSON(t, `{
		".c": {"v": {"C": "c"}},
		".b": {"extends": ".c", "v": {"B": "b"}},
		"job": {"extends": ".b", "v": {"J": "j"}}}`))
	for p, want := range map[string][]string{
		"job/v/C": {"job", ".b", ".c"},
		"job/v/B": {"job", ".b"},
		".b/v/C":  {".b", ".c"},
	} {
		if got := names(chainOf(t, get(t, out, p))); !slices.Equal(got, want) {
			t.Errorf("%s chain %v, want %v", p, got, want)
		}
	}
	if op := get(t, out, "job/v/J").Derivation().Op(); op != prov.OpParse {
		t.Errorf("own value job.v.J has op %v", op)
	}
}

func TestMergeCases(t *testing.T) {
	// Each result was checked by running lib/gitlab/ci/config/extendable.rb
	// at the pin.
	tests := []struct{ name, in, want string }{
		{"nested maps and two levels",
			`{".a": {"extends": ".b", "v": {"A": 1, "B": 1}}, ".b": {"v": {"B": 2, "C": 2}, "w": 1},
			  ".c": {"w": 2, "v": {"D": 3}}, "job": {"extends": [".a", ".c"], "v": {"A": 9}}}`,
			`{".a": {"v": {"B": 1, "C": 2, "A": 1}, "w": 1, "extends": ".b"}, ".b": {"v": {"B": 2, "C": 2}, "w": 1},
			  ".c": {"w": 2, "v": {"D": 3}}, "job": {"v": {"B": 1, "C": 2, "A": 9, "D": 3}, "w": 2, "extends": [".a", ".c"]}}`},
		{"diamond",
			`{".d": {"x": 1}, ".l": {"extends": ".d", "l": 1}, ".r": {"extends": ".d", "x": 2}, "job": {"extends": [".l", ".r"]}}`,
			`{".d": {"x": 1}, ".l": {"x": 1, "extends": ".d", "l": 1}, ".r": {"x": 2, "extends": ".d"}, "job": {"x": 2, "extends": [".l", ".r"], "l": 1}}`},
		{"non-map entries untouched",
			`{"stages": ["a"], ".v": {"A": "1"}, "job": {"extends": ".v"}}`,
			`{"stages": ["a"], ".v": {"A": "1"}, "job": {"A": "1", "extends": ".v"}}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := &builder{}
			out, l := run(t, b.fromJSON(t, tt.in))
			if l.Len() != 0 {
				t.Fatalf("diagnostics: %v", l.All())
			}
			equalValue(t, out, b.fromJSON(t, tt.want))
		})
	}
}

func TestNoExtendsSharesRoot(t *testing.T) {
	b := &builder{}
	root := b.fromJSON(t, `{"job": {"script": "x"}, "stages": ["a"]}`)
	if out, ds := Resolve(root, gitlabversion.DefaultProfile()); out != root || len(ds) != 0 {
		t.Fatalf("root copied or diagnostics: %v", ds)
	}
	s := b.fromJSON(t, `"scalar"`)
	if out, _ := Resolve(s, gitlabversion.DefaultProfile()); out != s {
		t.Fatal("non-map root not returned as is")
	}
}

// chain returns j0 extends j1 … j(n-1) extends jn, jn plain: n extends.
func chain(n int, reverse bool) string {
	var entries []string
	for i := range n {
		entries = append(entries, fmt.Sprintf(`"j%d": {"extends": "j%d"}`, i, i+1))
	}
	entries = append(entries, fmt.Sprintf(`"j%d": {"script": "x"}`, n))
	if reverse {
		slices.Reverse(entries)
	}
	return "{" + strings.Join(entries, ", ") + "}"
}

func TestErrors(t *testing.T) {
	// Each message was checked by running lib/gitlab/ci/config/extendable.rb
	// at the pin.
	tests := []struct {
		name, in string
		code     diag.Code
		gitlab   string
	}{
		{"names are to_s", `{"x": {"extends": [null, 1, 1.5, true]}, "1": {"s": 1}}`,
			diag.EXTUnknownBase, "x: unknown keys in `extends` (, 1.5, true)"},
		{"empty string", `{"job": {"extends": ""}}`, diag.EXTUnknownBase, "job: unknown keys in `extends` ()"},
		{"nested array inspected", `{"job": {"extends": [["a", 1, null]]}}`,
			diag.EXTUnknownBase, "job: unknown keys in `extends` ([\"a\", 1, nil])"},
		{"invalid, duplicates kept", `{".b": [1], "job": {"extends": [".b", ".b"]}}`,
			diag.EXTInvalidBase, "job: invalid base hashes in `extends` (.b, .b)"},
		{"unknown before invalid", `{".b": [1], "job": {"extends": [".b", ".c"]}}`,
			diag.EXTUnknownBase, "job: unknown keys in `extends` (.c)"},
		{"circular names the first entry", `{"a": {"extends": ".b"}, ".b": {"extends": "a"}}`,
			diag.EXTCircular, "a: circular dependency detected in `extends`"},
		{"self", `{"job": {"extends": "job"}}`, diag.EXTSelf, "job: circular dependency detected in `extends`"},
		{"12 extends: 11 ancestors", chain(12, false), diag.EXTTooDeep, "j11: nesting too deep in `extends`"},
		{"12 extends, deepest entry first", chain(12, true), diag.EXTTooDeep, "j11: nesting too deep in `extends`"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, l := run(t, (&builder{}).fromJSON(t, tt.in))
			if got := gitlabErrors(l); !slices.Equal(got, []string{tt.gitlab}) {
				t.Fatalf("GitLab view %q, want %q", got, tt.gitlab)
			}
			if d, _ := l.Fatal(); d.Code != tt.code || d.Message == "" || d.Deriv == nil {
				t.Errorf("diagnostic %+v, want code %s", d, tt.code)
			}
		})
	}
}

func TestElevenExtendsResolve(t *testing.T) {
	out, l := run(t, (&builder{}).fromJSON(t, chain(11, false)))
	if l.Len() != 0 {
		t.Fatalf("diagnostics: %v", l.All())
	}
	if got := names(chainOf(t, get(t, out, "j0/script"))); len(got) != 12 {
		t.Errorf("j0.script chain %v", got)
	}
}

func TestRecovery(t *testing.T) {
	b := &builder{}
	out, l := run(t, b.fromJSON(t, `{
		"a": {"extends": ".x"},
		"b": {"extends": ".y"},
		".p": {"extends": ".q", "k": 1},
		".q": {"extends": ".p"},
		"c": {"extends": [".p", ".missing"]}}`))
	if got, want := gitlabErrors(l), []string{"a: unknown keys in `extends` (.x)"}; !slices.Equal(got, want) {
		t.Fatalf("GitLab view %q, want %q", got, want)
	}
	var ext []string
	for _, d := range l.Extended() {
		ext = append(ext, string(d.Code)+" "+d.GitLab)
	}
	want := []string{
		"EXT001 b: unknown keys in `extends` (.y)",
		"EXT004 .p: circular dependency detected in `extends`",
		"EXT004 .q: circular dependency detected in `extends`",
		"EXT001 c: unknown keys in `extends` (.missing)",
	}
	if !slices.Equal(ext, want) {
		t.Fatalf("extended view %q, want %q", ext, want)
	}
	// The broken edges are dropped: c still gets .p's own key.
	equalValue(t, get(t, out, "c"), b.fromJSON(t, `{"extends": [".p", ".missing"], "k": 1}`))
}

func TestUnsupportedName(t *testing.T) {
	b := &builder{}
	out, l := run(t, b.fromJSON(t, `{".a": {"k": 1}, "job": {"extends": [".a", {"x": 1}]}}`))
	all := l.All()
	if len(all) != 1 || all[0].Code != diag.TOOLUnsupported || all[0].Feature != FeatureNonScalarName || !l.Incomplete() {
		t.Fatalf("diagnostics %+v", all)
	}
	if k := get(t, out, "job/k"); tree.KeyString(k) != "1" {
		t.Errorf("job.k = %v", k)
	}
}
