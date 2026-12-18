package keyword_test

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The harness every keyword test shares: load a mined compatibility case,
// run stages 1-5 on it, run one entry class on one value of the merged
// configuration, and compare with what GitLab recorded at that location.
// It is an external test package because it imports internal/engine, which
// will import this package once the entry stage is wired in.

// fixture is one recorded case of testdata/compat, after stages 1-5.
type fixture struct {
	name    string
	merged  *tree.Node
	exp     *compat.Expected
	profile gitlabversion.Profile
}

// fixtureNames returns the cases of testdata/compat/keywords matching glob
// ("stage-*"), without extension.
func fixtureNames(t *testing.T, glob string) []string {
	t.Helper()
	o, err := compat.DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob(filepath.Join(o.Root, "keywords", glob+".txtar"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no case matches keywords/%s.txtar (%v)", glob, err)
	}
	var names []string
	for _, f := range files {
		names = append(names, strings.TrimSuffix(filepath.Base(f), ".txtar"))
	}
	sort.Strings(names)
	return names
}

// loadFixture loads testdata/compat/keywords/<name>.txtar and runs stages 1-5
// on it, with the case's settings. It fails the test when the case has no
// recording or a stage 1-5 error.
func loadFixture(t *testing.T, name string) fixture {
	t.Helper()
	o, err := compat.DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pinText, err := os.ReadFile(o.PinFile)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(pinText))
	if err != nil {
		t.Fatal(err)
	}
	c, err := compat.LoadCase(o.Root, filepath.Join(o.Root, "keywords", name+".txtar"), pin)
	if err != nil {
		t.Fatal(err)
	}
	if c.Expected == nil {
		t.Fatalf("%s: no recording", name)
	}
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	prof := gitlabversion.DefaultProfile()
	for k, v := range c.Settings {
		if prof, err = prof.WithSetting(k, v); err != nil {
			t.Fatal(err)
		}
	}
	for k, v := range c.FeatureFlags {
		prof = prof.WithFeatureFlag(k, v == "true")
	}
	mode, err := include.ParseMode(c.Mode)
	if err != nil {
		t.Fatal(err)
	}
	res := engine.Run(context.Background(), engine.Options{Entry: c.Entry, Mode: mode, Resolver: fs, Profile: prof})
	if res.Merged() == nil {
		t.Fatalf("%s: stages 1-5 failed: %v", name, res.Diags.All())
	}
	return fixture{name: name, merged: res.Merged(), exp: c.Expected, profile: prof}
}

// run runs def on the value at path p of the merged configuration (nil when
// absent), placed at GitLab's location: ancestors are the keys above it
// ("jobs", "build"), key its own ("stage").
func (f fixture) run(def *entry.Def, p prov.Path, ancestors []string, key string) *entry.Result {
	v, _ := tree.Lookup(f.merged, p)
	return entry.Run(def, v, entry.Options{Profile: f.profile, Ancestors: ancestors, Key: key, Path: p})
}

// errorsAt returns GitLab's recorded errors located at location or below it,
// in order. location is matched lowercased, as GitLab writes it in messages
// from the validator.
func (f fixture) errorsAt(location string) []string {
	loc := strings.ToLower(location)
	var out []string
	for _, e := range f.exp.Errors {
		if strings.HasPrefix(e, loc+" ") || strings.HasPrefix(e, loc+":") {
			out = append(out, e)
		}
	}
	return out
}

// checkComposed fails when a node of the composed value v has a derivation
// that does not pass Check.
func checkComposed(t *testing.T, v *tree.Node) {
	t.Helper()
	tree.Walk(v, func(p prov.Path, n *tree.Node) bool {
		if err := n.Derivation().Check(); err != nil {
			t.Errorf("composed value at %s: %v", p.Dotted(), err)
		}
		return true
	})
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
