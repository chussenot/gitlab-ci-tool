package render_test

import (
	"encoding/base64"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func syn() tree.Meta {
	return tree.Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "test"})}
}

// fromValue builds a tree from the oracle's JSON value.
func fromValue(t testing.TB, v compat.Value) *tree.Node {
	t.Helper()
	switch v.Kind {
	case compat.Null:
		return tree.NewNull(syn())
	case compat.Bool:
		return tree.NewBool(v.Bool, syn())
	case compat.Number:
		if strings.ContainsAny(v.Str, ".eE") {
			f, err := strconv.ParseFloat(v.Str, 64)
			if err != nil {
				t.Fatal(err)
			}
			return tree.NewFloat(f, syn())
		}
		i, err := strconv.ParseInt(v.Str, 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		return tree.NewInt(i, syn())
	case compat.String:
		return tree.NewStr(v.Str, syn())
	case compat.Sym:
		return tree.NewSym(v.Str, syn())
	case compat.Float:
		f := math.NaN()
		switch v.Str {
		case "inf":
			f = math.Inf(1)
		case "-inf":
			f = math.Inf(-1)
		}
		return tree.NewFloat(f, syn())
	case compat.Bytes:
		b, _ := base64.StdEncoding.DecodeString(v.Str)
		return tree.NewBytes(b, syn())
	case compat.BigInt:
		n, _ := new(big.Int).SetString(v.Str, 10)
		return tree.NewBigInt(n, syn())
	case compat.Array:
		items := make([]*tree.Node, len(v.Items))
		for i, it := range v.Items {
			items[i] = fromValue(t, it)
		}
		return tree.NewSeq(items, syn())
	}
	b := tree.NewMapBuilder(len(v.Members))
	for _, m := range v.Members {
		k := tree.NewSym(m.Key, syn())
		if raw, ok := compat.BinaryKey(m.Key); ok {
			k = tree.ToSym(tree.NewBytes(raw, syn()), syn())
		}
		b.Set(k, fromValue(t, m.Value))
	}
	return b.Node(syn())
}

type recorded struct {
	name   string
	merged compat.Value
	yaml   string
	raw    []byte
}

// recordedCases returns every recorded merged / merged_yaml pair.
// binaryValue is a !binary value of a merged_yaml, with its base64.
var binaryValue = regexp.MustCompile(`[-:] !binary \|-\n\s+(\S+)`)

// lossyBinary reports a merged_yaml holding a !binary value that is valid
// UTF-8: the recording's merged writes it as its text, so the tree cannot be
// rebuilt from it (bead gct-9ec); internal/cli compares these cases from
// their source.
func lossyBinary(mergedYAML string) bool {
	for _, m := range binaryValue.FindAllStringSubmatch(mergedYAML, -1) {
		if raw, err := base64.StdEncoding.DecodeString(m[1]); err == nil && utf8.Valid(raw) {
			return true
		}
	}
	return false
}

func recordedCases(t testing.TB) []recorded {
	t.Helper()
	files, _ := filepath.Glob("../../testdata/compat/*/*.txtar")
	var out []recorded
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		_, rest, ok := strings.Cut(string(data), "\n-- expected/")
		if !ok {
			continue
		}
		_, body, _ := strings.Cut(rest, " --\n")
		if i := strings.Index(body, "\n-- "); i >= 0 {
			body = body[:i+1]
		}
		v, err := compat.ParseValue([]byte(body))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		m, _ := v.Get("merged")
		y, _ := v.Get("merged_yaml")
		if m.Kind != compat.Object || y.Kind != compat.String {
			continue
		}
		if lossyBinary(y.Str) {
			continue
		}
		rel, _ := filepath.Rel("../../testdata/compat", f)
		out = append(out, recorded{rel, m, y.Str, []byte(body)})
	}
	return out
}

func TestRecordedMergedYAML(t *testing.T) {
	cases := recordedCases(t)
	if len(cases) < 50 {
		t.Fatalf("only %d recorded cases", len(cases))
	}
	for _, c := range cases {
		got, err := render.MergedYAML(fromValue(t, c.merged), gitlabversion.Profile{})
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got != c.yaml {
			t.Errorf("%s: merged_yaml differs\n--- want\n%s\n--- got\n%s", c.name, c.yaml, got)
		}
	}
}

// TestPsychGoldens compares MergedYAML with text produced by Ruby 3.4.13
// (Psych 5.2.2, libyaml 0.2.5) and by Ruby 3.3.14 (Psych 5.1.2), under the
// matching profile; tools/render/gen_psych_goldens.rb regenerates
// testdata/render/psych.json and psych-ruby-3.3.14.json.
func TestPsychGoldens(t *testing.T) {
	ruby34, _ := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingRuby, "3.4.13")
	t.Run("ruby-3.4.13", func(t *testing.T) { psychGoldens(t, "../../testdata/render/psych.json", ruby34) })
	t.Run("ruby-3.3.14", func(t *testing.T) {
		psychGoldens(t, "../../testdata/render/psych-ruby-3.3.14.json", gitlabversion.DefaultProfile())
	})
}

func psychGoldens(t *testing.T, file string, prof gitlabversion.Profile) {
	if extra := os.Getenv("PSYCH_EXTRA"); extra != "" {
		file = extra // a larger corpus from the generator, for local fuzzing
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	all, err := compat.ParseValue(data)
	if err != nil {
		t.Fatal(err)
	}
	failed := 0
	for _, c := range all.Items {
		name, _ := c.Get("name")
		val, _ := c.Get("value")
		want, _ := c.Get("yaml")
		got, err := render.MergedYAML(fromValue(t, val), prof)
		if err != nil {
			t.Errorf("%s: %v", name.Str, err)
			failed++
		} else if got != want.Str {
			t.Errorf("%s:\n--- want\n%q\n--- got\n%q", name.Str, want.Str, got)
			failed++
		}
		if failed > 25 {
			t.Fatal("too many failures")
		}
	}
	t.Logf("%d cases", len(all.Items))
}
