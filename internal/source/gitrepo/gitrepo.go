// Package gitrepo is the gitrepo source of ADR-0005: a local git repository
// read at one commit, through the git command (`git rev-parse`, `git
// ls-tree`, `git cat-file`), never through the working tree. `diff --rev`
// reads each side through it.
//
// A Repo serves source.KindLocal requests of the root project with the path
// rules of source.LocalPath and the same view of the tree as source.Worktree:
// a symbolic link is a blob whose content is its target, a path through a
// symbolic link does not exist, a directory or a submodule is not a regular
// file. It implements source.Lister for wildcard includes.
package gitrepo

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"sort"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// entry is one blob, link or submodule of the tree.
type entry struct {
	mode, typ, object string
}

// Repo is the tree of one commit.
type Repo struct {
	dir string
	// Commit is the full SHA the revision resolved to.
	Commit string
	// entries maps each path of the tree (relative to dir) to its object;
	// dirs holds every directory path.
	entries map[string]entry
	dirs    map[string]bool
	// MaxBytes is the read limit; 0 means source.DefaultMaxBytes.
	MaxBytes int64
}

// RevisionError is a revision git cannot resolve to a commit.
type RevisionError struct {
	Rev string
	Msg string
}

func (e *RevisionError) Error() string { return fmt.Sprintf("unknown revision %q: %s", e.Rev, e.Msg) }

// Open resolves rev in the repository holding dir and reads the tree of
// that commit under dir. An unknown revision is a *RevisionError.
func Open(ctx context.Context, dir, rev string) (*Repo, error) {
	if rev == "" || strings.HasPrefix(rev, "-") {
		return nil, &RevisionError{Rev: rev, Msg: "not a revision"}
	}
	out, err := git(ctx, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		// --verify --quiet exits 1, silently, on a name that is not a
		// commit; 128 is another failure (no repository).
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 {
			return nil, &RevisionError{Rev: rev, Msg: "not a commit of the repository at " + dir}
		}
		return nil, err
	}
	r := &Repo{dir: dir, Commit: strings.TrimSpace(string(out)), entries: map[string]entry{}, dirs: map[string]bool{}}
	// Without --full-tree, paths are relative to dir and limited to it, as a
	// Worktree rooted at dir sees them.
	out, err = git(ctx, dir, "ls-tree", "-r", "-z", r.Commit)
	if err != nil {
		return nil, err
	}
	for _, rec := range bytes.Split(out, []byte{0}) {
		meta, path, ok := strings.Cut(string(rec), "\t")
		if !ok {
			continue
		}
		f := strings.Fields(meta)
		if len(f) != 3 {
			return nil, fmt.Errorf("git ls-tree: unexpected record %q", rec)
		}
		r.entries[path] = entry{mode: f[0], typ: f[1], object: f[2]}
		for i := strings.LastIndexByte(path, '/'); i > 0; i = strings.LastIndexByte(path[:i], '/') {
			r.dirs[path[:i]] = true
		}
	}
	return r, nil
}

// git runs git in dir and returns its standard output.
func git(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Fetch implements source.Resolver.
func (r *Repo) Fetch(ctx context.Context, req source.Request) (*source.Fetched, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	fail := func(class error, reason string, cause error) error {
		return &source.Error{Kind: req.Kind, Location: req.Location, Err: class, Reason: reason, Cause: cause}
	}
	if req.Kind != source.KindLocal || req.Project != "" {
		return nil, fail(source.ErrUnsupported, "a git revision serves local files of the root project", nil)
	}
	loc, err := source.LocalPath(req.Location)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(loc, "/")
	for i := 1; i < len(parts); i++ {
		dir := strings.Join(parts[:i], "/")
		if e, ok := r.entries[dir]; ok {
			if e.mode == "120000" {
				return nil, fail(source.ErrNotFound, dir+" is a symbolic link, which a git tree path cannot go through", nil)
			}
			return nil, fail(source.ErrNotFound, dir+" is not a directory", nil)
		}
	}
	e, ok := r.entries[loc]
	switch {
	case !ok && r.dirs[loc]:
		return nil, fail(source.ErrNotRegular, "", nil)
	case !ok:
		return nil, fail(source.ErrNotFound, "", nil)
	case e.typ != "blob":
		return nil, fail(source.ErrNotRegular, "", nil)
	}
	b, err := git(ctx, r.dir, "cat-file", "blob", e.object)
	if err != nil {
		return nil, fail(source.ErrRead, "", err)
	}
	f := &source.Fetched{Location: loc, Display: loc, SHA: r.Commit, Bytes: b, Symlink: e.mode == "120000"}
	limit := r.MaxBytes
	if limit <= 0 {
		limit = source.DefaultMaxBytes
	}
	if !f.Symlink && int64(len(b)) > limit {
		f.Bytes, f.Truncated = b[:limit], true
	}
	return f, nil
}

// ListLocal implements source.Lister: the blobs and links of the tree, in
// byte order.
func (r *Repo) ListLocal(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.entries))
	for p, e := range r.entries {
		if e.typ == "blob" {
			out = append(out, p)
		}
	}
	sort.Strings(out)
	return out, nil
}
