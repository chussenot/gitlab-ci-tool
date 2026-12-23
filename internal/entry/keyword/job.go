// Upstream: lib/gitlab/ci/config/entry/job.rb

package keyword

import (
	"errors"
	"math/big"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/inputs"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/duration"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const jobUpstream = "lib/gitlab/ci/config/entry/job.rb"

// jobAllowedWhen is Job::ALLOWED_WHEN.
var jobAllowedWhen = []string{"on_success", "on_failure", "always", "manual", "delayed"}

// jobAllowedKeys is Job.allowed_keys (ALLOWED_KEYS) + PROCESSABLE_ALLOWED_KEYS.
// dast_configuration, identity and secrets are the EE keys: each is accepted
// in a recorded fixture (ee-dast-both-profiles, kw-identity-invalid,
// secrets-vault-valid), and the oracle runs EE.
var jobAllowedKeys = append([]string{"tags", "script", "image", "services", "start_in", "artifacts",
	"cache", "dependencies", "before_script", "after_script", "hooks",
	"coverage", "retry", "parallel", "timeout", "inputs",
	"release", "id_tokens", "publish", "pages", "manual_confirmation", "run",
	"dast_configuration", "identity", "secrets"}, processableAllowedKeys...)

// JobMatching is Job.matching?: a Hash under a name that does not start
// with "." and has `script` or `run`.
func JobMatching(name, config *tree.Node) bool {
	return matching(name, config) && (has(config, "script") || has(config, "run"))
}

func delayed(n *entry.Node) bool { return strEq(n.Attr("when"), "delayed") }

// Job is Entry::Job (with EE's keys), a job that runs a script. Keywords of
// later slices are reported, not checked.
var Job = &entry.Def{
	Name:     "Job",
	Upstream: jobUpstream,
	Kind:     entry.Configurable,
	Attrs:    processableAttrs,
	Validations: append(processableValidations(),
		entry.Validates("config", entry.AllowedKeys(jobAllowedKeys...)),
		entry.Validates("config", entry.MutuallyExclusiveKeys("script", "run")),
		entry.Validates("config", entry.MutuallyExclusiveKeys("before_script", "run")),
		entry.Validates("config", entry.MutuallyExclusiveKeys("after_script", "run")),
		entry.Validates("script", entry.Presence()).If(func(n *entry.Node) bool {
			return isKind(n.Config(), tree.KindMap) && !n.Has("run")
		}),
		entry.Validates("when", entry.Type(entry.ClassString),
			entry.Inclusion(jobAllowedWhen...).WithMessage("should be one of: "+strings.Join(jobAllowedWhen, ", "))).AllowNil(),
		entry.Validates("dependencies", entry.ArrayOfStrings()).AllowNil(),
		entry.Validates("allow_failure", entry.HashOrBoolean()).AllowNil(),
		entry.Validates("manual_confirmation", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("run", entry.JSONSchema("keyword.schema", "ci_job_definition_run_steps", 0)).AllowNil(),
		entry.Validates("start_in", entry.Duration(entry.DurationOpts{Limit: "1 week"})).If(delayed),
		entry.Validates("start_in", entry.Absence()).If(func(n *entry.Node) bool { return n.Has("rules") || !delayed(n) }),
		entry.Validates("publish", entry.Absence().WithMessage("can only be used within a `pages` job")).
			Unless(func(n *entry.Node) bool { return isKind(n.Config(), tree.KindMap) && pagesJob(n) }),
		entry.Validate(jobDependenciesInNeeds).On(entry.Composed),
		entry.Validate(jobInputsBuilt).On(entry.Composed),
	),
	Children: append(processableChildren(),
		entry.Child{Key: "before_script", Def: Commands, Inherit: true},
		entry.Child{Key: "script", Def: Commands},
		entry.Child{Key: "after_script", Def: Commands, Inherit: true},
		entry.Child{Key: "hooks", Def: Hooks, Inherit: true},
		entry.Child{Key: "cache", Def: Caches, Inherit: true},
		entry.Child{Key: "image", Def: Image, Inherit: true},
		entry.Child{Key: "services", Def: Services, Inherit: true},
		entry.Child{Key: "timeout", Def: Timeout, Inherit: true},
		entry.Child{Key: "retry", Def: Retry, Inherit: true},
		entry.Child{Key: "tags", Def: Tags, Inherit: true},
		entry.Child{Key: "artifacts", Def: Artifacts, Inherit: true},
		entry.Child{Key: "needs", Def: Needs, Metadata: map[string]any{"allowed_needs": []string{"job", "cross_dependency"}}},
		entry.Child{Key: "coverage", Def: Coverage},
		entry.Child{Key: "release", Def: Release},
		entry.Child{Key: "parallel", Def: Parallel},
		entry.Child{Key: "allow_failure", Def: AllowFailure},
		entry.Child{Key: "id_tokens", Def: IDTokens, Inherit: true},
		entry.Child{Key: "publish", Def: Publish},
		entry.Child{Key: "pages", Def: Pages},
		entry.Child{Key: "inputs", Def: JobInputs},
		entry.Child{Key: "dast_configuration", Def: DastConfiguration},
		entry.Child{Key: "identity", Def: Identity},
		entry.Child{Key: "secrets", Def: Secrets},
	),
	Compose: processableCompose,
	Inherit: processableInherit,
	After:   processableAfter,
	Value:   jobValue,
}

// jobInputsBuilt is Job's `validate on: :composed` that builds the inputs:
// more than 50 are an error; otherwise Ci::Inputs::Builder checks each
// default against its type, options and regex, as it does for spec:inputs.
// What the builder cannot decide (a JSON coercion, a regular expression) stays
// a TOOL diagnostic.
func jobInputsBuilt(v *entry.V) {
	if !v.Defined("inputs") {
		return
	}
	iv := v.ChildValue("inputs")
	switch {
	case iv == nil: // inputs_value is nil (an input is invalid, as one with `rules` is): GitLab builds no inputs
	case iv.Len() > 50:
		v.Add("inputs", "has too many entries (maximum 50)")
	default:
		in, err := inputs.New(iv, nil, v.Node().Profile().RubyAtLeast("3.4"))
		if err != nil {
			feature := "inputs.types"
			var u *inputs.Unsure
			if errors.As(err, &u) {
				feature = u.Feature
				if u.Crash {
					v.Check("inputs", entry.Crash(diag.YAMLBinaryJoin, "Encoding::CompatibilityError", u.What))
					return
				}
			}
			v.Check("inputs", entry.Skip(feature, err.Error()))
			return
		}
		for _, f := range in.Errors() {
			v.Add("inputs", strings.Replace(f.Text.String(), " input:", ":", 1)) // error.sub(' input:', ':')
		}
	}
}

// jobDependenciesInNeeds is Job's first `validate on: :composed`: the
// dependencies of a job with needs must be job needs.
func jobDependenciesInNeeds(v *entry.V) {
	deps := v.Attr("dependencies")
	if entry.Blank(deps) {
		return
	}
	needs := v.ChildValue("needs")
	if entry.Blank(needs) {
		return
	}
	jobs := get(needs, "job")
	if jobs == nil && !entry.Blank(get(needs, "cross_dependency")) {
		v.Add("needs", "corresponding to dependencies must be from the same pipeline")
		return
	}
	var missing []*tree.Node
	for _, d := range seqOf(deps) {
		found := false
		for _, j := range seqOf(jobs) {
			found = found || tree.Equal(get(j, "name"), d)
		}
		if !found {
			missing = append(missing, d)
		}
	}
	if len(missing) == 0 {
		return
	}
	if s, ok := v.Join("dependencies", missing); ok {
		v.Add("dependencies", "the "+s+" should be part of needs")
	}
}

// pagesJob is Job#pages_job?.
func pagesJob(n *entry.Node) bool {
	p := n.Attr("pages")
	if !entry.Blank(p) {
		return true
	}
	name := processableAttrs["name"](n)
	return isKind(name, tree.KindSym) && toS(name) == "pages" && !isKind(p, tree.KindBool)
}

// known is the value of a child the tool computes, and whether it does:
// false for a keyword it reports as unsupported (or a placeholder).
func known(n *entry.Node, key string) (*tree.Node, bool) {
	c := n.Child(key)
	if c.Specified() && !c.Relevant() {
		return nil, false
	}
	return childValue(n, key), true
}

// definedValue is `key_defined? ? key_value : nil`.
func definedValue(n *entry.Node, key string) *tree.Node {
	if !n.Defined(key) {
		return nil
	}
	return childValue(n, key)
}

// jobValue is Job#value (and EE's): Processable's keys, then the job's,
// then compact.
func jobValue(n *entry.Node) *tree.Node {
	m := n.Normalized(n.Config())
	ignored := false
	if n.Defined("allow_failure") {
		af := n.ChildValue("allow_failure")
		ignored = isKind(af, tree.KindBool) && truthy(af)
	} else {
		ignored = manualAction(n)
	}
	var criteria *tree.Node
	if af := n.ChildValue("allow_failure"); n.Defined("allow_failure") && isKind(af, tree.KindMap) {
		criteria = af
	}
	scheduling := "stage"
	if n.Defined("needs") {
		scheduling = "dag"
	}
	var parallel *tree.Node
	if n.Has("parallel") {
		parallel = childValue(n, "parallel")
	}
	pairs := append(processableValue(n),
		kv{"before_script", childValue(n, "before_script")},
		kv{"script", childValue(n, "script")},
		kv{"image", childValue(n, "image")},
		kv{"services", childValue(n, "services")},
		kv{"cache", childValue(n, "cache")},
		kv{"tags", childValue(n, "tags")},
		kv{"when", n.Attr("when")},
		kv{"start_in", n.Attr("start_in")},
		kv{"dependencies", n.Attr("dependencies")},
		kv{"coverage", definedValue(n, "coverage")},
		kv{"retry", definedValue(n, "retry")},
		kv{"parallel", parallel},
		kv{"timeout", parsedTimeout(n)},
		kv{"artifacts", artifactsWithPagesPublishPath(n)},
		kv{"release", childValue(n, "release")},
		kv{"after_script", childValue(n, "after_script")},
		kv{"hooks", childValue(n, "hooks")},
		kv{"ignore", boolValue(ignored, n.ChildValue("allow_failure"), "ignored?", jobUpstream+":231-237")},
		kv{"allow_failure_criteria", criteria},
		kv{"needs", definedValue(n, "needs")},
		kv{"scheduling_type", entry.Inject(tree.Symbol(scheduling), "scheduling_type", jobUpstream+":210")},
		kv{"id_tokens", childValue(n, "id_tokens")},
		kv{"publish", n.Attr("publish")},
		kv{"pages", n.Attr("pages")},
		kv{"manual_confirmation", n.Attr("manual_confirmation")},
		kv{"run", n.Attr("run")},
		kv{"inputs", childValue(n, "inputs")},
		kv{"dast_configuration", childValue(n, "dast_configuration")},
		kv{"identity", childValue(n, "identity")},
		kv{"secrets", childValue(n, "secrets")},
	)
	return symMap(m, true, pairs...)
}

// boolValue is b as a node: from when it is that very boolean, else injected
// with the rule that computed it.
func boolValue(b bool, from *tree.Node, rule, upstream string) *tree.Node {
	if isKind(from, tree.KindBool) {
		if x, _ := from.Bool(); x == b {
			return from
		}
	}
	return entry.Inject(b, rule, upstream)
}

// parsedTimeout is Job#parsed_timeout: the job's own timeout in seconds; an
// inherited one only with feature flag ci_default_timeout_inheritance.
func parsedTimeout(n *entry.Node) *tree.Node {
	var src *tree.Node
	switch {
	case n.Has("timeout"):
		src = n.Attr("timeout")
	case n.Defined("timeout") && n.FeatureFlag("ci_default_timeout_inheritance"):
		src = n.Inherited("timeout", n.ChildValue("timeout"))
	default:
		return nil
	}
	d, ok, err := duration.Parse(toS(src))
	if err != nil || !ok {
		return nil
	}
	m := n.Normalized(src)
	switch {
	case d.IsFloat:
		return tree.NewFloat(d.Float, m)
	case d.Int.IsInt64():
		return tree.NewInt(d.Int.Int64(), m)
	}
	return tree.NewBigInt(new(big.Int).Set(d.Int), m)
}

// artifactsWithPagesPublishPath is Job#artifacts_with_pages_publish_path.
func artifactsWithPagesPublishPath(n *entry.Node) *tree.Node {
	a, ok := known(n, "artifacts")
	if !ok || !pagesJob(n) {
		return a
	}
	m := n.Normalized(n.Config())
	path := n.Attr("publish")
	if !truthy(path) {
		path = tree.NewStr("public", m)
	}
	if p := n.Attr("pages"); isKind(p, tree.KindMap) {
		if x := get(p, "publish"); truthy(x) {
			path = x
		}
	}
	if !isKind(a, tree.KindMap) {
		a = symMap(m, false)
	}
	paths := get(a, "paths")
	if !truthy(paths) {
		paths = tree.NewSeq(nil, m)
		a = merged(n, a, false, kv{"paths", paths})
	}
	for _, p := range seqOf(paths) {
		if tree.Equal(p, path) {
			return a
		}
	}
	return merged(n, a, false, kv{"paths", tree.NewSeq(append(seqOf(paths), path), m)})
}
