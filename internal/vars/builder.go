// Upstream: lib/gitlab/ci/variables/builder.rb
// Upstream: lib/gitlab/ci/variables/builder/pipeline.rb
// Upstream: lib/gitlab/ci/variables/collection/lazy_item.rb
// Upstream: lib/gitlab/ci/variables/builder/project.rb
// Upstream: lib/gitlab/ci/variables/builder/group.rb
// Upstream: lib/gitlab/ci/variables/builder/instance.rb
// Upstream: lib/gitlab/ci/variables/builder/release.rb
// Upstream: lib/gitlab/ci/variables/helpers.rb
// Upstream: lib/gitlab/ci/build/context/build.rb
// Upstream: lib/gitlab/ci/build/context/global.rb
// Upstream: app/models/concerns/has_environment_scope.rb
// Upstream: gems/gitlab-utils/lib/gitlab/utils/job.rb

package vars

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
)

// Builder is Variables::Builder for the pipeline a context describes.
type Builder struct {
	Context evalctx.Context
	// Label names the context in Variable.Source, e.g. "--context push.json".
	Label string
}

// Job is what the variables of a job follow from: its attributes before its
// rules are applied.
type Job struct {
	Name, Stage, When string
	// Instance is options:instance, the 1-based index of a parallel job (0: not
	// one); Parallel is the number of them (0: not parallel).
	Instance, Parallel int
	// Environment is options:environment; nil without one. Name, Action, Tier
	// and URL are as written ("" when not written; Action is then "start").
	Environment *Environment
}

// Environment is a job's environment.
type Environment struct{ Name, Action, Tier, URL string }

// Merge is Helpers.merge_variables(current, new_vars): added's variables, then
// current's of other names. The definition dropped is kept in Shadowed.
func Merge(current, added []Variable) []Variable {
	if len(added) == 0 {
		return current
	}
	out := make([]Variable, 0, len(added)+len(current))
	at := map[string]int{}
	for _, v := range slices.Concat(added, current) {
		i, ok := at[v.Key]
		if !ok {
			at[v.Key] = len(out)
			out = append(out, v)
			continue
		}
		out[i].Shadowed = append(slices.Clip(out[i].Shadowed), prov.VarDef{Source: v.Source, Origin: v.Origin})
		out[i].Shadowed = append(out[i].Shadowed, v.Shadowed...)
	}
	return out
}

// Inheritance is a job's inherit:variables: all the root variables, or only
// those Only names (none for `false`).
type Inheritance struct {
	All  bool
	Only []string
}

// Inherit is Helpers.inherit_yaml_variables: the job's yaml_variables from the
// root's (workflow:rules:variables merged in) and its own.
func Inherit(root, job []Variable, in Inheritance) []Variable {
	if !in.All {
		root = slices.DeleteFunc(slices.Clone(root), func(v Variable) bool { return !slices.Contains(in.Only, v.Key) })
	}
	return Merge(root, job)
}

// Include is what include locations and include:rules read (config_variables),
// lowest precedence first: evalctx.IncludeVariables with their sources.
func (b Builder) Include() Collection {
	var c Collection
	for _, v := range b.Context.IncludeVariables() {
		c = append(c, b.entry(v))
	}
	return c
}

// lazy are the predefined variables GitLab appends as a Collection::LazyItem,
// whose depends_on is nil: a `$` in the value is kept, and closes no circle.
// The persisted environment's CI_ENVIRONMENT_TIER and CI_ENVIRONMENT_URL are
// lazy only with a flag that is off at the pin.
var lazy = []string{
	"CI_COMMIT_DEFAULT_BRANCH_BASE_SHA", "CI_COMMIT_MESSAGE", "CI_COMMIT_MESSAGE_IS_TRUNCATED", "CI_COMMIT_TITLE",
	"CI_COMMIT_DESCRIPTION", "CI_COMMIT_TIMESTAMP", "CI_COMMIT_AUTHOR", "CI_COMMIT_USER_LOGIN", "CI_COMMIT_TAG",
	"CI_COMMIT_TAG_MESSAGE", "CI_MERGE_REQUEST_PIPELINE_BASE_SHA", "CI_OPEN_MERGE_REQUESTS", "CI_KUBERNETES_ACTIVE",
	"CI_DEPLOY_FREEZE",
}

func (b Builder) entry(v evalctx.Variable) Variable {
	raw := v.Raw || v.Origin == "predefined" && slices.Contains(lazy, v.Name)
	source := v.Origin
	if source != "predefined" {
		label := b.Label
		if label == "" {
			label = "--context"
		}
		source = label + ": " + source
	}
	return Variable{Key: v.Name, Value: v.Value, Masked: v.Masked, File: v.File, Raw: raw, Source: source}
}

// Workflow is what workflow:rules read (Build::Context::Global), lowest
// precedence first; yaml are the root variables.
func (b Builder) Workflow(yaml []Variable) Collection {
	c := b.build(nil, yaml, evalctx.None[string]())
	// `reject { |var| var[:key] =~ /\ACI_(JOB|BUILD)/ }`, whatever set them.
	return slices.DeleteFunc(c, func(v Variable) bool {
		return strings.HasPrefix(v.Key, "CI_JOB") || strings.HasPrefix(v.Key, "CI_BUILD")
	})
}

// Job is what a job's rules read (scoped_variables_for_pipeline_seed), lowest
// precedence first; yaml are its yaml_variables (Inherit). The environment's
// name is expanded with the variables the job has without it, and then chooses
// the scoped ones.
func (b Builder) Job(j Job, yaml []Variable) Collection {
	env := evalctx.None[string]()
	switch name, known := b.Environment(j, yaml); {
	case !known:
		env = evalctx.Fact[string]{}
	case !rstr.Blank(name): // `if environment.present?`
		env = evalctx.Value(name)
	}
	return b.build(&j, yaml, env)
}

// Environment is Build::Context::Build#seed_environment: the expanded name of
// j's environment, "" without one. known is false when it refers to a variable
// that is not known, whose value name then lacks.
func (b Builder) Environment(j Job, yaml []Variable) (name string, known bool) {
	if j.Environment == nil {
		return "", true
	}
	simple, _ := b.build(&j, yaml, evalctx.None[string]()).SortAndExpand()
	name, refs := Expand(j.Environment.Name, simple)
	return name, !slices.ContainsFunc(refs, func(r Ref) bool {
		v, ok := simple.Get(r.Name)
		return ok && v.Need != ""
	})
}

// Ranks of the sources, lowest first, after predefined and yaml.
var userDefined = []string{"instance", "group", "project", "pipeline", "schedule"}

// build assembles the collection; job is nil for workflow:rules.
func (b Builder) build(job *Job, yaml []Variable, env evalctx.Fact[string]) Collection {
	// An entry of origin predefined replaces what is derived. When workflow:rules
	// are read the iid is not allocated and the trigger's token not reachable, so
	// none replaces them there.
	replaces := func(v evalctx.Variable) bool {
		return v.Origin == "predefined" && (job != nil || v.Name != "CI_PIPELINE_IID" && v.Name != "CI_TRIGGER_SHORT_TOKEN")
	}
	given := map[string]bool{}
	for _, v := range b.Context.Variables {
		given[v.Name] = given[v.Name] || replaces(v)
	}
	var c, user, release Collection
	// place puts a predefined variable where GitLab's builder appends it.
	place := func(v Variable) {
		switch {
		case strings.HasPrefix(v.Key, "GITLAB_USER_"):
			user = append(user, v)
		case strings.HasPrefix(v.Key, "CI_RELEASE_"):
			release = append(release, v)
		default:
			c = append(c, v)
		}
	}
	for _, r := range evalctx.Table {
		if given[r.Name] {
			for _, v := range b.Context.Variables {
				if v.Name == r.Name && replaces(v) {
					place(b.entry(v))
				}
			}
			continue
		}
		if b.Context.Null(r.Name) {
			continue
		}
		var f evalctx.Fact[string]
		var need string
		switch {
		case r.Job:
			f, need = b.jobValue(r.Name, job, env)
		case r.Name == "CI_PIPELINE_IID":
			if job == nil {
				f = evalctx.Value("") // not allocated yet: `pipeline.iid.to_s`
			}
		default:
			f, need = b.Context.Derived(r.Name)
		}
		v := Variable{Key: r.Name, Source: "predefined", Raw: r.Name == "CI_RELEASE_DESCRIPTION" || slices.Contains(lazy, r.Name)}
		switch value, state := f.Get(); state {
		case evalctx.Given:
			v.Value = value
		case evalctx.Unknown:
			if v.Need = need; need == "" {
				v.Need = "variables"
			}
			if r.Name == "CI_CONFIG_REF_URI" {
				v.Value = b.refPath()
			}
		default:
			continue
		}
		place(v)
	}
	c = append(c, yaml...)
	c = append(c, user...)
	protected, known := false, evalctx.Unknown
	if p := b.Context.Pipeline; p != nil {
		protected, known = p.RefProtected.Get()
	}
	unprotectedRef := known == evalctx.Given && !protected
	for _, origin := range userDefined {
		var found []evalctx.Variable
		for _, v := range b.Context.Variables {
			if v.Origin == origin && (!v.Protected || !unprotectedRef) && scopeMayMatch(v.Scope, env) {
				found = append(found, v)
			}
		}
		// The most specific scope last: `*`, then patterns, then the name.
		name, _ := env.Get()
		slices.SortStableFunc(found, func(x, y evalctx.Variable) int { return specificity(x.Scope, name) - specificity(y.Scope, name) })
		for _, v := range found {
			out := b.entry(v)
			switch _, state := env.Get(); {
			case v.Protected && known != evalctx.Given:
				out.Need = NeedRefProtected
			case v.Scope != "" && v.Scope != "*" && state == evalctx.Unknown:
				out.Need = NeedEnvironment
			}
			c = append(c, out)
		}
		if origin == "project" {
			var configured []string
			for _, v := range yaml {
				configured = append(configured, v.Key)
			}
			for _, name := range b.Context.Hidden(configured...) {
				c = append(c, Variable{Key: name, Source: b.entry(evalctx.Variable{Origin: "value not given"}).Source, Need: NeedHidden})
			}
		}
		// Any name: GitLab reserves none. Only what comes after it is certain.
		if _, state := env.Get(); origin == "project" && b.Context.ScopedNotKnown && state != evalctx.Absent {
			c = append(c, Variable{any: true, Source: b.entry(evalctx.Variable{Origin: "environment scope not known"}).Source, Need: NeedScoped})
		}
	}
	// Last, so that they win: those the trigger API adds are pipeline variables,
	// and a pipeline it creates has no schedule ones.
	for _, name := range b.Context.NotGiven() {
		source := "trigger API"
		if name != "TRIGGER_PAYLOAD" && name != "TRIGGER_REQUEST_BODY" {
			source = b.entry(evalctx.Variable{Origin: "value not given"}).Source
		}
		c = append(c, Variable{Key: name, Source: source, Need: "variables"})
	}
	return append(c, release...)
}

// refPath is what CI_CONFIG_REF_URI ends with (Ci::Pipeline#ci_config_ref_uri):
// CI_CONFIG_PATH, when the context gives it, and the ref; the rest of it is the
// server and the project.
func (b Builder) refPath() string {
	path := ""
	for _, v := range b.Context.Variables {
		if v.Name == "CI_CONFIG_PATH" && v.Origin == "predefined" {
			path = "//" + v.Value
		}
	}
	p := b.Context.Pipeline
	if p != nil && p.Tag != "" {
		return path + "@refs/tags/" + p.Tag
	}
	ref, _ := b.Context.Derived("CI_COMMIT_REF_NAME")
	name, _ := ref.Get()
	return path + "@refs/heads/" + name
}

// scopeMayMatch is HasEnvironmentScope.for_environment: without an environment
// only `*`; an unknown name may match any scope.
func scopeMayMatch(scope string, env evalctx.Fact[string]) bool {
	if scope == "" || scope == "*" {
		return true
	}
	name, state := env.Get()
	switch state {
	case evalctx.Absent:
		return false
	case evalctx.Unknown:
		return true
	}
	// LIKE with `*` as the only wildcard.
	parts := strings.Split(scope, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	return regexp.MustCompile(`\A` + strings.Join(parts, `(?s:.*)`) + `\z`).MatchString(name)
}

func specificity(scope, env string) int {
	switch scope {
	case "", "*":
		return 0
	case env:
		return 2
	}
	return 1
}

// parallelSuffix is Gitlab::Utils::Job::PARALLEL_VARIANT_REGEX.
var parallelSuffix = regexp.MustCompile(`(?:[\x08\t\n\v\f\r :]+(?:\[.*\]|\d+[\t\n\v\f\r :/\\]+\d+)){1,3}[\t\n\v\f\r ]*\z`)

// jobValue is predefined_variables_from_job_attr, and the user, release and
// deployment variables; job is nil for workflow:rules (Ci::Build#scoped_variables
// of a build with no name). need is the context field that would give it.
func (b Builder) jobValue(name string, job *Job, env evalctx.Fact[string]) (evalctx.Fact[string], string) {
	no, unknown := evalctx.None[string](), evalctx.Fact[string]{}
	p := b.Context.Pipeline
	if p == nil {
		return unknown, ""
	}
	when := func(set bool, v string) (evalctx.Fact[string], string) {
		if !set {
			return no, ""
		}
		return evalctx.Value(v), ""
	}
	envName, envState := env.Get()
	switch {
	case strings.HasPrefix(name, "GITLAB_USER_"):
		return unknown, "variables"
	case strings.HasPrefix(name, "CI_RELEASE_"): // `return unless @pipeline.tag?`
		if !p.RefKnown() {
			return unknown, evalctx.NotKnownRef
		}
		if p.Tag == "" {
			return no, ""
		}
		return unknown, "variables"
	case p.Source == "" && (name == "CI_PIPELINE_TRIGGERED" || name == "CI_TRIGGER_SHORT_TOKEN" && job != nil):
		return unknown, evalctx.NotKnownSource
	case name == "CI_PIPELINE_TRIGGERED":
		return when(p.Source == "trigger", "true")
	case name == "CI_TRIGGER_SHORT_TOKEN":
		// workflow:rules read it through an unsaved build, whose `trigger` is nil
		// (Ci::Processable: has_one through the pipeline).
		if p.Source != "trigger" || job == nil {
			return no, ""
		}
		return unknown, "variables"
	case name == "CI_NODE_TOTAL":
		total := 1
		if job != nil && job.Parallel > 0 {
			total = job.Parallel
		}
		return evalctx.Value(strconv.Itoa(total)), ""
	case strings.HasPrefix(name, "KUBE"):
		// Without an environment there is no deployment_variables; KUBECONFIG
		// also comes from agents.
		if name != "KUBECONFIG" && envState == evalctx.Absent {
			return no, ""
		}
		return unknown, "variables"
	case job == nil, name == "CI_JOB_TAGS", name == "CI_TRACEPARENT", name == "CI_TRACESTATE":
		return no, "" // not set when rules are evaluated
	}
	switch name {
	case "CI_JOB_NAME":
		return evalctx.Value(job.Name), ""
	case "CI_JOB_NAME_SLUG":
		return evalctx.Value(evalctx.Slugify(job.Name)), ""
	case "CI_JOB_GROUP_NAME":
		group := job.Name
		if at := parallelSuffix.FindStringIndex(group); at != nil {
			group = group[:at[0]]
		}
		return evalctx.Value(strings.Trim(group, "\x00\t\n\v\f\r ")), ""
	case "CI_JOB_STAGE":
		return evalctx.Value(job.Stage), ""
	case "CI_JOB_MANUAL": // Ci::Processable::ACTIONABLE_WHEN
		return when(job.When == "manual" || job.When == "delayed", "true")
	case "CI_NODE_INDEX":
		return when(job.Instance > 0, strconv.Itoa(job.Instance))
	}
	// CI_ENVIRONMENT_*.
	if envState == evalctx.Absent {
		return no, ""
	}
	e := job.Environment
	switch name {
	case "CI_ENVIRONMENT_NAME":
		if envState == evalctx.Given {
			return evalctx.Value(envName), ""
		}
	case "CI_ENVIRONMENT_ACTION":
		if e.Action == "" {
			return evalctx.Value("start"), ""
		}
		return evalctx.Value(e.Action), ""
	case "CI_ENVIRONMENT_TIER": // else the persisted environment's
		if e.Tier != "" {
			return evalctx.Value(e.Tier), ""
		}
	case "CI_ENVIRONMENT_URL":
		if e.URL != "" {
			return evalctx.Value(e.URL), ""
		}
	}
	return unknown, "variables"
}
