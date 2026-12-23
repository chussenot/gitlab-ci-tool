package source

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
)

// Request asks a Resolver for the content behind one include location. Fields
// a kind does not use are ignored; later kinds (project, remote, template,
// component) add fields here without changing the interface.
type Request struct {
	// Kind is the kind of location: KindLocal in slice 1.
	Kind Kind
	// Location is the location as written in the include entry, after
	// variable expansion: a path for KindLocal ("/ci/build.yml").
	Location string
	// Project and Ref name the repository a KindLocal path is read from
	// (inside a project or component include, local: means that other
	// repository), or the target of a KindProject include. Empty means the
	// root project at the analysed revision.
	Project, Ref string
}

// Fetched is the content a Resolver returns.
type Fetched struct {
	// Location is the canonical location as GitLab names it in include
	// metadata: for a local file, the path without leading slashes.
	Location string
	// Display is the path to show to users.
	Display string
	// Project, Ref and SHA identify the repository state read from; empty
	// for a working tree.
	Project, Ref, SHA string
	// Bytes is the content, exactly as read, but for Raw.
	Bytes []byte
	// Raw is the content as read when Bytes is its conversion to UTF-8 (a
	// remote file served as ISO-8859-1), nil otherwise.
	Raw []byte
	// Binary reports a content Ruby labels ASCII-8BIT (a remote file whose
	// response names no charset Ruby knows): see Document.Binary.
	Binary bool
	// Symlink reports that the location is a symbolic link: Bytes is the
	// link's target path, which is what GitLab reads from a git tree
	// (diag.LINTSymlink).
	Symlink bool
	// Truncated reports that the file was larger than the resolver's read
	// limit and Bytes holds only the first part, as Gitaly's blob size limit
	// does.
	Truncated bool
}

// Resolver is the one I/O path of the engine: it fetches the content behind
// an include location. Implementations return an *Error for every failure the
// caller should report, and must not read outside their own root.
type Resolver interface {
	// Fetch returns the content req names. A kind the resolver does not
	// serve fails with ErrUnsupported.
	Fetch(ctx context.Context, req Request) (*Fetched, error)
}

// Local fetches the include:local file at path from the root project.
func Local(ctx context.Context, r Resolver, path string) (*Fetched, error) {
	return r.Fetch(ctx, Request{Kind: KindLocal, Location: path})
}

// The failure classes of Fetch. An *Error wraps exactly one of them; test with
// errors.Is.
var (
	// ErrNotFound: no file at the location (diag.SRCNotFound).
	ErrNotFound = errors.New("not found")
	// ErrEscapesRoot: the location's ".." components lead outside the root
	// (diag.SRCEscapesRoot).
	ErrEscapesRoot = errors.New("path escapes the repository root")
	// ErrNotRegular: the location is a directory or another non-file
	// (diag.SRCNotRegular).
	ErrNotRegular = errors.New("not a regular file")
	// ErrRead: the file exists but could not be read (diag.SRCRead).
	ErrRead = errors.New("read error")
	// ErrNotCanonical: the location has ".", empty, or non-escaping ".."
	// components, which a git tree lookup does not resolve
	// (diag.SRCNotCanonical).
	ErrNotCanonical = errors.New("path not in canonical form")
	// ErrUnsupported: the resolver does not serve this kind of request
	// (diag.TOOLUnsupported).
	ErrUnsupported = errors.New("unsupported source")
)

// Error is a failed Fetch.
type Error struct {
	// Kind is the request's kind.
	Kind Kind
	// Location is the requested location, as written.
	Location string
	// Err is the failure class: one of the sentinel errors above.
	Err error
	// Reason adds a detail to Err ("goes through a symbolic link"); may be
	// empty.
	Reason string
	// Cause is the underlying error (an os error), or nil.
	Cause error
}

// Error returns "source: local "x.yml": not found: <reason>: <cause>".
func (e *Error) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "source: %s %q: %v", e.Kind, e.Location, e.Err)
	if e.Reason != "" {
		b.WriteString(": " + e.Reason)
	}
	if e.Cause != nil {
		b.WriteString(": " + e.Cause.Error())
	}
	return b.String()
}

// Unwrap returns the failure class and, when there is one, the cause, so
// errors.Is matches both.
func (e *Error) Unwrap() []error {
	if e.Cause == nil {
		return []error{e.Err}
	}
	return []error{e.Err, e.Cause}
}

// Code returns the diagnostic code of the failure class: one per class.
func (e *Error) Code() diag.Code {
	switch {
	case errors.Is(e.Err, ErrNotFound):
		return diag.SRCNotFound
	case errors.Is(e.Err, ErrEscapesRoot):
		return diag.SRCEscapesRoot
	case errors.Is(e.Err, ErrNotRegular):
		return diag.SRCNotRegular
	case errors.Is(e.Err, ErrNotCanonical):
		return diag.SRCNotCanonical
	case errors.Is(e.Err, ErrUnsupported):
		return diag.TOOLUnsupported
	default:
		return diag.SRCRead
	}
}

// CodeOf returns the diagnostic code of err when it is (or wraps) an *Error.
func CodeOf(err error) (diag.Code, bool) {
	var e *Error
	if !errors.As(err, &e) {
		return "", false
	}
	return e.Code(), true
}

func fail(req Request, class error, reason string, cause error) *Error {
	return &Error{Kind: req.Kind, Location: req.Location, Err: class, Reason: reason, Cause: cause}
}

// LocalPath applies GitLab's include:local path rules to location: every
// leading slash is removed, and the rest must be a path of plain components,
// as a git tree lookup needs. It returns the canonical location, or an *Error
// (kind KindLocal) wrapping ErrNotFound (empty path, NUL byte), ErrEscapesRoot
// (".." leading above the root) or ErrNotCanonical (".", "..", empty
// components).
func LocalPath(location string) (string, error) {
	req := Request{Kind: KindLocal, Location: location}
	loc := strings.TrimLeft(location, "/")
	if loc == "" {
		return "", fail(req, ErrNotFound, "empty path", nil)
	}
	if strings.ContainsRune(loc, 0) {
		return "", fail(req, ErrNotFound, "NUL byte in path", nil)
	}
	depth, canonical := 0, true
	for _, c := range strings.Split(loc, "/") {
		switch c {
		case "..":
			canonical = false
			depth--
			if depth < 0 {
				return "", fail(req, ErrEscapesRoot, "", nil)
			}
		case ".", "":
			canonical = false
		default:
			depth++
		}
	}
	if !canonical {
		return "", fail(req, ErrNotCanonical, "GitLab looks paths up as written", nil)
	}
	return loc, nil
}
