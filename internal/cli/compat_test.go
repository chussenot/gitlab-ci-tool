package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// recordedMergedYAML returns the merged_yaml of the recording for pin in a
// case archive: the recording is the file expected/<pin>.json of the txtar.
func recordedMergedYAML(t *testing.T, archive string, pin compat.Pin) (string, bool) {
	t.Helper()
	marker := "\n-- " + pin.ExpectedName() + " --\n"
	i := strings.Index(archive, marker)
	if i < 0 {
		return "", false
	}
	body := archive[i+len(marker):]
	if j := strings.Index(body, "\n-- "); j >= 0 {
		body = body[:j+1]
	}
	v, err := compat.ParseValue([]byte(body))
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	m, ok := v.Get("merged_yaml")
	if !ok || m.Kind != compat.String {
		return "", false
	}
	return m.Str, true
}

// TestDumpEqualsRecordedMergedYAML materialises every recorded compatibility
// case on disk, runs `dump` on it and requires the output to be GitLab's
// merged_yaml, byte for byte, for every case the engine reproduces (the cases
// compat.LocalEngine passes on merged).
func TestDumpEqualsRecordedMergedYAML(t *testing.T) {
	opts, err := compat.DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pinData, err := os.ReadFile(opts.PinFile)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(pinData))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	err = filepath.WalkDir(opts.Root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".txtar") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	compared, skipped := 0, 0
	for _, file := range files {
		c, err := compat.LoadCase(opts.Root, file, pin)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		if c.Expected == nil || !c.Expected.Valid {
			skipped++
			continue
		}
		obs := compat.LocalEngine{}.Run(c)
		// dump does not run the entry stage yet (gct-mn1): on a case whose jobs GitLab's
		// entries may rewrite in place it warns and exits 2.
		if obs.Unsupported || rewritable(c.Expected.Merged) || !obs.Implemented.Has(compat.FieldMerged) || !obs.Merged.Equal(c.Expected.Merged) {
			skipped++
			continue
		}
		archive, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		want, ok := recordedMergedYAML(t, string(archive), pin)
		if !ok {
			skipped++
			continue
		}
		t.Run(c.Path, func(t *testing.T) {
			dir := t.TempDir()
			for _, f := range c.Files {
				p := filepath.Join(dir, filepath.FromSlash(f.Name))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(f.Data), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			args := []string{"dump", "-C", dir, "--mode", c.Mode, "-f", c.Entry}
			for _, k := range sortedKeys(c.Settings) {
				args = append(args, "--setting", k+"="+c.Settings[k])
			}
			got := runIn(t, testdata, args...)
			if got.code != 0 {
				t.Fatalf("exit %d\n%s", got.code, transcript(got))
			}
			if got.stdout != want {
				t.Errorf("dump differs from the recorded merged_yaml:\n--- recorded\n%s\n--- dump\n%s", want, got.stdout)
			}
		})
		compared++
	}
	if compared < 50 {
		t.Errorf("only %d recorded cases compared (%d skipped): the corpus or the engine changed", compared, skipped)
	}
	t.Logf("compared %d recorded cases, skipped %d", compared, skipped)
}

// rewritable reports whether a job (not hidden) of merged holds a path GitLab's
// entries may rewrite in place (internal/entryrewrite).
func rewritable(merged compat.Value) bool {
	for _, m := range merged.Members {
		if strings.HasPrefix(m.Key, ".") {
			continue
		}
		for _, p := range [][2]string{{"artifacts", "reports"}, {"allow_failure", "exit_codes"}, {"retry", "when"}, {"retry", "exit_codes"}} {
			if v, ok := m.Value.Get(p[0]); ok {
				if _, ok := v.Get(p[1]); ok {
					return true
				}
			}
		}
	}
	return false
}
