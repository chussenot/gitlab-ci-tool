// Upstream: lib/gitlab/ci/config/external/processor.rb:48-62

package include

import (
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// merge is `base.deep_merge!(over)` (ActiveSupport) as the Processor applies
// it, recording provenance: a replaced value gets an override derivation
// whose Edge is the include that supplied over (edge, -1 for the entry
// document), and a map merged from both sides gets an include-merge
// derivation naming every document that contributed to it.
func (p *processor) merge(base, over *tree.Node, edge int) *tree.Node {
	return tree.DeepMerge(base, over, tree.MergeOptions{
		Stage:         prov.StageIncluded,
		Cause:         prov.OpIncludeMerge,
		Edge:          edge,
		MapDerivation: p.mapDerivation,
	})
}

// mapDerivation is the derivation of a map deep-merged from base and over:
// an include-merge whose inputs are both maps and whose detail lists the
// documents of both, flattened, in merge order.
func (p *processor) mapDerivation(base, over *tree.Node) *prov.Derivation {
	docs := append(p.docsOf(base), p.docsOf(over)...)
	return prov.New(prov.Spec{
		Op:     prov.OpIncludeMerge,
		Stage:  prov.StageIncluded,
		Pos:    spanPtr(over.Span()),
		Inputs: []*prov.Derivation{base.Derivation(), over.Derivation()},
		Detail: p.mergeDetail(docs),
	})
}

// mergeDetail returns the include-merge detail of docs, with the edge that
// loaded each one (-1 for the entry document).
func (p *processor) mergeDetail(docs []prov.DocID) prov.IncludeMergeDetail {
	edges := make([]int, len(docs))
	for i, d := range docs {
		if e, ok := p.edgeOfDoc[d]; ok {
			edges[i] = e
		} else {
			edges[i] = -1
		}
	}
	return prov.IncludeMergeDetail{Docs: docs, Edges: edges}
}

// docsOf returns the documents a value came from: those of its include-merge
// derivation, or the document of its own position.
func (p *processor) docsOf(n *tree.Node) []prov.DocID {
	if d := n.Derivation(); d.Op() == prov.OpIncludeMerge {
		if det, ok := d.Detail().(prov.IncludeMergeDetail); ok {
			return append([]prov.DocID(nil), det.Docs...)
		}
	}
	return []prov.DocID{p.docOf(n)}
}

// docOf returns the document of a value: its span's, else the first origin
// with a position, else the entry document.
func (p *processor) docOf(n *tree.Node) prov.DocID {
	if s := n.Span(); s.IsValid() {
		return s.Doc()
	}
	for _, o := range n.Derivation().Origins() {
		if s, ok := o.Pos(); ok && s.IsValid() {
			return s.Doc()
		}
	}
	return p.graph.Root
}

// deleteInclude is `@content.delete(:include)`.
func deleteInclude(n *tree.Node) *tree.Node {
	if n == nil || n.Kind() != tree.KindMap {
		return n
	}
	m := n.Map()
	for k := range m.Keys() {
		if s, ok := k.Sym(); ok && s == "include" {
			b := m.Builder()
			b.Delete(k)
			return n.WithMap(b.Freeze())
		}
	}
	return n
}

// wrapRoot gives the merged root an include-merge derivation, unless it
// already has one: the root is the result of merging documents.
func (p *processor) wrapRoot(root *tree.Node) *tree.Node {
	if root == nil || root.Derivation().Op() == prov.OpIncludeMerge {
		return root
	}
	return root.WithDerivation(prov.New(prov.Spec{
		Op:     prov.OpIncludeMerge,
		Stage:  prov.StageIncluded,
		Inputs: []*prov.Derivation{root.Derivation()},
		Detail: p.mergeDetail([]prov.DocID{p.docOf(root)}),
	}))
}
