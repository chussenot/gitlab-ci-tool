// Upstream: lib/gitlab/ci/config.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Composed returns what Gitlab::Ci::Config hands on from a Root run res:
// {stages, variables, workflow, jobs}, read as Config#stages,
// Config#root_variables_with_data, the workflow entry's rules, name and
// auto_cancel, and Config#jobs. A part whose entry is invalid is null, as
// the `*_value` readers return; nil when the composition raised.
func Composed(res *entry.Result) *tree.Node {
	if res == nil || res.Root == nil {
		return nil
	}
	r := res.Root
	part := func(key string, f func(*entry.Node) *tree.Node) *tree.Node {
		c := r.Child(key)
		if c == nil || !c.Valid() {
			return nil
		}
		return f(c)
	}
	workflow := func(w *entry.Node) *tree.Node {
		return symMap(w.Normalized(w.Config()), false,
			kv{"rules", childValue(w, "rules")}, kv{"name", w.Attr("name")}, kv{"auto_cancel", childValue(w, "auto_cancel")})
	}
	return symMap(r.Normalized(r.Config()), false,
		kv{"stages", part("stages", (*entry.Node).Value)},
		kv{"variables", part("variables", variablesValueWithData)},
		kv{"workflow", part("workflow", workflow)},
		kv{"jobs", part("jobs", (*entry.Node).Value)})
}
