package source

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// DefaultMaxBytes is the default read limit of a Worktree: Gitaly's blob size
// limit for blobs_at (10 MiB). Larger files are truncated, as GitLab
// truncates them; the YAML size limit (2 MiB) rejects them in any case.
const DefaultMaxBytes = 10 << 20

// Worktree resolves include:local locations against a directory, typically a
// checkout of the repository. It reads through an os.Root, so nothing outside
// the directory is ever opened, and it follows GitLab's view of a git tree:
// a symbolic link is not followed but read as its target path (Fetched.Symlink),
// and a path through a symbolic link to a directory does not exist.
//
// A Worktree serves KindLocal requests of the root project only (Request.
// Project empty). It must be closed.
type Worktree struct {
	root    *os.Root
	display string
	// MaxBytes is the read limit; 0 means DefaultMaxBytes.
	MaxBytes int64
}

// NewWorktree opens a Worktree rooted at dir. Display paths are made relative
// to the current working directory when dir is under it.
func NewWorktree(dir string) (*Worktree, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	display := ""
	if abs, err := filepath.Abs(dir); err == nil {
		if wd, err := os.Getwd(); err == nil {
			if rel, err := filepath.Rel(wd, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				display = rel
			} else {
				display = abs
			}
		}
	}
	if display == "." {
		display = ""
	}
	return &Worktree{root: root, display: filepath.ToSlash(display)}, nil
}

// Dir returns the directory the Worktree is rooted at.
func (w *Worktree) Dir() string { return w.root.Name() }

// Close releases the directory.
func (w *Worktree) Close() error { return w.root.Close() }

// Fetch implements Resolver.
func (w *Worktree) Fetch(ctx context.Context, req Request) (*Fetched, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Kind != KindLocal || req.Project != "" {
		return nil, fail(req, ErrUnsupported, "the working tree serves local files of the root project", nil)
	}
	loc, err := LocalPath(req.Location)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(loc, "/")
	for i := 1; i < len(parts); i++ {
		dir := strings.Join(parts[:i], "/")
		fi, err := w.root.Lstat(dir)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return nil, fail(req, ErrNotFound, "", nil)
		case err != nil:
			return nil, fail(req, ErrRead, "", err)
		case fi.Mode()&fs.ModeSymlink != 0:
			return nil, fail(req, ErrNotFound, dir+" is a symbolic link, which a git tree path cannot go through", nil)
		case !fi.IsDir():
			return nil, fail(req, ErrNotFound, dir+" is not a directory", nil)
		}
	}
	f := &Fetched{Location: loc, Display: w.displayPath(loc)}
	fi, err := w.root.Lstat(loc)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fail(req, ErrNotFound, "", nil)
	case err != nil:
		return nil, fail(req, ErrRead, "", err)
	case fi.Mode()&fs.ModeSymlink != 0:
		target, err := w.root.Readlink(loc)
		if err != nil {
			return nil, fail(req, ErrRead, "", err)
		}
		f.Bytes, f.Symlink = []byte(target), true
		return f, nil
	case !fi.Mode().IsRegular():
		return nil, fail(req, ErrNotRegular, "", nil)
	}
	file, err := w.root.Open(loc)
	if err != nil {
		return nil, fail(req, ErrRead, "", err)
	}
	defer func() { _ = file.Close() }()
	limit := w.MaxBytes
	if limit <= 0 {
		limit = DefaultMaxBytes
	}
	b, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, fail(req, ErrRead, "", err)
	}
	if int64(len(b)) > limit {
		b, f.Truncated = b[:limit], true
	}
	f.Bytes = b
	return f, nil
}

func (w *Worktree) displayPath(loc string) string {
	if w.display == "" {
		return loc
	}
	return w.display + "/" + loc
}
