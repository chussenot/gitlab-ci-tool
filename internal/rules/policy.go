// Upstream: lib/gitlab/ci/build/policy.rb
// Upstream: lib/gitlab/ci/build/policy/refs.rb
// Upstream: lib/gitlab/ci/build/policy/variables.rb
// Upstream: lib/gitlab/ci/build/policy/changes.rb
// Upstream: lib/gitlab/ci/build/policy/kubernetes.rb

package rules

import (
	"errors"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/untrusted"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const onlyExcept = "only-except"

// policies is all_of_only? && none_of_except?: every policy of only holds and
// none of except does, in the order they are written; outcome is the job's when
// they do. A clause's Rule is the index of the policy in its `only` or
// `except`. A decision by GitLab's default `only` alone has no clause.
func (e *evaluation) policies(only, except *tree.Node, outcome string) Result {
	for _, p := range []struct {
		kind   prov.ClauseKind
		policy *tree.Node
	}{{prov.ClauseOnly, only}, {prov.ClauseExcept, except}} {
		// Policy.fabricate, before any is evaluated.
		if v, ok := lookup(p.policy, "kubernetes"); ok && v.Kind() == tree.KindNull {
			_, err := e.clause(prov.ClauseTrace{Kind: p.kind, Expr: "kubernetes: null", Pos: v.Span()}, func(*trace) (bool, error) {
				return false, &UnsupportedError{Feature: onlyExcept, What: "a null `" + string(p.kind) + ":kubernetes` (GitLab raises NoMethodError)", At: p.policy}
			})
			return e.fail(err)
		}
	}
decided:
	for _, p := range []struct {
		kind   prov.ClauseKind
		policy *tree.Node
		want   bool
	}{{prov.ClauseOnly, only, true}, {prov.ClauseExcept, except, false}} {
		if p.policy == nil || p.policy.Kind() != tree.KindMap {
			continue
		}
		i := 0
		for k, v := range p.policy.Map().All() {
			name := tree.KeyString(k)
			ok, err := e.clause(prov.ClauseTrace{Rule: i, Kind: p.kind, Expr: name + ": " + strings.Join(stringsOf(v), ", "), Pos: v.Span()},
				func(t *trace) (bool, error) { return t.policy(name, v) })
			switch {
			case err != nil:
				return e.fail(err)
			case ok != p.want:
				outcome = prov.OutcomeExcluded
				break decided
			}
			i++
		}
	}
	if except == nil && defaultOnly(only) {
		e.d.Default, e.d.Clauses = true, nil
	}
	return e.end(outcome)
}

// defaultOnly reports that only is Entry::Policy::DEFAULT_ONLY, not written.
func defaultOnly(only *tree.Node) bool {
	refs := get(only, "refs")
	return refs != nil && only.Len() == 1 && refs.Derivation().Op() == prov.OpInject
}

func lookup(n *tree.Node, key string) (*tree.Node, bool) {
	if n == nil || n.Kind() != tree.KindMap {
		return nil, false
	}
	return n.Get(key)
}

func (t *trace) policy(name string, v *tree.Node) (bool, error) {
	if err := t.e.binary(v, onlyExcept); err != nil {
		return false, err
	}
	switch name {
	case "refs":
		return t.refs(v)
	case "variables":
		for _, it := range items(v) {
			if ok, err := t.expression(it); ok || err != nil {
				return ok, err
			}
		}
		return false, nil
	case "changes":
		return t.changesPolicy(v)
	case "kubernetes":
		active, state := t.e.ctx.Facts.KubernetesActive.Get()
		t.fact("project.kubernetes_active", map[bool]string{true: "true", false: "false"}[active], state)
		if state == evalctx.Unknown {
			return false, &UndecidedError{Fact: "project.kubernetes_active", At: v}
		}
		return active, nil
	}
	return false, &UnsupportedError{Feature: onlyExcept, What: "the policy `" + name + "`", At: v}
}

// changesPolicy is Policy::Changes: no expansion, no limit of comparisons, and
// an empty diff matches nothing.
func (t *trace) changesPolicy(v *tree.Node) (bool, error) {
	changed, state := t.e.ctx.Facts.ChangedPaths.Get()
	switch state {
	case evalctx.Unknown:
		return false, &UndecidedError{Fact: "changed_paths", At: v}
	case evalctx.Absent:
		t.Reason = "GitLab has no diff for this pipeline: the policy holds"
		return true, nil
	}
	globs, shown := stringsOf(v), map[string]string{}
	for _, g := range globs {
		shown[g] = g
	}
	if err := t.glob(changed, globs, shown, v); err != nil {
		return false, err
	}
	if len(t.Files) == 0 {
		t.Reason = "no path of the diff matches"
		if len(changed) == 0 {
			t.Reason = "the diff is empty"
		}
	}
	return len(t.Files) > 0, nil
}

// fact records a field of the context a clause read.
func (t *trace) fact(name, value string, state evalctx.State) {
	r := prov.VarRead{Name: name, Source: t.e.ctx.Label}
	switch state {
	case evalctx.Given:
		r.State, r.Value = prov.VarDefined, value
	case evalctx.Absent:
		r.State = prov.VarUndefined
	}
	t.read(r)
}

// refs is Policy::Refs.
func (t *trace) refs(v *tree.Node) (bool, error) {
	for _, it := range items(v) {
		ok, err := t.ref(it)
		if err != nil {
			return false, err
		}
		if ok {
			t.Reason = "`" + textOf(it) + "` matches"
			return true, nil
		}
	}
	return false, nil
}

func (t *trace) ref(it *tree.Node) (bool, error) {
	facts := t.e.ctx.Facts
	p := facts.Pipeline
	if p == nil {
		return false, &UndecidedError{Fact: "pipeline", At: it}
	}
	set := func(name, value string) bool {
		state := evalctx.Absent
		if value != "" {
			state = evalctx.Given
		}
		t.fact(name, value, state)
		return value != ""
	}
	pattern, path, hasPath := strings.Cut(textOf(it), "@")
	if hasPath {
		if facts.Project == "" {
			t.fact("project.full_path", "", evalctx.Unknown)
			return false, &UndecidedError{Fact: "project.full_path", At: it}
		}
		if set("project.full_path", facts.Project); facts.Project != path {
			return false, nil
		}
	} else if pattern == "" { // "".split('@', 2) has no pattern
		return false, nil
	}
	if p.Source == "" {
		t.fact("pipeline.source", "", evalctx.Unknown)
		return false, &UndecidedError{Fact: evalctx.NotKnownSource, At: it}
	}
	// The ref of a merge request pipeline is neither a branch nor a tag.
	refKnown := p.RefKnown() || p.Source == "merge_request_event"
	if !refKnown && (pattern == "tags" || pattern == "branches") {
		t.fact("pipeline.branch", "", evalctx.Unknown)
		return false, &UndecidedError{Fact: evalctx.NotKnownRef, At: it}
	}
	if set("pipeline.tag", p.Tag) && pattern == "tags" {
		return true, nil
	}
	if set("pipeline.branch", p.Branch) && pattern == "branches" {
		return true, nil
	}
	set("pipeline.source", p.Source)
	source := strings.TrimSuffix(p.Source, "_event")
	plural := source + "s" // String#pluralize, for the sources evalctx takes
	if source == "push" {
		plural = "pushes"
	}
	if pattern == source || pattern == plural {
		return true, nil
	}
	if !refKnown {
		return false, &UndecidedError{Fact: evalctx.NotKnownRef, At: it}
	}
	ref := p.Branch + p.Tag
	if ref == "" { // a merge request pipeline
		return false, nil
	}
	re, err := untrusted.FromRubySyntax(pattern)
	switch {
	case err == nil:
		return re.MatchString(ref), nil
	case errors.Is(err, untrusted.ErrInvalid):
		return pattern == ref, nil
	}
	return false, &UnsupportedError{Feature: onlyExcept, What: "the regular expression of the ref `" + pattern + "`", At: it}
}
