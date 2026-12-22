package lock

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
)

// StoreDir is the content store, beside the lockfile.
const StoreDir = ".gitlab-ci-tool/store/sha256"

func objectPath(digest string) string {
	return path.Join(StoreDir, strings.TrimPrefix(digest, "sha256:"))
}

// readObject returns the store object of e, checked against its digest and
// size: an *Error wrapping ErrObject when it is missing or altered.
func readObject(dir string, e *Entry) ([]byte, error) {
	b, err := readRooted(dir, objectPath(e.Digest), e.Size)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, &Error{Key: e.Key, Err: ErrObject, Detail: "its store object " + objectPath(e.Digest) + " is missing"}
	case err != nil:
		return nil, &Error{Key: e.Key, Err: ErrObject, Detail: "its store object could not be read", Cause: err}
	case int64(len(b)) != e.Size || Digest(b) != e.Digest:
		return nil, &Error{Key: e.Key, Err: ErrObject, Detail: "its store object " + objectPath(e.Digest) + " does not match the entry's digest"}
	}
	return b, nil
}

// readRooted reads name under dir, never outside it, and at most limit+1
// bytes (enough to see that a file is longer than limit).
func readRooted(dir, name string, limit int64) ([]byte, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, limit+1))
}

// Write writes f and the store objects of its found entries to dir, taking
// their bytes from objects (digest -> content) and leaving in place an
// object that already verifies, or that an entry of old kept without its
// bytes names, then removes every store object f does not
// reference. The lockfile itself is written only when it differs from old
// (Equal): an unchanged lockfile keeps its bytes, timestamps included. It
// reports whether the lockfile was written.
func Write(dir string, f, old *File, objects map[string][]byte) (bool, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return false, err
	}
	defer func() { _ = root.Close() }()
	keep := map[string]bool{}
	for _, e := range f.Entries {
		if e.Outcome != Found || keep[e.Digest] {
			continue
		}
		keep[e.Digest] = true
		if _, err := readObject(dir, e); err == nil {
			continue
		}
		b, ok := objects[e.Digest]
		if o := old.Entry(e.Key); !ok && o != nil && o.Digest == e.Digest {
			continue // kept as it is, damaged object included
		}
		if !ok {
			return false, fmt.Errorf("lock: no content for %s", e.Key)
		}
		if err := root.MkdirAll(StoreDir, 0o755); err != nil {
			return false, err
		}
		if err := root.WriteFile(objectPath(e.Digest), b, 0o644); err != nil {
			return false, err
		}
	}
	if names, err := fs.ReadDir(root.FS(), StoreDir); err == nil {
		for _, n := range names {
			if digestRE.MatchString("sha256:"+n.Name()) && !keep["sha256:"+n.Name()] {
				if err := root.Remove(path.Join(StoreDir, n.Name())); err != nil {
					return false, err
				}
			}
		}
	}
	if old != nil && f.Equal(old) {
		return false, nil
	}
	tmp := FileName + ".tmp"
	if err := root.WriteFile(tmp, f.Marshal(), 0o644); err != nil {
		return false, err
	}
	return true, root.Rename(tmp, FileName)
}

// same reports whether two entries are equal but for their resolution time.
func same(a, b *Entry) bool {
	if a == nil || b == nil {
		return false
	}
	return bytes.Equal((&File{Entries: []*Entry{a}}).timeless().Marshal(), (&File{Entries: []*Entry{b}}).timeless().Marshal())
}
