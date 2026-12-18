package invariants

import (
	"bytes"
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// DocTable adapts a result's registry and include graph to render.DocTable,
// as the CLI will.
type DocTable struct{ Res *engine.Result }

// DocInfos lists the registered documents with the include edge that brought
// each in.
func (t DocTable) DocInfos() []render.DocInfo {
	var out []render.DocInfo
	for _, d := range t.Res.Registry.Docs() {
		info := render.DocInfo{ID: d.ID, Kind: d.Kind.String(), Display: d.Display, Digest: d.Digest}
		if g := t.Res.Graph; g != nil {
			if i := g.EdgeOf(d.ID); i >= 0 {
				e := g.Edges[i]
				info.IncludedBy = &render.DocEdge{Parent: e.Parent, Entry: e.Entry, Index: e.Index}
			}
		}
		out = append(out, info)
	}
	return out
}

// Outputs renders everything a run can show, in one byte string: each
// snapshot with its provenance, the merged value as YAML and JSON, the
// provenance JSON of the last snapshot, the include metadata and the
// diagnostics with their marks. Two runs on the same input must give the
// same bytes.
func Outputs(res *engine.Result) []byte {
	var b bytes.Buffer
	docs := DocTable{res}
	names := render.DocNames(docs)
	for _, sn := range res.Snapshots {
		fmt.Fprintf(&b, "== stage %s\n%s", sn.Stage, render.StageYAMLProvenance(sn.Root, names))
	}
	if m := res.Merged(); m != nil {
		y, err := render.MergedYAML(m, gitlabversion.Profile{})
		fmt.Fprintf(&b, "== merged_yaml (err %v)\n%s", err, y)
		j, err := render.MergedJSON(m, gitlabversion.Profile{})
		fmt.Fprintf(&b, "== merged json (err %v)\n%s\n", err, j)
	}
	for _, sn := range res.Snapshots {
		if sn.Stage < prov.StageMerged {
			continue
		}
		j, err := render.ProvenanceJSON(sn.Root, docs)
		fmt.Fprintf(&b, "== provenance json %s (err %v)\n%s\n", sn.Stage, err, j)
	}
	if res.Graph != nil {
		for _, in := range res.Graph.Includes() {
			extra := "-"
			if in.Extra != nil {
				extra = render.StageYAMLProvenance(tree.NewMap(in.Extra, tree.Meta{Deriv: erased}), names)
			}
			fmt.Fprintf(&b, "== include %s %q %q %q %q %q\n%s", in.Type, in.ContextProject, in.ContextSHA, in.Location, in.Blob, in.Raw, extra)
		}
		for _, e := range res.Graph.Edges {
			fmt.Fprintf(&b, "== edge %d->%v %s %s %s %d\n", e.Parent, derefDoc(e.Child), e.Entry, e.Path, e.Status, e.Index)
		}
	}
	fmt.Fprintf(&b, "== diagnostics last=%s complete=%v exit=%d\n%s", res.Last, res.Complete, res.ExitCode, render.Diagnostics(res.Diags.All(), names))
	for _, d := range res.Diags.All() {
		fmt.Fprintf(&b, "%s reported=%v certain=%v\n", d.Code, d.Reported, d.Certain)
	}
	return b.Bytes()
}

func derefDoc(d *prov.DocID) string {
	if d == nil {
		return "-"
	}
	return d.String()
}

// erased is the one derivation every node of a stripped tree carries.
var erased = prov.Inject(prov.StageMerged, prov.InjectDetail{Reason: "erased"})

// Strip returns root with its provenance erased: every node rebuilt with no
// span and one shared, meaningless derivation; values, tags, styles, key
// order and aliases' values are kept. Rendering the stripped tree must give
// what rendering root gives: provenance never changes a value.
func Strip(root *tree.Node) *tree.Node {
	if root == nil {
		return nil
	}
	return strip(root, map[*tree.Node]*tree.Node{})
}

func strip(n *tree.Node, memo map[*tree.Node]*tree.Node) *tree.Node {
	v := n.Resolve()
	if out, ok := memo[v]; ok {
		return out
	}
	m := tree.Meta{Tag: v.Tag(), Style: v.Style(), Deriv: erased}
	var out *tree.Node
	switch v.Kind() {
	case tree.KindNull:
		out = tree.NewNull(m)
	case tree.KindBool:
		b, _ := v.Bool()
		out = tree.NewBool(b, m)
	case tree.KindInt:
		if v.IsBig() {
			i, _ := v.BigInt()
			out = tree.NewBigInt(i, m)
		} else {
			i, _ := v.Int()
			out = tree.NewInt(i, m)
		}
	case tree.KindFloat:
		f, _ := v.Float()
		out = tree.NewFloat(f, m)
	case tree.KindStr:
		s, _ := v.Str()
		out = tree.NewStr(s, m)
	case tree.KindSym:
		s, _ := v.Sym()
		out = tree.NewSym(s, m)
	case tree.KindBytes:
		s, _ := v.Bytes()
		out = tree.NewBytes(s, m)
	case tree.KindTmpl:
		s, _ := v.Tmpl()
		out = tree.NewTmpl(s, m)
	case tree.KindSeq:
		items := make([]*tree.Node, 0, v.Len())
		for _, it := range v.Items() {
			items = append(items, strip(it, memo))
		}
		out = tree.NewSeq(items, m)
	case tree.KindMap:
		b := tree.NewMapBuilder(v.Len())
		for k, val := range v.Map().All() {
			b.Set(strip(k, memo), strip(val, memo))
		}
		out = b.Node(m)
	case tree.KindRef:
		p, _ := v.RefPayload()
		out = tree.NewRef(strip(p, memo), m)
	default:
		panic(fmt.Sprintf("invariants: cannot strip a %s", v.Kind()))
	}
	memo[v] = out
	return out
}
