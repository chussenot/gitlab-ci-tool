package source

import (
	"context"
	"errors"
	"io/fs"
	"sort"
)

// Lister is the optional listing capability of a Resolver: the paths of every
// file of the root project, as a git tree lists its blobs (`git ls-tree -r`:
// files and symbolic links, never directories), in canonical form and in byte
// order. GitLab needs it for wildcard local includes
// (Repository#search_files_by_wildcard_path). A Resolver that cannot list
// does not implement it.
type Lister interface {
	ListLocal(ctx context.Context) ([]string, error)
}

// ListLocal implements Lister.
func (m MemFS) ListLocal(ctx context.Context) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out, nil
}

// ListLocal implements Lister. The .git directory at the root is not part of
// the tree and is skipped; symbolic links are listed, not followed.
func (w *Worktree) ListLocal(ctx context.Context) ([]string, error) {
	var out []string
	err := fs.WalkDir(w.root.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if d.IsDir() {
			if p == ".git" {
				return fs.SkipDir
			}
			return nil
		}
		if p == ".git" {
			return nil
		}
		out = append(out, p)
		return nil
	})
	if err != nil {
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, &Error{Kind: KindLocal, Err: ErrRead, Cause: err}
	}
	sort.Strings(out)
	return out, nil
}
