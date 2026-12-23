package lock

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// FileName is the lockfile, at the repository root.
const FileName = ".gitlab-ci-tool.lock"

// Version is the lockfile_version this package reads and writes.
const Version = 1

// Type is the kind of an external request.
type Type string

// The entry types.
const (
	TypeRemote      Type = "remote"
	TypeProjectFile Type = "project-file"
	TypeProjectTree Type = "project-tree"
	TypeComponent   Type = "component"
	TypeTemplate    Type = "template"
)

// The outcomes: Found, or a failure GitLab reports the same way on every
// attempt.
const (
	Found           = "found"
	ProjectNotFound = "project-not-found"
	RefNotFound     = "ref-not-found"
	FileNotFound    = "file-not-found"
	FileEmpty       = "file-empty"
	HTTPStatus      = "http-status"
	EmptyResponse   = "empty-response"
	ComponentError  = "component-error"
)

// DownloadCode is the one assumption of this format: GitLab's download_code
// permission check, which the analysis cannot make offline.
const DownloadCode = "download_code"

// schema is what each type's request, resolved and failure fields are, in
// the order they are written.
type schema struct {
	request, resolved, failures []string
	assumes                     bool
}

var schemas = map[Type]schema{
	TypeRemote:      {request: []string{"url"}, resolved: []string{"url"}, failures: []string{HTTPStatus, EmptyResponse}},
	TypeProjectFile: {request: []string{"project", "ref", "file"}, resolved: []string{"project", "sha", "file"}, failures: []string{ProjectNotFound, RefNotFound, FileNotFound, FileEmpty}, assumes: true},
	TypeProjectTree: {request: []string{"project", "ref"}, resolved: []string{"project", "sha"}, failures: []string{ProjectNotFound, RefNotFound}, assumes: true},
	// step is ADR-0013's "step that matched": catalog, release or ref.
	TypeComponent: {request: []string{"address"}, resolved: []string{"project", "sha", "path", "name", "version", "reference", "step"}, failures: []string{ComponentError}, assumes: true},
	TypeTemplate:  {request: []string{"name"}, resolved: []string{"name", "path", "gitlab_version"}},
}

// Request is one external request, after variable expansion: what a source
// is asked. Only the fields of its Type are used.
type Request struct {
	Type    Type
	URL     string // remote
	Project string // project-file, project-tree
	Ref     string // project-file, project-tree
	File    string // project-file
	Address string // component
	Name    string // template
}

// Remote is the request of a remote: include.
func Remote(url string) Request { return Request{Type: TypeRemote, URL: url} }

// ProjectFile is the request of one file of a project: include, normalised
// as File::Project does: the project downcased, ref HEAD when empty, leading
// slashes removed from the file.
func ProjectFile(project, ref, file string) Request {
	if ref == "" {
		ref = "HEAD"
	}
	return Request{Type: TypeProjectFile, Project: strings.ToLower(project), Ref: ref, File: strings.TrimLeft(file, "/")}
}

// ProjectTree is the request of a project's file list at a ref or SHA, which
// wildcards and rules:exists read in another project.
func ProjectTree(project, ref string) Request {
	return Request{Type: TypeProjectTree, Project: strings.ToLower(project), Ref: ref}
}

// Component is the request of a component: address, as expanded.
func Component(address string) Request { return Request{Type: TypeComponent, Address: address} }

// Template is the request of a template: name (the location, with its
// .gitlab-ci.yml suffix).
func Template(name string) Request { return Request{Type: TypeTemplate, Name: name} }

// Key is the entry key of r: the type, a space and the type's key fields.
func (r Request) Key() string {
	switch r.Type {
	case TypeRemote:
		return "remote " + r.URL
	case TypeProjectFile:
		return "project-file " + r.Project + "@" + r.Ref + ":" + r.File
	case TypeProjectTree:
		return "project-tree " + r.Project + "@" + r.Ref
	case TypeComponent:
		return "component " + r.Address
	case TypeTemplate:
		return "template " + r.Name
	}
	return string(r.Type) + " ?"
}

// Location is the key fields of r as its key writes them: the key without
// the type.
func (r Request) Location() string { return strings.TrimPrefix(r.Key(), string(r.Type)+" ") }

// String is the request as diagnostics name it: its key.
func (r Request) String() string { return r.Key() }

func (r Request) field(name string) string {
	switch name {
	case "url":
		return r.URL
	case "project":
		return r.Project
	case "ref":
		return r.Ref
	case "file":
		return r.File
	case "address":
		return r.Address
	}
	return r.Name
}

func requestOf(t Type, m map[string]string) Request {
	return Request{Type: t, URL: m["url"], Project: m["project"], Ref: m["ref"], File: m["file"], Address: m["address"], Name: m["name"]}
}

// Failure holds the parameters GitLab's message for a failure needs.
type Failure struct {
	// Status is the 4xx status of an http-status failure.
	Status int `json:"status,omitempty"`
	// Message is GitLab's text after "Component '<address>' - " of a
	// component-error failure.
	Message string `json:"message,omitempty"`
}

// Entry is one locked request.
type Entry struct {
	Key     string
	Type    Type
	Request Request
	// Outcome is Found or one of the failures of the type.
	Outcome string
	// Failure is nil when Outcome is Found.
	Failure *Failure
	// Resolved, Digest ("sha256:<hex>") and Size describe found content;
	// zero otherwise.
	Resolved map[string]string
	Digest   string
	Size     int64
	// Charset is the charset the server named for a found remote file, as it
	// sent it, "" when it named none, nil when that is not recorded (CharsetOf).
	Charset *string
	// Assumptions are the server checks assumed to pass offline, sorted.
	Assumptions []string
	// ResolvedAt is the RFC 3339 UTC time of the resolution; never compared.
	ResolvedAt string
	// File is the text of the lockfile the entry was read from, nil for an
	// entry that is not written yet; never compared.
	File []byte
}

// GitLab identifies the pinned GitLab profile entries were resolved for.
type GitLab struct {
	Version string `json:"version"`
	Edition string `json:"edition"`
	Commit  string `json:"commit"`
}

// File is a lockfile.
type File struct {
	// Tool is the version of the tool that wrote the file; never compared.
	Tool   string
	GitLab GitLab
	// ContextDigest is "sha256:<hex>" of the canonical --context file, or
	// "" when lock ran without one (written as null).
	ContextDigest string
	// GeneratedAt is the RFC 3339 UTC time of the last write; never compared.
	GeneratedAt string
	// Entries are sorted bytewise by Key.
	Entries []*Entry
}

// Entry returns the entry with key, or nil.
func (f *File) Entry(key string) *Entry {
	if f == nil {
		return nil
	}
	i, ok := slices.BinarySearchFunc(f.Entries, key, func(e *Entry, k string) int { return strings.Compare(e.Key, k) })
	if !ok {
		return nil
	}
	return f.Entries[i]
}

// FormatError is a lockfile the tool cannot read: a usage error (exit 3).
type FormatError struct {
	Path string
	Msg  string
}

func (e *FormatError) Error() string { return e.Path + ": " + e.Msg }

// Read reads dir's lockfile. It returns nil, nil when there is none, and a
// *FormatError when the file does not parse, lacks a required field, holds
// an unknown one, repeats a key or has another lockfile_version.
func Read(dir string) (*File, error) {
	data, err := os.ReadFile(dir + string(os.PathSeparator) + FileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	f, err := Parse(data)
	if err != nil {
		return nil, &FormatError{Path: FileName, Msg: err.Error()}
	}
	return f, nil
}

var (
	digestRE = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	commitRE = regexp.MustCompile(`^[0-9a-f]{40}$`)
	// shaRE is a commit of any repository, a SHA-256 one included.
	shaRE = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	// projectRE is a project's full path: a namespace and a name at least.
	projectRE = regexp.MustCompile(`^[\w.-]+(?:/[\w.-]+)+$`)
	// versionRE is Ci::Catalog::Resources::Version#name: a semantic version,
	// "" for a version published before GitLab required one.
	versionRE = regexp.MustCompile(`^(?:v?\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.+-]+)?)?$`)
)

// componentSteps are the values of a component's resolved.step.
var componentSteps = []string{"bundle", "catalog", "release", "ref"}

// wireFile and wireEntry are the JSON form, read strictly: a missing field is
// a nil pointer.
type wireFile struct {
	LockfileVersion *int            `json:"lockfile_version"`
	Tool            *string         `json:"tool"`
	GitLab          *GitLab         `json:"gitlab"`
	ContextDigest   json.RawMessage `json:"context_digest"`
	GeneratedAt     *string         `json:"generated_at"`
	Entries         *[]wireEntry    `json:"entries"`
}

type wireEntry struct {
	Key         *string           `json:"key"`
	Type        *Type             `json:"type"`
	Request     map[string]string `json:"request"`
	Outcome     *string           `json:"outcome"`
	Failure     *Failure          `json:"failure"`
	Resolved    map[string]string `json:"resolved"`
	Digest      *string           `json:"digest"`
	Size        *int64            `json:"size"`
	Charset     *string           `json:"charset"`
	Assumptions *[]string         `json:"assumptions"`
	ResolvedAt  *string           `json:"resolved_at"`
}

// Parse reads a lockfile's bytes (see Read).
func Parse(data []byte) (*File, error) {
	var head struct {
		V json.RawMessage `json:"lockfile_version"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("does not parse: %w", err)
	}
	if head.V == nil {
		return nil, errors.New(`lacks the field "lockfile_version"`)
	}
	if v := string(head.V); v != "1" {
		return nil, fmt.Errorf("lockfile version %s is not supported (this tool reads version %d)", v, Version)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var w wireFile
	if err := dec.Decode(&w); err != nil {
		return nil, fmt.Errorf("does not parse: %w", err)
	}
	if dec.More() {
		return nil, errors.New("does not parse: more than one JSON value")
	}
	switch {
	case w.Tool == nil:
		return nil, errors.New(`lacks the field "tool"`)
	case w.GitLab == nil:
		return nil, errors.New(`lacks the field "gitlab"`)
	case w.ContextDigest == nil:
		return nil, errors.New(`lacks the field "context_digest"`)
	case w.GeneratedAt == nil:
		return nil, errors.New(`lacks the field "generated_at"`)
	case w.Entries == nil:
		return nil, errors.New(`lacks the field "entries"`)
	}
	f := &File{Tool: *w.Tool, GitLab: *w.GitLab, GeneratedAt: *w.GeneratedAt}
	if g := f.GitLab; g.Version == "" || (g.Edition != "ce" && g.Edition != "ee") || !commitRE.MatchString(g.Commit) {
		return nil, errors.New(`field "gitlab": want a version, an edition (ce or ee) and a 40-hex commit`)
	}
	if string(w.ContextDigest) != "null" {
		if err := json.Unmarshal(w.ContextDigest, &f.ContextDigest); err != nil || !digestRE.MatchString(f.ContextDigest) {
			return nil, errors.New(`field "context_digest": want null or "sha256:<64 hex digits>"`)
		}
	}
	if _, err := time.Parse(time.RFC3339, f.GeneratedAt); err != nil {
		return nil, fmt.Errorf(`field "generated_at": %w`, err)
	}
	seen := map[string]bool{}
	for i, we := range *w.Entries {
		e, err := we.entry()
		if err != nil {
			return nil, fmt.Errorf("entries[%d]: %w", i, err)
		}
		if v, ok := e.Resolved["gitlab_version"]; ok && v != f.GitLab.Version {
			return nil, fmt.Errorf("entries[%d]: %s: resolved.gitlab_version %q: want %q, the version of gitlab", i, e.Key, v, f.GitLab.Version)
		}
		if seen[e.Key] {
			return nil, fmt.Errorf("entries[%d]: the key %q is repeated", i, e.Key)
		}
		seen[e.Key] = true
		e.File = data
		f.Entries = append(f.Entries, e)
	}
	slices.SortFunc(f.Entries, func(a, b *Entry) int { return strings.Compare(a.Key, b.Key) })
	return f, nil
}

func (w wireEntry) entry() (*Entry, error) {
	if w.Key == nil || w.Type == nil || w.Request == nil || w.Outcome == nil || w.Assumptions == nil || w.ResolvedAt == nil {
		return nil, errors.New("want key, type, request, outcome, assumptions and resolved_at")
	}
	s, ok := schemas[*w.Type]
	if !ok {
		return nil, fmt.Errorf("unknown type %q", *w.Type)
	}
	if err := sameFields("request", w.Request, s.request); err != nil {
		return nil, err
	}
	e := &Entry{Key: *w.Key, Type: *w.Type, Request: requestOf(*w.Type, w.Request), Outcome: *w.Outcome,
		Assumptions: *w.Assumptions, ResolvedAt: *w.ResolvedAt}
	if want := e.Request.Key(); e.Key != want {
		return nil, fmt.Errorf("key %q does not match its request (%q)", e.Key, want)
	}
	if e.Outcome == Found {
		if w.Failure != nil || w.Resolved == nil || w.Digest == nil || w.Size == nil {
			return nil, fmt.Errorf("%s: a found entry has resolved, digest and size, and no failure", e.Key)
		}
		if err := sameFields("resolved", w.Resolved, s.resolved); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Key, err)
		}
		if !digestRE.MatchString(*w.Digest) || *w.Size < 0 {
			return nil, fmt.Errorf(`%s: want a digest "sha256:<64 hex digits>" and a size >= 0`, e.Key)
		}
		e.Resolved, e.Digest, e.Size = w.Resolved, *w.Digest, *w.Size
		// An earlier build wrote masked values in keys and resolved fields: no
		// request matches such an entry, and lock drops it.
		if !strings.Contains(e.Key, vars.MaskedString) {
			if err := resolvedOK(e); err != nil {
				return nil, fmt.Errorf("%s: %w", e.Key, err)
			}
		}
	} else {
		if !slices.Contains(s.failures, e.Outcome) {
			return nil, fmt.Errorf("%s: outcome %q is not one of found, %s", e.Key, e.Outcome, strings.Join(s.failures, ", "))
		}
		if w.Failure == nil || w.Resolved != nil || w.Digest != nil || w.Size != nil {
			return nil, fmt.Errorf("%s: a failure entry has failure, and no resolved, digest or size", e.Key)
		}
		if err := failureOK(e.Outcome, w.Failure); err != nil {
			return nil, fmt.Errorf("%s: %w", e.Key, err)
		}
		e.Failure = w.Failure
	}
	if w.Charset != nil && (e.Type != TypeRemote || e.Outcome != Found) {
		return nil, fmt.Errorf("%s: only a found remote entry has a charset", e.Key)
	}
	e.Charset = w.Charset
	if want := assumptionsOf(e.Type); !slices.Equal(e.Assumptions, want) {
		return nil, fmt.Errorf("%s: assumptions %q, want %q", e.Key, e.Assumptions, want)
	}
	if _, err := time.Parse(time.RFC3339, e.ResolvedAt); err != nil {
		return nil, fmt.Errorf("%s: resolved_at: %w", e.Key, err)
	}
	return e, nil
}

func sameFields(what string, m map[string]string, want []string) error {
	for _, k := range want {
		if _, ok := m[k]; !ok {
			return fmt.Errorf("%s lacks %q", what, k)
		}
	}
	if len(m) != len(want) {
		return fmt.Errorf("%s holds a field other than %s", what, strings.Join(want, ", "))
	}
	return nil
}

// resolvedOK checks the values of a found entry's resolved fields: their form,
// and that those the request determines agree with it. The others (a SHA, the
// step) only the server can tell.
func resolvedOK(e *Entry) error {
	want := map[string]string{} // the fields the request determines
	switch e.Type {
	case TypeRemote:
		want["url"] = e.Request.URL
	case TypeProjectFile:
		want["file"] = e.Request.File
	case TypeTemplate:
		want["name"] = e.Request.Name
	case TypeComponent:
		full, ref, _ := strings.Cut(e.Request.Address, "@")
		want["name"], want["reference"] = full[strings.LastIndex(full, "/")+1:], ref
	}
	for _, k := range schemas[e.Type].resolved {
		v := e.Resolved[k]
		ok, form := true, ""
		switch k {
		case "project":
			ok, form = projectRE.MatchString(v), "a project's full path"
			// A component's project may have moved; the others follow no redirect.
			if e.Type != TypeComponent {
				ok, form = ok && strings.EqualFold(v, e.Request.Project), "the full path of the request's project"
			}
		case "sha":
			ok, form = shaRE.MatchString(v), "a full commit SHA"
		case "version":
			ok, form = versionRE.MatchString(v) && (v == "" || e.Resolved["step"] == "catalog" || e.Resolved["step"] == "bundle"), "a semantic version with step bundle or catalog, or empty"
		case "step":
			ok, form = slices.Contains(componentSteps, v), "one of "+strings.Join(componentSteps, ", ")
		case "path":
			if e.Type == TypeTemplate {
				ok, form = strings.HasPrefix(v, "templates/") && strings.HasSuffix(v, "/"+e.Request.Name), "the template's path in the bundle"
			} else {
				base := "templates/" + want["name"]
				ok, form = v == base+".yml" || v == base+"/template.yml", base+".yml or "+base+"/template.yml"
			}
		case "gitlab_version": // Parse compares it with the file's
		default:
			ok, form = v == want[k], fmt.Sprintf("%q, as requested", want[k])
		}
		if !ok {
			return fmt.Errorf("resolved.%s %q: want %s", k, v, form)
		}
	}
	return nil
}

func failureOK(outcome string, f *Failure) error {
	switch outcome {
	case HTTPStatus:
		if f.Status < 400 || f.Status > 499 || Transient(f.Status) || f.Message != "" {
			return errors.New(`failure: want {"status": <4xx other than 408, 425, 429>}`)
		}
	case ComponentError:
		if f.Message == "" || f.Status != 0 {
			return errors.New(`failure: want {"message": "<GitLab's text>"}`)
		}
	default:
		if *f != (Failure{}) {
			return errors.New("failure: want {}")
		}
	}
	return nil
}

// Transient reports an HTTP status that says nothing certain about the
// requested file: a timeout, too early, too many requests, or a 5xx. GitLab
// retries a 5xx; any of them may answer differently a moment later, so none
// is locked.
func Transient(status int) bool {
	return status == 408 || status == 425 || status == 429 || status >= 500
}

func assumptionsOf(t Type) []string {
	if schemas[t].assumes {
		return []string{DownloadCode}
	}
	return []string{}
}

// ordered is a JSON object of string fields written in a fixed order.
type ordered struct {
	keys []string
	m    map[string]string
}

func (o ordered) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(jsonString(k))
		b.WriteByte(':')
		b.Write(jsonString(o.m[k]))
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// jsonString encodes s without HTML escaping, as the whole file is.
func jsonString(s string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimSuffix(b.Bytes(), []byte("\n"))
}

type outFile struct {
	LockfileVersion int        `json:"lockfile_version"`
	Tool            string     `json:"tool"`
	GitLab          GitLab     `json:"gitlab"`
	ContextDigest   *string    `json:"context_digest"`
	GeneratedAt     string     `json:"generated_at"`
	Entries         []outEntry `json:"entries"`
}

type outEntry struct {
	Key         string   `json:"key"`
	Type        Type     `json:"type"`
	Request     ordered  `json:"request"`
	Outcome     string   `json:"outcome"`
	Failure     *Failure `json:"failure,omitempty"`
	Resolved    *ordered `json:"resolved,omitempty"`
	Digest      string   `json:"digest,omitempty"`
	Size        *int64   `json:"size,omitempty"`
	Charset     *string  `json:"charset,omitempty"`
	Assumptions []string `json:"assumptions"`
	ResolvedAt  string   `json:"resolved_at"`
}

// Marshal writes f canonically: two-space indentation, keys in the spec's
// order, entries sorted by key, absent optional fields omitted (but
// context_digest, null) and a final newline.
func (f *File) Marshal() []byte {
	out := outFile{LockfileVersion: Version, Tool: f.Tool, GitLab: f.GitLab, GeneratedAt: f.GeneratedAt, Entries: []outEntry{}}
	if f.ContextDigest != "" {
		out.ContextDigest = &f.ContextDigest
	}
	entries := slices.Clone(f.Entries)
	slices.SortFunc(entries, func(a, b *Entry) int { return strings.Compare(a.Key, b.Key) })
	for _, e := range entries {
		s := schemas[e.Type]
		req := map[string]string{}
		for _, k := range s.request {
			req[k] = e.Request.field(k)
		}
		o := outEntry{Key: e.Key, Type: e.Type, Request: ordered{s.request, req}, Outcome: e.Outcome,
			Failure: e.Failure, Charset: e.Charset, Assumptions: e.Assumptions, ResolvedAt: e.ResolvedAt}
		if e.Outcome == Found {
			o.Resolved, o.Digest, o.Size = &ordered{s.resolved, e.Resolved}, e.Digest, &e.Size
		}
		if o.Assumptions == nil {
			o.Assumptions = []string{}
		}
		out.Entries = append(out.Entries, o)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		panic(fmt.Sprintf("lock: marshal: %v", err)) // only strings, integers and fixed structs
	}
	return b.Bytes()
}

// Equal reports whether f and g hold the same content, the tool version and
// the timestamps excluded.
func (f *File) Equal(g *File) bool {
	if f == nil || g == nil {
		return f == g
	}
	return bytes.Equal(f.timeless().Marshal(), g.timeless().Marshal())
}

func (f *File) timeless() *File {
	c := *f
	c.Tool, c.GeneratedAt, c.Entries = "", "", nil
	for _, e := range f.Entries {
		ec := *e
		ec.ResolvedAt = ""
		c.Entries = append(c.Entries, &ec)
	}
	return &c
}

// Digest is "sha256:<hex>" of b.
func Digest(b []byte) string {
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// ContextDigest is the context_digest of a --context file: the digest of its
// JSON re-encoded with sorted keys and no insignificant space, without the
// value of a variable marked masked (its key and the flag stay). A digest of
// the values would let anyone holding the lockfile test guesses of a weak
// secret offline; no locked content depends on them (a request built from a
// masked variable is never made), so the lockfile is not stale when one
// changes.
func ContextDigest(data []byte) (string, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return "", err
	}
	dropMaskedValues(v)
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return Digest(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

// dropMaskedValues deletes, from each item of the context's variables, the
// value of a masked one. Keys match whatever their case, though the context
// reader refuses one not in lower case; an item with any masked key set to true
// loses every value key.
func dropMaskedValues(v any) {
	top, _ := v.(map[string]any)
	for k, list := range top {
		if !strings.EqualFold(k, "variables") {
			continue
		}
		items, _ := list.([]any)
		for _, it := range items {
			m, _ := it.(map[string]any)
			masked := false
			for k, x := range m {
				masked = masked || strings.EqualFold(k, "masked") && x == true
			}
			for k := range m {
				if masked && strings.EqualFold(k, "value") {
					delete(m, k)
				}
			}
		}
	}
}
