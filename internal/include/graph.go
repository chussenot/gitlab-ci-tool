// Upstream: lib/gitlab/ci/config/external/context.rb:162-164
// Upstream: lib/gitlab/ci/config/external/file/base.rb:63-69

package include

import (
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// EdgeStatus is what became of an include entry.
type EdgeStatus uint8

// The statuses of an edge.
const (
	// EdgeLoaded: the document was fetched, loaded, expanded and merged.
	EdgeLoaded EdgeStatus = iota + 1
	// EdgeFailed: the include failed (missing file, wrong extension, YAML
	// error, …) or processing stopped before it was loaded; nothing of it was
	// merged.
	EdgeFailed
	// EdgeUnsupported: the include was not followed: the tool does not
	// resolve it or the context does not say whether include:rules keeps it
	// or where it is (a TOOL001 diagnostic), or its content is not available
	// offline (a SRC diagnostic: not locked, a store object missing or
	// altered).
	EdgeUnsupported
	// EdgeSkipped: include:rules dropped the include. It is not part of
	// GitLab's expandset: it does not count towards ci_max_includes and has
	// no include metadata.
	EdgeSkipped
)

// String returns "loaded", "failed", "unsupported" or "skipped".
func (s EdgeStatus) String() string {
	switch s {
	case EdgeLoaded:
		return "loaded"
	case EdgeFailed:
		return "failed"
	case EdgeUnsupported:
		return "unsupported"
	case EdgeSkipped:
		return "skipped"
	}
	return "status(?)"
}

// Edge is one include: why a document is part of the configuration
// (docs/explanation/provenance.md §2.2). Edges but the skipped ones are
// exactly GitLab's expandset: every include GitLab counts towards
// ci_max_includes, repeats included, in the order GitLab appends them (all
// direct includes of a list, then the includes of the first one, and so on).
// An include dropped by include:rules is an EdgeSkipped edge, recorded when
// its list is filtered, before the list's other edges. The synthetic include
// that wraps the entry file in pipeline mode is not an edge, as GitLab leaves
// it out.
type Edge struct {
	// Parent is the including document.
	Parent prov.DocID
	// Child is the included document, nil when it was not loaded (Status is
	// not EdgeLoaded).
	Child *prov.DocID
	// Entry is the span of the include entry in the parent: the list item,
	// or the include: value itself for the string and hash forms. Zero when
	// the entry has no position.
	Entry prov.Span
	// Path is the address of the include entry in the parent ("include[1]",
	// or "include" for a single entry).
	Path prov.Path
	// Index is the include's position in the parent's resolved include list:
	// its merge order among its siblings; -1 for a skipped edge and for one the
	// context leaves undecided.
	Index int
	// Kind is the include type (source.KindLocal, KindProject, …).
	Kind source.Kind
	// Location is the location as GitLab names it in include metadata: for a
	// local include the path with leading slashes removed, not otherwise
	// normalised; variables expanded, and a masked variable's value in its
	// MaskSecret form: derived from the masked expansion, never the value.
	Location string
	// real is the location the include resolved, which identity checks
	// compare (two masked values of one length display alike). Never shown.
	real string
	// Written is the location as written, before variable expansion, when it
	// differs from Location; "" otherwise.
	Written string
	// Variables are the variable references the expansion of the entry met,
	// in order (an unset one expanded to "").
	Variables []vars.Ref
	// Rule is, for a skipped edge, the rule that dropped it ("rules[0]"), or
	// "" when no rule matched.
	Rule string
	// Extra holds the entry's other keys (GitLab's metadata `extra`: params
	// except local), in order; nil when there are none.
	Extra *tree.Map
	// Status says what became of the include.
	Status EdgeStatus
	// Inputs is the entry's `inputs:` node as written (with its provenance),
	// nil when it has none.
	Inputs *tree.Node
	// ContextProject and ContextSHA are the project (full path) and commit
	// of the context the include was evaluated in: the analysed project's
	// (Graph.Instance), a project or component file's, or "" in a remote or
	// template file, which has none.
	ContextProject, ContextSHA string
	// Lock is the lock entry the content came from (project, remote and
	// component includes, and local includes of another project), nil for a
	// file of the working tree or the template bundle.
	Lock *lock.Entry
}

// Graph is the include graph of one run: the documents, indexed by DocID,
// and the edges in GitLab's processing order. Document IDs are assigned in
// load order (depth-first: an included file's own includes load before its
// next sibling), which is GitLab's fetch-and-expand order.
type Graph struct {
	// Docs are the registry's documents, indexed by DocID.
	Docs []*source.Document
	// Edges are the includes, in GitLab's expandset order.
	Edges []Edge
	// Root is the entry document. Valid only when HasRoot is true.
	Root    prov.DocID
	HasRoot bool
	// Instance is the identity used for include metadata.
	Instance Instance
}

// EdgeOf returns the index of the edge that brought doc in, or -1 for the
// entry document or an unknown one.
func (g *Graph) EdgeOf(doc prov.DocID) int {
	for i, e := range g.Edges {
		if e.Child != nil && *e.Child == doc {
			return i
		}
	}
	return -1
}

// Chain returns the edges from the entry document down to the edge that
// brought doc in, outermost first; empty for the entry document.
func (g *Graph) Chain(doc prov.DocID) []Edge {
	var rev []Edge
	for {
		i := g.EdgeOf(doc)
		if i < 0 {
			break
		}
		rev = append(rev, g.Edges[i])
		doc = g.Edges[i].Parent
	}
	out := make([]Edge, len(rev))
	for i, e := range rev {
		out[len(rev)-1-i] = e
	}
	return out
}

// File::Template::HOST and GitlabCiYmlTemplate::BASE_DIR: the raw URL of a
// template in include metadata, whatever the instance.
const (
	templateRawHost = "https://gitlab.com/gitlab-org/gitlab/-/raw/master"
	templateDir     = "lib/gitlab/ci/templates"
)

// Include is one entry of GitLab's include metadata (Config#metadata[:includes],
// the CI Lint `includes` field), in GitLab's key order.
type Include struct {
	// Type is the include type: "local", "project", "remote", …
	Type string
	// ContextProject and ContextSHA identify the project and commit the
	// include statement was evaluated in (the includer's).
	ContextProject, ContextSHA string
	// Location is the location as GitLab prints it.
	Location string
	// Blob and Raw are the file's URLs; "" stands for GitLab's nil (an
	// include that is not local, or not loaded).
	Blob, Raw string
	// Extra is the entry's other keys, in order; nil when there are none.
	Extra *tree.Map
}

// Includes returns GitLab's include metadata, one entry per edge. GitLab only
// exposes it when the configuration loaded; for an unsupported edge only Type
// and Location are filled, and the result is incomplete anyway.
func (g *Graph) Includes() []Include {
	out := make([]Include, 0, len(g.Edges))
	for _, e := range g.Edges {
		if e.Status == EdgeSkipped {
			continue
		}
		in := Include{
			Type:     e.Kind.String(),
			Location: e.Location,
			Extra:    e.Extra,
		}
		if e.Status != EdgeUnsupported {
			in.ContextProject = e.ContextProject
			in.ContextSHA = e.ContextSHA
		}
		if e.Status == EdgeLoaded {
			var r map[string]string
			if e.Lock != nil {
				r = e.Lock.Resolved
			}
			switch e.Kind {
			case source.KindLocal:
				in.Blob = g.Instance.fileURL("blob", e.ContextProject, e.ContextSHA, e.Location)
				in.Raw = g.Instance.fileURL("raw", e.ContextProject, e.ContextSHA, e.Location)
			case source.KindProject:
				in.Blob = g.Instance.fileURL("blob", r["project"], r["sha"], e.Location)
				in.Raw = g.Instance.fileURL("raw", r["project"], r["sha"], e.Location)
			case source.KindRemote:
				in.Raw = e.Location
			case source.KindComponent:
				in.Blob = g.Instance.fileURL("blob", r["project"], r["sha"], r["path"])
			case source.KindTemplate:
				in.Raw = templateRawHost + "/" + templateDir + "/" + e.Location
			}
		}
		out = append(out, in)
	}
	return out
}

// LocalDoc returns the document a loaded include of location, as resolved
// (not as displayed), brought in: where-used finds a file whose displayed
// name holds a masked value by its path.
func (g *Graph) LocalDoc(location string) (prov.DocID, bool) {
	for _, e := range g.Edges {
		if e.Child != nil && e.Kind == source.KindLocal && e.real == location {
			return *e.Child, true
		}
	}
	return 0, false
}
