package lock

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

const (
	t0  = "2026-12-01T10:00:00Z"
	sha = "1111111111111111111111111111111111111111"
)

func pin() GitLab {
	p := gitlabversion.Current
	return GitLab{Version: p.Version, Edition: p.Edition, Commit: p.Commit}
}

func found(req Request, content string, resolved map[string]string) *Entry {
	return &Entry{Key: req.Key(), Type: req.Type, Request: req, Outcome: Found, Resolved: resolved,
		Digest: Digest([]byte(content)), Size: int64(len(content)), Assumptions: assumptionsOf(req.Type), ResolvedAt: t0}
}

func failed(req Request, outcome string, f Failure) *Entry {
	return &Entry{Key: req.Key(), Type: req.Type, Request: req, Outcome: outcome, Failure: &f,
		Assumptions: assumptionsOf(req.Type), ResolvedAt: t0}
}

func sample() *File {
	return &File{Tool: "test", GitLab: pin(), GeneratedAt: t0, Entries: []*Entry{
		found(Remote("https://example.com/ci.yml?a=1&b=<2>"), "a: 1\n", map[string]string{"url": "https://example.com/ci.yml?a=1&b=<2>"}),
		failed(Remote("https://example.com/gone.yml"), HTTPStatus, Failure{Status: 404}),
		found(ProjectFile("Group/Lib", "", "/a.yml"), "b: 1\n", map[string]string{"project": "group/lib", "sha": sha, "file": "a.yml"}),
		failed(ProjectFile("group/lib", "v9", "a.yml"), RefNotFound, Failure{}),
		found(ProjectTree("group/lib", "v1"), "a.yml\n", map[string]string{"project": "group/lib", "sha": sha}),
		found(Component("gitlab.com/g/p/c@1.0"), "c: 1\n", map[string]string{"project": "g/p", "sha": sha,
			"path": "templates/c.yml", "name": "c", "version": "1.0.0", "reference": "1.0", "step": "catalog"}),
		failed(Component("gitlab.com/g/p/d@1.0"), ComponentError, Failure{Message: "content not found"}),
		found(Template("Jobs/SAST.gitlab-ci.yml"), "", map[string]string{"name": "Jobs/SAST.gitlab-ci.yml", "path": "templates/Jobs/SAST.gitlab-ci.yml", "gitlab_version": "19.7.0"}),
	}}
}

func TestMarshalParseRoundTrip(t *testing.T) {
	f := sample()
	b := f.Marshal()
	g, err := Parse(b)
	if err != nil {
		t.Fatalf("Parse(Marshal()): %v\n%s", err, b)
	}
	if string(g.Marshal()) != string(b) {
		t.Errorf("round trip differs:\n%s\nthen\n%s", b, g.Marshal())
	}
	s := string(b)
	for _, want := range []string{
		"{\n  \"lockfile_version\": 1,\n  \"tool\": \"test\",\n  \"gitlab\": {\n",
		`"context_digest": null,`,
		`"url": "https://example.com/ci.yml?a=1&b=<2>"`, // no HTML escaping
		`"key": "project-file group/lib@HEAD:a.yml"`,
		`"failure": {},`,
		`"failure": {` + "\n" + `        "status": 404` + "\n      },",
		`"assumptions": [` + "\n" + `        "download_code"` + "\n      ],",
		`"assumptions": [],`,
		`"size": 0,`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("the lockfile lacks %q:\n%s", want, s)
		}
	}
	if !strings.HasSuffix(s, "}\n") || strings.Contains(s, "\"resolved\": null") {
		t.Errorf("final newline, no null resolved:\n%s", s)
	}
	keys := []string{}
	for _, e := range g.Entries {
		keys = append(keys, e.Key)
	}
	for i := 1; i < len(keys); i++ {
		if keys[i-1] >= keys[i] {
			t.Errorf("entries not sorted: %q", keys)
		}
	}
	if g.Entry("remote https://example.com/gone.yml") == nil || g.Entry("remote nowhere") != nil {
		t.Error("Entry lookup")
	}
}

func TestParseErrors(t *testing.T) {
	good := string(sample().Marshal())
	for name, tc := range map[string]struct{ data, want string }{
		"version 2":     {strings.Replace(good, `"lockfile_version": 1`, `"lockfile_version": 2`, 1), "lockfile version 2 is not supported"},
		"no version":    {`{"tool": "x"}`, `lacks the field "lockfile_version"`},
		"not JSON":      {"{", "does not parse"},
		"unknown field": {strings.Replace(good, `"tool": "test",`, `"tool": "test", "extra": 1,`, 1), `unknown field "extra"`},
		"no entries":    {noEntries(good), `lacks the field "entries"`},
		"bad digest":    {strings.Replace(good, `"context_digest": null`, `"context_digest": "md5:x"`, 1), "context_digest"},
		"key mismatch":  {strings.Replace(good, `"key": "remote https://example.com/gone.yml"`, `"key": "remote https://example.com/other.yml"`, 1), "does not match its request"},
		"bad outcome":   {strings.Replace(good, `"outcome": "ref-not-found"`, `"outcome": "file-empty-ish"`, 1), `outcome "file-empty-ish" is not one of`},
		"bad status":    {strings.Replace(good, `"status": 404`, `"status": 503`, 1), "want {\"status\": <4xx"},
		"429 status":    {strings.Replace(good, `"status": 404`, `"status": 429`, 1), "other than 408, 425, 429"},
		"assumptions":   {strings.Replace(good, `"assumptions": [],`, `"assumptions": ["download_code"],`, 1), "assumptions"},
		"duplicate": {strings.Replace(good, `"entries": [`, `"entries": [`+entryJSON(failed(Remote("https://example.com/gone.yml"), HTTPStatus, Failure{Status: 404}))+",", 1),
			"is repeated"},
	} {
		_, err := Parse([]byte(tc.data))
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

func noEntries(lockfile string) string {
	head, _, _ := strings.Cut(lockfile, ",\n  \"entries\"")
	return head + "}"
}

func entryJSON(e *Entry) string {
	s := string((&File{GitLab: pin(), GeneratedAt: t0, Entries: []*Entry{e}}).Marshal())
	return s[strings.Index(s, "[")+1 : strings.LastIndex(s, "]")]
}

func TestRead(t *testing.T) {
	dir := t.TempDir()
	if f, err := Read(dir); f != nil || err != nil {
		t.Fatalf("no lockfile: %v, %v", f, err)
	}
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(`{"lockfile_version": 3}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var fe *FormatError
	if _, err := Read(dir); !errors.As(err, &fe) || !strings.HasPrefix(err.Error(), FileName+": lockfile version 3") {
		t.Errorf("version 3: %v", err)
	}
}

func TestContextDigest(t *testing.T) {
	a, err := ContextDigest([]byte(`{"b": 1, "a": {"y": "<&>", "x": 1.50}}`))
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := ContextDigest([]byte(`{"a":{"x":1.50,"y":"<&>"},"b":1}`)); a != b {
		t.Errorf("key order or spacing changed the digest: %s, %s", a, b)
	}
	if want := Digest([]byte(`{"a":{"x":1.50,"y":"<&>"},"b":1}`)); a != want {
		t.Errorf("digest %s, want %s", a, want)
	}
	if _, err := ContextDigest([]byte("{")); err == nil {
		t.Error("bad JSON: want an error")
	}
	// A masked value is not digested (no offline guessing oracle); its key,
	// its flag and an unmasked value are.
	digest := func(s string) string {
		d, err := ContextDigest([]byte(s))
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	masked := digest(`{"variables": [{"key": "T", "value": "guess-one-1", "masked": true}]}`)
	if other := digest(`{"variables": [{"key": "T", "value": "guess-two-2", "masked": true}]}`); masked != other {
		t.Errorf("a masked value changed the digest: %s, %s", masked, other)
	}
	// Keys match as the context's reader matches them: in any case.
	if digest(`{"Variables": [{"key": "T", "VALUE": "guess-two-2", "Masked": true}]}`) != digest(`{"Variables": [{"key": "T", "Masked": true}]}`) {
		t.Error("a masked value under keys in another case changed the digest")
	}
	if masked != digest(`{"variables": [{"key": "T", "masked": true}]}`) {
		t.Error("the digest of a masked variable is not that of its key and flag")
	}
	for _, s := range []string{`{"variables": [{"key": "U", "value": "guess-one-1", "masked": true}]}`,
		`{"variables": [{"key": "T", "value": "guess-one-1", "masked": false}]}`} {
		if digest(s) == masked {
			t.Errorf("%s: same digest as another key or an unmasked value", s)
		}
	}
	if digest(`{"variables": [{"key": "T", "value": "a"}]}`) == digest(`{"variables": [{"key": "T", "value": "b"}]}`) {
		t.Error("an unmasked value did not change the digest")
	}
}

func TestStale(t *testing.T) {
	f := sample()
	if why := f.Stale(gitlabversion.Current, ""); len(why) != 0 {
		t.Errorf("fresh: %q", why)
	}
	f.GitLab.Version = "18.0.0"
	f.ContextDigest = Digest(nil)
	why := f.Stale(gitlabversion.Current, "")
	if len(why) != 2 || !strings.Contains(why[0], "GitLab 18.0.0") || !strings.Contains(why[1], "context digest") {
		t.Errorf("stale: %q", why)
	}
}

// store writes f and its objects (contents by key) under a new directory.
func store(t *testing.T, f *File, contents map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	objects := map[string][]byte{}
	for _, e := range f.Entries {
		if e.Outcome == Found {
			objects[e.Digest] = []byte(contents[e.Key])
		}
	}
	if _, err := Write(dir, f, nil, objects); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestReader(t *testing.T) {
	remote := Remote("https://example.com/ci.yml")
	gone := Remote("https://example.com/gone.yml")
	altered := Remote("https://example.com/altered.yml")
	f := &File{Tool: "test", GitLab: pin(), GeneratedAt: t0, Entries: []*Entry{
		found(altered, "x: 1\n", map[string]string{"url": altered.URL}),
		found(remote, "a: 1\n", map[string]string{"url": remote.URL}),
		failed(gone, HTTPStatus, Failure{Status: 404}),
	}}
	dir := store(t, f, map[string]string{remote.Key(): "a: 1\n", altered.Key(): "x: 1\n"})
	if err := os.WriteFile(filepath.Join(dir, objectPath(Digest([]byte("x: 1\n")))), []byte("x: 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	r := NewReader(dir, f, false)

	e, b, err := r.Get(ctx, remote)
	if err != nil || string(b) != "a: 1\n" || e.Resolved["url"] != remote.URL {
		t.Errorf("found: %v %q %v", e, b, err)
	}
	if e, b, err := r.Get(ctx, gone); err != nil || b != nil || e.Outcome != HTTPStatus || e.Failure.Status != 404 {
		t.Errorf("failure: %v %q %v", e, b, err)
	}
	wantCode(t, r, altered, ErrObject, diag.SRCLockObject)
	wantCode(t, r, Remote("https://example.com/new.yml"), ErrNotLocked, diag.SRCNotLocked)
	if u := r.Unused(); len(u) != 0 {
		t.Errorf("unused: %v", u)
	}
	if u := NewReader(dir, f, false).Unused(); len(u) != 3 {
		t.Errorf("a new reader: %d unused, want 3", len(u))
	}
	wantCode(t, NewReader(dir, f, true), remote, ErrStale, diag.SRCLockStaleRefused)
	wantCode(t, NewReader(dir, nil, false), remote, ErrNotLocked, diag.SRCNotLocked)
	if err := os.Remove(filepath.Join(dir, objectPath(e.Digest))); err != nil {
		t.Fatal(err)
	}
	wantCode(t, r, remote, ErrObject, diag.SRCLockObject)
}

func wantCode(t *testing.T, s Source, req Request, class error, code diag.Code) {
	t.Helper()
	_, _, err := s.Get(context.Background(), req)
	var le *Error
	if !errors.As(err, &le) || !errors.Is(err, class) || le.Code() != code || le.Key != req.Key() {
		t.Errorf("%s: %v, want %v (%s)", req, err, class, code)
	}
}

// fakeResolver answers from a map and counts its calls.
type fakeResolver struct {
	answers map[string]*Resolution
	calls   int
}

func (f *fakeResolver) Resolve(_ context.Context, req Request) (*Resolution, error) {
	f.calls++
	if res, ok := f.answers[req.Key()]; ok {
		return res, nil
	}
	return nil, errors.New("HTTP 503")
}

func TestSession(t *testing.T) {
	ctx := context.Background()
	kept, unseen := Remote("https://example.com/kept.yml"), Remote("https://example.com/unseen.yml")
	old := &File{Tool: "old", GitLab: pin(), GeneratedAt: t0, Entries: []*Entry{
		found(kept, "k: 1\n", map[string]string{"url": kept.URL}),
		found(unseen, "u: 1\n", map[string]string{"url": unseen.URL}),
	}}
	dir := store(t, old, map[string]string{kept.Key(): "k: 1\n", unseen.Key(): "u: 1\n"})
	fresh, down := Remote("https://example.com/fresh.yml"), Remote("https://example.com/down.yml")
	res := &fakeResolver{answers: map[string]*Resolution{
		fresh.Key(): {Outcome: Found, Resolved: map[string]string{"url": fresh.URL}, Content: []byte("f: 1\n")},
		kept.Key():  {Outcome: Found, Resolved: map[string]string{"url": kept.URL}, Content: []byte("k: 1\n")},
	}}
	now := func() time.Time { return time.Date(2026, 12, 18, 9, 0, 0, 0, time.FixedZone("x", 3600)) }
	s := &Session{Dir: dir, Old: old, Keep: true, Resolver: res, Now: now}

	if _, b, err := s.Get(ctx, kept); err != nil || string(b) != "k: 1\n" || res.calls != 0 {
		t.Errorf("kept: %q %v, %d calls", b, err, res.calls)
	}
	e, b, err := s.Get(ctx, fresh)
	if err != nil || string(b) != "f: 1\n" || e.ResolvedAt != "2026-12-18T08:00:00Z" || e.Assumptions == nil {
		t.Errorf("fresh: %+v %q %v", e, b, err)
	}
	if _, _, err := s.Get(ctx, down); !errors.Is(err, ErrFetch) || !strings.Contains(err.Error(), "HTTP 503") {
		t.Errorf("down: %v", err)
	}
	tpl := Template("Jobs/SAST.gitlab-ci.yml")
	if e, b, err := s.Get(ctx, tpl); err != nil || len(b) == 0 || e.Resolved["path"] != "templates/Jobs/SAST.gitlab-ci.yml" || e.Resolved["gitlab_version"] != gitlabversion.Current.Version {
		t.Errorf("template: %+v %v", e, err)
	}
	calls := res.calls
	s.Get(ctx, fresh) //nolint:errcheck // memoized
	s.Get(ctx, down)  //nolint:errcheck
	if res.calls != calls || s.Unresolved() != 1 {
		t.Errorf("memo: %d calls, %d unresolved", res.calls-calls, s.Unresolved())
	}

	header := File{Tool: "test", GitLab: pin(), GeneratedAt: t0}
	if keys := entryKeys(s.File(header, false)); keys != "remote https://example.com/fresh.yml,remote https://example.com/kept.yml,template Jobs/SAST.gitlab-ci.yml" {
		t.Errorf("File: %s", keys)
	}
	if keys := entryKeys(s.File(header, true)); !strings.Contains(keys, unseen.Key()) {
		t.Errorf("File keepUnseen: %s", keys)
	}

	// --update: everything is resolved again; an unchanged answer keeps
	// its resolution time.
	u := &Session{Dir: dir, Old: old, Resolver: res, Now: now}
	if e, _, err := u.Get(ctx, kept); err != nil || e.ResolvedAt != t0 || res.calls != calls+1 {
		t.Errorf("update: %+v %v", e, err)
	}
	// No network: every request but templates is an error.
	n := &Session{Dir: dir, Now: now}
	wantCode(t, n, fresh, ErrNetworkDisabled, diag.SRCNetworkDisabled)
	if _, _, err := n.Get(ctx, tpl); err != nil {
		t.Errorf("template without network: %v", err)
	}
}

func entryKeys(f *File) string {
	var keys []string
	for _, e := range f.Entries {
		keys = append(keys, e.Key)
	}
	return strings.Join(keys, ",")
}

func TestWrite(t *testing.T) {
	dir := t.TempDir()
	a, b := Remote("https://example.com/a.yml"), Remote("https://example.com/b.yml")
	f := &File{Tool: "test", GitLab: pin(), GeneratedAt: t0, Entries: []*Entry{
		found(a, "a: 1\n", map[string]string{"url": a.URL}),
		found(b, "b: 1\n", map[string]string{"url": b.URL}),
	}}
	objects := map[string][]byte{Digest([]byte("a: 1\n")): []byte("a: 1\n"), Digest([]byte("b: 1\n")): []byte("b: 1\n")}
	if written, err := Write(dir, f, nil, objects); err != nil || !written {
		t.Fatalf("first write: %v %v", written, err)
	}
	first, _ := os.ReadFile(filepath.Join(dir, FileName))
	read, err := Read(dir)
	if err != nil {
		t.Fatal(err)
	}

	// Same content, other timestamps and tool: nothing is written.
	g := *f
	g.Tool, g.GeneratedAt = "other", "2027-01-01T00:00:00Z"
	if written, err := Write(dir, &g, read, objects); err != nil || written {
		t.Errorf("unchanged: %v %v", written, err)
	}
	if again, _ := os.ReadFile(filepath.Join(dir, FileName)); string(again) != string(first) {
		t.Error("an unchanged lockfile was rewritten")
	}

	// b removed: its object is pruned, a's stays.
	h := *f
	h.Entries = f.Entries[:1]
	if written, err := Write(dir, &h, read, nil); err != nil || !written {
		t.Fatalf("prune: %v %v", written, err)
	}
	if _, err := os.Stat(filepath.Join(dir, objectPath(f.Entries[1].Digest))); !os.IsNotExist(err) {
		t.Errorf("b's object not pruned: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, objectPath(f.Entries[0].Digest))); err != nil {
		t.Errorf("a's object: %v", err)
	}
	if _, err := Write(dir, f, nil, nil); err == nil {
		t.Error("an object with no content: want an error")
	}
}
