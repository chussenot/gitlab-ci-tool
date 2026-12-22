package cli

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/source/gitrepo"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// gitRepo makes a repository in a temporary directory with one commit per
// map of files (path -> content, "" deletes), and returns its directory.
func gitRepo(t *testing.T, commits ...map[string]string) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false"}, args...)...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	git("init", "-q")
	for i, files := range commits {
		writeFiles(t, dir, files)
		git("add", "-A")
		git("commit", "-q", "-m", "c"+string(rune('0'+i)))
	}
	return dir
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if content == "" {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// templateRepo: the second commit changes default.image in
// templates/base.yml only; the working tree then adds an uncommitted job and
// a lockfile that does not parse.
func templateRepo(t *testing.T) string {
	ci := "include: templates/base.yml\nbuild:\n  script: [make]\ntest:\n  script: [make test]\n"
	dir := gitRepo(t,
		map[string]string{".gitlab-ci.yml": ci, "templates/base.yml": "default:\n  image: alpine\n"},
		map[string]string{"templates/base.yml": "default:\n  image: golang\n"},
	)
	writeFiles(t, dir, map[string]string{
		".gitlab-ci.yml":       ci + "wip:\n  script: [echo]\n",
		".gitlab-ci-tool.lock": "not a lockfile\n",
	})
	return dir
}

// TestDiffRev is the semantic-diff scenarios "Change in an included
// template" and "Uncommitted change ignored": every job inheriting the
// changed default:image is reported with templates/base.yml on both sides,
// and nothing of the working tree (job wip, its broken lockfile) is read.
func TestDiffRev(t *testing.T) {
	dir := templateRepo(t)
	if got := runIn(t, dir, "check"); got.code != 3 {
		t.Fatalf("check of the working tree, want exit 3 on its lockfile:\n%s", transcript(got))
	}
	got := runIn(t, dir, "diff", "--rev", "HEAD~1..HEAD")
	if got.code != 0 {
		t.Errorf("exit %d, want 0", got.code)
	}
	for _, job := range []string{"job build changed", "job test changed"} {
		if !strings.Contains(got.stdout, job) {
			t.Errorf("%q missing", job)
		}
	}
	checkGolden(t, "diff-provenance", got)

	got = runIn(t, dir, "diff", "--rev", "HEAD~1..HEAD", "--format", "json")
	if got.code != 0 || strings.Contains(got.stdout, "wip") {
		t.Errorf("exit %d, or the uncommitted job wip appears", got.code)
	}
	checkGolden(t, "diff-rev-ignores-worktree", got)
	if again := runIn(t, dir, "diff", "--rev", "HEAD~1..HEAD", "--format", "json"); again != got {
		t.Errorf("second run differs")
	}
	if got := runIn(t, dir, "diff", "--rev", "HEAD..HEAD"); got.code != 0 || !strings.Contains(got.stdout, "No difference") {
		t.Errorf("HEAD..HEAD with a dirty working tree, want no difference:\n%s", transcript(got))
	}
}

// TestDiffRevErrors: an unknown revision is a usage error, and a revision's
// own lockfile is read (here, one that does not parse).
func TestDiffRevErrors(t *testing.T) {
	dir := gitRepo(t,
		map[string]string{".gitlab-ci.yml": "build:\n  script: [make]\n"},
		map[string]string{".gitlab-ci-tool.lock": "not a lockfile\n"},
	)
	got := runIn(t, dir, "diff", "--rev", "HEAD~1..nope")
	checkGolden(t, "diff-rev-unknown", got)
	if got.code != 3 {
		t.Errorf("unknown revision: exit %d, want 3", got.code)
	}
	if got := runIn(t, dir, "diff", "--rev", "HEAD~1..HEAD"); got.code != 3 || !strings.Contains(got.stderr, ".gitlab-ci-tool.lock") {
		t.Errorf("a revision's broken lockfile, want exit 3 naming it:\n%s", transcript(got))
	}
	if got := runIn(t, dir, "diff", "--rev", "HEAD~1..HEAD~1", "nope.yml"); got.code != 3 || !strings.Contains(got.stderr, "entry file nope.yml: no such file") {
		t.Errorf("missing entry at a revision:\n%s", transcript(got))
	}
	if got := runIn(t, t.TempDir(), "diff", "--rev", "HEAD~1..HEAD"); got.code != 3 {
		t.Errorf("outside a repository: exit %d, want 3\n%s", got.code, transcript(got))
	}
}

// TestRevLockStore: under --rev, the lock reader serves a revision's store
// objects, not the working tree's.
func TestRevLockStore(t *testing.T) {
	content := []byte("remote:\n  script: [x]\n")
	digest := lock.Digest(content)
	req := lock.Remote("https://example.com/ci.yml")
	lf := &lock.File{Tool: "test", GitLab: lock.GitLab{Version: "19.7.0", Edition: "ee", Commit: strings.Repeat("0", 40)}, GeneratedAt: "2026-12-01T10:00:00Z",
		Entries: []*lock.Entry{{Key: req.Key(), Type: lock.TypeRemote, Request: req, Outcome: lock.Found,
			Resolved: map[string]string{"url": req.URL}, Digest: digest, Size: int64(len(content)), ResolvedAt: "2026-12-01T10:00:00Z"}}}
	object := lock.StoreDir + "/" + strings.TrimPrefix(digest, "sha256:")
	dir := gitRepo(t, map[string]string{".gitlab-ci.yml": "a:\n  script: [x]\n", lock.FileName: string(lf.Marshal()), object: string(content)})
	writeFiles(t, dir, map[string]string{object: "altered in the working tree\n"})
	repo, err := gitrepo.Open(context.Background(), dir, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	got, store, err := revLock(context.Background(), repo)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(store) }()
	_, b, err := lock.NewReader(store, got, false).Get(context.Background(), req)
	if err != nil || string(b) != string(content) {
		t.Errorf("Get = %q, %v; want the committed object", b, err)
	}
}

// TestDiffRevNoNetwork extends TestNoNetwork to the git source: in a
// blob:none clone of a file:// remote, diff --rev reads the commits' blobs
// it has and fails on those it lacks, as an unreadable source, never by
// fetching them; an inherited GIT_DIR does not redirect the read.
func TestDiffRevNoNetwork(t *testing.T) {
	src := templateRepo(t)
	dst := filepath.Join(t.TempDir(), "clone")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	git("-C", src, "config", "uploadpack.allowFilter", "true")
	git("clone", "-q", "--filter=blob:none", "file://"+src, dst) // checks out HEAD's blobs only
	before := git("-C", dst, "count-objects", "-v")
	got := runIn(t, dst, "diff", "--rev", "HEAD~1..HEAD")
	if got.code != 2 || !strings.Contains(got.stderr, "templates/base.yml") {
		t.Errorf("HEAD~1's blob is missing, want exit 2 naming it:\n%s", transcript(got))
	}
	if after := git("-C", dst, "count-objects", "-v"); after != before {
		t.Errorf("git fetched objects:\n%s\nthen\n%s", before, after)
	}
	other := gitRepo(t, map[string]string{"README": "no configuration here\n"})
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	if got := runIn(t, dst, "diff", "--rev", "HEAD..HEAD"); got.code != 0 || !strings.Contains(got.stdout, "No difference") {
		t.Errorf("HEAD..HEAD under an inherited GIT_DIR:\n%s", transcript(got))
	}
}
