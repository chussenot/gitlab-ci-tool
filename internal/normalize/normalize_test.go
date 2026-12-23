package normalize_test

import (
	"encoding/base64"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/normalize"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const moduleRoot = "../.."

// TestRecordedCases feeds Config#jobs as GitLab recorded it (`composed`) to
// Run, for every case of the corpus that has one, and compares the result
// with GitLab's Result#builds (`jobs`): per build, in order, its name, its
// job_variables, its needs_attributes, and the dependencies, parallel and
// instance of its options. For an invalid case it compares the normaliser's
// error with GitLab's, or checks there is none when GitLab's error comes from
// the logical checks. Every value of the result must have a valid derivation.
func TestRecordedCases(t *testing.T) {
	pinText, err := os.ReadFile(filepath.Join(moduleRoot, "gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(pinText))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(moduleRoot, "testdata", "compat")
	names, err := filepath.Glob(filepath.Join(root, "*", "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	var matched, expanded, normErrors, logicErrors, skipped int
	for _, name := range names {
		c, err := compat.LoadCase(root, name, pin)
		if err != nil {
			t.Fatal(err)
		}
		exp := c.Expected
		if exp == nil || exp.Composed.Kind == compat.Null {
			skipped++ // no Config#jobs recorded: the entry stage failed or the case is not recorded
			continue
		}
		t.Run(c.Path, func(t *testing.T) {
			composed, _ := exp.Composed.Get("jobs")
			jobs := toTree(composed)
			prof := gitlabversion.DefaultProfile()
			for k, v := range c.FeatureFlags {
				prof = prof.WithFeatureFlag(k, v == "true")
			}
			res := normalize.Run(jobs, prof)
			msg, _ := res.Message()
			checkDerivations(t, res.Jobs)
			if res.Jobs != jobs {
				expanded++
			}
			if !exp.Valid {
				if len(res.Errors) > 0 || strings.Contains(exp.Errors[0], "in matrix configuration") {
					if want := strings.Join(exp.Errors, ", "); msg.String() != want {
						t.Errorf("error = %q, want %q", msg, want)
					}
					normErrors++
				} else {
					logicErrors++
				}
				return
			}
			if len(res.Errors) > 0 {
				t.Fatalf("unexpected errors %q", msg)
			}
			compareBuilds(t, res.Jobs, exp.Jobs)
			matched++
		})
	}
	t.Logf("%d valid cases matched (%d expanded), %d normaliser errors, %d invalid by a logical check, %d without composed", matched, expanded, normErrors, logicErrors, skipped)
	if expanded < 30 || normErrors < 1 {
		t.Errorf("too few parallel cases: %d expanded, %d normaliser errors", expanded, normErrors)
	}
}

// compareBuilds compares the normalised jobs with Result#builds.
func compareBuilds(t *testing.T, jobs *tree.Node, builds compat.Value) {
	t.Helper()
	got, wantNames := compat.NewArray(), compat.NewArray()
	for k := range jobs.Map().Keys() {
		got.Items = append(got.Items, toValue(tree.ToStr(k, tree.Meta{Deriv: k.Derivation()})))
	}
	want := make([]string, len(builds.Items))
	for i, b := range builds.Items {
		n, _ := b.Get("name")
		wantNames.Items = append(wantNames.Items, n)
		want[i] = n.Str
	}
	if d := compat.Diff(wantNames, got); d != "" {
		t.Fatalf("job names %s", d)
	}
	i := 0
	for _, job := range jobs.Map().All() {
		b := builds.Items[i]
		i++
		name, _ := job.Get("name")
		if d := compat.Diff(wantNames.Items[i-1], toValue(tree.ToStr(name, tree.Meta{Deriv: name.Derivation()}))); d != "" {
			t.Errorf("%s: name value %s", want[i-1], d)
		}
		jv, _ := job.Get("job_variables")
		wantJV, _ := b.Get("job_variables")
		if d := compat.Diff(wantJV, transformToArray(jv)); d != "" {
			t.Errorf("%s: job_variables %s", want[i-1], d)
		}
		needs, _ := job.Get("needs")
		list, _ := getNode(needs, "job")
		wantNeeds, has := b.Get("needs_attributes")
		switch {
		case list == nil && has:
			t.Errorf("%s: no needs, want %v", want[i-1], wantNeeds)
		case list != nil && !has:
			t.Errorf("%s: needs %v, want none", want[i-1], list)
		case list != nil:
			if d := compat.Diff(wantNeeds, toValue(list)); d != "" {
				t.Errorf("%s: needs %s", want[i-1], d)
			}
		}
		opts, _ := b.Get("options")
		for _, key := range []string{"dependencies", "parallel", "instance"} {
			v, ok := job.Get(key)
			w, has := opts.Get(key)
			if ok && v.Kind() == tree.KindNull {
				ok = false // compacted away
			}
			if ok != has {
				t.Errorf("%s: options.%s present = %v, want %v", want[i-1], key, ok, has)
				continue
			}
			if ok {
				if d := compat.Diff(w, toValue(v)); d != "" {
					t.Errorf("%s: options.%s %s", want[i-1], key, d)
				}
			}
		}
	}
}

func getNode(n *tree.Node, key string) (*tree.Node, bool) {
	if n == nil || n.Kind() != tree.KindMap {
		return nil, false
	}
	return n.Get(key)
}

// transformToArray is Variables::Helpers.transform_to_array.
func transformToArray(vars *tree.Node) compat.Value {
	out := compat.NewArray()
	if vars == nil || vars.Kind() != tree.KindMap {
		return out
	}
	for k, v := range vars.Map().All() {
		ms := []compat.Member{{Key: "key", Value: toValue(tree.ToStr(k, tree.Meta{Deriv: k.Derivation()}))}}
		if v.Kind() == tree.KindMap {
			for _, m := range toValue(v).Members {
				if m.Key != "key" {
					ms = append(ms, m)
				}
			}
		} else {
			ms = append(ms, compat.Member{Key: "value", Value: toValue(v)})
		}
		out.Items = append(out.Items, compat.NewObject(ms...))
	}
	return out
}

// checkDerivations checks the derivation of every value and key of n.
func checkDerivations(t *testing.T, n *tree.Node) {
	t.Helper()
	if n == nil {
		return
	}
	seen := map[*prov.Derivation]bool{}
	check := func(at prov.Path, x *tree.Node) {
		d := x.Derivation()
		if seen[d] {
			return
		}
		seen[d] = true
		if err := d.Check(); err != nil {
			t.Fatalf("%s: %v", at, err)
		}
	}
	tree.Walk(n, func(p prov.Path, x *tree.Node) bool {
		check(p, x)
		if x.Kind() == tree.KindMap {
			for k := range x.Map().Keys() {
				check(p, k)
			}
		}
		return true
	})
}

// TestJobNamedMatrix: toTree takes String keys from where a key is, not from
// its name, so a job named matrix keeps its Symbol keys.
func TestJobNamedMatrix(t *testing.T) {
	v, err := compat.ParseValue([]byte(`{"matrix":{"name":"matrix","parallel":{"matrix":[{"A":["x","y"]}]}}}`))
	if err != nil {
		t.Fatal(err)
	}
	res := normalize.Run(toTree(v), gitlabversion.DefaultProfile())
	var got []string
	for k := range res.Jobs.Map().Keys() {
		got = append(got, toValue(tree.ToStr(k, tree.Meta{Deriv: k.Derivation()})).Str)
	}
	if want := "matrix: [x], matrix: [y]"; strings.Join(got, ", ") != want {
		t.Errorf("jobs = %q, want %q", got, want)
	}
}

var recorded = prov.Inject(prov.StageComposed, prov.InjectDetail{Reason: "recorded by GitLab"})

// toTree converts a recorded value to a tree as Config#jobs holds it:
// Symbol keys, except the String keys of a job's job_variables and of the rows
// of parallel:matrix (of a job or of one of its needs). at is the path of map
// keys from the jobs map to v, so a job's name is never taken for a keyword.
func toTree(v compat.Value, at ...string) *tree.Node {
	n := len(at)
	strKeys := n == 2 && at[1] == "job_variables" ||
		n >= 3 && at[n-2] == "parallel" && at[n-1] == "matrix"
	m := tree.Meta{Deriv: recorded}
	switch v.Kind {
	case compat.Null:
		return tree.NewNull(m)
	case compat.Bool:
		return tree.NewBool(v.Bool, m)
	case compat.String:
		return tree.NewStr(v.Str, m)
	case compat.Sym:
		if raw, ok := compat.BinaryKey(v.Str); ok {
			return tree.ToSym(tree.NewBytes(raw, m), m)
		}
		return tree.NewSym(v.Str, m)
	case compat.Number:
		if strings.ContainsAny(v.Str, ".eE") {
			f, _ := strconv.ParseFloat(v.Str, 64)
			return tree.NewFloat(f, m)
		}
		i, _ := strconv.ParseInt(v.Str, 10, 64)
		return tree.NewInt(i, m)
	case compat.BigInt:
		i, _ := new(big.Int).SetString(v.Str, 10)
		return tree.NewBigInt(i, m)
	case compat.Float:
		f, _ := strconv.ParseFloat(v.Str, 64)
		return tree.NewFloat(f, m)
	case compat.Bytes:
		raw, _ := base64.StdEncoding.DecodeString(v.Str)
		return tree.NewBytes(raw, m)
	case compat.Array:
		items := make([]*tree.Node, len(v.Items))
		for i, it := range v.Items {
			items[i] = toTree(it, at...)
		}
		return tree.NewSeq(items, m)
	case compat.Object:
		b := tree.NewMapBuilder(len(v.Members))
		for _, mb := range v.Members {
			k := tree.NewStr(mb.Key, m)
			if raw, ok := compat.BinaryKey(mb.Key); ok {
				k = tree.NewBytes(raw, m)
			}
			if !strKeys {
				k = tree.ToSym(k, m)
			}
			b.Set(k, toTree(mb.Value, append(at[:n:n], mb.Key)...))
		}
		return b.Node(m)
	}
	panic(fmt.Sprintf("unexpected recorded value %v", v))
}

// toValue is n as a recorded value.
func toValue(n *tree.Node) compat.Value {
	b, err := render.MergedJSON(n, gitlabversion.DefaultProfile())
	if err != nil {
		return compat.NewString(err.Error())
	}
	v, err := compat.ParseValue(b)
	if err != nil {
		return compat.NewString(err.Error())
	}
	return v
}
