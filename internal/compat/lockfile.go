package compat

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// IsLockMember tells the members of a case that are the tool's view of what
// lies outside the repository (the lockfile and its store objects, named as
// in a repository) from the repository's own files.
func IsLockMember(name string) bool {
	return name == lock.FileName || strings.HasPrefix(name, lock.StoreDir+"/")
}

// writeLock writes the case's lock members under dir.
func (c *Case) writeLock(dir string) error {
	for _, f := range c.Lock {
		full := filepath.Join(dir, filepath.FromSlash(f.Name))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(full, []byte(f.Data), 0o644); err != nil {
			return err
		}
	}
	return nil
}

// LockedSource is the lock.Source the replay reads external includes
// through: a lock.Reader over the case's committed lockfile and store
// objects, as check reads a repository's. The caller runs cleanup.
func (c *Case) LockedSource() (src lock.Source, cleanup func(), err error) {
	if len(c.Lock) == 0 {
		return lock.NewReader("", nil, false), func() {}, nil
	}
	dir, err := os.MkdirTemp("", "gitlab-ci-tool-case-")
	if err != nil {
		return nil, nil, err
	}
	cleanup = func() { _ = os.RemoveAll(dir) }
	if err := c.writeLock(dir); err != nil {
		cleanup()
		return nil, nil, err
	}
	f, err := lock.Read(dir)
	if err != nil {
		cleanup()
		return nil, nil, err
	}
	return lock.NewReader(dir, f, false), cleanup, nil
}

// GenerateLock is what lock would write for the case's external.yaml: the
// requests the engine makes, answered from the declared world, written by
// lock.Write with fixed timestamps and tool name, so that regenerating is
// byte-stable. nil when the case makes no external request.
func (c *Case) GenerateLock() ([]File, error) {
	src, err := c.ExternalSource()
	if err != nil {
		return nil, err
	}
	sess := src.(*lock.Session)
	opts, why := c.engineOptions(sess)
	if why != "" {
		return nil, errors.New(why)
	}
	engine.Run(context.Background(), opts)
	// ExternalSource's clock is the epoch, so resolved_at is too.
	const epoch = "1970-01-01T00:00:00Z"
	cur := gitlabversion.Current
	f := sess.File(lock.File{Tool: "gitlab-ci-tool compat-fixtures", GeneratedAt: epoch,
		GitLab: lock.GitLab{Version: cur.Version, Edition: cur.Edition, Commit: cur.Commit}}, false)
	if len(f.Entries) == 0 {
		return nil, nil
	}
	dir, err := os.MkdirTemp("", "gitlab-ci-tool-lockgen-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	if _, err := lock.Write(dir, f, nil, sess.Objects()); err != nil {
		return nil, err
	}
	var out []File
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		out = append(out, File{Name: filepath.ToSlash(rel), Data: string(b)})
		return nil
	})
	// The lockfile first, then the objects by name.
	slices.SortFunc(out, func(a, b File) int {
		if (a.Name == lock.FileName) != (b.Name == lock.FileName) {
			if a.Name == lock.FileName {
				return -1
			}
			return 1
		}
		return strings.Compare(a.Name, b.Name)
	})
	return out, err
}

// WithLock returns the txtar archive with its lock members replaced by
// members: placed before the first expected/ member (else before a final
// member that lacks a newline, else last), as the recorder places expected/.
// Every other byte of the archive is kept.
func WithLock(archive string, members []File) (string, error) {
	comment, files, err := parseTxtar(archive)
	if err != nil {
		return "", err
	}
	var kept []File
	for _, f := range files {
		if !IsLockMember(f.Name) {
			kept = append(kept, f)
		}
	}
	at := slices.IndexFunc(kept, func(f File) bool { return strings.HasPrefix(f.Name, "expected/") })
	if at < 0 {
		at = len(kept)
		if n := len(kept); n > 0 && kept[n-1].Data != "" && !strings.HasSuffix(kept[n-1].Data, "\n") {
			at = n - 1
		}
	}
	for _, m := range members {
		if !strings.HasSuffix(m.Data, "\n") {
			return "", fmt.Errorf("%s does not end in a newline, so a txtar member cannot follow it", path.Base(m.Name))
		}
	}
	all := append(slices.Clone(kept[:at]), append(slices.Clone(members), kept[at:]...)...)
	var b strings.Builder
	b.WriteString(comment)
	for _, f := range all {
		b.WriteString("-- " + f.Name + " --\n" + f.Data)
	}
	return b.String(), nil
}
