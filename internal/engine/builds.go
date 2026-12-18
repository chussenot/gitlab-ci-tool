// Upstream: lib/gitlab/ci/yaml_processor/result.rb

package engine

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// resultEntry names the GitLab class in the normalize derivations of the
// build attributes.
const resultEntry = "YamlProcessor::Result"

// builtJobKeys are the keys of a normalised job whose build attributes the
// tool builds: those Entry::Job#value and Entry::Bridge#value (with
// Processable#value) produce, `instance`, which the normaliser adds, and the
// EE keys `secrets` and `dast_configuration`, whose attributes are taken from
// recordings only (design D2). Any other key comes from EE code
// no recording covers. `identity` is one: no recording holds a valid job with
// a value for it (identity-google-cloud-not-saas is a logical error,
// identity-null drops the key).
var builtJobKeys = map[string]bool{
	"name": true, "stage": true, "extends": true, "rules": true, "job_variables": true,
	"root_variables_inheritance": true, "only": true, "except": true, "environment": true,
	"environment_name": true, "resource_group": true, "description": true, "interruptible": true,
	"before_script": true, "script": true, "image": true, "services": true, "cache": true,
	"tags": true, "when": true, "start_in": true, "dependencies": true, "coverage": true,
	"retry": true, "parallel": true, "timeout": true, "artifacts": true, "release": true,
	"after_script": true, "hooks": true, "ignore": true, "allow_failure_criteria": true,
	"needs": true, "scheduling_type": true, "id_tokens": true, "publish": true, "pages": true,
	"manual_confirmation": true, "run": true, "inputs": true, "trigger": true, "instance": true,
	"secrets": true, "dast_configuration": true,
}

// buildJobs is Result#builds: one build_attributes hash per normalised job, in
// order. It returns nil and a TOOL diagnostic per job holding a key outside
// builtJobKeys.
func buildJobs(stages, jobs *tree.Node, jobsPath prov.Path) (*tree.Node, []diag.Diagnostic) {
	m := jobs.Map()
	var out []*tree.Node
	var tools []diag.Diagnostic
	for k, job := range m.All() {
		name, _ := k.Text()
		for jk := range job.Map().All() {
			if t, _ := jk.Text(); !builtJobKeys[t] {
				sp := jk.Span()
				tools = append(tools, diag.Unsupported("keyword."+strings.ReplaceAll(t, "_", "-"), prov.StageNormalized, jobsPath.Key(name).Key(t), &sp).
					WithMessagef("the build attributes of `%s` come from EE code, which the tool does not reproduce", t))
			}
		}
		out = append(out, buildAttributes(stages, job))
	}
	if len(tools) > 0 {
		return nil, tools
	}
	return tree.NewSeq(out, derived(jobs)), nil
}

// derived is the meta of a value Result builds from the values of from.
func derived(from ...*tree.Node) tree.Meta {
	var in []*prov.Derivation
	for _, f := range from {
		if f != nil && f.Derivation() != nil {
			in = append(in, f.Derivation())
		}
	}
	return tree.Meta{Deriv: prov.New(prov.Spec{
		Op: prov.OpNormalize, Stage: prov.StageNormalized, Inputs: in,
		Detail: prov.NormalizeDetail{Entry: resultEntry},
	})}
}

// hash builds a Symbol-keyed Hash with Ruby's #compact: nil values are left
// out.
type hash struct {
	b    *tree.MapBuilder
	meta tree.Meta
}

func newHash(meta tree.Meta) *hash { return &hash{b: tree.NewMapBuilder(8), meta: meta} }

func (h *hash) set(key string, v *tree.Node) {
	if isNil(v) {
		return
	}
	h.b.Set(tree.NewSym(key, h.meta), v)
}

func (h *hash) node() *tree.Node { return h.b.Node(h.meta) }

// buildAttributes is Result#build_attributes for one job.
func buildAttributes(stages, job *tree.Node) *tree.Node {
	h := newHash(derived(job))
	stage := get(job, "stage")
	if !isNil(stage) {
		for i, s := range stages.ItemSlice() {
			if tree.Equal(s, stage) {
				h.set("stage_idx", tree.NewInt(int64(i), derived(stage, stages)))
				break
			}
		}
	}
	h.set("stage", stage)
	h.set("tag_list", get(job, "tags"))
	if n := get(job, "name"); n != nil {
		s, _ := n.Text()
		h.set("name", tree.NewStr(s, derived(n)))
	}
	h.set("allow_failure", get(job, "ignore"))
	if w := get(job, "when"); truthy(w) {
		h.set("when", w)
	} else {
		h.set("when", tree.NewStr("on_success", tree.Meta{Deriv: prov.Inject(prov.StageNormalized, prov.InjectDetail{
			Reason: "implicit when: on_success", Upstream: "lib/gitlab/ci/yaml_processor/result.rb:160",
		})}))
	}
	h.set("environment", get(job, "environment_name"))
	h.set("coverage_regex", get(job, "coverage"))
	h.set("inputs", get(job, "inputs"))
	h.set("job_variables", transformToArray(job, get(job, "job_variables")))
	h.set("root_variables_inheritance", get(job, "root_variables_inheritance"))
	needs := get(job, "needs")
	h.set("needs_attributes", get(needs, "job"))
	h.set("interruptible", get(job, "interruptible"))
	h.set("only", get(job, "only"))
	h.set("except", get(job, "except"))
	h.set("rules", get(job, "rules"))
	h.set("cache", get(job, "cache"))
	h.set("resource_group_key", get(job, "resource_group"))
	h.set("scheduling_type", get(job, "scheduling_type"))
	h.set("id_tokens", get(job, "id_tokens"))
	if run := get(job, "run"); !isNil(run) {
		ec := newHash(derived(run))
		ec.set("run_steps", run)
		h.set("execution_config", ec.node())
	}
	h.set("options", buildOptions(job))
	// Recorded, not ported: `secrets` is the entry's value, after `options`
	// (testdata/compat/keywords/ee-dast-secrets-attribute-order.txtar); `{}`
	// is kept and null left out (secrets-empty-hash, secrets-null).
	h.set("secrets", get(job, "secrets"))
	return h.node()
}

// buildOptions is Result#build_options.
func buildOptions(job *tree.Node) *tree.Node {
	o := newHash(derived(job))
	for _, k := range [...][2]string{
		{"image", "image"}, {"services", "services"}, {"allow_failure_criteria", "allow_failure_criteria"},
		{"artifacts", "artifacts"}, {"dependencies", "dependencies"},
	} {
		o.set(k[0], get(job, k[1]))
	}
	needs := get(job, "needs")
	o.set("cross_dependencies", get(needs, "cross_dependency"))
	for _, k := range [...][2]string{
		{"job_timeout", "timeout"}, {"before_script", "before_script"}, {"script", "script"},
		{"manual_confirmation", "manual_confirmation"}, {"after_script", "after_script"}, {"hooks", "hooks"},
		{"environment", "environment"}, {"resource_group_key", "resource_group"}, {"retry", "retry"},
		{"parallel", "parallel"}, {"instance", "instance"}, {"start_in", "start_in"}, {"trigger", "trigger"},
	} {
		o.set(k[0], get(job, k[1]))
	}
	if b := get(needs, "bridge"); b != nil && b.Kind() == tree.KindSeq && len(b.ItemSlice()) > 0 {
		o.set("bridge_needs", b.Item(0))
	}
	for _, k := range [...]string{"release", "publish", "pages", "description"} {
		o.set(k, get(job, k))
	}
	// Recorded, not ported: `dast_configuration` is the entry's value, last
	// of the options (testdata/compat/keywords/ee-dast-secrets-attribute-order.txtar);
	// `{}` and null profiles are kept, a null value left out
	// (ee-dast-empty-hash, ee-dast-profiles-null, ee-dast-null).
	o.set("dast_configuration", get(job, "dast_configuration"))
	return o.node()
}

// transformToArray is Variables::Helpers.transform_to_array: [] for a blank
// hash, else one {key:, value:} (or {key:, **data.except(:key)}) per
// variable.
func transformToArray(job, vars *tree.Node) *tree.Node {
	var items []*tree.Node
	if vars != nil && vars.Kind() == tree.KindMap {
		for k, data := range vars.Map().All() {
			name, _ := k.Text()
			v := newHash(derived(data))
			v.b.Set(tree.NewSym("key", v.meta), tree.NewStr(name, derived(k)))
			if data.Kind() == tree.KindMap {
				for dk, dv := range data.Map().All() {
					if s, ok := dk.Sym(); !ok || s != "key" {
						v.b.Set(dk, dv)
					}
				}
			} else {
				v.b.Set(tree.NewSym("value", v.meta), data)
			}
			items = append(items, v.node())
		}
	}
	if vars == nil {
		return tree.NewSeq(items, derived(job))
	}
	return tree.NewSeq(items, derived(vars))
}

// get is hash[:key]: nil when n is not a Hash or has no key.
func get(n *tree.Node, key string) *tree.Node {
	if n == nil || n.Kind() != tree.KindMap {
		return nil
	}
	v, _ := n.Map().Get(key)
	return v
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
