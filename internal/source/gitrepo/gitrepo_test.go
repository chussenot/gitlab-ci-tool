package gitrepo

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// gitIn runs git in dir, without the user's configuration, and returns its
// output.
func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// repo commits a.yml, ci/b.yml, a link to a.yml and a link to ci/, then
// changes a.yml in the working tree and adds an untracked file.
func repo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) { gitIn(t, dir, args...) }
	write := func(name, content string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run("init", "-q")
	write("a.yml", "committed\n")
	write("ci/b.yml", "b\n")
	for link, target := range map[string]string{"link.yml": "a.yml", "cilink": "ci"} {
		if err := os.Symlink(target, filepath.Join(dir, link)); err != nil {
			t.Skip("no symbolic links here:", err)
		}
	}
	run("add", "-A")
	run("commit", "-q", "-m", "one")
	write("a.yml", "uncommitted\n")
	write("untracked.yml", "u\n")
	return dir
}

func TestRepo(t *testing.T) {
	dir := repo(t)
	ctx := context.Background()
	r, err := Open(ctx, dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	f, err := source.Local(ctx, r, "/a.yml")
	if err != nil || string(f.Bytes) != "committed\n" || f.Location != "a.yml" || f.SHA != r.Commit {
		t.Errorf("a.yml: %+v, %v; want the committed bytes", f, err)
	}
	if f, err := source.Local(ctx, r, "link.yml"); err != nil || !f.Symlink || string(f.Bytes) != "a.yml" {
		t.Errorf("link.yml: %+v, %v; want the link's target", f, err)
	}
	for loc, want := range map[string]error{
		"untracked.yml": source.ErrNotFound, "ci": source.ErrNotRegular, "cilink/b.yml": source.ErrNotFound,
		"a.yml/x": source.ErrNotFound, "ci/../a.yml": source.ErrNotCanonical, "../x.yml": source.ErrEscapesRoot,
	} {
		if _, err := source.Local(ctx, r, loc); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", loc, err, want)
		}
	}
	if _, err := r.Fetch(ctx, source.Request{Kind: source.KindLocal, Location: "a.yml", Project: "g/p"}); !errors.Is(err, source.ErrUnsupported) {
		t.Errorf("another project: %v", err)
	}
	if got, _ := r.ListLocal(ctx); !slices.Equal(got, []string{"a.yml", "ci/b.yml", "cilink", "link.yml"}) {
		t.Errorf("ListLocal = %q", got)
	}
	var re *RevisionError
	if _, err := Open(ctx, dir, "nope"); !errors.As(err, &re) {
		t.Errorf("unknown revision: %v, want a *RevisionError", err)
	}
	if _, err := Open(ctx, dir, "--output=x"); !errors.As(err, &re) {
		t.Errorf("an option as revision: %v, want a *RevisionError", err)
	}
	if _, err := Open(ctx, t.TempDir(), "HEAD"); err == nil || errors.As(err, &re) {
		t.Errorf("no repository: %v, want another error", err)
	}
}

// TestPartialCloneNoFetch: in a blob:none clone of a file:// remote, a blob
// the clone lacks is a read error, and git fetches nothing.
func TestPartialCloneNoFetch(t *testing.T) {
	src := repo(t)
	gitIn(t, src, "config", "uploadpack.allowFilter", "true")
	dst := filepath.Join(t.TempDir(), "clone")
	gitIn(t, src, "clone", "-q", "--no-checkout", "--filter=blob:none", "file://"+src, dst)
	before := gitIn(t, dst, "count-objects", "-v")
	ctx := context.Background()
	r, err := Open(ctx, dst, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := source.Local(ctx, r, "a.yml"); !errors.Is(err, source.ErrRead) {
		t.Errorf("a.yml in a partial clone: %v, want %v", err, source.ErrRead)
	}
	if after := gitIn(t, dst, "count-objects", "-v"); after != before {
		t.Errorf("git fetched objects:\n%s\nthen\n%s", before, after)
	}
}

// TestInheritedGitEnvIgnored: GIT_DIR and GIT_WORK_TREE naming another
// repository do not redirect the read.
func TestInheritedGitEnvIgnored(t *testing.T) {
	dir, other := repo(t), t.TempDir()
	gitIn(t, other, "init", "-q")
	gitIn(t, other, "commit", "-q", "--allow-empty", "-m", "other")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	t.Setenv("GIT_WORK_TREE", other)
	ctx := context.Background()
	r, err := Open(ctx, dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	if f, err := source.Local(ctx, r, "a.yml"); err != nil || string(f.Bytes) != "committed\n" {
		t.Errorf("a.yml: %+v, %v; want the bytes of the repository at dir", f, err)
	}
}

// A renamed file is two paths, a path is not quoted, equal trees give an empty
// list, and a commit the repository lacks is an error, not an empty diff.
func TestChangedPaths(t *testing.T) {
	dir := repo(t)
	head := func() string { return strings.TrimSpace(gitIn(t, dir, "rev-parse", "HEAD")) }
	from := head()
	gitIn(t, dir, "mv", "ci/b.yml", "ci/é c.yml")
	gitIn(t, dir, "commit", "-q", "-m", "rename")
	to := head()
	ctx := context.Background()
	if got, err := ChangedPaths(ctx, filepath.Join(dir, "ci"), from, to); err != nil || !slices.Equal(got, []string{"ci/b.yml", "ci/é c.yml"}) {
		t.Errorf("%q, %v", got, err)
	}
	if got, err := ChangedPaths(ctx, dir, to, to); err != nil || got == nil || len(got) != 0 {
		t.Errorf("no change: %q, %v", got, err)
	}
	for _, sha := range []string{strings.Repeat("ab", 20), "HEAD", "--output=x", ""} {
		if got, err := ChangedPaths(ctx, dir, sha, to); err == nil {
			t.Errorf("%q: %q", sha, got)
		}
	}
}
