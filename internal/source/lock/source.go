package lock

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// Source serves the external requests of one analysis. Get returns the
// request's entry and, when its Outcome is Found, the content, checked
// against the entry's digest. A failure outcome is not an error: the entry
// says what GitLab reports. An error is an *Error.
type Source interface {
	Get(ctx context.Context, req Request) (*Entry, []byte, error)
}

// The failure classes of Get. An *Error wraps exactly one; test with
// errors.Is.
var (
	// ErrNotLocked: the lockfile has no entry for the request (check).
	ErrNotLocked = errors.New("not locked")
	// ErrObject: the entry's store object is missing or altered.
	ErrObject = errors.New("store object missing or altered")
	// ErrStale: --locked refuses an entry of a stale lockfile.
	ErrStale = errors.New("stale")
	// ErrNetworkDisabled: lock would need the network, which is off.
	ErrNetworkDisabled = errors.New("network disabled")
	// ErrFetch: lock could not resolve the request (transient or refused).
	ErrFetch = errors.New("not resolved")
)

// Error is a failed Get.
type Error struct {
	// Key is the request's key.
	Key string
	// Err is the failure class.
	Err error
	// Detail says what happened, for the diagnostic's message.
	Detail string
	// Cause is the underlying error, or nil.
	Cause error
}

func (e *Error) Error() string {
	msg := e.Key + ": " + e.Detail
	if e.Cause != nil {
		msg += ": " + e.Cause.Error()
	}
	return msg
}

func (e *Error) Unwrap() []error {
	if e.Cause == nil {
		return []error{e.Err}
	}
	return []error{e.Err, e.Cause}
}

// Code is the SRC diagnostic of the failure.
func (e *Error) Code() diag.Code {
	switch {
	case errors.Is(e.Err, ErrNotLocked):
		return diag.SRCNotLocked
	case errors.Is(e.Err, ErrObject):
		return diag.SRCLockObject
	case errors.Is(e.Err, ErrStale):
		return diag.SRCLockStaleRefused
	case errors.Is(e.Err, ErrNetworkDisabled):
		return diag.SRCNetworkDisabled
	}
	return diag.SRCFetch
}

// Stale lists why f does not hold resolutions for pin and contextDigest
// ("" without --context): empty when it does.
func (f *File) Stale(pin gitlabversion.Pin, contextDigest string) []string {
	var out []string
	if want := (GitLab{Version: pin.Version, Edition: pin.Edition, Commit: pin.Commit}); f.GitLab != want {
		out = append(out, fmt.Sprintf("it was resolved for GitLab %s-%s (%.12s), not the pinned %s", f.GitLab.Version, f.GitLab.Edition, f.GitLab.Commit, pin))
	}
	if f.ContextDigest != contextDigest {
		out = append(out, fmt.Sprintf("its context digest %s differs from the current context's %s", orNone(f.ContextDigest), orNone(contextDigest)))
	}
	return out
}

func orNone(s string) string {
	if s == "" {
		return "(none)"
	}
	return s
}

// TemplateStale reports whether a template entry's digest differs from the
// bundle's content for its name.
func TemplateStale(e *Entry) bool {
	_, content, ok, err := source.LookupTemplate(strings.TrimSuffix(e.Request.Name, source.TemplateSuffix))
	return err != nil || !ok || Digest(content) != e.Digest
}

// Reader serves requests from a lockfile and its store only; it never
// resolves anything. Every analysis command but lock reads through it.
type Reader struct {
	dir  string
	file *File
	// refuse: --locked and the lockfile is stale.
	refuse bool
	used   map[string]bool
}

// NewReader reads requests from f (nil: no lockfile) and the store under dir.
// With refuseStale (--locked on a stale lockfile) every entry is refused.
func NewReader(dir string, f *File, refuseStale bool) *Reader {
	return &Reader{dir: dir, file: f, refuse: refuseStale, used: map[string]bool{}}
}

// Get implements Source.
func (r *Reader) Get(_ context.Context, req Request) (*Entry, []byte, error) {
	key := req.Key()
	e := r.file.Entry(key)
	if e == nil {
		return nil, nil, &Error{Key: key, Err: ErrNotLocked, Detail: "not in " + FileName + "; run gitlab-ci-tool lock --allow-network"}
	}
	r.used[key] = true
	if r.refuse {
		return nil, nil, &Error{Key: key, Err: ErrStale, Detail: "the lockfile is stale and --locked refuses its entries"}
	}
	if e.Outcome != Found {
		return e, nil, nil
	}
	b, err := readObject(r.dir, e)
	if err != nil {
		return nil, nil, err
	}
	return e, b, nil
}

// Use marks key as used without reading it (template entries, whose content
// comes from the bundle).
func (r *Reader) Use(key string) { r.used[key] = true }

// Unused returns the entries no Get or Use asked for, in key order.
func (r *Reader) Unused() []*Entry {
	var out []*Entry
	if r.file != nil {
		for _, e := range r.file.Entries {
			if !r.used[e.Key] {
				out = append(out, e)
			}
		}
	}
	return out
}

// Resolution is what a network source answers for one request.
type Resolution struct {
	// Outcome is Found or a failure of the request's type.
	Outcome string
	// Failure holds a failure's parameters; nil when Found.
	Failure *Failure
	// Resolved holds the type's resolved fields when Found.
	Resolved map[string]string
	// Content is the found content.
	Content []byte
	// Charset is the Charset of the entry of a found remote file.
	Charset *string
}

// Resolver resolves requests over the network. An error is a failure that
// is never locked: transient (timeout, connection error, HTTP 5xx) or
// refused by the source's rules.
type Resolver interface {
	Resolve(ctx context.Context, req Request) (*Resolution, error)
}

// Session is lock's Source: it keeps the entries of the previous lockfile
// whose object verifies, locks templates from the bundle, and resolves the
// rest through Resolver, which is nil when the network is not allowed.
type Session struct {
	// Dir is the repository root, where the store is.
	Dir string
	// Old is the previous lockfile, or nil.
	Old *File
	// Keep allows reusing Old's entries: false when Old is stale or every
	// request is to be resolved again (lock --update). Old still gives a
	// re-resolved entry that did not change its resolution time.
	Keep bool
	// Resolver resolves remote, project and component requests; nil means
	// the network is not allowed.
	Resolver Resolver
	// Now is the clock of resolved_at.
	Now func() time.Time
	// Masked reports an entry that holds the value of a masked variable, which
	// must not be written: its request is then not resolved. Nil: none does.
	Masked func(*Entry) bool

	done    map[string]*Entry
	errs    map[string]error
	objects map[string][]byte
	// failures counts the failure outcomes served.
	failures int
}

// Get implements Source.
func (s *Session) Get(ctx context.Context, req Request) (*Entry, []byte, error) {
	key := req.Key()
	if s.done == nil {
		s.done, s.errs, s.objects = map[string]*Entry{}, map[string]error{}, map[string][]byte{}
	}
	if e, ok := s.done[key]; ok {
		return e, s.objects[e.Digest], nil
	}
	if err, ok := s.errs[key]; ok {
		return nil, nil, err
	}
	old := s.Old.Entry(key)
	if s.Keep && old != nil && (old.Type != TypeTemplate || !TemplateStale(old)) {
		if old.Outcome != Found {
			return s.record(old, nil), nil, nil
		}
		if b, err := readObject(s.Dir, old); err == nil && !old.CharsetUnknown(b) {
			return s.record(old, b), b, nil
		}
	}
	var res *Resolution
	var err error
	switch {
	case req.Type == TypeTemplate:
		res, err = templateResolution(req)
	case s.Resolver == nil:
		err = &Error{Key: key, Err: ErrNetworkDisabled, Detail: "not locked, and the network is disabled: run gitlab-ci-tool lock --allow-network"}
	default:
		if res, err = s.Resolver.Resolve(ctx, req); err != nil {
			err = &Error{Key: key, Err: ErrFetch, Detail: "could not be resolved, nothing was locked", Cause: err}
		}
	}
	if err != nil {
		s.errs[key] = err
		return nil, nil, err
	}
	now := s.Now
	if now == nil {
		now = time.Now
	}
	e := &Entry{Key: key, Type: req.Type, Request: req, Outcome: res.Outcome, Failure: res.Failure,
		Assumptions: assumptionsOf(req.Type), ResolvedAt: now().UTC().Format(time.RFC3339)}
	if res.Outcome == Found {
		e.Resolved, e.Digest, e.Size = res.Resolved, Digest(res.Content), int64(len(res.Content))
		e.Charset = res.Charset
		if err := resolvedOK(e); err != nil { // never write what Parse refuses
			err = &Error{Key: key, Err: ErrFetch, Detail: "the server's answer is malformed, nothing was locked", Cause: err}
			s.errs[key] = err
			return nil, nil, err
		}
	}
	if s.Masked != nil && s.Masked(e) {
		err := &Error{Key: key, Err: ErrFetch, Detail: "its resolution holds the value of a masked variable, nothing was locked"}
		s.errs[key] = err
		return nil, nil, err
	}
	if same(e, old) {
		e.ResolvedAt = old.ResolvedAt
	}
	return s.record(e, res.Content), res.Content, nil
}

func (s *Session) record(e *Entry, b []byte) *Entry {
	s.done[e.Key] = e
	if e.Outcome == Found {
		s.objects[e.Digest] = b
	} else {
		s.failures++
	}
	return e
}

func templateResolution(req Request) (*Resolution, error) {
	p, content, ok, err := source.LookupTemplate(strings.TrimSuffix(req.Name, source.TemplateSuffix))
	if err != nil || !ok {
		return nil, fmt.Errorf("no template %s in the bundle", req.Name) // GitLab's not-found error is the analysis's
	}
	return &Resolution{Outcome: Found, Content: content,
		Resolved: map[string]string{"name": req.Name, "path": p, "gitlab_version": gitlabversion.Current.Version}}, nil
}

// Unresolved is the number of requests that ended in an error.
func (s *Session) Unresolved() int { return len(s.errs) }

// Errors are the requests that ended in an error, by key.
func (s *Session) Errors() map[string]error { return s.errs }

// Failures is the number of failure outcomes served.
func (s *Session) Failures() int { return s.failures }

// File returns the lockfile of the session, with header's fields: the entries
// it served, and with keepUnseen also Old's entries it was not asked for and
// whose object verifies (a run that could not see every request keeps their
// pins; only meaningful when Keep is true).
func (s *Session) File(header File, keepUnseen bool) *File {
	f := header
	f.Entries = nil
	for _, e := range s.done {
		f.Entries = append(f.Entries, e)
	}
	if keepUnseen && s.Old != nil {
		for _, e := range s.Old.Entries {
			if _, ok := s.done[e.Key]; ok {
				continue
			}
			if _, err := readObject(s.Dir, e); e.Outcome != Found || err == nil {
				f.Entries = append(f.Entries, e)
			}
		}
	}
	slices.SortFunc(f.Entries, func(a, b *Entry) int { return strings.Compare(a.Key, b.Key) })
	return &f
}

// Objects returns the content of the found entries served, by digest.
func (s *Session) Objects() map[string][]byte { return s.objects }
