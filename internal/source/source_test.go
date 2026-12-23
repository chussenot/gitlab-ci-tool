package source

import (
	"context"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
)

func TestKindText(t *testing.T) {
	for k := KindRoot; k <= KindInjected; k++ {
		b, err := k.MarshalText()
		if err != nil {
			t.Fatal(err)
		}
		var back Kind
		if err := back.UnmarshalText(b); err != nil || back != k {
			t.Errorf("%v: round trip %v %v", k, back, err)
		}
	}
	if Kind(0).IsValid() || Kind(0).String() != "kind(0)" {
		t.Error("zero kind")
	}
	if _, err := ParseKind("nope"); err == nil {
		t.Error("ParseKind accepted nope")
	}
}

func TestLocalPath(t *testing.T) {
	for _, tc := range []struct {
		in, want string
		err      error
	}{
		{"a.yml", "a.yml", nil},
		{"/a.yml", "a.yml", nil},
		{"///ci/a.yml", "ci/a.yml", nil},
		{"ci/sub/a.yml", "ci/sub/a.yml", nil},
		{"", "", ErrNotFound},
		{"/", "", ErrNotFound},
		{"a\x00.yml", "", ErrNotFound},
		{"../a.yml", "", ErrEscapesRoot},
		{"/../a.yml", "", ErrEscapesRoot},
		{"ci/../../a.yml", "", ErrEscapesRoot},
		{"ci/../a.yml", "", ErrNotCanonical},
		{"./a.yml", "", ErrNotCanonical},
		{"ci//a.yml", "", ErrNotCanonical},
		{"ci/", "", ErrNotCanonical},
		{"ci/./a.yml", "", ErrNotCanonical},
	} {
		got, err := LocalPath(tc.in)
		if tc.err == nil {
			if err != nil || got != tc.want {
				t.Errorf("LocalPath(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
			continue
		}
		if !errors.Is(err, tc.err) {
			t.Errorf("LocalPath(%q) error %v, want %v", tc.in, err, tc.err)
		}
	}
}

func TestErrorCodes(t *testing.T) {
	cause := errors.New("EIO")
	for class, code := range map[error]diag.Code{
		ErrNotFound:     diag.SRCNotFound,
		ErrEscapesRoot:  diag.SRCEscapesRoot,
		ErrNotRegular:   diag.SRCNotRegular,
		ErrRead:         diag.SRCRead,
		ErrNotCanonical: diag.SRCNotCanonical,
		ErrUnsupported:  diag.TOOLUnsupported,
	} {
		e := fail(Request{Kind: KindLocal, Location: "x.yml"}, class, "why", cause)
		if e.Code() != code {
			t.Errorf("%v: code %s, want %s", class, e.Code(), code)
		}
		if got, ok := CodeOf(e); !ok || got != code {
			t.Errorf("CodeOf(%v) = %s %v", class, got, ok)
		}
		if !errors.Is(e, class) || !errors.Is(e, cause) {
			t.Errorf("%v: errors.Is does not match class and cause", class)
		}
		if _, ok := diag.Lookup(code); !ok {
			t.Errorf("%s not registered", code)
		}
	}
	e := fail(Request{Kind: KindLocal, Location: "x.yml"}, ErrNotFound, "why", cause)
	if got := e.Error(); got != `source: local "x.yml": not found: why: EIO` {
		t.Errorf("Error() = %q", got)
	}
	if _, ok := CodeOf(errors.New("plain")); ok {
		t.Error("CodeOf matched a plain error")
	}
}

// fetchCase is shared by the Worktree and MemFS tests: both must apply the
// same rules.
type fetchCase struct {
	loc  string
	want string // content, when err is nil
	err  error
}

var commonCases = []fetchCase{
	{"a.yml", "a: 1\n", nil},
	{"/a.yml", "a: 1\n", nil},
	{"//ci/b.yml", "b: 2\n", nil},
	{"missing.yml", "", ErrNotFound},
	{"ci/missing.yml", "", ErrNotFound},
	{"nodir/a.yml", "", ErrNotFound},
	{"a.yml/x.yml", "", ErrNotFound},
	{"ci", "", ErrNotRegular},
	{"../a.yml", "", ErrEscapesRoot},
	{"ci/../../etc/passwd", "", ErrEscapesRoot},
	{"ci/../a.yml", "", ErrNotCanonical},
	{"./a.yml", "", ErrNotCanonical},
	{"", "", ErrNotFound},
}

func runFetch(t *testing.T, r Resolver, cases []fetchCase) {
	t.Helper()
	ctx := context.Background()
	for _, tc := range cases {
		f, err := Local(ctx, r, tc.loc)
		if tc.err != nil {
			var se *Error
			if !errors.Is(err, tc.err) || !errors.As(err, &se) {
				t.Errorf("%q: error %v, want %v as *Error", tc.loc, err, tc.err)
			} else if se.Location != tc.loc || se.Kind != KindLocal {
				t.Errorf("%q: error names %v %q", tc.loc, se.Kind, se.Location)
			}
			continue
		}
		if err != nil {
			t.Errorf("%q: %v", tc.loc, err)
			continue
		}
		if string(f.Bytes) != tc.want {
			t.Errorf("%q: content %q, want %q", tc.loc, f.Bytes, tc.want)
		}
	}
}

func TestMemFS(t *testing.T) {
	m := MemFS{"a.yml": []byte("a: 1\n"), "ci/b.yml": []byte("b: 2\n")}
	runFetch(t, m, commonCases)
	f, err := Local(context.Background(), m, "/ci/b.yml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Location != "ci/b.yml" || f.Display != "ci/b.yml" {
		t.Errorf("location %q display %q", f.Location, f.Display)
	}
	f.Bytes[0] = 'X'
	if m["ci/b.yml"][0] != 'b' {
		t.Error("Fetch returned the map's own slice")
	}
}

func TestUnsupportedRequests(t *testing.T) {
	w := newTree(t)
	for _, r := range []Resolver{MemFS{}, w} {
		for _, req := range []Request{
			{Kind: KindProject, Location: "a.yml", Project: "g/p"},
			{Kind: KindRemote, Location: "https://example.com/a.yml"},
			{Kind: KindLocal, Location: "a.yml", Project: "g/p"},
		} {
			_, err := r.Fetch(context.Background(), req)
			if code, _ := CodeOf(err); !errors.Is(err, ErrUnsupported) || code != diag.TOOLUnsupported {
				t.Errorf("%T %v: %v", r, req, err)
			}
		}
	}
}

func TestCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, r := range []Resolver{MemFS{"a.yml": nil}, newTree(t)} {
		if _, err := Local(ctx, r, "a.yml"); !errors.Is(err, context.Canceled) {
			t.Errorf("%T: %v", r, err)
		}
	}
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newTree builds base/repo with a.yml and ci/b.yml, plus base/outside.yml
// next to the repository, and returns a Worktree on base/repo.
func newTree(t *testing.T) *Worktree {
	t.Helper()
	base := t.TempDir()
	repo := filepath.Join(base, "repo")
	write(t, filepath.Join(repo, "a.yml"), "a: 1\n")
	write(t, filepath.Join(repo, "ci", "b.yml"), "b: 2\n")
	write(t, filepath.Join(base, "outside.yml"), "secret: 1\n")
	w, err := NewWorktree(repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Close() })
	return w
}

func TestWorktree(t *testing.T) {
	w := newTree(t)
	runFetch(t, w, commonCases)
	f, err := Local(context.Background(), w, "/ci/b.yml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Location != "ci/b.yml" || f.Symlink || f.Truncated {
		t.Errorf("fetched %+v", f)
	}
	if filepath.Base(w.Dir()) != "repo" {
		t.Errorf("Dir() = %q", w.Dir())
	}
}

func TestWorktreeSymlinks(t *testing.T) {
	w := newTree(t)
	repo := w.Dir()
	links := map[string]string{
		"link.yml":      "a.yml",                                  // inside: read as text
		"escape.yml":    "../outside.yml",                         // leaves the root: still only text
		"abs.yml":       filepath.Join(repo, "..", "outside.yml"), // absolute target
		"cidir":         "ci",                                     // directory link
		"outdir":        "..",                                     // directory link leaving the root
		"ci/parent.yml": "../a.yml",
	}
	for name, target := range links {
		if err := os.Symlink(target, filepath.Join(repo, name)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	ctx := context.Background()
	for name, target := range links {
		if name == "cidir" || name == "outdir" {
			continue
		}
		f, err := Local(ctx, w, name)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if !f.Symlink || string(f.Bytes) != target {
			t.Errorf("%s: symlink %v content %q, want the link text %q", name, f.Symlink, f.Bytes, target)
		}
	}
	for _, loc := range []string{"cidir/b.yml", "outdir/outside.yml", "outdir/repo/a.yml"} {
		if _, err := Local(ctx, w, loc); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v, want not found (a git tree path cannot go through a link)", loc, err)
		}
	}
	// A link to a directory, fetched itself, is a link: its text.
	if f, err := Local(ctx, w, "outdir"); err != nil || !f.Symlink || string(f.Bytes) != ".." {
		t.Errorf("outdir: %+v %v", f, err)
	}
}

func TestWorktreeTruncates(t *testing.T) {
	w := newTree(t)
	w.MaxBytes = 3
	f, err := Local(context.Background(), w, "a.yml")
	if err != nil {
		t.Fatal(err)
	}
	if !f.Truncated || string(f.Bytes) != "a: " {
		t.Errorf("truncated %v %q", f.Truncated, f.Bytes)
	}
	w.MaxBytes = 5
	if f, _ := Local(context.Background(), w, "a.yml"); f.Truncated {
		t.Error("a file exactly at the limit is not truncated")
	}
}

func TestWorktreeUnreadable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads anything")
	}
	w := newTree(t)
	p := filepath.Join(w.Dir(), "a.yml")
	if err := os.Chmod(p, 0); err != nil {
		t.Fatal(err)
	}
	_, err := Local(context.Background(), w, "a.yml")
	if code, _ := CodeOf(err); code != diag.SRCRead {
		t.Errorf("unreadable file: %v (%s)", err, code)
	}
}

func TestWorktreeDisplay(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wd, "testdata", "tree")
	w, err := NewWorktree(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	f, err := Local(context.Background(), w, "a.yml")
	if err != nil {
		t.Fatal(err)
	}
	if f.Display != "testdata/tree/a.yml" {
		t.Errorf("display %q", f.Display)
	}
	if _, err := NewWorktree(filepath.Join(wd, "testdata", "nope")); err == nil {
		t.Error("NewWorktree on a missing directory succeeded")
	}
}

func TestRegistry(t *testing.T) {
	var r Registry
	if _, ok := r.Get(0); ok {
		t.Error("empty registry returned a document")
	}
	m := MemFS{"a.yml": []byte("a: 1\n"), "b.yml": []byte("b: 1\n")}
	var ids []uint32
	for i, loc := range []string{"a.yml", "b.yml", "a.yml"} {
		f, err := Local(context.Background(), m, loc)
		if err != nil {
			t.Fatal(err)
		}
		k := KindLocal
		if i == 0 {
			k = KindRoot
		}
		d := r.Register(NewDocument(k, f))
		ids = append(ids, uint32(d.ID))
		if d.Digest != sha256.Sum256(m[loc]) {
			t.Errorf("%s: digest", loc)
		}
		if got, ok := r.Get(d.ID); !ok || got != d {
			t.Errorf("Get(%v) did not return the registered document", d.ID)
		}
	}
	if ids[0] != 0 || ids[1] != 1 || ids[2] != 2 {
		t.Errorf("IDs %v, want 0 1 2 in registration order", ids)
	}
	if r.Len() != 3 || len(r.Docs()) != 3 || r.Docs()[0].Kind != KindRoot {
		t.Error("Len/Docs")
	}
}

func TestBlank(t *testing.T) {
	for in, want := range map[string]bool{
		"": true, " \n\t\r": true, " \x00\n": true, "\u00a0\u3000": false, "a": false, " # c": false, "\xff": false,
	} {
		if got := Blank([]byte(in)); got != want {
			t.Errorf("Blank(%q) = %v", in, got)
		}
	}
}
