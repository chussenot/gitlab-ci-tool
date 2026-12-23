// Upstream: lib/gitlab/ci/yaml_processor.rb

package logic

import (
	"fmt"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// maxNeedNameLength is Ci::BuildNeed::MAX_JOB_NAME_LENGTH.
const maxNeedNameLength = 255

// reservedStages are the stages the recordings ee-reserved-stage-* refuse.
var reservedStages = []string{".pipeline-policy-pre", ".pipeline-policy-post"}

// job is one entry of Config#jobs.
type job struct {
	name  tree.RubyString // the key, as "#{name}" writes it
	value *tree.Node      // the composed job hash
	path  prov.Path
	cfg   *tree.Node // the merged config, for a span when the value has none
}

type checker struct {
	ruby34 bool
	stages []tree.RubyString
	jobs   []job
	byName map[tree.RubyString]*job // @jobs[name.to_sym]: Symbol keys only
	out    []diag.Diagnostic
	// shared is normalize.Result.Shared; validated is @validated_needs
	// (compare_by_identity), nil when the normaliser expanded nothing: each
	// job then holds its own lists, as in Ruby.
	shared    map[*tree.Node]*tree.Node
	validated map[*tree.Node]map[tree.RubyString]bool
}

// Validate runs run_logical_validations! on jobs, the normalised Config#jobs
// (normalize.Result.Jobs) of the composed configuration of res, and returns
// its diagnostics in GitLab's order: LOG for the errors GitLab raises (the
// first is GitLab's, the others the extended view's), TOOL for the checks the
// tool does not port. shared is normalize.Result.Shared: a needs list shared
// with an earlier job's is checked once per stage, as YamlProcessor does. It
// returns nil when stage 8 does not run: res raised or holds an error (the
// caller does not call it after a normaliser error). A diagnostic after a TOOL
// one, or after any when res is incomplete, is not certain.
func Validate(res *entry.Result, jobs *tree.Node, shared map[*tree.Node]*tree.Node) []diag.Diagnostic {
	if res == nil || res.Root == nil || res.Raised || len(res.Errors) > 0 {
		return nil
	}
	c := &checker{ruby34: res.Root.Profile().RubyAtLeast("3.4"), byName: map[tree.RubyString]*job{}}
	for _, s := range items(valueOf(res.Root.Child("stages"))) {
		c.stages = append(c.stages, c.text(s))
	}
	jobsEntry := res.Root.Child("jobs")
	if jobs != valueOf(jobsEntry) {
		c.shared, c.validated = shared, map[*tree.Node]map[tree.RubyString]bool{}
	}
	if jobs != nil && jobs.Map() != nil {
		var symbols []int
		for k, v := range jobs.Map().All() {
			if k.Kind() == tree.KindSym {
				symbols = append(symbols, len(c.jobs))
			}
			j := job{name: c.text(k), value: v}
			if jobsEntry != nil {
				j.path = jobsEntry.Path().Key(j.name.String())
				if e := jobsEntry.ChildAt(k); e != nil {
					j.path, j.cfg = e.Path(), e.Config()
				}
			}
			c.jobs = append(c.jobs, j)
		}
		for _, i := range symbols {
			c.byName[c.jobs[i].name] = &c.jobs[i]
		}
	}

	if res.Root.FeatureFlag("ci_check_limits_during_job_normalization") {
		// shortcut: the normaliser's needs size limit is not ported (flag off upstream); port it if the flag is ever replayed.
		c.tool(prov.StageNormalized, prov.Path{}, nil, "normalize.parallel",
			"the normaliser's needs size limit (feature flag ci_check_limits_during_job_normalization) is not checked")
	}
	for i := range c.jobs {
		j := &c.jobs[i]
		c.validateStage(j)
		c.validateDependencies(j)
		c.validateNeeds(j)
		c.validateDynamicChildPipelineDependencies(j)
		c.validateEnvironment(j)
		c.validatePagesPublish(j)
		c.validateIdentity(j)
	}
	c.checkCircularDependencies()

	certain := res.Complete()
	for i := range c.out {
		c.out[i].Certain = certain
		if c.out[i].Code == diag.TOOLUnsupported {
			certain = false
		}
	}
	return c.out
}

// validateStage is validate_job_stage!, with the reserved-stage check of
// testdata/compat/logic/ee-reserved-stage-*.txtar.
func (c *checker) validateStage(j *job) {
	st := get(j.value, "stage")
	if !truthy(st) {
		return
	}
	s, isStr := str(st)
	if injectedReservedStage(j) {
		c.tool(prov.StageLogic, j.path.Key("stage"), spanOf(st, j.cfg), "logic.stages", fmt.Sprintf(
			"%s job: the stage %s comes from an injection; where GitLab places this reserved stage and which jobs it accepts there is not known, so the job's stage is not checked", j.name, s))
		return
	}
	if !isStr || c.stageIndex(s) < 0 {
		c.error(diag.LOGStageUndefined, j, "stage", st, "%s job: chosen stage %s does not exist; available stages are %s",
			j.name, c.text(st), c.stages)
		return
	}
	for _, r := range reservedStages {
		if s == tree.Text(r) {
			c.error(diag.LOGStageReserved, j, "stage", st, "%s job: chosen stage `%s` is reserved for Pipeline Execution Policies", j.name, s)
			return
		}
	}
}

// injectedReservedStage says whether a recorded injection, not the project,
// puts j in a reserved stage. The recordings only show the project's own jobs
// refused there, and GitLab's code outside EE does not name these stages.
func injectedReservedStage(j *job) bool {
	st := get(j.value, "stage")
	s, ok := str(st)
	return ok && slices.ContainsFunc(reservedStages, func(r string) bool { return s == tree.Text(r) }) &&
		slices.ContainsFunc(st.Derivation().Origins(), func(o *prov.Derivation) bool { return o.Op() == prov.OpPolicyInject })
}

// validateDependencies is validate_job_dependencies!.
func (c *checker) validateDependencies(j *job) {
	deps := get(j.value, "dependencies")
	at := j.path.Key("dependencies")
	for i, d := range items(deps) {
		if !c.validateDependency(j, c.text(d), d, at.Index(i), "dependency", false) {
			return
		}
	}
}

// validateDynamicChildPipelineDependencies is
// validate_dynamic_child_pipeline_dependencies!: the `job` of each `artifact`
// include of a trigger is a dependency.
func (c *checker) validateDynamicChildPipelineDependencies(j *job) {
	inc := get(get(j.value, "trigger"), "include")
	if inc == nil {
		return
	}
	at := j.path.Key("trigger").Key("include")
	for i, it := range items(inc) { // Array(includes): a Hash or a String gives no Hash item
		if dep := get(it, "job"); truthy(dep) {
			// The entry checks no type: `dependency.to_sym` (yaml_processor.rb:147) raises
			// NoMethodError on anything but a String or a Symbol.
			if _, isStr := str(dep); !isStr && dep.Kind() != tree.KindSym {
				c.out = append(c.out, diag.Crash(diag.LOGTriggerJobCrash, prov.StageLogic, at.Index(i).Key("job"), spanOf(dep, j.cfg),
					"NoMethodError", fmt.Sprintf("%s job: the `job` of a `trigger:include` item is not a string", j.name)))
				return
			}
			if !c.validateDependency(j, c.text(dep), dep, at.Index(i).Key("job"), "dependency", false) {
				return
			}
		}
	}
}

// validateNeeds is validate_job_needs!: the job's needs, then each rule's.
func (c *checker) validateNeeds(j *job) {
	c.validateNeedsSpecification(j, get(j.value, "needs"), j.path.Key("needs"))
	for i, r := range items(get(j.value, "rules")) {
		c.validateNeedsSpecification(j, get(r, "needs"), j.path.Key("rules").Index(i).Key("needs"))
	}
}

// validateNeedsSpecification checks the `job` needs of one list, once per
// list and stage (@validated_needs).
func (c *checker) validateNeedsSpecification(j *job, needs *tree.Node, at prov.Path) {
	list := get(needs, "job")
	if !truthy(list) {
		return
	}
	if c.validated != nil {
		id := list
		if s, ok := c.shared[list]; ok {
			id = s
		}
		stage := c.text(get(j.value, "stage"))
		if c.validated[id] == nil {
			c.validated[id] = map[tree.RubyString]bool{}
		}
		if c.validated[id][stage] {
			return
		}
		c.validated[id][stage] = true
	}
	var names []tree.RubyString
	for _, n := range items(list) {
		nameNode := get(n, "name")
		name := c.text(nameNode)
		optional := truthy(get(n, "optional"))
		if !c.validateDependency(j, name, nameNode, at, "need", optional) {
			return
		}
		names = append(names, name)
	}
	count := map[tree.RubyString]int{}
	var dups []tree.RubyString
	for _, n := range names {
		if count[n]++; count[n] == 2 {
			dups = append(dups, n)
		}
	}
	if len(dups) > 0 {
		c.errorAt(diag.LOGNeedDuplicated, at, spanOf(list, j.cfg), "%s has the following needs duplicated: %s.", j.name, dups)
	}
}

// validateDependency is validate_job_dependency!, depType "need" or
// "dependency". It returns false where Ruby raises.
func (c *checker) validateDependency(j *job, name tree.RubyString, nameNode *tree.Node, at prov.Path, depType string, optional bool) bool {
	sp := spanOf(nameNode, j.cfg)
	undefined, order := diag.LOGNeedUndefined, diag.LOGNeedStageOrder
	if depType == "dependency" {
		undefined, order = diag.LOGDependencyUndefined, diag.LOGDependencyStageOrder
	}
	if c.byName[name] == nil {
		if optional {
			return true
		}
		c.errorAt(undefined, at, sp, "%s job: undefined %s: %s", j.name, depType, name)
		return false
	}
	if depType == "need" && name.Len() > maxNeedNameLength {
		c.errorAt(diag.LOGNeedNameTooLong, at, sp, "%s job: need `%s` name is too long (maximum is %d characters)", j.name, name, maxNeedNameLength)
		return false
	}
	if injectedReservedStage(j) || injectedReservedStage(c.byName[name]) {
		return true // the order is unknown; validateStage says so
	}
	jobIndex, depIndex := c.jobStageIndex(j), c.jobStageIndex(c.byName[name])
	if jobIndex < 0 {
		// Integer <= nil raises ArgumentError in Ruby; only the extended view
		// gets here, after this job's stage error.
		return true
	}
	if depIndex >= 0 && depIndex <= jobIndex {
		return true
	}
	c.errorAt(order, at, sp, "%s job: %s %s is not defined in current or prior stages", j.name, depType, name)
	return false
}

// validateEnvironment is validate_job_environment! and validate_on_stop_job!.
func (c *checker) validateEnvironment(j *job) {
	env := get(j.value, "environment")
	if env == nil || env.Map() == nil {
		return
	}
	onStopNode := get(env, "on_stop")
	if !truthy(onStopNode) {
		return
	}
	onStop := c.text(onStopNode)
	at, sp := j.path.Key("environment").Key("on_stop"), spanOf(onStopNode, j.cfg)
	target := c.byName[onStop]
	if target == nil {
		c.errorAt(diag.LOGOnStopUndefined, at, sp, "%s job: on_stop job %s is not defined", j.name, onStop)
		return
	}
	targetEnv := get(target.value, "environment")
	if !truthy(targetEnv) {
		c.errorAt(diag.LOGOnStopNoEnvironment, at, sp, "%s job: on_stop job %s does not have environment defined", j.name, onStop)
		return
	}
	if !tree.Equal(get(env, "name"), get(targetEnv, "name")) {
		c.errorAt(diag.LOGOnStopEnvironmentName, at, sp, "%s job: on_stop job %s have different environment name", j.name, onStop)
		return
	}
	if s, ok := str(get(targetEnv, "action")); ok && s == tree.Text("stop") {
		return
	}
	c.errorAt(diag.LOGOnStopAction, at, sp, "%s job: on_stop job %s needs to have action stop defined", j.name, onStop)
}

// validatePagesPublish is validate_job_pages_publish!.
func (c *checker) validatePagesPublish(j *job) {
	pages := get(j.value, "pages")
	if pages == nil || pages.Map() == nil {
		return
	}
	_, hasPublish := j.value.Get("publish")
	if _, nested := pages.Get("publish"); hasPublish && nested {
		c.errorAt(diag.LOGPagesPublish, j.path.Key("pages"), spanOf(pages, j.cfg),
			"%s job: use either %s:publish or %s:pages:publish", j.name, j.name, j.name)
	}
}

// validateIdentity refuses `identity: google_cloud`, as a self-managed
// instance does. The recordings identity-and-*-error and
// identity-google-cloud-not-saas place it after the pages check of the job.
func (c *checker) validateIdentity(j *job) {
	if id := get(j.value, "identity"); id != nil && isGoogleCloud(id) {
		c.error(diag.LOGIdentityUnavailable, j, "identity", id, "%s job: The google_cloud_support feature is not available", j.name)
	}
}

func isGoogleCloud(id *tree.Node) bool { s, ok := str(id); return ok && s == tree.Text("google_cloud") }

// stageIndex is @stages.index(stage), -1 for nil.
func (c *checker) stageIndex(s tree.RubyString) int {
	for i, x := range c.stages {
		if x == s {
			return i
		}
	}
	return -1
}

// jobStageIndex is stage_index(name).
func (c *checker) jobStageIndex(j *job) int {
	s, ok := str(get(j.value, "stage"))
	if !ok {
		return -1
	}
	return c.stageIndex(s)
}

func (c *checker) error(code diag.Code, j *job, key string, v *tree.Node, format string, args ...any) {
	c.errorAt(code, j.path.Key(key), spanOf(v, j.cfg), format, args...)
}

// errorAt records a GitLab error. A RubyString among args, or a list of them
// joined by ", ", is written as Ruby interpolates it; where that raises, the
// GitLab crashes.
func (c *checker) errorAt(code diag.Code, at prov.Path, sp *prov.Span, format string, args ...any) {
	var parts []tree.RubyString
	for i, a := range args {
		switch a := a.(type) {
		case tree.RubyString:
			parts = append(parts, a)
		case []tree.RubyString:
			parts = append(parts, a...)
			joined, _ := tree.Join(a, ", ")
			args[i] = joined
		}
	}
	if _, ok := tree.Join(parts, ""); !ok {
		c.out = append(c.out, diag.Crash(diag.YAMLBinaryJoin, prov.StageLogic, at, sp, "Encoding::CompatibilityError",
			fmt.Sprintf(format, args...)+": this error joins a non-ASCII !!binary string and other non-ASCII text"))
		return
	}
	msg := fmt.Sprintf(format, args...)
	c.out = append(c.out, diag.New(code, at, sp).WithGitLab(msg).WithMessage(msg))
}

func (c *checker) tool(stage prov.Stage, at prov.Path, sp *prov.Span, feature, msg string) {
	c.out = append(c.out, diag.Unsupported(feature, stage, at, sp).WithMessage(msg))
}

// valueOf is the entry's value, nil for no entry.
func valueOf(e *entry.Node) *tree.Node {
	if e == nil {
		return nil
	}
	return e.Value()
}

// get is hash[key] for a Symbol key: nil when n is not a Hash or has no key.
func get(n *tree.Node, key string) *tree.Node {
	if n == nil {
		return nil
	}
	v, _ := n.Get(key)
	return v
}

// str returns the content of a String node.
func str(n *tree.Node) (tree.RubyString, bool) {
	if n == nil || n.Kind() != tree.KindStr && n.Kind() != tree.KindBytes {
		return tree.RubyString{}, false
	}
	return tree.TextOf(n, false), true
}

// items returns the items of a Seq, nil for anything else.
func items(n *tree.Node) []*tree.Node {
	if n == nil || n.Kind() != tree.KindSeq {
		return nil
	}
	return n.ItemSlice()
}

func isNil(n *tree.Node) bool { return n == nil || n.Kind() == tree.KindNull }

// truthy is Ruby truthiness: anything but nil and false.
func truthy(n *tree.Node) bool {
	if isNil(n) {
		return false
	}
	b, ok := n.Bool()
	return !ok || b
}

// text is "#{n}".
func (c *checker) text(n *tree.Node) tree.RubyString { return tree.TextOf(n, c.ruby34) }

// spanOf returns the span of the first node that has one.
func spanOf(nodes ...*tree.Node) *prov.Span {
	for _, v := range nodes {
		if v != nil && v.Span().IsValid() {
			s := v.Span()
			return &s
		}
	}
	return nil
}
