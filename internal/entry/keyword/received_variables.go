// Upstream: lib/gitlab/ci/variables/helpers.rb
// Upstream: lib/gitlab/ci/yaml_processor/result.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// ReceivedVariables is Result#yaml_variables_for(job) on composed entries:
// inherit_yaml_variables(from: the root variables with data, to: the job's
// job_variables, inheritance: its root_variables_inheritance). It returns the
// list of {key, value[, raw]} the job receives: its own variables first, then
// the globals inherit:variables allows and the job does not set. A received
// global has an inherit-variables derivation from the global, naming the
// inherit:variables setting (zero when implicit); a job variable that
// overrides a global it would have received has one too, with the global as
// shadowed. It returns nil for an inherit:variables that is neither a boolean
// nor an array, or an invalid variable: an invalid configuration, which
// GitLab never reaches.
func ReceivedVariables(root, job *entry.Node) *tree.Node {
	m := job.Normalized(job.Config())
	own := variablesValueWithData(job.Child("variables"))
	globals := variablesValueWithData(root.Child("variables"))
	if own == nil || globals == nil {
		return nil
	}
	text := func(n *tree.Node) tree.RubyString { return tree.TextOf(n, false) }
	setting := inheritVariablesValue(job.Child("inherit"))
	allowed := func(tree.RubyString) (bool, *tree.Node) { return true, setting }
	switch {
	case setting == nil:
		// Hash#fetch(:root_variables_inheritance, true): absent when nil.
	case isKind(setting, tree.KindBool):
		b, _ := setting.Bool()
		allowed = func(tree.RubyString) (bool, *tree.Node) { return b, setting }
	case isKind(setting, tree.KindSeq):
		allowed = func(key tree.RubyString) (bool, *tree.Node) {
			for _, it := range setting.Items() {
				if isStr(it) && text(it) == key {
					return true, it
				}
			}
			return false, nil
		}
	default:
		return nil
	}
	var items []*tree.Node
	seen := map[tree.RubyString]bool{}
	gotGlobal := map[tree.RubyString]*tree.Node{}
	for k, data := range globals.Map().All() {
		if ok, _ := allowed(text(k)); ok {
			gotGlobal[text(k)] = data
		}
	}
	add := func(k, data *tree.Node, d *prov.Derivation) {
		key := text(k)
		if seen[key] {
			return // uniq { |var| var[:key] }: the first wins
		}
		seen[key] = true
		b := tree.NewMapBuilder(1 + data.Len())
		b.Set(entry.SymKey("key"), k)
		for dk, dv := range data.Map().All() {
			b.Set(dk, dv)
		}
		items = append(items, b.Node(tree.Meta{Span: data.Span(), Deriv: d}))
	}
	inherited := func(key tree.RubyString, global *tree.Node, shadowed ...*prov.Derivation) *prov.Derivation {
		_, via := allowed(key)
		var span prov.Span
		if via != nil {
			span = via.Span()
		}
		return prov.New(prov.Spec{Op: prov.OpInheritVariables, Stage: prov.StageComposed,
			Inputs: []*prov.Derivation{global.Derivation()}, Shadowed: shadowed,
			Detail: prov.InheritVariablesDetail{Variable: key.String(), Inherit: span}})
	}
	for k, data := range own.Map().All() {
		d := data.Derivation()
		if g, ok := gotGlobal[text(k)]; ok {
			d = inherited(text(k), data, g.Derivation())
		}
		add(k, data, d)
	}
	for k, data := range globals.Map().All() {
		if _, ok := gotGlobal[text(k)]; ok {
			add(k, data, inherited(text(k), data))
		}
	}
	return tree.NewSeq(items, m)
}
