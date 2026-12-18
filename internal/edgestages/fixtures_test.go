package edgestages_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/edgestages"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

var stagesLine = regexp.MustCompile(`(?m)^stages:[ \t]*(.*)$`)

func meta() tree.Meta {
	sp := prov.PointSpan(prov.Pos{Doc: 1, Line: 1, Col: 1})
	return tree.Meta{Span: sp, Deriv: prov.Parse(sp, prov.ParseDetail{})}
}

// TestRecordedStages feeds the stages: line of every recorded stages case
// through Inject and compares with the oracle's merged stages. Cases whose
// stages: value is not a one-line flow list or scalar, or that include other
// files, are left to the engine tests.
func TestRecordedStages(t *testing.T) {
	pin := compat.Pin{Version: "19.7.0", Tag: "v19.7.0-ee", Edition: "ee"}
	files, _ := filepath.Glob("../../testdata/compat/stages/*.txtar")
	if len(files) == 0 {
		t.Fatal("no fixtures")
	}
	checked := 0
	for _, f := range files {
		data, _ := os.ReadFile(f)
		c, err := compat.ParseCase(string(data), pin)
		if err != nil || c.Expected == nil || c.Expected.Merged.Kind != compat.Object {
			continue
		}
		src, _ := c.File(".gitlab-ci.yml")
		// A Ruby-symbol key (:stages:) is the loader's business (yamlx), not Inject's.
		if strings.Contains(src, "include:") || strings.Contains(src, ":stages:") {
			continue
		}
		b := tree.NewMapBuilder(1)
		if m := stagesLine.FindStringSubmatch(src); m != nil {
			v := strings.TrimSpace(m[1])
			var val *tree.Node
			switch {
			case strings.HasPrefix(v, "[") && strings.HasSuffix(v, "]"):
				var items []*tree.Node
				for _, s := range strings.Split(v[1:len(v)-1], ",") {
					if s = strings.TrimSpace(s); s != "" {
						items = append(items, tree.NewStr(s, meta()))
					}
				}
				val = tree.NewSeq(items, meta())
			case v != "" && !strings.ContainsAny(v, "[]{}#&*!|>'\"%@`"):
				val = tree.NewStr(v, meta())
			default:
				continue
			}
			b.Set(tree.NewSym("stages", meta()), val)
		}
		out := edgestages.Inject(b.Node(meta()))
		want, wantOK := c.Expected.Merged.Get("stages")
		got, gotOK := out.Map().Get("stages")
		if wantOK != gotOK {
			t.Errorf("%s: stages key present=%v, want %v", f, gotOK, wantOK)
			continue
		}
		checked++
		if !gotOK {
			continue
		}
		if d := compat.Diff(want, toValue(got)); d != "" {
			t.Errorf("%s: %s", filepath.Base(f), d)
		}
	}
	if checked < 8 {
		t.Errorf("only %d cases checked", checked)
	}
}

func toValue(n *tree.Node) compat.Value {
	if n.Kind() == tree.KindSeq {
		items := []compat.Value{}
		for _, it := range n.Items() {
			items = append(items, toValue(it))
		}
		return compat.NewArray(items...)
	}
	s, _ := n.Str()
	return compat.NewString(s)
}
