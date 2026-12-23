// Upstream: lib/gitlab/ci/yaml_processor/dag.rb

package logic

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// checkCircularDependencies is check_circular_dependencies and
// Dag.check_circular_dependencies!: Ruby's TSort over the job needs (not rule
// needs), jobs in configuration order. TSort raises at the first cycle.
func (c *checker) checkCircularDependencies() {
	nodes := map[tree.RubyString][]tree.RubyString{}
	var order []tree.RubyString
	for _, j := range c.jobs {
		name := c.text(get(j.value, "name"))
		var needs []tree.RubyString
		for _, n := range items(get(get(j.value, "needs"), "job")) {
			needs = append(needs, c.text(get(n, "name")))
		}
		if _, seen := nodes[name]; !seen {
			order = append(order, name)
		}
		nodes[name] = needs
	}
	if msg, at := tsort(order, nodes); msg != "" {
		code, j := diag.LOGCycle, c.byName[at]
		if strings.HasPrefix(msg, "self-dependency") {
			code = diag.LOGSelfNeed
		}
		msg = "The pipeline has circular dependencies: " + msg
		if j == nil {
			c.out = append(c.out, diag.New(code, c.jobs[0].path, nil).WithGitLab(msg).WithMessage(msg))
			return
		}
		c.errorAt(code, j.path.Key("needs"), spanOf(get(j.value, "needs"), j.cfg), "%s", msg)
	}
}

// tsort is TSort.tsort_each with Dag's tsort_each_child: it returns the
// TSort::Cyclic message of the first cycle, and the job it is about, or "" and the zero name.
func tsort(order []tree.RubyString, nodes map[tree.RubyString][]tree.RubyString) (msg string, at tree.RubyString) {
	const done = -1
	ids := map[tree.RubyString]int{} // id_map; done stands for Ruby's nil
	var stack []tree.RubyString
	var visit func(node tree.RubyString) int
	visit = func(node tree.RubyString) int {
		nodeID := len(ids)
		minID := nodeID
		ids[node] = nodeID
		base := len(stack)
		stack = append(stack, node)
		if children, ok := nodes[node]; ok {
			for _, ch := range children {
				if ch == node {
					msg, at = "self-dependency: "+node.String(), node
					return minID
				}
			}
			for _, ch := range children {
				if id, seen := ids[ch]; seen {
					if id != done && id < minID {
						minID = id
					}
					continue
				}
				if sub := visit(ch); msg != "" {
					return minID
				} else if sub < minID {
					minID = sub
				}
			}
		}
		if nodeID == minID {
			comp := append([]tree.RubyString(nil), stack[base:]...)
			stack = stack[:base]
			for _, n := range comp {
				ids[n] = done
			}
			if len(comp) > 1 {
				q := make([]string, len(comp))
				for i, n := range comp {
					q[i] = n.Inspect()
				}
				msg, at = "topological sort failed: ["+strings.Join(q, ", ")+"]", comp[0]
			}
		}
		return minID
	}
	for _, n := range order {
		if _, seen := ids[n]; !seen {
			visit(n)
			if msg != "" {
				return msg, at
			}
		}
	}
	return "", at
}
