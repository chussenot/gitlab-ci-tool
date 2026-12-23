package inject

import (
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

func file(merge, content string) []byte {
	return []byte(`{"schema":"` + Schema + `","injections":[{"kind":"execution_policy","source":"s","merge":"` + merge +
		`","content":"` + content + `"}]}`)
}

func project(t *testing.T, src string) *tree.Node {
	t.Helper()
	_, root, ds := yamlx.LoadUninterpolated(&source.Document{Bytes: []byte(src)}, gitlabversion.Profile{})
	if root == nil || len(ds) > 0 {
		t.Fatal(ds)
	}
	return root
}

func TestApply(t *testing.T) {
	const repo = "stages: [.pre, a, .post]\njob: {image: alpine, tags: [x]}\n"
	const add = `new: {script: y}\njob: {tags: [z], image: busybox, when: manual}\nstages: [b]`
	for merge, want := range map[string]string{
		Over:  `{stages: [".pre", "b", ".post"], job: {image: "busybox", tags: ["z"], when: "manual"}, new: {script: "y"}}`,
		Under: `{stages: [".pre", "a", ".post"], job: {image: "alpine", tags: ["x"], when: "manual"}, new: {script: "y"}}`,
	} {
		inj, err := Parse(file(merge, add), gitlabversion.Profile{})
		if err != nil {
			t.Fatal(err)
		}
		root := Apply(project(t, repo), inj, []prov.DocID{1})
		if got := root.String(); got != want {
			t.Errorf("%s:\n got %s\nwant %s", merge, got, want)
		}
		// Every node's derivation is sound; the added and the replaced values
		// are policy-inject ones.
		var walk func(*tree.Node)
		walk = func(n *tree.Node) {
			if err := n.Derivation().Check(); err != nil {
				t.Error(err)
			}
			for _, v := range n.ItemSlice() {
				walk(v)
			}
			if n.Kind() == tree.KindMap {
				for _, v := range n.Map().All() {
					walk(v)
				}
			}
		}
		walk(root)
		job, _ := root.Get("job")
		when, _ := job.Get("when")
		if d := when.Derivation(); d.Op() != prov.OpPolicyInject || d.Detail().String() != "injection execution_policy: s" {
			t.Errorf("%s: added value: %s", merge, d)
		}
		image, _ := job.Get("image")
		d := image.Derivation()
		if d.Op() != prov.OpOverride || d.Stage() != prov.StageInjected ||
			(d.Inputs()[0].Op() == prov.OpPolicyInject) != (merge == Over) {
			t.Errorf("%s: replaced value: %s", merge, d)
		}
	}
}

func TestParseErrors(t *testing.T) {
	for _, c := range []struct{ data, want string }{
		{`{"schema":"v0","injections":[]}`, `field "schema"`},
		{`{"schema":"` + Schema + `","injections":[]}`, `field "injections"`},
		{`{"schema":"` + Schema + `","nope":1}`, `unknown field "nope"`},
		{`{"schema":"` + Schema + `","schema":"x"}`, `repeated`},
		{strings.Replace(string(file(Over, "a: 1")), "execution_policy", "other", 1), "injections[0].kind"},
		{strings.Replace(string(file(Over, "a: 1")), `"source":"s"`, `"source":""`, 1), "injections[0].source"},
		{string(file("replace", "a: 1")), "injections[0].merge"},
		{string(file(Over, "")), "injections[0].content"},
		{string(file(Over, "[1]")), "injections[0].content"},
		{string(file(Over, "a: [")), "injections[0].content"},
		{string(file(Over, "include: a.yml")), "include is not supported"},
		{string(file(Over, "a: {extends: .b}")), "extends is not supported"},
		{string(file(Over, "a: !reference [b]")), "!reference is not supported"},
		{string(file(Over, `spec:\n---\na: 1`)), "spec: header"},
	} {
		if _, err := Parse([]byte(c.data), gitlabversion.Profile{}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.data, err, c.want)
		}
	}
}
