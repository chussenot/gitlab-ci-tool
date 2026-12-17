package source

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListLocal(t *testing.T) {
	dir := t.TempDir()
	for _, p := range []string{"b.yml", "B.yml", "ci/a.yml", ".git/config", "ci/.hidden.yml"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(p)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, p), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("b.yml", filepath.Join(dir, "link.yml")); err != nil {
		t.Fatal(err)
	}
	w, err := NewWorktree(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = w.Close() }()
	got, err := w.ListLocal(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := "B.yml b.yml ci/.hidden.yml ci/a.yml link.yml"; strings.Join(got, " ") != want {
		t.Errorf("worktree lists %q, want %q", got, want)
	}
	m := MemFS{"b": nil, "a/c": nil, "B": nil}
	got, _ = m.ListLocal(context.Background())
	if strings.Join(got, " ") != "B a/c b" {
		t.Errorf("memfs lists %q", got)
	}
}
