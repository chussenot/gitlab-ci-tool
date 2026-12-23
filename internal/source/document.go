// Package source holds the documents of a run and the one I/O path the
// engine uses to obtain them (docs/explanation/architecture.md §5.1,
// docs/explanation/decisions/0005-explicit-external-resolution.md).
//
// It is in layer L1 and, besides cli, the only package that performs I/O.
//
//   - Document is one configuration document, identified by a prov.DocID
//     that a Registry assigns in the order the engine registers documents,
//     so IDs are deterministic.
//   - Resolver fetches the content behind an include location. Slice 1
//     resolves local files only: Worktree reads a directory, MemFS a map
//     (tests and the compatibility runner). Project, remote, template and
//     component sources are later Request kinds of the same interface.
//   - Failures are *Error values wrapping one of the sentinel errors
//     (ErrNotFound, ErrEscapesRoot, …), each mapped to one diag code by
//     (*Error).Code.
//
// # Local paths
//
// GitLab reads include:local files from the git tree at the pipeline SHA,
// after removing every leading slash from the location
// (research/includes.md §3.2). The path is otherwise looked up as written:
// "." and ".." components and empty components do not resolve, and a
// symbolic link is a blob whose content is the link's target path. LocalPath
// and the resolvers reproduce those rules, and never read outside their root.
package source

import (
	"crypto/sha256"
	"fmt"
	"math"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// Kind is the origin of a document. The zero value is not a kind.
type Kind uint8

// The kinds, as include metadata names them (plus root, inline and injected).
const (
	// KindRoot is the root configuration file (.gitlab-ci.yml, or the
	// project's configured path).
	KindRoot Kind = iota + 1
	// KindLocal is an include:local file of the including project.
	KindLocal
	// KindProject is an include:project file of another project.
	KindProject
	// KindRemote is an include:remote URL.
	KindRemote
	// KindTemplate is an include:template from the GitLab installation.
	KindTemplate
	// KindComponent is an include:component from the CI/CD Catalog.
	KindComponent
	// KindArtifact is an include:artifact of a parent pipeline's job.
	KindArtifact
	// KindInline is content given directly, that no include names (CI Lint
	// content, standard input, the --context file, the lockfile).
	KindInline
	// KindInjected is server-side configuration recorded in an injection
	// file (pipeline execution policies, required templates).
	KindInjected
)

var kindNames = [...]string{"", "root", "local", "project", "remote", "template", "component", "artifact", "inline", "injected"}

// String returns the kind's stable name ("root", "local", …), or "kind(N)"
// for an invalid value.
func (k Kind) String() string {
	if k.IsValid() {
		return kindNames[k]
	}
	return fmt.Sprintf("kind(%d)", uint8(k))
}

// IsValid reports whether k is one of KindRoot through KindInjected.
func (k Kind) IsValid() bool { return k >= KindRoot && k <= KindInjected }

// ParseKind returns the kind named name, as String spells it.
func ParseKind(name string) (Kind, error) {
	for k := KindRoot; k <= KindInjected; k++ {
		if kindNames[k] == name {
			return k, nil
		}
	}
	return 0, fmt.Errorf("source: unknown kind %q", name)
}

// MarshalText implements encoding.TextMarshaler with the kind's name.
func (k Kind) MarshalText() ([]byte, error) {
	if !k.IsValid() {
		return nil, fmt.Errorf("source: cannot marshal invalid kind %d", uint8(k))
	}
	return []byte(k.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseKind.
func (k *Kind) UnmarshalText(b []byte) error {
	v, err := ParseKind(string(b))
	if err != nil {
		return err
	}
	*k = v
	return nil
}

// Piece is one MultiDocYaml chunk of a document: where GitLab's regular
// expression split it. GitLab's Psych error lines are relative to the piece,
// so the YAML layer records pieces to translate positions both ways.
type Piece struct {
	// Offset is the 0-based byte offset of the piece's first byte.
	Offset int
	// Line is the 1-based line of the document on which the piece starts.
	Line int
}

// Document is one configuration document of a run. Once registered it is
// not modified, except Pieces, which the YAML layer fills when it splits the
// document; Bytes must never be modified.
type Document struct {
	// ID identifies the document in positions (prov.Pos.Doc).
	ID prov.DocID
	// Kind is the document's origin.
	Kind Kind
	// Location is the location as GitLab names it in include metadata: for
	// a local file, the path without leading slashes ("ci/build.yml").
	Location string
	// Display is the path shown to users, relative to the working directory
	// when the document is a file under it.
	Display string
	// Project, Ref and SHA identify the repository state the document was
	// read from; empty when unknown or not applicable (the working tree).
	Project, Ref, SHA string
	// Digest is the SHA-256 of Raw, or of Bytes without one, set by
	// Registry.Register.
	Digest [32]byte
	// Pieces are the MultiDocYaml pieces, filled by the YAML layer.
	Pieces []Piece
	// Bytes are the exact bytes parsed.
	Bytes []byte
	// Raw is what Bytes was converted from, nil when it was not (Fetched.Raw).
	Raw []byte
	// Binary reports a text Ruby labels ASCII-8BIT: GitLab's loader strips no
	// byte order mark from it, and invalid UTF-8 in it is a YAML syntax error.
	Binary bool
}

// NewDocument returns an unregistered document of kind k with f's location,
// display path, repository identity and bytes.
func NewDocument(k Kind, f *Fetched) Document {
	return Document{
		Kind:     k,
		Location: f.Location,
		Display:  f.Display,
		Project:  f.Project,
		Ref:      f.Ref,
		SHA:      f.SHA,
		Bytes:    f.Bytes,
		Raw:      f.Raw,
		Binary:   f.Binary,
	}
}

// Registry assigns document IDs and gives documents back by ID. IDs are dense
// and assigned in registration order, starting at 0, so a run that registers
// documents in GitLab's include order gets the same IDs every time. The zero
// Registry is empty and ready to use. A Registry is not safe for concurrent
// use.
type Registry struct {
	docs []*Document
}

// Register assigns d the next ID, computes its Digest and returns the stored
// document. It panics when the registry already holds 2^32 documents.
func (r *Registry) Register(d Document) *Document {
	if len(r.docs) >= math.MaxUint32 {
		panic("source: too many documents")
	}
	d.ID = prov.DocID(len(r.docs))
	d.Digest = sha256.Sum256(d.Bytes)
	if d.Raw != nil {
		d.Digest = sha256.Sum256(d.Raw)
	}
	p := &d
	r.docs = append(r.docs, p)
	return p
}

// Get returns the document with ID id.
func (r *Registry) Get(id prov.DocID) (*Document, bool) {
	if int(id) >= len(r.docs) {
		return nil, false
	}
	return r.docs[id], true
}

// Docs returns every document, indexed by ID. The slice is newly allocated;
// the documents are shared.
func (r *Registry) Docs() []*Document { return append([]*Document(nil), r.docs...) }

// Len returns the number of registered documents.
func (r *Registry) Len() int { return len(r.docs) }

// Blank is String#blank? on a file's content: GitLab reports such an
// include:local file as empty (diag.SRCEmpty).
func Blank(b []byte) bool { return rstr.Blank(string(b)) }
