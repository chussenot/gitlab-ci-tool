package invariants_test

import (
	"bytes"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// erasure checks that stripping provenance from root changes no rendered
// value, and returns the merged JSON of the stripped tree.
func erasure(t *testing.T, root *tree.Node) []byte {
	t.Helper()
	s := invariants.Strip(root)
	for _, n := range []*tree.Node{s} {
		tree.Walk(n, func(_ prov.Path, x *tree.Node) bool {
			if x.Derivation().Op() != prov.OpInject || x.Span().IsValid() {
				t.Fatalf("Strip left provenance on %s", x)
			}
			return true
		})
	}
	if render.StageYAML(s) != render.StageYAML(root) {
		t.Errorf("StageYAML changes when provenance is stripped:\n%s\nvs\n%s", render.StageYAML(root), render.StageYAML(s))
	}
	if y1, e1 := render.MergedYAML(root, gitlabversion.Profile{}); true {
		y2, e2 := render.MergedYAML(s, gitlabversion.Profile{})
		if y1 != y2 || (e1 == nil) != (e2 == nil) {
			t.Errorf("MergedYAML changes when provenance is stripped (%v, %v):\n%s\nvs\n%s", e1, e2, y1, y2)
		}
	}
	j1, e1 := render.MergedJSON(root, gitlabversion.Profile{})
	j2, e2 := render.MergedJSON(s, gitlabversion.Profile{})
	if !bytes.Equal(j1, j2) || (e1 == nil) != (e2 == nil) {
		t.Errorf("MergedJSON changes when provenance is stripped (%v, %v):\n%s\nvs\n%s", e1, e2, j1, j2)
	}
	if !hasRef(root) && !tree.Equal(root, s) {
		t.Error("the stripped tree is not Equal to the original")
	}
	if e2 != nil {
		return nil
	}
	return j2
}

// hasRef reports whether a !reference is anywhere in n, keys included: a
// reference equals only itself, so a stripped copy cannot be Equal.
func hasRef(n *tree.Node) bool {
	switch n.Kind() {
	case tree.KindRef:
		return true
	case tree.KindSeq:
		for _, x := range n.Items() {
			if hasRef(x) {
				return true
			}
		}
	case tree.KindMap:
		for k, x := range n.Map().All() {
			if hasRef(k) || hasRef(x) {
				return true
			}
		}
	}
	return false
}

// TestErasure: on every snapshot of every input, stripping provenance
// changes no rendered value; on every recorded case whose merged value the
// engine reproduces, the stripped merged value still equals GitLab's
// recorded `merged`.
func TestErasure(t *testing.T) {
	compared := 0
	for _, in := range append(caseInputs(t), generated()...) {
		t.Run(in.name, func(t *testing.T) {
			res := in.run()
			for _, sn := range res.Snapshots {
				erasure(t, sn.Root)
			}
			m := res.Merged()
			if m == nil || in.c == nil || in.c.Expected == nil || !in.c.Expected.Recorded.Has(compat.FieldMerged) {
				return
			}
			want := in.c.Expected.Merged
			orig, err := render.MergedJSON(m, gitlabversion.Profile{})
			if err != nil {
				return
			}
			ov, err := compat.ParseValue(orig)
			if err != nil || !ov.Equal(want) {
				return // the engine does not pass this case: compat reports it
			}
			sv, err := compat.ParseValue(erasure(t, m))
			if err != nil {
				t.Fatalf("stripped merged JSON: %v", err)
			}
			if d := compat.Diff(want, sv); d != "" {
				t.Errorf("stripped merged differs from the recorded one: %s", d)
			}
			compared++
		})
	}
	if compared < 50 {
		t.Errorf("only %d cases compared with their recorded merged value", compared)
	}
	t.Logf("%d cases compared with their recorded merged value", compared)
}
