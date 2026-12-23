package cli

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// writeCaseLock writes in dir the lockfile of what the case's external.yaml
// serves: the requests an engine run over its world makes, as lock would
// lock them.
func writeCaseLock(t *testing.T, dir string, c *compat.Case, contextDigest string) {
	t.Helper()
	src, err := c.ExternalSource()
	if err != nil {
		t.Fatal(err)
	}
	sess := src.(*lock.Session)
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	mode, _ := include.ParseMode(c.Mode)
	ectx, _ := c.Context()
	engine.Run(context.Background(), engine.Options{Entry: c.Entry, Mode: mode, Resolver: fs,
		Profile: gitlabversion.DefaultProfile(), Context: &ectx, External: sess})
	f := sess.File(lock.File{GitLab: lock.GitLab{Version: gitlabversion.Current.Version, Edition: gitlabversion.Current.Edition,
		Commit: gitlabversion.Current.Commit}, ContextDigest: contextDigest, Tool: "test", GeneratedAt: "1970-01-01T00:00:00Z"}, false)
	if len(f.Entries) == 0 {
		return
	}
	if _, err := lock.Write(dir, f, nil, sess.Objects()); err != nil {
		t.Fatal(err)
	}
}

// recording returns the recording for pin in a case archive (the file
// expected/<pin>.json of the txtar), false when there is none.
func recording(t *testing.T, archive string, pin compat.Pin) (compat.Value, bool) {
	t.Helper()
	marker := "\n-- " + pin.ExpectedName() + " --\n"
	i := strings.Index(archive, marker)
	if i < 0 {
		return compat.Value{}, false
	}
	body := archive[i+len(marker):]
	if j := strings.Index(body, "\n-- "); j >= 0 {
		body = body[:j+1]
	}
	v, err := compat.ParseValue([]byte(body))
	if err != nil {
		t.Fatalf("recording: %v", err)
	}
	return v, true
}

// recordedMergedYAML returns the merged_yaml of the recording for pin in a
// case archive, false when it has none or it is null.
func recordedMergedYAML(t *testing.T, archive string, pin compat.Pin) (string, bool) {
	t.Helper()
	v, ok := recording(t, archive, pin)
	if !ok {
		return "", false
	}
	m, ok := v.Get("merged_yaml")
	if !ok || m.Kind != compat.String {
		return "", false
	}
	return m.Str, true
}

// hasDiff reports whether ctx gives changed paths, or the diff of a ref
// other than the two every case's repository has.
func hasDiff(ctx evalctx.Context) bool {
	if _, state := ctx.ChangedPaths.Get(); state == evalctx.Given {
		return true
	}
	for ref := range ctx.Diffs {
		if ref != "main" && ref != "HEAD" {
			return true
		}
	}
	return false
}

// writeContext writes ctx as a --context file and returns its path.
func writeContext(t *testing.T, ctx evalctx.Context) string {
	t.Helper()
	type variable struct {
		Key   string `json:"key"`
		Value string `json:"value"`
	}
	f := struct {
		Schema       string              `json:"schema"`
		Variables    []variable          `json:"variables"`
		ChangedPaths []string            `json:"changed_paths"`
		Diffs        map[string][]string `json:"diffs"`
	}{Schema: evalctx.Schema, Diffs: map[string][]string{}}
	f.ChangedPaths, _ = ctx.ChangedPaths.Get()
	for ref, d := range ctx.Diffs { // the file cannot say that no other ref resolves
		f.Diffs[ref], _ = d.Get()
	}
	for _, v := range ctx.Variables {
		f.Variables = append(f.Variables, variable{v.Name, v.Value})
	}
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "context.json")
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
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
		if c.Expected == nil || !c.Expected.Valid || c.Mode == compat.ModeDryRun { // simulate's, not dump's
			skipped++
			continue
		}
		obs := compat.LocalEngine{}.Run(c)
		if obs.Unsupported || len(obs.MaskedPaths) > 0 || !obs.Implemented.Has(compat.FieldMerged) || !obs.Merged.Equal(c.Expected.Merged) {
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
			ctxDigest := ""
			if ectx, _ := c.Context(); len(ectx.Variables) > 0 || hasDiff(ectx) {
				p := writeContext(t, ectx)
				args = append(args, "--context", p)
				ctxDigest, _ = lock.ContextDigest([]byte(readFile(t, p)))
			}
			writeCaseLock(t, dir, c, ctxDigest)
			for _, k := range sortedKeys(c.Settings) {
				args = append(args, "--setting", k+"="+c.Settings[k])
			}
			got := runIn(t, testdata, args...)
			// dump exits with the verdict of stages 1–6: 2 when the entry
			// stage met something out of scope, never 1 on a valid recording.
			if got.code != 0 && got.code != 2 {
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
