package source

import (
	"context"
	"strings"
)

// MemFS is a Resolver over files held in memory: path -> content, paths in
// canonical form (no leading slash, no "." or ".." components), for tests and
// the compatibility runner. A path that is a proper prefix of another
// ("ci" for "ci/a.yml") is a directory. Symbolic links are not modelled.
//
// Like Worktree it serves KindLocal requests of the root project only, and
// applies the same path rules (LocalPath). Fetch returns a copy of the
// content, so the map can be shared.
type MemFS map[string][]byte

// Fetch implements Resolver.
func (m MemFS) Fetch(ctx context.Context, req Request) (*Fetched, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if req.Kind != KindLocal || req.Project != "" {
		return nil, fail(req, ErrUnsupported, "an in-memory source serves local files of the root project", nil)
	}
	loc, err := LocalPath(req.Location)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(loc, "/")
	for i := 1; i < len(parts); i++ {
		if _, ok := m[strings.Join(parts[:i], "/")]; ok {
			return nil, fail(req, ErrNotFound, strings.Join(parts[:i], "/")+" is not a directory", nil)
		}
	}
	if b, ok := m[loc]; ok {
		return &Fetched{Location: loc, Display: loc, Bytes: append([]byte{}, b...)}, nil
	}
	for k := range m {
		if strings.HasPrefix(k, loc+"/") {
			return nil, fail(req, ErrNotRegular, "", nil)
		}
	}
	return nil, fail(req, ErrNotFound, "", nil)
}
