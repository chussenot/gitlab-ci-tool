package cli

import (
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// dumpStages are the stages dump can print in this slice, in order.
var dumpStages = []prov.Stage{prov.StageLoaded, prov.StageIncluded, prov.StageExtended, prov.StageReferenced, prov.StageMerged, prov.StageInjected, prov.StageComposed, prov.StageNormalized}

func runDump(inv *invocation) (int, error) {
	fs := newFlagSet("dump")
	c := &config{cmd: "dump"}
	c.register(fs)
	stageName := fs.String("stage", "merged", "stage to print")
	withProv := fs.Bool("provenance", false, "annotate every value with its origin")
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	format, err := c.checkFormat([]string{"text", "json"}, map[string]string{"yaml": "text"})
	if err != nil {
		return 0, err
	}
	stage, err := parseDumpStage(*stageName)
	if err != nil {
		return 0, err
	}
	// merged is GitLab's Config#to_hash, which holds the in-place rewrites of
	// the entries (stage 6): both run to the entry stage.
	stop := stage
	if stage == prov.StageMerged {
		stop = prov.StageComposed
	}
	c.stage = stage
	s, err := c.run(inv, pos, stop)
	if err != nil {
		return 0, err
	}
	root, _ := s.res.Snapshot(stage)
	switch stage {
	case prov.StageMerged:
		// GitLab has no merged configuration for a configuration it rejects.
		root = s.res.Merged()
	case prov.StageComposed:
		root = s.res.Composed()
	}
	code := exitFor(s)

	var out []byte
	if root != nil {
		out, err = renderDump(root, stage, *withProv, format == "json", s)
		if code, err = s.unrenderable(stage, err, code); err != nil {
			return 0, failf("cannot render the %s configuration: %v", stage, err)
		}
	}
	if format == "json" {
		envelope(inv, s, "dump", out)
		return code, nil
	}
	emitDiagnostics(inv, s)
	_, _ = inv.stdout.Write(out)
	return code, nil
}

func parseDumpStage(name string) (prov.Stage, error) {
	st, err := prov.ParseStage(name)
	names := make([]string, len(dumpStages))
	for i, d := range dumpStages {
		names[i] = d.String()
	}
	if err != nil {
		return 0, briefUsagef("dump", "--stage %q is not a stage; valid stages: %s", name, strings.Join(names, ", "))
	}
	for _, d := range dumpStages {
		if d == st {
			return st, nil
		}
	}
	return 0, briefUsagef("dump", "--stage %q is not implemented in this slice; valid stages: %s", name, strings.Join(names, ", "))
}

// renderDump renders one stage's tree; nil root is handled by the caller.
func renderDump(root *tree.Node, stage prov.Stage, withProv, asJSON bool, s *session) ([]byte, error) {
	switch {
	case asJSON && withProv:
		return render.ProvenanceJSON(root, s.table)
	case asJSON:
		return render.MergedJSON(jsonSafe(root), s.prof)
	case withProv && stage >= prov.StageMerged:
		t, err := render.ProvenanceYAML(root, s.names)
		return []byte(t), err
	case withProv:
		return []byte(render.StageYAMLProvenance(root, s.names)), nil
	case stage >= prov.StageMerged:
		t, err := render.MergedYAML(root, s.prof)
		return []byte(t), err
	default:
		return []byte(render.StageYAML(root)), nil
	}
}

// jsonSafe rewrites what MergedJSON cannot carry: a !reference becomes
// {"$reference": <payload>} and a $[[ ]] template its source text, so that the
// earlier stages have a JSON form. A tree without either is returned as is.
func jsonSafe(n *tree.Node) *tree.Node {
	r := n.Resolve()
	meta := tree.Meta{Deriv: r.Derivation()}
	switch r.Kind() {
	case tree.KindRef:
		payload, _ := r.RefPayload()
		b := tree.NewMapBuilder(1)
		b.Set(tree.NewStr("$reference", meta), jsonSafe(payload))
		return b.Node(meta)
	case tree.KindTmpl:
		t, _ := r.Tmpl()
		return tree.NewStr(t, meta)
	case tree.KindSeq:
		items := r.ItemSlice()
		out := make([]*tree.Node, len(items))
		for i, it := range items {
			out[i] = jsonSafe(it)
		}
		return tree.NewSeq(out, meta)
	case tree.KindMap:
		b := tree.NewMapBuilder(r.Len())
		for k, v := range r.Map().All() {
			b.Set(k, jsonSafe(v))
		}
		return b.Node(meta)
	}
	return r
}
