package keyword_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// assetKeywords are the keywords of bead gct-kgc, with their class and
// where they may appear besides jobs.
var assetKeywords = []struct {
	key           string
	def           *entry.Def
	root, dflt    bool
	locationAlias string // a second location GitLab uses (Caches has no key)
}{
	{"image", keyword.Image, true, true, ""},
	{"services", keyword.Services, true, true, ""},
	{"cache", keyword.Caches, true, true, "caches"},
	{"artifacts", keyword.Artifacts, false, true, ""},
	{"environment", keyword.Environment, false, false, ""},
}

// assetKnown are recorded cases a class cannot match yet, with the reason.
var assetKnown = map[string]string{}

// TestAssetsAgainstGitLab runs Image, Services, Caches, Artifacts and
// Environment on every occurrence of their keyword (top level, default:, a
// job) in every case of their families. The messages at the location must be
// GitLab's (repeated once per entry that holds the node through
// inheritance), the warnings too, and the composed value of a job's own
// keyword must be GitLab's composed one. When the class reports a TOOL
// diagnostic, its messages must be among GitLab's.
func TestAssetsAgainstGitLab(t *testing.T) {
	var names []string
	for _, g := range []string{"image-*", "services-*", "cache-*", "artifacts-*", "environment-*"} {
		names = append(names, fixtureNames(t, g)...)
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			if why, ok := assetKnown[name]; ok {
				t.Skip(why)
			}
			f := loadFixture(t, name)
			if f.merged.Kind() != tree.KindMap {
				return
			}
			for _, kw := range assetKeywords {
				for _, at := range assetLocations(f, kw.key, kw.root, kw.dflt) {
					res := f.run(kw.def, at.path, at.ancestors, kw.key)
					loc := strings.Join(append(append([]string(nil), at.ancestors...), kw.key), ":")
					want := f.errorsAt(loc)
					if kw.locationAlias != "" {
						want = mergeOrdered(f.exp.Errors, want, f.errorsAt(strings.Join(append(append([]string(nil), at.ancestors...), kw.locationAlias), ":")))
					}
					got := res.Messages()
					if res.Complete() {
						if !repeated(want, got) {
							t.Errorf("%s: errors %q, GitLab %q", loc, got, want)
						}
					} else if !subset(got, want) {
						t.Errorf("%s: errors %q not among GitLab's %q (tools %v)", loc, got, want, res.Tools)
					}
					if w, g := warningsAt(f.exp.Warnings, loc), res.WarningMessages(); !repeated(w, g) {
						t.Errorf("%s: warnings %q, GitLab %q", loc, g, w)
					}
					checkComposed(t, res.Value())
					if len(at.ancestors) == 2 && len(got) == 0 && res.Complete() {
						compareComposed(t, f, at.ancestors[1], kw.key, res.Value())
					}
				}
			}
		})
	}
}

type assetAt struct {
	path      prov.Path
	ancestors []string
}

// assetLocations lists where key appears: the top level, default:, jobs.
func assetLocations(f fixture, key string, root, dflt bool) []assetAt {
	var out []assetAt
	if _, ok := f.merged.Get(key); ok && root {
		out = append(out, assetAt{prov.KeyPath(key), nil})
	}
	if d, ok := f.merged.Get("default"); ok && dflt && d.Kind() == tree.KindMap {
		if _, ok := d.Get(key); ok {
			out = append(out, assetAt{prov.KeyPath("default", key), []string{"default"}})
		}
	}
	for k, job := range f.merged.Map().All() {
		name := tree.KeyString(k)
		if rootKeywords[name] || name == "default" || strings.HasPrefix(name, ".") || job.Kind() != tree.KindMap {
			continue
		}
		if _, ok := job.Get(key); ok {
			out = append(out, assetAt{prov.KeyPath(name, key), []string{"jobs", name}})
		}
	}
	return out
}

// compareComposed compares v with GitLab's composed value of the job's
// keyword, when GitLab recorded one.
func compareComposed(t *testing.T, f fixture, job, key string, v *tree.Node) {
	t.Helper()
	jobs, ok := f.exp.Composed.Get("jobs")
	if !ok {
		return
	}
	j, ok := jobs.Get(job)
	if !ok {
		return
	}
	want, ok := j.Get(key)
	if !ok {
		return
	}
	b, err := render.MergedJSON(v)
	if err != nil {
		t.Errorf("%s:%s: render: %v", job, key, err)
		return
	}
	got, err := compat.ParseValue(b)
	if err != nil {
		t.Errorf("%s:%s: %v", job, key, err)
		return
	}
	if d := compat.Diff(want, got); d != "" {
		t.Errorf("jobs:%s:%s value: %s", job, key, d)
	}
}

// repeated reports whether want is got repeated k >= 1 times (or both empty):
// a node held through inheritance reports its messages once per holder.
func repeated(want, got []string) bool {
	if len(got) == 0 {
		return len(want) == 0
	}
	if len(want) == 0 || len(want)%len(got) != 0 {
		return false
	}
	for i, w := range want {
		if w != got[i%len(got)] {
			return false
		}
	}
	return true
}

func subset(got, want []string) bool {
	have := map[string]bool{}
	for _, w := range want {
		have[w] = true
	}
	for _, g := range got {
		if !have[g] {
			return false
		}
	}
	return true
}

// mergeOrdered returns the messages of all that are in a or b, in all's order.
func mergeOrdered(all, a, b []string) []string {
	in := map[string]bool{}
	for _, s := range append(append([]string(nil), a...), b...) {
		in[s] = true
	}
	var out []string
	for _, s := range all {
		if in[s] {
			out = append(out, s)
		}
	}
	return out
}

func warningsAt(ws []string, loc string) []string {
	var out []string
	for _, w := range ws {
		if strings.HasPrefix(w, loc+" ") || strings.HasPrefix(w, loc+":") {
			out = append(out, w)
		}
	}
	return out
}

// TestAssetShorthands checks that the string forms compose to the same
// typed view as the mapping forms, with normalize and inject derivations.
func TestAssetShorthands(t *testing.T) {
	run := func(def *entry.Def, key, src string) *entry.Result {
		t.Helper()
		doc, diags := yamlx.LoadDocument([]byte("v: "+src), yamlx.Options{})
		if doc == nil {
			t.Fatalf("yaml %q: %v", src, diags)
		}
		v, _ := doc.Get("v")
		res := entry.Run(def, v, entry.Options{Ancestors: []string{"jobs", "a"}, Key: key, Path: prov.KeyPath("v")})
		if len(res.Errors) > 0 || !res.Complete() {
			t.Fatalf("%s: errors %v, tools %v", src, res.Messages(), res.Tools)
		}
		checkComposed(t, res.Value())
		return res
	}
	for _, c := range []struct {
		def         *entry.Def
		key         string
		short, long string
	}{
		{keyword.Image, "image", "alpine", "{name: alpine}"},
		{keyword.Services, "services", "[s, t]", "[{name: s}, {name: t}]"},
		{keyword.Environment, "environment", "prod", "{name: prod, action: start}"},
	} {
		s, m := run(c.def, c.key, c.short).Value(), run(c.def, c.key, c.long).Value()
		if !reflect.DeepEqual(tree.Erase(s), tree.Erase(m)) {
			t.Errorf("%s: %v and %v differ", c.key, tree.Erase(s), tree.Erase(m))
		}
	}
	img := run(keyword.Image, "image", "alpine").Value()
	if img.Derivation().Op() != prov.OpNormalize {
		t.Errorf("image shorthand derivation %v, want normalize", img.Derivation())
	}
	env, _ := run(keyword.Environment, "environment", "prod").Value().Get("action")
	if env.Derivation().Op() != prov.OpInject {
		t.Errorf("environment action derivation %v, want inject", env.Derivation())
	}
	cache := run(keyword.Caches, "cache", "{paths: [p], policy: nopushx}").Value()
	want := []any{tree.ErasedMap{
		{Key: tree.Symbol("paths"), Value: []any{"p"}},
		{Key: tree.Symbol("key"), Value: "default"},
		{Key: tree.Symbol("unprotect"), Value: false},
		{Key: tree.Symbol("policy"), Value: "nopushx"},
		{Key: tree.Symbol("when"), Value: "on_success"},
		{Key: tree.Symbol("fallback_keys"), Value: []any{}},
	}}
	if got := tree.Erase(cache); !reflect.DeepEqual(got, want) {
		t.Errorf("cache value %v, want %v", got, want)
	}
	if w, _ := cache.Item(0).Get("when"); w.Derivation().Op() != prov.OpInject {
		t.Errorf("cache when derivation %v, want inject", w.Derivation())
	}
}
