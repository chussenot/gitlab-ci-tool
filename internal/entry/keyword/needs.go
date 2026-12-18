// Upstream: lib/gitlab/ci/config/entry/needs.rb
//
// The limit on cross-project needs is derived from the oracle recordings
// testdata/compat/keywords/ee-needs-project-{five-valid,six,five-pipeline-five-valid}.txtar
// (EE v19.7.0), not from GitLab source.

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// needsCrossLimit is NEEDS_CROSS_PIPELINE_DEPENDENCIES_LIMIT, and the same
// limit recorded for cross-project needs (ee-needs-project-five-valid, -six).
const needsCrossLimit = 5

// Needs is Entry::Needs (with the recorded EE limit), a job's, bridge's or rule's
// `needs:`: one Need per item. The parent's metadata allowed_needs lists the
// types it accepts. Its value groups the needs' values by type. Whether the
// needed jobs exist is checked later (stage 8).
var Needs = &entry.Def{
	Name:     "Needs",
	Upstream: "lib/gitlab/ci/config/entry/needs.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validate(func(v *entry.V) {
			c := v.Config()
			if !isKind(c, tree.KindMap) && !isKind(c, tree.KindSeq) {
				v.Add("config", "can only be a Hash or an Array")
			}
			if isKind(c, tree.KindMap) && c.Len() == 0 {
				v.Add("config", "can not be an empty Hash")
			}
			if numberParallelBuild(c) {
				v.Add("config", `cannot use "parallel: <number>".`)
			}
		}),
		entry.Validate(func(v *entry.V) {
			var extra []string
			allowed := strs(v.Node().Opt("allowed_needs"))
			for _, t := range needTypes(v.Node()) {
				ok := false
				for _, a := range allowed {
					ok = ok || a == t
				}
				if !ok {
					extra = append(extra, t)
				}
			}
			if len(extra) > 0 {
				v.Add("config", "uses invalid types: "+strings.Join(extra, ", "))
			}
		}).On(entry.Composed),
		crossLimit("pipeline").On(entry.Composed),
		crossLimit("project").On(entry.Composed), // EE, counted apart: ee-needs-project-five-pipeline-five-valid
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Need },
	Value: func(n *entry.Node) *tree.Node {
		types := needTypes(n)
		groups := make([]kv, len(types))
		for i, t := range types {
			var items []*tree.Node
			for _, c := range n.Children() {
				if needType[c.Def()] == t {
					v := c.Value()
					if v == nil {
						v = tree.NewNull(n.Normalized(c.Config()))
					}
					items = append(items, v)
				}
			}
			groups[i] = kv{t, tree.NewSeq(items, n.Normalized(n.Config()))}
		}
		return symMap(n.Normalized(n.Config()), false, groups...)
	},
}

// crossLimit is the check that at most five cross-dependency needs have a
// pipeline (CE) or a project (EE, as recorded).
func crossLimit(key string) entry.Validation {
	return entry.Validate(func(v *entry.V) {
		count := 0
		for _, c := range v.Node().Children() {
			if needType[c.Def()] == "cross_dependency" && truthy(get(c.Value(), key)) {
				count++
			}
		}
		if count > needsCrossLimit {
			v.Add("config", "must be less than or equal to 5")
		}
	})
}

// needTypes are the types of the needs, in order of first appearance
// (group_by's key order), untyped ones left out.
func needTypes(n *entry.Node) []string {
	var types []string
	seen := map[string]bool{}
	for _, c := range n.Children() {
		if t := needType[c.Def()]; t != "" && !seen[t] {
			seen[t] = true
			types = append(types, t)
		}
	}
	return types
}

// numberParallelBuild is Needs#number_parallel_build?.
func numberParallelBuild(c *tree.Node) bool {
	numeric := func(h *tree.Node) bool {
		if !isKind(h, tree.KindMap) {
			return false
		}
		p, _ := h.Get("parallel")
		return isKind(p, tree.KindInt) || isKind(p, tree.KindFloat)
	}
	if isKind(c, tree.KindSeq) {
		for _, it := range c.Items() {
			if numeric(it) {
				return true
			}
		}
		return false
	}
	return numeric(c)
}
