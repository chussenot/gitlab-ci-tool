package render

import (
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// DocInfo describes one document of a run for the provenance output: what
// source.Document holds, reduced to plain values so that render needs no
// import of the source layer (the CLI adapts its registry to DocTable).
type DocInfo struct {
	// ID is the document's identifier, as positions refer to it.
	ID prov.DocID
	// Kind is the document's kind as source.Kind spells it ("root", "local",
	// …); may be empty.
	Kind string
	// Display is the path shown to users.
	Display string
	// Digest is the SHA-256 of the exact bytes parsed.
	Digest [32]byte
	// IncludedBy is the include edge that pulled the document in; nil for the
	// root.
	IncludedBy *DocEdge
}

// DocEdge is one include edge: Entry is where the include: item sits in the
// Parent document, Index its position in that document's include list (the
// merge order).
type DocEdge struct {
	Parent prov.DocID
	Entry  prov.Span
	Index  int
}

// DocTable lists the documents of a run, in any order (render sorts them by
// ID).
type DocTable interface {
	DocInfos() []DocInfo
}

// sortedDocs returns the documents of t ordered by ID, a nil table giving none.
func sortedDocs(t DocTable) []DocInfo {
	if t == nil {
		return nil
	}
	docs := slices.Clone(t.DocInfos())
	slices.SortStableFunc(docs, func(a, b DocInfo) int { return int(a.ID) - int(b.ID) })
	return docs
}

// DocNames returns the DocName that names a document by its Display path, for
// every renderer taking one. IDs the table does not list, and a nil table,
// give "" (prov.DocID's own "doc0" form).
func DocNames(t DocTable) DocName {
	docs := sortedDocs(t)
	return func(id prov.DocID) string {
		if i, ok := slices.BinarySearchFunc(docs, id, func(d DocInfo, id prov.DocID) int { return int(d.ID) - int(id) }); ok {
			return docs[i].Display
		}
		return ""
	}
}
