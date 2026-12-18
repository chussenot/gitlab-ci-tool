package keyword_test

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// TestInheritanceDerivations checks the provenance of the values a job does
// not write: inherited ones carry a `default` derivation over the value they
// come from (the top-level one through default:) with the inherit:default
// setting that allowed it; implicit ones an inject. The errors and values
// themselves are GitLab's (testdata/compat/entry/default-inheritance-*).
func TestInheritanceDerivations(t *testing.T) {
	res := entry.Run(keyword.Root, loadYAML(t, "image: top\ndefault:\n  tags: [t]\n"+
		"a: {script: x}\nb: {script: x, inherit: {default: [tags]}, needs: [a]}"), entry.Options{})
	if len(res.Errors) > 0 {
		t.Fatal(res.Messages())
	}
	checkComposed(t, res.Value())
	jobs := res.Root.Child("jobs").Value()
	job := func(name string) *tree.Node { j, _ := jobs.Get(name); return j }
	key := func(j *tree.Node, k string) *tree.Node {
		v, ok := j.Get(k)
		if !ok {
			t.Fatalf("no %s in %v", k, tree.Erase(j))
		}
		return v
	}

	img := key(job("a"), "image")
	d := img.Derivation()
	if d.Op() != prov.OpDefault || d.Detail().(prov.DefaultDetail).Key != "image" || d.Detail().(prov.DefaultDetail).Inherit.IsValid() {
		t.Errorf("a image: %v, want an implicit default derivation", d)
	}
	if leaf := d.Leaves(); len(leaf) != 1 || leaf[0].Op() != prov.OpParse {
		t.Errorf("a image must come from the top-level image: %v", leaf)
	} else if p, _ := leaf[0].Pos(); p.Start.Line != 1 {
		t.Errorf("a image from line %d, want 1 (top level)", p.Start.Line)
	}

	tags := key(job("b"), "tags").Derivation()
	if via := tags.Detail().(prov.DefaultDetail).Inherit; tags.Op() != prov.OpDefault || via.Start.Line != 5 {
		t.Errorf("b tags: %v, want default allowed by inherit:default at line 5", tags)
	}
	if _, ok := job("b").Get("image"); ok {
		t.Error("b must not inherit image")
	}

	for _, c := range []struct{ job, key string }{
		{"a", "stage"}, {"a", "only"}, {"a", "ignore"}, {"a", "scheduling_type"}, {"a", "root_variables_inheritance"},
	} {
		for _, l := range key(job(c.job), c.key).Derivation().Leaves() {
			if l.Op() != prov.OpInject {
				t.Errorf("%s %s: from %v, want an inject", c.job, c.key, l)
			}
		}
	}
	need := key(job("b"), "needs")
	n0, _ := need.Get("job")
	for _, k := range []string{"artifacts", "optional"} {
		if op := key(n0.Item(0), k).Derivation().Op(); op != prov.OpInject {
			t.Errorf("b needs %s: %v, want inject", k, op)
		}
	}
}
