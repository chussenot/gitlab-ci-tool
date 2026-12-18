package entryrewrite

import (
	"slices"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func meta() tree.Meta {
	return tree.Meta{Deriv: prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "test"})}
}

func mapOf(kv ...any) *tree.Node {
	b := tree.NewMapBuilder(len(kv) / 2)
	for i := 0; i < len(kv); i += 2 {
		var v *tree.Node
		switch x := kv[i+1].(type) {
		case *tree.Node:
			v = x
		case string:
			v = tree.NewStr(x, meta())
		}
		b.Set(tree.NewSym(kv[i].(string), meta()), v)
	}
	return b.Node(meta())
}

func job(kv ...any) *tree.Node { return mapOf(kv...) }

// keys is the sorted, distinct job-relative key paths ("artifacts:reports")
// of paths(merged).
func keys(merged *tree.Node) []string {
	var found []string
	for _, p := range paths(merged) {
		found = append(found, p.GitLab()[len(p.At(0).Key())+1:])
	}
	slices.Sort(found)
	return slices.Compact(found)
}

func TestPaths(t *testing.T) {
	str := func(s string) *tree.Node { return tree.NewStr(s, meta()) }
	for name, tc := range map[string]struct {
		merged *tree.Node
		want   []string
	}{
		"empty":                    {mapOf(), nil},
		"plain job":                {mapOf("j", job("script", "x")), nil},
		"artifacts without report": {mapOf("j", job("artifacts", mapOf("paths", "a"))), nil},
		"artifacts reports":        {mapOf("j", job("artifacts", mapOf("reports", mapOf("junit", "a")))), []string{"artifacts:reports"}},
		"reports in default":       {mapOf("default", job("artifacts", mapOf("reports", mapOf("junit", "a")))), []string{"artifacts:reports"}},
		"hidden job":               {mapOf(".h", job("artifacts", mapOf("reports", mapOf("junit", "a")))), nil},
		"allow_failure bool":       {mapOf("j", job("allow_failure", tree.NewBool(true, meta()))), nil},
		"allow_failure codes":      {mapOf("j", job("allow_failure", mapOf("exit_codes", tree.NewInt(1, meta())))), []string{"allow_failure:exit_codes"}},
		"retry number":             {mapOf("j", job("retry", tree.NewInt(2, meta()))), nil},
		"retry max only":           {mapOf("j", job("retry", mapOf("max", tree.NewInt(2, meta())))), nil},
		"retry when":               {mapOf("j", job("retry", mapOf("when", "always"))), []string{"retry:when"}},
		"retry exit codes":         {mapOf("j", job("retry", mapOf("exit_codes", tree.NewInt(3, meta())))), []string{"retry:exit_codes"}},
		"release assets":           {mapOf("j", job("release", mapOf("assets", mapOf()))), nil},
		"scalar top-level": {mapOf("stages", tree.NewSeq([]*tree.Node{str("a")}, meta()),
			"variables", mapOf("A", "b")), nil},
		"sorted, distinct": {mapOf(
			"a", job("retry", mapOf("when", "always"), "release", mapOf("assets", mapOf())),
			"b", job("retry", mapOf("when", "always"), "artifacts", mapOf("reports", mapOf("junit", "a")))),
			[]string{"artifacts:reports", "retry:when"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := keys(tc.merged); !slices.Equal(got, tc.want) {
				t.Errorf("keys = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestUnsettled(t *testing.T) {
	merged := mapOf(
		"a", job("retry", mapOf("when", "always")),
		"b", job("artifacts", mapOf("reports", mapOf("junit", "a")), "allow_failure", mapOf("exit_codes", "1")))
	for name, tc := range map[string]struct {
		tools []prov.Path
		want  []prov.Path
	}{
		"settled": {nil, nil},
		"unbuilt job": {[]prov.Path{prov.KeyPath("b")},
			[]prov.Path{prov.KeyPath("b", "artifacts", "reports"), prov.KeyPath("b", "allow_failure", "exit_codes")}},
		"unbuilt keyword": {[]prov.Path{prov.KeyPath("b", "artifacts")}, []prov.Path{prov.KeyPath("b", "artifacts", "reports")}},
		"other keyword":   {[]prov.Path{prov.KeyPath("a", "image")}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			if got := Unsettled(merged, tc.tools); !slices.EqualFunc(got, tc.want, prov.Path.Equal) {
				t.Errorf("Unsettled = %v, want %v", got, tc.want)
			}
		})
	}
}
