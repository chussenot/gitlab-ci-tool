// Upstream: lib/gitlab/ci/config/entry/bridge.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// bridgeAllowedWhen is Bridge::ALLOWED_WHEN.
var bridgeAllowedWhen = []string{"on_success", "on_failure", "always", "manual"}

// BridgeMatching is Bridge.matching?: a Hash under a name that does not
// start with "." and has `trigger` or `needs` (tried after JobMatching).
func BridgeMatching(name, config *tree.Node) bool {
	return matching(name, config) && (has(config, "trigger") || has(config, "needs"))
}

// bridgeNeeds is Bridge#bridge_needs: needs_value[:bridge].
func bridgeNeeds(v *entry.V) *tree.Node { return get(v.ChildValue("needs"), "bridge") }

// Bridge is Entry::Bridge, a job that triggers a downstream pipeline. Only
// its structure is checked: the content of `trigger` and `parallel` are
// keywords of a later slice, reported as TOOL.
var Bridge = &entry.Def{
	Name:     "Bridge",
	Upstream: "lib/gitlab/ci/config/entry/bridge.rb",
	Kind:     entry.Configurable,
	Attrs:    processableAttrs,
	Validations: append(processableValidations(),
		entry.Validates("config", entry.AllowedKeys(append([]string{"trigger", "parallel"}, processableAllowedKeys...)...)),
		entry.Validates("when", entry.Type(entry.ClassString),
			entry.Inclusion(bridgeAllowedWhen...).WithMessage("should be one of: "+strings.Join(bridgeAllowedWhen, ", "))).AllowNil(),
		entry.Validates("allow_failure", entry.Boolean()).AllowNil(),
		entry.Validate(func(v *entry.V) {
			if !v.Defined("trigger") && entry.Blank(bridgeNeeds(v)) {
				v.Add("config", "should contain either a trigger or a needs:pipeline")
			}
		}).On(entry.Composed),
		entry.Validate(func(v *entry.V) {
			if b := bridgeNeeds(v); !entry.Blank(b) && b.Len() != 1 {
				v.Add("config", "should contain at most one bridge need")
			}
		}).On(entry.Composed),
	),
	Children: append(processableChildren(),
		entry.Child{Key: "trigger", Def: laterSlice},
		entry.Child{Key: "needs", Def: Needs, Metadata: map[string]any{"allowed_needs": []string{"job", "bridge"}}},
		entry.Child{Key: "parallel", Def: laterSlice, Metadata: map[string]any{"allowed_strategies": []string{"matrix"}}},
	),
	Compose: processableCompose,
	Inherit: processableInherit,
	After:   processableAfter,
	Value: func(n *entry.Node) *tree.Node {
		m := n.Normalized(n.Config())
		needs := definedValue(n, "needs")
		ignore := n.Attr("allow_failure")
		if isNil(ignore) {
			ignore = boolValue(manualAction(n), nil, "ignored?", "lib/gitlab/ci/config/entry/bridge.rb:83-85")
		}
		scheduling := "stage"
		if n.Defined("needs") && !truthy(get(needs, "bridge")) {
			scheduling = "dag"
		}
		var parallel *tree.Node
		if n.Has("parallel") {
			parallel = childValue(n, "parallel")
		}
		return symMap(m, true, append(processableValue(n),
			kv{"trigger", definedValue(n, "trigger")},
			kv{"needs", needs},
			kv{"ignore", ignore},
			kv{"when", n.Attr("when")},
			kv{"scheduling_type", entry.Inject(tree.Symbol(scheduling), "scheduling_type", "lib/gitlab/ci/config/entry/bridge.rb:74")},
			kv{"parallel", parallel},
		)...)
	},
}
