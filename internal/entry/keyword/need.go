// Upstream: lib/gitlab/ci/config/entry/need.rb
//
// The two EE needs (BridgeHash, CrossProjectDependency) and the order they are
// tried in are derived from the oracle recordings
// testdata/compat/keywords/ee-needs-*.txtar (EE v19.7.0), not from GitLab source.

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const needUpstream = "lib/gitlab/ci/config/entry/need.rb"

// Need is Entry::Need, one item of `needs:`: a job name, a job Hash, a
// cross-pipeline dependency, then the two EE needs as recorded: a Hash with
// neither job nor project is a bridge need (ee-needs-hash-empty,
// ee-needs-hash-artifacts-only, ee-needs-ref-only), one with project or ref a
// cross-project dependency (ee-needs-ref-and-job, ee-needs-project-with-pipeline).
var Need = &entry.Def{
	Name:     "Need",
	Upstream: needUpstream,
	Strategies: []entry.Strategy{
		{Def: JobString, If: isStr},
		{Def: JobHash, If: func(c *tree.Node) bool {
			return isKind(c, tree.KindMap) && has(c, "job") && !has(c, "project") && !has(c, "ref") && !has(c, "pipeline")
		}},
		{Def: CrossPipelineDependency, If: func(c *tree.Node) bool {
			return isKind(c, tree.KindMap) && has(c, "job") && has(c, "pipeline") && !has(c, "project")
		}},
		{Def: BridgeHash, If: func(c *tree.Node) bool {
			return isKind(c, tree.KindMap) && !has(c, "job") && !has(c, "project")
		}},
		{Def: CrossProjectDependency, If: func(c *tree.Node) bool {
			return isKind(c, tree.KindMap) && (has(c, "project") || has(c, "ref"))
		}},
	},
	Unknown: needUnknown,
}

// needType is Need#type of each strategy class; a class not listed has none.
var needType = map[*entry.Def]string{}

func init() {
	needType[JobString] = "job"
	needType[JobHash] = "job"
	needType[CrossPipelineDependency] = "cross_dependency"
	needType[BridgeHash] = "bridge"
	needType[CrossProjectDependency] = "cross_dependency"
}

// JobString is Entry::Need::JobString: `needs: [name]`.
var JobString = &entry.Def{
	Name:     "JobString",
	Upstream: needUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.Type(entry.ClassString)),
	},
	Value: func(n *entry.Node) *tree.Node {
		m := n.Normalized(n.Config())
		return symMap(m, false, kv{"name", n.Config()},
			kv{"artifacts", entry.Inject(true, "need artifacts: true", needUpstream+":39")},
			kv{"optional", entry.Inject(false, "need optional: false", needUpstream+":40")})
	},
}

// JobHash is Entry::Need::JobHash: {job, artifacts, optional, parallel}.
var JobHash = &entry.Def{
	Name:     "JobHash",
	Upstream: needUpstream,
	Kind:     entry.Configurable,
	Children: []entry.Child{{Key: "parallel", Def: Parallel, Inherit: true}},
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("job", "artifacts", "optional", "parallel")),
		entry.Validates("job", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("artifacts", entry.Boolean()).AllowNil(),
		entry.Validates("optional", entry.Boolean()).AllowNil(),
		entry.Validate(func(v *entry.V) {
			if needMatrixAlias(v.ChildValue("parallel")) {
				v.Add("config", "parallel:matrix value aliases are not supported in needs")
			}
		}).On(entry.Composed),
	},
	Value: func(n *entry.Node) *tree.Node {
		m := n.Normalized(n.Config())
		pairs := []kv{{"name", n.Attr("job")},
			{"artifacts", artifactsOrNil(n, m)}, {"optional", bang(n.Attr("optional"), m)}}
		if n.Has("parallel") { // result[:parallel] = parallel_value if has_parallel?
			pairs = append(pairs, kv{"parallel", childValue(n, "parallel")})
		}
		return symMap(m, false, pairs...)
	},
}

// needMatrixAlias is JobHash#parallel_matrix_value_alias?: a matrix row with a
// Hash value. Reachable only with ci_parallel_matrix_value_alias on, which
// MatrixVariables reports as TOOL.
func needMatrixAlias(parallel *tree.Node) bool {
	matrix := get(parallel, "matrix")
	if !isKind(matrix, tree.KindSeq) {
		return false
	}
	for _, row := range matrix.ItemSlice() {
		if isKind(row, tree.KindMap) && hasAlias(row) {
			return true
		}
	}
	return false
}

// CrossPipelineDependency is Entry::Need::CrossPipelineDependency:
// {pipeline, job, artifacts, optional}.
var CrossPipelineDependency = &entry.Def{
	Name:     "CrossPipelineDependency",
	Upstream: needUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("pipeline", "job", "artifacts", "optional")),
		entry.Validates("pipeline", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("job", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("artifacts", entry.Boolean()).AllowNil(),
		entry.Validates("optional", entry.Boolean()).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		m := n.Normalized(n.Config())
		return merged(n, n.Config(), false, kv{"artifacts", artifactsOrNil(n, m)}, kv{"optional", bang(n.Attr("optional"), m)})
	},
}

// BridgeHash is the EE need of an upstream pipeline, of type bridge
// (ee-needs-bridge-pipeline-valid, ee-needs-bridge-pipeline-on-job): {pipeline},
// a present string (ee-needs-bridge-pipeline-unknown-key, -integer, -empty).
var BridgeHash = &entry.Def{
	Name: "BridgeHash",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("pipeline")),
		entry.Validates("pipeline", entry.Type(entry.ClassString), entry.Presence()),
	},
}

// CrossProjectDependency is the EE need of another project's job, of type
// cross_dependency (ee-needs-project-on-bridge): {project, ref, job, artifacts}
// (ee-needs-project-optional), the first three present strings
// (ee-needs-project-integers, -empty-strings, -missing-ref, -missing-job, -only),
// artifacts a boolean or nil, true unless false (ee-needs-project-artifacts-*,
// ee-needs-project-default-artifacts-valid).
var CrossProjectDependency = &entry.Def{
	Name: "CrossProjectDependency",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("project", "ref", "job", "artifacts")),
		entry.Validates("project", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("ref", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("job", entry.Type(entry.ClassString), entry.Presence()),
		entry.Validates("artifacts", entry.Boolean()).AllowNil(),
	},
	Value: func(n *entry.Node) *tree.Node {
		return merged(n, n.Config(), false, kv{"artifacts", artifactsOrNil(n, n.Normalized(n.Config()))})
	},
}

// needUnknown is Entry::Need::UnknownStrategy: no type, a nil value.
var needUnknown = &entry.Def{
	Name:     "UnknownStrategy",
	Upstream: needUpstream,
	Value:    func(*entry.Node) *tree.Node { return nil },
	Errors: func(n *entry.Node) []string {
		return []string{n.Location() + " has an unsupported type"}
	},
}

// artifactsOrNil is `artifacts || artifacts.nil?`.
func artifactsOrNil(n *entry.Node, m tree.Meta) *tree.Node {
	a := n.Attr("artifacts")
	if !isNil(a) { // a value, or false || false
		return a
	}
	if a == nil { // absent: GitLab's implicit artifacts: true
		return entry.Inject(true, "need artifacts: true", needUpstream+":76")
	}
	return tree.NewBool(true, m)
}

// bang is `!!v`.
func bang(v *tree.Node, m tree.Meta) *tree.Node {
	if isKind(v, tree.KindBool) {
		return v
	}
	if v == nil { // absent: GitLab's implicit optional: false
		return entry.Inject(false, "need optional: false", needUpstream+":77")
	}
	return tree.NewBool(truthy(v), m)
}

// has is config.key?(:key).
func has(c *tree.Node, key string) bool {
	_, ok := c.Get(key)
	return ok
}
