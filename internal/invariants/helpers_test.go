package invariants_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// input is one engine input: a case's files and options, or a generated one.
type input struct {
	name  string
	files map[string]string
	opts  engine.Options
	c     *compat.Case // nil for a generated input
}

// fresh returns opts with a new MemFS built from the files: each run gets its
// own map, so its iteration order is drawn afresh.
func (in input) run() *engine.Result {
	fsys := source.MemFS{}
	for k, v := range in.files {
		fsys[k] = []byte(v)
	}
	opts := in.opts
	opts.Resolver = fsys
	return engine.Run(context.Background(), opts)
}

// loadCases loads every compatibility case under testdata/compat.
func loadCases(t testing.TB) []*compat.Case {
	t.Helper()
	o, err := compat.DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pinData, err := os.ReadFile(o.PinFile)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(pinData))
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	err = filepath.WalkDir(o.Root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".txtar") {
			files = append(files, p)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	var out []*compat.Case
	for _, f := range files {
		c, err := compat.LoadCase(o.Root, f, pin)
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		out = append(out, c)
	}
	if len(out) < 100 {
		t.Fatalf("only %d cases under %s", len(out), o.Root)
	}
	return out
}

// caseInputs are the cases the determinism, erasure and removal tests run:
// those without variables or feature flags, with settings the profile knows,
// and without their context or lockfile.
func caseInputs(t testing.TB) []input {
	t.Helper()
	var out []input
	for _, c := range loadCases(t) {
		if in, ok := caseInput(c); ok {
			out = append(out, in)
		}
	}
	return out
}

// caseInput sets the engine up as compat.LocalEngine does.
func caseInput(c *compat.Case) (input, bool) {
	if len(c.FeatureFlags) > 0 || len(c.Variables) > 0 {
		return input{}, false
	}
	prof := gitlabversion.DefaultProfile()
	keys := make([]string, 0, len(c.Settings))
	for k := range c.Settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var err error
		if prof, err = prof.WithSetting(k, c.Settings[k]); err != nil {
			return input{}, false
		}
	}
	mode, err := include.ParseMode(c.Mode)
	if err != nil {
		return input{}, false
	}
	files := map[string]string{}
	for _, f := range c.Files {
		files[f.Name] = f.Data
	}
	return input{name: c.Path, files: files, c: c, opts: engine.Options{Entry: c.Entry, Mode: mode, Profile: prof}}, true
}

// report fails t with the violations, at most a screenful.
func report(t testing.TB, vs []invariants.Violation) {
	t.Helper()
	for i, v := range vs {
		if i == 25 {
			t.Errorf("… and %d more", len(vs)-i)
			break
		}
		t.Error(v)
	}
}
