package entry_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Stand-ins for the GitLab classes the framework scenarios need: each keeps
// only what the scenarios exercise (shape, validations, children,
// inheritance), declared the way the keyword packages declare the real ones.
// The expected messages were recorded from GitLab 19.7.0 with the real
// classes, on the same YAML.

func isMap(c *tree.Node) bool { return c != nil && c.Kind() == tree.KindMap }
func isSeq(c *tree.Node) bool { return c != nil && c.Kind() == tree.KindSeq }
func isInt(c *tree.Node) bool { return c != nil && c.Kind() == tree.KindInt }
func hasKey(c *tree.Node, k string) bool {
	if !isMap(c) {
		return false
	}
	_, ok := c.Get(k)
	return ok
}

var (
	tTimeout = &entry.Def{Name: "Timeout", Validations: []entry.Validation{
		entry.Validates("config", entry.Duration(entry.DurationOpts{Limit: "1 month"})),
	}}

	tImage = &entry.Def{
		Name: "Image",
		Validations: []entry.Validation{
			entry.Validates("config", entry.HashOrString()),
			entry.Validates("config", entry.AllowedKeys("name", "entrypoint")),
			entry.Validates("name", entry.Type(entry.ClassString), entry.Presence()),
		},
		Attrs: map[string]func(n *entry.Node) *tree.Node{"name": func(n *entry.Node) *tree.Node {
			if c := n.Config(); c.Kind() == tree.KindStr {
				return c
			}
			return n.Attr("name")
		}},
		Value: func(n *entry.Node) *tree.Node {
			c := n.Config()
			if c.Kind() != tree.KindStr {
				return c
			}
			b := tree.NewMapBuilder(1)
			b.Set(entry.SymKey("name"), c)
			return b.Node(n.Normalized(c))
		},
	}

	tPolicy = &entry.Def{
		Name: "Policy",
		Strategies: []entry.Strategy{
			{Def: &entry.Def{Name: "RefsPolicy", Validations: []entry.Validation{entry.Validates("config", entry.ArrayOfStringsOrRegexps())}}, If: isSeq},
			{Def: &entry.Def{Name: "ComplexPolicy", Kind: entry.Configurable}, If: isMap},
		},
		Unknown: &entry.Def{Name: "UnknownStrategy", Errors: func(n *entry.Node) []string {
			return []string{n.Location() + " has to be either an array of conditions or a hash"}
		}},
	}

	tRetry = &entry.Def{
		Name: "Retry",
		Strategies: []entry.Strategy{
			{Def: &entry.Def{Name: "SimpleRetry", Validations: []entry.Validation{entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2)))}}, If: isInt},
			{Def: &entry.Def{Name: "FullRetry", Kind: entry.Configurable}, If: isMap},
		},
		Unknown: &entry.Def{
			Name:     "UnknownStrategy",
			Location: func(*entry.Node) string { return "retry config" },
			Errors:   func(n *entry.Node) []string { return []string{n.Location() + " has to be either an integer or a hash"} },
		},
	}

	tRule = &entry.Def{Name: "Rule", Kind: entry.Configurable, Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("if", "when")),
		entry.Validates("when", entry.AllowedValues("on_success", "on_failure", "always", "never", "manual", "delayed")).AllowNil(),
		entry.Validates("if", entry.Expression()).AllowNil(),
	}}

	tRules = &entry.Def{
		Name: "Rules", Kind: entry.ComposableArray,
		Validations: []entry.Validation{entry.Validates("config", entry.Presence()), entry.Validates("config", entry.Type(entry.ClassArray))},
		Composable:  func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return tRule },
	}

	tCache = &entry.Def{Name: "Cache", Kind: entry.Configurable, Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys("key", "paths")),
	}}

	tCaches = &entry.Def{
		Name: "Caches", Kind: entry.ComposableArray,
		Init: func(n *entry.Node) { n.SetKey(nil) },
		Validations: []entry.Validation{entry.Validate(func(v *entry.V) {
			c := v.Config()
			if !isMap(c) && !isSeq(c) {
				v.Add("config", "can only be a Hash or an Array")
			}
			if limit := v.Node().Profile().MaxCachesPerJob; isSeq(c) && c.Len() > limit {
				v.Add("config", fmt.Sprintf("no more than %d caches can be created", limit))
			}
		})},
		Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return tCache },
	}

	tJob = &entry.Def{
		Name: "Job", Kind: entry.Configurable,
		Validations: []entry.Validation{
			entry.Validates("config", entry.AllowedKeys("script", "stage", "timeout", "only", "retry", "rules", "cache", "image", "coverage", "allow_failure", "dependencies")),
			entry.Validates("allow_failure", entry.HashOrBoolean()).AllowNil(),
			entry.Validates("dependencies", entry.Skip("needs", "`dependencies` against `needs`")),
			entry.Validate(func(v *entry.V) { v.Node().Set("sawImage", v.Defined("image")) }).On(entry.Composed),
		},
		Children: []entry.Child{
			{Key: "stage", Def: keyword.Stage},
			{Key: "timeout", Def: tTimeout},
			{Key: "only", Def: tPolicy},
			{Key: "retry", Def: tRetry},
			{Key: "rules", Def: tRules},
			{Key: "cache", Def: tCaches},
			{Key: "image", Def: tImage, Inherit: true},
			{Key: "coverage", Def: entry.Unsupported("coverage")},
		},
		Inherit: func(_, deps *entry.Node, key string, current *entry.Node) (*entry.Node, prov.Span) {
			if current.Specified() {
				return nil, prov.Span{}
			}
			return deps.Child("default").Child(key), prov.Span{}
		},
		After: func(n, deps *entry.Node) {
			rules := n.ChildValue("rules")
			if deps.Defined("workflow") || !isSeq(rules) || rules.Len() == 0 {
				return
			}
			last := rules.ItemSlice()[rules.Len()-1]
			if w, _ := last.Get("when"); isMap(last) && last.Len() == 1 && w != nil && tree.KeyString(w) != "never" {
				n.AddWarning("may allow multiple pipelines to run for a single action due to `rules:when` clause with no `workflow:rules` - read more: https://docs.gitlab.com/ee/ci/jobs/job_troubleshooting.html#warning-job-may-allow-multiple-pipelines-to-run-for-a-single-action")
			}
		},
	}

	tBridge = &entry.Def{
		Name: "Bridge", Kind: entry.Configurable,
		Validations: []entry.Validation{
			entry.Validates("config", entry.AllowedKeys("trigger", "needs", "stage")),
			entry.Validate(func(v *entry.V) {
				if !v.Defined("trigger") && v.Attr("needs") == nil {
					v.Add("config", "should contain either a trigger or a needs:pipeline")
				}
			}).On(entry.Composed),
		},
		Children: []entry.Child{
			{Key: "trigger", Def: &entry.Def{Name: "Trigger", Validations: []entry.Validation{entry.Validates("config", entry.HashOrString())}}},
			{Key: "stage", Def: keyword.Stage},
		},
	}

	tJobs = &entry.Def{
		Name: "Jobs", Kind: entry.ComposableHash,
		Validations: []entry.Validation{
			entry.Validates("config", entry.Type(entry.ClassHash)),
			entry.Validate(func(v *entry.V) {
				visible := false
				for _, e := range v.Config().Map().Entries() {
					if jobType(e.Value) == nil {
						v.Add("base", tree.KeyString(e.Key)+" config should implement the script:, run:, or trigger: keyword")
					} else {
						visible = true
					}
				}
				if !visible {
					v.Add("config", "should contain at least one visible job")
				}
			}),
		},
		Composable: func(_ *entry.Node, _, value *tree.Node) *entry.Def { return jobType(value) },
	}

	tDefault = &entry.Def{
		Name: "Default", Kind: entry.Configurable,
		Validations: []entry.Validation{entry.Validates("config", entry.AllowedKeys("image"))},
		Children:    []entry.Child{{Key: "image", Def: tImage, Inherit: true}},
		Inherit: func(n, deps *entry.Node, key string, current *entry.Node) (*entry.Node, prov.Span) {
			top := deps.Child(key)
			if top.Specified() && current.Specified() {
				n.Raise(key + " is defined in top-level and `default:` entry")
			}
			if current.Specified() {
				return nil, prov.Span{}
			}
			return top, prov.Span{}
		},
	}

	tWorkflow = &entry.Def{Name: "Workflow", Kind: entry.Configurable, Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys("rules", "name")),
	}}

	rootReserved = []string{"default", "image", "workflow"}

	tRoot = &entry.Def{
		Name: "Root", Kind: entry.Configurable,
		Children: []entry.Child{
			{Key: "default", Def: tDefault, Reserved: true},
			{Key: "image", Def: tImage, Reserved: true},
			{Key: "workflow", Def: tWorkflow, Reserved: true},
		},
		// Root#compose_jobs!: the jobs entry, built from the other keys, last.
		Compose: func(n, _ *entry.Node) {
			b := n.Config().Map().Builder()
			for _, k := range rootReserved {
				b.Delete(entry.SymKey(k))
			}
			n.Create(entry.Spec{Def: tJobs, Value: b.Node(n.Normalized(n.Config())), Key: entry.SymKey("jobs"), Path: n.Path()})
		},
	}
)

func jobType(c *tree.Node) *entry.Def {
	switch {
	case hasKey(c, "script"):
		return tJob
	case hasKey(c, "trigger"):
		return tBridge
	}
	return nil
}

func runRoot(t *testing.T, src string, prof gitlabversion.Profile) *entry.Result {
	t.Helper()
	return entry.Run(tRoot, loadYAML(t, src), entry.Options{Profile: prof})
}

const multiplePipelines = " may allow multiple pipelines to run for a single action due to `rules:when` clause with no `workflow:rules` - read more: https://docs.gitlab.com/ee/ci/jobs/job_troubleshooting.html#warning-job-may-allow-multiple-pipelines-to-run-for-a-single-action"

// TestFrameworkAgainstGitLab checks gating, order, location, case, strategies,
// inheritance and warnings, with both values of the feature flag that skips
// the redundant :composed pass.
func TestFrameworkAgainstGitLab(t *testing.T) {
	imageErrs := []string{"default:image config should be a hash or a string", "default:image name should be a string", "default:image name can't be blank"}
	cases := []struct {
		name, yaml       string
		errors, warnings []string
	}{
		{"unclassifiable job hides the others", "a: {stage: x}\nb: {script: x, foo: 1}",
			[]string{"jobs a config should implement the script:, run:, or trigger: keyword"}, nil},
		{"bad key hides children", "a: {script: x, foo: 1, stage: 1}",
			[]string{"jobs:a config contains unknown keys: foo"}, nil},
		{"lowercased job and attribute", "RSpec: {script: x, allow_failure: 1}",
			[]string{"jobs:rspec allow failure should be a hash or a boolean value"}, nil},
		{"spaces in an unclassifiable job", "'My Job': {stage: build}\nb: {script: x}",
			[]string{"jobs my_job config should implement the script:, run:, or trigger: keyword"}, nil},
		{"message outside the validator", "RSpec: {script: x, only: 1}",
			[]string{"jobs:RSpec:only has to be either an array of conditions or a hash"}, nil},
		{"rule location", "a: {script: x, rules: [{when: always}, {when: bogus}]}",
			[]string{"jobs:a:rules:rule when unknown value: bogus"}, nil},
		{"caches location", "a: {script: x, cache: [{key: a}, {key: b}, {key: c}, {key: d}, {key: e}]}",
			[]string{"jobs:a:caches config no more than 4 caches can be created"}, nil},
		{"cache item location", "a: {script: x, cache: [{key: a}, {key: b}, 1]}",
			[]string{"jobs:a:cache config should be a hash", "jobs:a:cache config should be a hash"}, nil},
		{"duplicated type check", "workflow: []\na: {script: x}",
			[]string{"workflow config should be a hash", "workflow config should be a hash"}, nil},
		{"declaration order", "a: {script: x, timeout: 1, stage: 1}",
			[]string{"jobs:a:stage config should be a string", "jobs:a:timeout config should be a duration", "jobs:a:timeout config should not exceed the limit"}, nil},
		{"unknown strategy location", "a: {script: x, retry: '2'}",
			[]string{"retry config has to be either an integer or a hash"}, nil},
		{"invalid bridge runs its composed check", "b: {trigger: other/project, foo: 1}",
			[]string{"jobs:b config contains unknown keys: foo", "jobs:b config should contain either a trigger or a needs:pipeline"}, nil},
		{"inherited errors repeat per holder", "default: {image: 1}\na: {script: x}\nb: {script: x, image: alpine}\nc: {script: x}",
			slices.Concat(imageErrs, imageErrs, imageErrs), nil},
		{"inherited invalid node", "default: {image: {name: x, foo: 1}}\na: {script: x}",
			[]string{"default:image config contains unknown keys: foo", "default:image config contains unknown keys: foo"}, nil},
		{"inherit error", "default: {image: alpine}\nimage: alpine\na: {script: x}",
			[]string{"image is defined in top-level and `default:` entry"}, nil},
		{"warnings", "a: {script: x, rules: [{when: always}]}\nb: {script: x, rules: [{when: always}]}",
			nil, []string{"jobs:a" + multiplePipelines, "jobs:b" + multiplePipelines}},
		{"warnings keep their case", "RSpec: {script: x, rules: [{when: always}]}",
			nil, []string{"jobs:RSpec" + multiplePipelines}},
		{"null stage", "a: {script: x, stage: null}", nil, nil},
	}
	for _, skip := range []bool{false, true} {
		prof := gitlabversion.DefaultProfile().WithFeatureFlag("ci_config_skip_unneeded_composed_validation", skip)
		for _, c := range cases {
			res := runRoot(t, c.yaml, prof)
			if got := res.Messages(); !slices.Equal(got, c.errors) && len(got)+len(c.errors) > 0 {
				t.Errorf("%s (skip %v): errors\n got %q\nwant %q", c.name, skip, got, c.errors)
			}
			if got := res.WarningMessages(); !slices.Equal(got, c.warnings) && len(got)+len(c.warnings) > 0 {
				t.Errorf("%s (skip %v): warnings\n got %q\nwant %q", c.name, skip, got, c.warnings)
			}
			for _, d := range res.Diagnostics() {
				if !d.Certain || d.Code.Mnemonic() != "KEY" {
					t.Errorf("%s: %s certain=%v: want a certain KEY diagnostic", c.name, d.Message, d.Certain)
				}
			}
			if v := res.Value(); v != nil {
				checkDerivations(t, c.name, v)
			}
		}
	}
}

func TestInheritErrorIsTheOnlyError(t *testing.T) {
	res := runRoot(t, "default: {image: alpine}\nimage: alpine\na: {script: x, stage: 1}", gitlabversion.DefaultProfile())
	if !res.Raised || len(res.Errors) != 1 || res.Errors[0].Code != diag.KEYInheritConflict || len(res.Warnings) != 0 {
		t.Fatalf("got raised=%v %v", res.Raised, res.Diagnostics())
	}
}

func TestCacheLimitSetting(t *testing.T) {
	prof, err := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingCIMaxCachesPerJob, "2")
	if err != nil {
		t.Fatal(err)
	}
	res := runRoot(t, "a: {script: x, cache: [{key: a}, {key: b}, {key: c}]}", prof)
	if want := []string{"jobs:a:caches config no more than 2 caches can be created"}; !slices.Equal(res.Messages(), want) {
		t.Fatalf("got %q, want %q", res.Messages(), want)
	}
}

// job returns the composed node of job name.
func job(t *testing.T, res *entry.Result, name string) *entry.Node {
	t.Helper()
	j := res.Root.Child("jobs").Child(name)
	if j == nil {
		t.Fatalf("no job %s", name)
	}
	return j
}

func TestValues(t *testing.T) {
	prof := gitlabversion.DefaultProfile()

	t.Run("null stage", func(t *testing.T) {
		a := job(t, runRoot(t, "a: {script: x, stage: null}", prof), "a")
		if a.Defined("stage") || tree.KeyString(a.ChildValue("stage")) != "test" {
			t.Fatalf("stage defined=%v value=%v", a.Defined("stage"), a.ChildValue("stage"))
		}
		if _, ok := a.Value().Get("stage"); ok {
			t.Fatal("an unspecified stage is in the job's value")
		}
	})

	t.Run("invalid jobs read as nil", func(t *testing.T) {
		res := runRoot(t, "a: {script: x, foo: 1}\nb: {script: x}", prof)
		if res.Root.ChildValue("jobs") != nil {
			t.Fatal("the value of an invalid jobs entry was read")
		}
		if runRoot(t, "a: {script: x}", prof).Root.ChildValue("jobs") == nil {
			t.Fatal("valid jobs read as nil")
		}
	})

	t.Run("image shorthand", func(t *testing.T) {
		res := runRoot(t, "a: {script: x, image: alpine}", prof)
		img := job(t, res, "a").ChildValue("image")
		name, _ := img.Get("name")
		d := img.Derivation()
		if tree.KeyString(name) != "alpine" || d.Op() != prov.OpNormalize || len(d.Inputs()) != 1 || d.Inputs()[0] != name.Derivation() {
			t.Fatalf("image %v derivation %v", tree.Erase(img), d)
		}
		checkDerivations(t, "image", res.Value())
	})

	t.Run("inherited value", func(t *testing.T) {
		res := runRoot(t, "default: {image: alpine}\na: {script: x}\nb: {script: x, image: {name: y}}", prof)
		a, b := job(t, res, "a"), job(t, res, "b")
		img, _ := a.Value().Get("image")
		if d := img.Derivation(); d.Op() != prov.OpDefault || d.Inputs()[0].Op() != prov.OpNormalize {
			t.Fatalf("inherited image derivation %v", d)
		}
		own, _ := b.Value().Get("image")
		if cfg, _ := b.Config().Get("image"); own != cfg {
			t.Fatal("an image written in the job is not the tree's node")
		}
		checkDerivations(t, "inherited", res.Value())
	})

	t.Run("composed checks do not see inherited entries", func(t *testing.T) {
		a := job(t, runRoot(t, "default: {image: alpine}\na: {script: x}", prof), "a")
		if saw, _ := a.Get("sawImage").(bool); saw || !a.Defined("image") {
			t.Fatalf("composed check saw image=%v, inherited=%v", saw, a.Defined("image"))
		}
	})
}

func TestToolDiagnostics(t *testing.T) {
	prof := gitlabversion.DefaultProfile()

	t.Run("unsupported keyword", func(t *testing.T) {
		res := runRoot(t, "a: {script: x, coverage: '/\\d+%/', stage: 1}", prof)
		if res.Complete() || len(res.Tools) != 1 || !strings.Contains(res.Tools[0].Message, "coverage") {
			t.Fatalf("tools %v", res.Tools)
		}
		if len(res.Errors) != 1 || res.Errors[0].Message != "jobs:a:stage config should be a string" || !res.Errors[0].Certain {
			t.Fatalf("errors %v", res.Errors)
		}
		if _, ok := job(t, res, "a").Value().Get("coverage"); ok {
			t.Fatal("an unsupported keyword is in the composed value")
		}
	})

	t.Run("rule condition", func(t *testing.T) {
		res := runRoot(t, "a: {script: x, rules: [{if: '$CI_COMMIT_BRANCH == \"main\"'}, {if: '$A =='}]}", prof)
		if !res.Complete() || !slices.Equal(res.Messages(), []string{"jobs:a:rules:rule if invalid expression syntax"}) {
			t.Fatalf("tools %v errors %v", res.Tools, res.Errors)
		}
		// Ruby raises NoMethodError on a regexp compared with a string.
		res = runRoot(t, "a: {script: x, rules: [{if: '/a/ == \"a\"'}]}", prof)
		if res.Complete() || len(res.Tools) != 1 || !strings.Contains(res.Tools[0].Message, "CI expression construct") || len(res.Errors) != 0 {
			t.Fatalf("tools %v errors %v", res.Tools, res.Errors)
		}
	})

	t.Run("skipped check in the job's own validation", func(t *testing.T) {
		res := runRoot(t, "workflow: []\na: {script: x, dependencies: [b], cache: [1]}\nb: {script: x}", prof)
		if len(res.Tools) != 1 || !strings.Contains(res.Tools[0].Message, "jobs:a dependencies") {
			t.Fatalf("tools %v", res.Tools)
		}
		want := []string{"workflow config should be a hash", "workflow config should be a hash", "jobs:a:cache config should be a hash", "jobs:a:cache config should be a hash"}
		if !slices.Equal(res.Messages(), want) {
			t.Fatalf("got %q", res.Messages())
		}
		for i, d := range res.Errors {
			if d.Certain != (i < 2) {
				t.Errorf("%s: certain=%v", d.Message, d.Certain)
			}
		}
	})
}

// checkDerivations checks every node of a composed value.
func checkDerivations(t *testing.T, name string, v *tree.Node) {
	t.Helper()
	tree.Walk(v, func(_ prov.Path, n *tree.Node) bool {
		if err := n.Derivation().Check(); err != nil {
			t.Errorf("%s: %v: %v", name, tree.Erase(n), err)
		}
		return true
	})
}
