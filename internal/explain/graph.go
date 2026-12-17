package explain

import (
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// Graph is what explain needs to know about the documents of a run: the
// documents, to name them, and the include edges, to give each position its
// include chain (docs/explanation/provenance.md §2.1–2.2). The engine fills
// it from its source.Registry and its include graph. A nil *Graph is valid:
// documents are then named doc0, doc1, … and have no include chain.
type Graph struct {
	// Docs are the run's documents. They are looked up by their ID field,
	// so the slice order does not matter, but Registry.Docs order (by ID)
	// is the natural one.
	Docs []*source.Document
	// Edges are the include edges in GitLab processing order: the order of
	// the include graph's edge list, which prov.IncludeMergeDetail.Edges and
	// prov.OverrideDetail.Edge index.
	Edges []Edge
}

// Edge is one include edge: the include item at Entry, item Index of the
// include: list of document Parent, brought in document Child.
type Edge struct {
	Parent prov.DocID
	Child  prov.DocID
	// Entry is the position of the include item in Parent (the list element
	// or the scalar).
	Entry prov.Span
	// Index is the item's 0-based index in Parent's include: list.
	Index int
}

// Document returns the document with ID id, or nil.
func (g *Graph) Document(id prov.DocID) *source.Document {
	if g == nil {
		return nil
	}
	if int(id) < len(g.Docs) && g.Docs[id] != nil && g.Docs[id].ID == id {
		return g.Docs[id]
	}
	for _, d := range g.Docs {
		if d != nil && d.ID == id {
			return d
		}
	}
	return nil
}

// Name returns the name a document is shown with: its display path, else its
// location, else "doc<N>".
func (g *Graph) Name(id prov.DocID) string {
	if d := g.Document(id); d != nil {
		if d.Display != "" {
			return d.Display
		}
		if d.Location != "" {
			return d.Location
		}
	}
	return id.String()
}

// includedBy returns the index of the first edge whose child is id.
func (g *Graph) includedBy(id prov.DocID) int {
	if g == nil {
		return -1
	}
	for i, e := range g.Edges {
		if e.Child == id {
			return i
		}
	}
	return -1
}

// ChainLink is one document of an include chain.
type ChainLink struct {
	// Doc and File identify the document (File is Graph.Name).
	Doc  prov.DocID `json:"doc"`
	File string     `json:"file"`
	// Kind is the document's source.Kind name ("root", "local", …), "" when
	// unknown.
	Kind string `json:"kind"`
	// Location is the document's location as GitLab names it.
	Location string `json:"location"`
	// Edge is the index in Graph.Edges of the include that brought the
	// document in; -1 for the root (or a document no edge leads to).
	Edge int `json:"edge"`
	// Index is that include item's index in the parent's include: list;
	// -1 when Edge is -1.
	Index int `json:"index"`
	// Entry is the position of that include item in the parent; nil when
	// Edge is -1.
	Entry *Position `json:"entry"`
}

// IncludeChain returns the include chain of document id: the document
// itself, then the document that included it, and so on up to the root.
// It is empty for a nil graph or an unknown document.
func (g *Graph) IncludeChain(id prov.DocID) []ChainLink {
	out := []ChainLink{}
	if g.Document(id) == nil {
		return out
	}
	seen := map[prov.DocID]bool{}
	for !seen[id] {
		seen[id] = true
		l := ChainLink{Doc: id, File: g.Name(id), Edge: -1, Index: -1}
		if d := g.Document(id); d != nil {
			if d.Kind.IsValid() {
				l.Kind = d.Kind.String()
			}
			l.Location = d.Location
		}
		e := g.includedBy(id)
		if e >= 0 {
			l.Edge = e
			l.Index = g.Edges[e].Index
			l.Entry = g.position(g.Edges[e].Entry)
		}
		out = append(out, l)
		if e < 0 {
			break
		}
		id = g.Edges[e].Parent
	}
	return out
}

// chainText renders a chain as
// `templates/base.yml ← templates/language.yml (include[0]) ← .gitlab-ci.yml (include[0])`:
// each parent is annotated with the index of the include item that brought
// the previous document.
func chainText(c []ChainLink) string {
	var sb strings.Builder
	for i, l := range c {
		if i > 0 {
			sb.WriteString(" ← ")
		}
		sb.WriteString(l.File)
		if i > 0 && c[i-1].Index >= 0 {
			sb.WriteString(" (include[" + strconv.Itoa(c[i-1].Index) + "])")
		}
	}
	return sb.String()
}
