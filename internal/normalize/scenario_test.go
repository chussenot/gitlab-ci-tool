package normalize_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/normalize"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// jobsOf parses Config#jobs written as a recording writes it.
func jobsOf(t testing.TB, js string) *tree.Node {
	t.Helper()
	v, err := compat.ParseValue([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	return toTree(v, false)
}

func run(t testing.TB, js string) *normalize.Result {
	t.Helper()
	res := normalize.Run(jobsOf(t, js), gitlabversion.DefaultProfile())
	if tt, ok := t.(*testing.T); ok {
		checkDerivations(tt, res.Jobs)
	}
	return res
}

func names(n *tree.Node) []string {
	var out []string
	for k := range n.Map().Keys() {
		out = append(out, tree.KeyString(k))
	}
	return out
}

func job(t *testing.T, res *normalize.Result, name string) *tree.Node {
	t.Helper()
	j, ok := res.Jobs.Get(name)
	if !ok {
		t.Fatalf("no job %q in %q", name, names(res.Jobs))
	}
	return j
}

func TestIdentityWithoutParallel(t *testing.T) {
	in := jobsOf(t, `{"a": {"name": {"$sym": "a"}, "job_variables": {}, "needs": {"job": [{"name": "b", "artifacts": true, "optional": false}]}}, "b": {"name": {"$sym": "b"}}}`)
	if res := normalize.Run(in, gitlabversion.DefaultProfile()); res.Jobs != in || len(res.Errors) > 0 {
		t.Fatalf("not the identity: %v", res.Jobs)
	}
	if res := normalize.Run(nil, gitlabversion.DefaultProfile()); res.Jobs != nil {
		t.Fatal("nil jobs")
	}
}

func TestNumberExpandsInPlace(t *testing.T) {
	res := run(t, `{"a": {"name": {"$sym": "a"}}, "t": {"name": {"$sym": "t"}, "parallel": {"number": 3}}, "b": {"name": {"$sym": "b"}}}`)
	if got := fmt.Sprint(names(res.Jobs)); got != "[a t 1/3 t 2/3 t 3/3 b]" {
		t.Fatalf("jobs %s", got)
	}
	j := job(t, res, "t 2/3")
	if got := fmt.Sprint(tree.Erase(j)); got != `[{name t 2/3} {parallel [{number 3} {total 3}]} {instance 2}]` {
		t.Errorf("t 2/3 = %s", got)
	}
	d := j.Derivation()
	det, _ := d.Detail().(prov.MatrixExpandDetail)
	if d.Op() != prov.OpMatrixExpand || det.Instance != 2 || det.Total != 3 || det.Name != "t 2/3" || len(det.Row) != 0 {
		t.Errorf("derivation %v", d)
	}
}

func TestMatrixProductOrderAndVariables(t *testing.T) {
	res := run(t, `{"b": {"name": {"$sym": "b"}, "job_variables": {"A": {"value": "1"}, "P": {"value": "none"}},
		"parallel": {"matrix": [{"P": ["aws", "gcp"], "S": ["x", "y"]}, {"P": ["azure"]}]}}}`)
	if got := fmt.Sprint(names(res.Jobs)); got != "[b: [aws, x] b: [aws, y] b: [gcp, x] b: [gcp, y] b: [azure]]" {
		t.Fatalf("jobs %s", got)
	}
	j := job(t, res, "b: [gcp, x]")
	vars, _ := j.Get("job_variables")
	if got := transformToArray(vars); !got.Equal(mustValue(t, `[{"key": "A", "value": "1"}, {"key": "P", "value": "gcp"}, {"key": "S", "value": "x"}]`)) {
		t.Errorf("job_variables %v", got)
	}
	inst, _ := j.Get("instance")
	par, _ := j.Get("parallel")
	if i, _ := inst.Int(); i != 3 || !strings.Contains(fmt.Sprint(tree.Erase(par)), "{total 5}") {
		t.Errorf("instance %v parallel %v", tree.Erase(inst), tree.Erase(par))
	}
	// trace names the row and the combination.
	det, _ := j.Derivation().Detail().(prov.MatrixExpandDetail)
	if fmt.Sprint(det.Row) != "[{P gcp} {S x}]" || det.Instance != 3 || det.Total != 5 {
		t.Errorf("detail %+v", det)
	}
	p, _ := vars.Map().GetStr("P")
	if p.Derivation().Op() != prov.OpOverride || p.Derivation().Inputs()[0].Op() != prov.OpMatrixExpand {
		t.Errorf("P derivation %v", p.Derivation())
	}
}

func TestNeedsAndDependencies(t *testing.T) {
	res := run(t, `{
		"test": {"name": {"$sym": "test"}, "parallel": {"number": 2}},
		"b": {"name": {"$sym": "b"}, "parallel": {"matrix": [{"P": ["aws", "gcp"], "S": ["x", "y"]}]}},
		"lint": {"name": {"$sym": "lint"}, "job_variables": {}, "dependencies": ["test", "other"],
			"needs": {"job": [{"name": "test", "artifacts": false, "optional": true}, {"name": "other", "artifacts": true, "optional": false}]}},
		"d": {"name": {"$sym": "d"}, "job_variables": {},
			"needs": {"job": [{"name": "b", "artifacts": true, "optional": false, "parallel": {"matrix": [{"P": ["gcp"], "S": ["x"]}]}}]}},
		"e": {"name": {"$sym": "e"}, "job_variables": {},
			"needs": {"job": [{"name": "b", "artifacts": true, "optional": false, "parallel": {"matrix": [{"P": ["gcp"], "S": ["x"]}]}}]}}}`)
	lint := job(t, res, "lint")
	needs, _ := lint.Get("needs")
	list, _ := needs.Get("job")
	if got := fmt.Sprint(tree.Erase(list)); got != "[[{name test 1/2} {artifacts false} {optional true}] [{name test 2/2} {artifacts false} {optional true}] [{name other} {artifacts true} {optional false}]]" {
		t.Errorf("lint needs %s", got)
	}
	if d := list.Item(0).Derivation(); d.Op() != prov.OpNormalize {
		t.Errorf("need derivation %v", d)
	}
	deps, _ := lint.Get("dependencies")
	if got := fmt.Sprint(tree.Erase(deps)); got != "[test 1/2 test 2/2 other]" {
		t.Errorf("dependencies %s", got)
	}
	dl, _ := job(t, res, "d").Get("needs")
	dList, _ := dl.Get("job")
	if got := fmt.Sprint(tree.Erase(dList)); got != "[[{name b: [gcp, x]} {artifacts true} {optional false}]]" {
		t.Errorf("d needs %s", got)
	}
	el, _ := job(t, res, "e").Get("needs")
	eList, _ := el.Get("job")
	if res.Shared[eList] != dList {
		t.Errorf("e's equal needs list is not shared with d's: %v", res.Shared)
	}
}

func TestInterpolationAndErrors(t *testing.T) {
	res := run(t, `{
		"build": {"name": {"$sym": "build"}, "parallel": {"matrix": [{"P": ["aws"]}]}},
		"deploy": {"name": {"$sym": "deploy"}, "job_variables": {}, "parallel": {"matrix": [{"P": ["aws", "gcp"]}]},
			"needs": {"job": [{"name": "build", "artifacts": true, "optional": false, "parallel": {"matrix": [{"P": ["$[[ matrix.P ]]"]}]}}]}}}`)
	if len(res.Errors) > 0 {
		t.Fatal(res.Errors)
	}
	n, _ := job(t, res, "deploy: [gcp]").Get("needs")
	list, _ := n.Get("job")
	if got := fmt.Sprint(tree.Erase(list)); got != "[[{name build: [gcp]} {artifacts true} {optional false}]]" {
		t.Errorf("needs %s", got)
	}

	res = run(t, `{
		"build": {"name": {"$sym": "build"}, "parallel": {"matrix": [{"P": ["aws"]}]}},
		"deploy": {"name": {"$sym": "deploy"}, "job_variables": {}, "parallel": {"matrix": [{"P": ["aws", "gcp"]}]},
			"needs": {"job": [{"name": "build", "artifacts": true, "optional": false, "parallel": {"matrix": [{"P": ["$[[ matrix.REGION ]]", "$[[matrix.X]]"]}]}}]}}}`)
	if msg, ok := res.Message(); len(res.Errors) != 4 || !ok || msg.String() != "deploy job: 'REGION' does not exist in matrix configuration, deploy job: 'X' does not exist in matrix configuration" {
		t.Errorf("errors %d %q", len(res.Errors), msg)
	}
	if s, _ := res.Errors[0].At.Str(); s != "$[[ matrix.REGION ]]" {
		t.Errorf("error at %q", s)
	}
}

func TestGsub(t *testing.T) {
	for _, c := range []struct{ s, pat, repl, want string }{
		{"a-X-X", "X", "y", "a-y-y"},
		{"a-X-b", "X", `<\0\&\1\\\q>`, `a-<XX\\q>-b`},
		{"a-X-b", "X", "[\\`|\\']", "a-[a-|-b]-b"},
	} {
		if got := normalize.Gsub(c.s, c.pat, c.repl); got != c.want {
			t.Errorf("gsub(%q, %q, %q) = %q, want %q", c.s, c.pat, c.repl, got, c.want)
		}
	}
}

func mustValue(t *testing.T, js string) compat.Value {
	t.Helper()
	v, err := compat.ParseValue([]byte(js))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// BenchmarkMatrix200 normalises a 200-instance matrix that a job needs and
// depends on.
func BenchmarkMatrix200(b *testing.B) {
	var vals []string
	for i := range 20 {
		vals = append(vals, fmt.Sprintf("%q", fmt.Sprint("v", i)))
	}
	js := `{"build": {"name": {"$sym": "build"}, "job_variables": {"A": {"value": "1"}}, "script": ["echo"],
		"parallel": {"matrix": [{"X": [` + strings.Join(vals, ",") + `], "Y": ["a","b","c","d","e","f","g","h","i","j"]}]},
		"needs": {"job": [{"name": "prep", "artifacts": true, "optional": false}]}},
		"prep": {"name": {"$sym": "prep"}, "job_variables": {}},
		"test": {"name": {"$sym": "test"}, "job_variables": {}, "dependencies": ["build"],
		"needs": {"job": [{"name": "build", "artifacts": true, "optional": false}]}}}`
	jobs := jobsOf(b, js)
	prof := gitlabversion.DefaultProfile()
	if n := normalize.Run(jobs, prof).Jobs.Map().Len(); n != 202 {
		b.Fatalf("%d jobs", n)
	}
	for b.Loop() {
		normalize.Run(jobs, prof)
	}
}
