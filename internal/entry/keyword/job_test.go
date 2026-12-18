package keyword_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// jobPrefixes are the case families of the job-level keywords.
var jobPrefixes = []string{"job", "script", "when", "allow-failure", "tags", "timeout", "retry",
	"interruptible", "needs", "rules", "only-except"}

// jobKnownDifferences are cases whose recording the tool cannot match yet,
// with the reason.
var jobKnownDifferences = map[string]string{}

// classify is Jobs.find_type for the classes of this package: Hidden is
// another bead's, so a hidden name or a non-matching job gives nil.
func classify(name, config *tree.Node) *entry.Def {
	switch {
	case keyword.JobMatching(name, config):
		return keyword.Job
	case keyword.BridgeMatching(name, config):
		return keyword.Bridge
	}
	return nil
}

// runJob runs def on the job name of the merged configuration, as Jobs
// creates it: below `jobs`, with metadata name.
func (f fixture) runJob(def *entry.Def, key, config *tree.Node) *entry.Result {
	name := tree.KeyString(key)
	return entry.Run(def, config, entry.Options{Profile: f.profile, Ancestors: []string{"jobs"}, Key: name,
		Path: prov.KeyPath(name), Metadata: map[string]any{"name": key}})
}

// rootDependent says why a case cannot be checked one job at a time: its
// jobs inherit from `default:` or the legacy globals, or read workflow:rules,
// or GitLab never composed its jobs (Root or Jobs invalid, or an earlier
// stage failed). TestWholeConfigurationAgainstGitLab checks those cases whole.
func rootDependent(f fixture) string {
	for _, k := range []string{"default", "workflow", "image", "services", "cache", "before_script", "after_script"} {
		if _, ok := f.merged.Get(k); ok {
			return "root " + k + ": needs Root"
		}
	}
	for _, e := range f.exp.Errors {
		if !strings.HasPrefix(e, "jobs:") && !strings.HasPrefix(e, "retry ") && !strings.Contains(e, ": undefined need: ") {
			return "jobs not composed: " + e
		}
	}
	return ""
}

// errorsOfJob are GitLab's messages about job name: located below
// jobs:<name>, and retry's (located at "retry") when the job has retry.
func errorsOfJob(all []string, name string, hasRetry, lower bool) []string {
	loc := "jobs:" + name
	if lower {
		loc = strings.ToLower(loc)
	}
	var out []string
	for _, e := range all {
		if strings.HasPrefix(e, loc+" ") || strings.HasPrefix(e, loc+":") || (hasRetry && strings.HasPrefix(e, "retry ")) {
			out = append(out, e)
		}
	}
	return out
}

// TestJobsAgainstGitLab runs Job or Bridge on every job of the job-level
// keyword cases: when the tool checks everything, the errors and warnings
// must be GitLab's, in order, and the composed job GitLab's.
func TestJobsAgainstGitLab(t *testing.T) {
	var checked, incomplete, skipped, withErrors, withWarnings, composed int
	tools := map[string]int{}
	for _, p := range jobPrefixes {
		for _, name := range fixtureNames(t, p+"-*") {
			f, err := tryLoadFixture(name)
			if errors.Is(err, errStages) {
				skipped++ // GitLab stopped before the entry stage too
				continue
			}
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if why := rootDependent(f); why != "" {
				skipped++
				continue
			}
			for k, cfg := range f.merged.Map().All() {
				jobName := tree.KeyString(k)
				def := classify(k, cfg)
				if rootKeywords[jobName] || def == nil {
					continue
				}
				res := f.runJob(def, k, cfg)
				hasRetry := cfg.Map() != nil && has(cfg, "retry")
				want := errorsOfJob(f.exp.Errors, jobName, hasRetry, true)
				wantW := errorsOfJob(f.exp.Warnings, jobName, hasRetry, false)
				if !res.Complete() {
					incomplete++
					for _, d := range res.Tools {
						tools[d.Feature]++
					}
					continue
				}
				checked++
				if why, ok := jobKnownDifferences[name]; ok {
					t.Logf("%s: known difference: %s", name, why)
					continue
				}
				if len(want) > 0 {
					withErrors++
				}
				if len(wantW) > 0 {
					withWarnings++
				}
				if got := res.Messages(); !equalStrings(got, want) {
					t.Errorf("%s %s: errors\n got  %q\n want %q", name, jobName, got, want)
				}
				if got := res.WarningMessages(); !equalStrings(got, wantW) {
					t.Errorf("%s %s: warnings\n got  %q\n want %q", name, jobName, got, wantW)
				}
				if len(f.exp.Errors) > 0 || f.exp.Composed.Kind != compat.Object {
					continue
				}
				jobs, _ := f.exp.Composed.Get("jobs")
				exp, ok := jobs.Get(jobName)
				if !ok {
					continue
				}
				composed++
				if d := compat.Diff(exp, toValue(res.Value())); d != "" {
					t.Errorf("%s %s: composed %s", name, jobName, d)
				}
				checkComposed(t, res.Value())
			}
		}
	}
	t.Logf("jobs checked %d (%d with errors, %d with warnings, %d composed values), incomplete %d (TOOL %v), cases skipped %d",
		checked, withErrors, withWarnings, composed, incomplete, tools, skipped)
	if checked < 100 {
		t.Errorf("only %d jobs checked", checked)
	}
}

// TestJobClassification checks Job versus Bridge on every recorded case
// GitLab composed: a composed job with `script` or `run` is a Job.
func TestJobClassification(t *testing.T) {
	n := 0
	for _, name := range fixtureNames(t, "*") {
		f, err := tryLoadFixture(name)
		if err != nil || f.exp.Composed.Kind != compat.Object {
			continue
		}
		jobs, _ := f.exp.Composed.Get("jobs")
		for _, m := range jobs.Members {
			_, script := m.Value.Get("script")
			_, run := m.Value.Get("run")
			var key, cfg *tree.Node
			for k, v := range f.merged.Map().All() {
				if tree.KeyString(k) == m.Key {
					key, cfg = k, v
				}
			}
			if key == nil {
				continue // a job GitLab composed from a non-String key
			}
			want := keyword.Bridge
			if script || run {
				want = keyword.Job
			}
			if got := classify(key, cfg); got != want {
				t.Errorf("%s %s: classified %v, GitLab %s", name, m.Key, got, want.Name)
			}
			n++
		}
	}
	t.Logf("%d composed jobs classified", n)
}

func has(m *tree.Node, key string) bool { _, ok := m.Get(key); return ok }

// toValue is the oracle's JSON form of a composed value.
func toValue(n *tree.Node) compat.Value {
	if n == nil {
		return compat.Value{}
	}
	switch n.Kind() {
	case tree.KindNull:
		return compat.Value{}
	case tree.KindBool:
		b, _ := n.Bool()
		return compat.NewBool(b)
	case tree.KindInt:
		if n.IsBig() {
			return compat.NewBigInt(tree.KeyString(n))
		}
		return compat.NewNumber(tree.KeyString(n))
	case tree.KindFloat:
		return compat.NewNumber(tree.KeyString(n))
	case tree.KindSym:
		s, _ := n.Sym()
		return compat.NewSym(s)
	case tree.KindSeq:
		items := []compat.Value{}
		for _, it := range n.Items() {
			items = append(items, toValue(it))
		}
		return compat.NewArray(items...)
	case tree.KindMap:
		var ms []compat.Member
		for k, v := range n.Map().All() {
			ms = append(ms, compat.Member{Key: tree.KeyString(k), Value: toValue(v)})
		}
		return compat.NewObject(ms...)
	}
	s, _ := n.Text()
	return compat.NewString(s)
}

var errStages = errors.New("stages 1-5 failed")

// tryLoadFixture is loadFixture returning an error instead of failing.
func tryLoadFixture(name string) (fixture, error) { return tryLoadCase("keywords", name) }

// tryLoadCase loads testdata/compat/<area>/<name>.txtar and runs stages 1-5.
func tryLoadCase(area, name string) (fixture, error) {
	o, err := compat.DefaultOptions()
	if err != nil {
		return fixture{}, err
	}
	pinText, err := os.ReadFile(o.PinFile)
	if err != nil {
		return fixture{}, err
	}
	pin, err := compat.ParsePin(string(pinText))
	if err != nil {
		return fixture{}, err
	}
	c, err := compat.LoadCase(o.Root, filepath.Join(o.Root, area, name+".txtar"), pin)
	if err != nil {
		return fixture{}, err
	}
	if c.Expected == nil {
		return fixture{}, errors.New("no recording")
	}
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	prof := gitlabversion.DefaultProfile()
	for k, v := range c.Settings {
		if prof, err = prof.WithSetting(k, v); err != nil {
			return fixture{}, err
		}
	}
	for k, v := range c.FeatureFlags {
		prof = prof.WithFeatureFlag(k, v == "true")
	}
	mode, err := include.ParseMode(c.Mode)
	if err != nil {
		return fixture{}, err
	}
	res := engine.Run(context.Background(), engine.Options{Entry: c.Entry, Mode: mode, Resolver: fs, Profile: prof})
	if res.Merged() == nil {
		return fixture{}, errStages
	}
	return fixture{name: name, merged: res.Merged(), exp: c.Expected, profile: prof}, nil
}
