// Upstream: lib/gitlab/ci/config/external/rules.rb
// Upstream: lib/gitlab/ci/build/rules.rb
// Upstream: lib/gitlab/ci/build/rules/rule.rb
// Upstream: lib/gitlab/ci/pipeline/seed/build.rb
// Upstream: lib/gitlab/ci/pipeline/chain/evaluate_workflow_rules.rb

// Package rules decides what a pipeline has: an include by its
// `include:rules` (Include), the pipeline by `workflow:rules` (Workflow) and a
// job by its `rules`, or its `only` and `except` (Job). It takes the values the
// entry stage composed, already validated, and the variables of internal/vars.
//
// Every evaluation is a prov.Decision (ADR-0015), whose trace holds each
// clause evaluated, in GitLab's order, up to the one that decided. The first
// clause that reads a fact the context does not give ends it undecided
// (*UndecidedError), an error GitLab raises ends it failed (*ParseError; the
// pipeline is then excluded, as GitLab filters it), and what the tool does not reproduce ends it undecided too (*UnsupportedError),
// never with a guess: an expression construct internal/expr does not port, a
// regular expression outside internal/rubycompat/onigmo, `exists:project`, a
// repository it cannot list, and a NUL byte or invalid UTF-8 in a glob or a
// path.
//
// It is layer L1.
package rules

import (
	"errors"
	"fmt"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// Context is what rules read.
type Context struct {
	// Facts gives the changed paths, the diffs against other refs, the
	// pipeline and the project.
	Facts evalctx.Context
	// Label names the context in the decisions, as vars.Builder.Label does.
	Label string
	// Variables are the raw variables (variables_hash) of what is decided:
	// vars.Builder's Include, Workflow or Job.
	Variables vars.Collection
	// Files lists the files of the context's project at its SHA, sorted
	// (ls_files); nil when the context has no project. It is called once per
	// `exists` evaluated.
	Files func() ([]string, error)
	// Undetermined, when set, reports a variable not in Variables whose value
	// is unknown rather than null.
	Undetermined func(name string) bool
	// Unset, when set, is called for each variable read but not set.
	Unset func(name string)
}

// Result is one evaluation.
type Result struct {
	Decision prov.Decision
	// Rule is the rule that matched, nil when none did.
	Rule *tree.Node
	// Variables are the `variables` of the rule that matched, to merge
	// (vars.Merge) over the job's, or for workflow:rules over the root's.
	Variables []vars.Variable
	// Err is why the decision is undecided or failed: an *UndecidedError, an
	// *UnsupportedError or a *ParseError. It is also the *ParseError GitLab
	// swallows when it filters a pipeline for it; nil otherwise.
	Err error
}

// JobResult is the evaluation of a job.
type JobResult struct {
	Result
	// Attributes are the job's build attributes with what the rule that
	// matched sets: when, allow_failure, options:start_in, interruptible, and
	// needs_attributes with its scheduling_type. nil unless the job is in the
	// pipeline.
	Attributes *tree.Node
}

// UnsupportedError is a clause the tool does not evaluate.
type UnsupportedError struct {
	// Feature is the feature id of the TOOL diagnostic.
	Feature string
	// What names the construct.
	What string
	// At is the value the construct was met in.
	At *tree.Node
}

func (e *UnsupportedError) Error() string { return e.What + " is not evaluated" }

// UndecidedError is a clause reading a fact the context does not give: the
// decision is neither a match nor a miss.
type UndecidedError struct {
	// Fact names it: a variable, or a field of the context (changed_paths,
	// diffs["ref"], project.default_branch, project.full_path,
	// project.kubernetes_active), or a name of `not_known`.
	Fact string
	// Need is, for a variable another field of the context would give, that
	// field (vars.Variable.Need).
	Need string
	At   *tree.Node
}

func (e *UndecidedError) Error() string {
	if e.Need != "" {
		return e.Fact + " is not known: the context does not give " + e.Need
	}
	return e.Fact + " is not given"
}

// ParseError is Clause::ParseError: GitLab's error for the rule.
type ParseError struct {
	Message string
	At      *tree.Node
}

func (e *ParseError) Error() string { return e.Message }

// Include is External::Rules#evaluate on the composed `include:rules` of the
// include at subject: OutcomeIncluded when the first rule that matches has not
// `when: never`, OutcomeExcluded otherwise.
func Include(subject prov.Path, rules *tree.Node, ctx Context) Result {
	e := evaluation{ctx: ctx, include: true}
	e.d.Subject = subject
	return e.rules(rules, "", "include:rules:variables", func(string) string { return prov.OutcomeIncluded })
}

// Workflow is the evaluation of the composed `workflow`: OutcomeIncluded when
// the pipeline goes on, OutcomeExcluded when GitLab filters it. A clause that
// raises Clause::ParseError filters it too, whatever the rules after it: no rule
// matched, Err is the *ParseError and the last clause, undecided because it gave
// no result, has its message as the reason. GitLab does not show that error.
func Workflow(workflow *tree.Node, ctx Context) Result {
	e := evaluation{ctx: ctx}
	e.d.Subject = prov.KeyPath("workflow")
	list := get(workflow, "rules")
	if list == nil {
		e.d.Default = true
		return e.end(prov.OutcomeIncluded)
	}
	// Rule.fabricate_list reads them all before it evaluates one.
	if i := slices.IndexFunc(list.ItemSlice(), NullRule); i >= 0 {
		return e.fail(&UnsupportedError{Feature: "workflow.rules", What: "a null rule of `workflow:rules` (GitLab raises NoMethodError)", At: list.ItemSlice()[i]})
	}
	r := e.rules(list, "always", "workflow:rules:variables", func(string) string { return prov.OutcomeIncluded })
	if r.Decision.Outcome == prov.OutcomeFailed {
		// Rules#evaluate gives `when: never` with the errors, and only
		// Seed::Build reads them.
		r.Decision.Outcome = prov.OutcomeExcluded
	}
	return r
}

// Job is Seed::Build#included? on the build attributes of a job
// (engine.Result.Builds): "when:<value>" when it is in the pipeline,
// OutcomeExcluded when it is not. The variables of the context are the job's
// before its rules (vars.Builder.Job).
func Job(build *tree.Node, ctx Context) JobResult {
	e := evaluation{ctx: ctx}
	e.d.Subject = prov.KeyPath(textOf(get(build, "name")))
	when := textOf(get(build, "when"))
	list := get(build, "rules")
	only, except := get(build, "only"), get(build, "except")
	var r Result
	switch {
	case list != nil:
		r = e.rules(list, when, "rules:variables", func(when string) string { return "when:" + when })
	case only != nil || except != nil:
		r = e.policies(only, except, "when:"+when)
	default:
		e.d.Default = true
		r = e.end("when:" + when)
	}
	out := JobResult{Result: r}
	if r.Err == nil && r.Decision.Outcome != prov.OutcomeExcluded {
		out.Attributes = attributes(build, r.Rule)
	}
	return out
}

// evaluation is one decision under way.
type evaluation struct {
	ctx Context
	// include: the clauses of include:rules have their own feature id.
	include bool
	d       prov.Decision
	// expanded is variables_hash_expanded, once something needed it.
	expanded vars.Collection
}

// end is the result of a decision that was reached.
func (e *evaluation) end(outcome string) Result {
	e.d.Outcome = outcome
	e.d.Context.Label = e.ctx.Label
	return Result{Decision: e.d}
}

// fail is the result of a decision err ended.
func (e *evaluation) fail(err error) Result {
	outcome := prov.OutcomeUndecided
	var parse *ParseError
	if errors.As(err, &parse) {
		outcome = prov.OutcomeFailed
	}
	r := e.end(outcome)
	r.Err = err
	return r
}

// rules is Rules#evaluate: the first rule whose clauses all hold, tried in the
// order of its keys, gives `when`.
func (e *evaluation) rules(list *tree.Node, defaultWhen, source string, outcome func(when string) string) Result {
	for i, rule := range list.ItemSlice() {
		ok, err := e.matches(i, rule)
		if err != nil {
			return e.fail(err)
		}
		if !ok {
			continue
		}
		when := defaultWhen
		if w := get(rule, "when"); w != nil {
			when = textOf(w)
		}
		e.d.Matched, e.d.Pos = &i, rule.Span()
		o := prov.OutcomeExcluded
		if when != "never" {
			o = outcome(when)
		}
		r := e.end(o)
		r.Rule, r.Variables = rule, vars.FromYAML(get(rule, "variables"), source)
		return r
	}
	return e.end(prov.OutcomeExcluded)
}

// NullRule reports that GitLab raises a NoMethodError on a composed rule: it is
// null, which the entries of `include:rules` and `workflow:rules` accept.
func NullRule(rule *tree.Node) bool { return rule == nil || rule.Kind() == tree.KindNull }

func (e *evaluation) matches(i int, rule *tree.Node) (bool, error) {
	if rule.Kind() != tree.KindMap {
		return false, nil
	}
	for k, v := range rule.Map().All() {
		c := prov.ClauseTrace{Rule: i, Pos: v.Span()}
		var eval func(*trace) (bool, error)
		switch tree.KeyString(k) {
		case "if":
			c.Kind, c.Expr = prov.ClauseIf, textOf(v)
			eval = func(t *trace) (bool, error) { return t.expression(v) }
		case "changes":
			c.Kind, c.Expr = prov.ClauseChanges, patterns(v)
			eval = func(t *trace) (bool, error) { return t.changes(v) }
		case "exists":
			c.Kind, c.Expr = prov.ClauseExists, patterns(v)
			eval = func(t *trace) (bool, error) { return t.exists(v) }
		default: // an attribute
			continue
		}
		if ok, err := e.clause(c, eval); err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// clause evaluates one clause and records it.
func (e *evaluation) clause(c prov.ClauseTrace, eval func(*trace) (bool, error)) (bool, error) {
	t := trace{ClauseTrace: c, e: e}
	ok, err := eval(&t)
	if err != nil {
		t.Reason = err.Error()
	} else {
		t.Result = prov.ResultOf(ok)
	}
	slices.Sort(t.Files)
	e.d.Clauses = append(e.d.Clauses, t.ClauseTrace)
	e.contextReads(t.Vars)
	return ok, err
}

// contextReads adds what the context gave, or did not, to the decision's
// ContextRef: everything the configuration does not define.
func (e *evaluation) contextReads(reads []prov.VarRead) {
	for _, r := range reads {
		if r.Origin == nil && !hasRead(e.d.Context.Read, r.Name) {
			e.d.Context.Read = append(e.d.Context.Read, r)
		}
	}
}

func hasRead(reads []prov.VarRead, name string) bool {
	return slices.ContainsFunc(reads, func(r prov.VarRead) bool { return r.Name == name })
}

// attributes is Seed::Build#attributes for what Rules::Result sets: a rule's
// values are the rule's own nodes, so each keeps the place it was written at.
func attributes(build, rule *tree.Node) *tree.Node {
	if rule == nil {
		return build
	}
	b := build.Map().Builder()
	set := func(b *tree.MapBuilder, key string, v *tree.Node) {
		if v != nil {
			b.Set(tree.NewSym(key, tree.Meta{Deriv: v.Derivation()}), v)
		}
	}
	set(b, "when", get(rule, "when"))
	set(b, "allow_failure", get(rule, "allow_failure"))
	set(b, "interruptible", get(rule, "interruptible"))
	if needs := get(get(rule, "needs"), "job"); needs != nil {
		set(b, "needs_attributes", needs)
		if needs.Len() > 0 {
			set(b, "scheduling_type", tree.NewSym("dag", tree.Meta{Deriv: prov.New(prov.Spec{
				Op: prov.OpNormalize, Stage: prov.StageNormalized, Inputs: []*prov.Derivation{needs.Derivation()},
				Detail: prov.NormalizeDetail{Entry: "Build::Rules::Result"},
			})}))
		}
	}
	if options := get(build, "options"); options != nil {
		o := options.Map().Builder()
		set(o, "start_in", get(rule, "start_in"))
		if get(rule, "allow_failure") != nil {
			// allow_failure_criteria_attributes: the rule's allow_failure wins
			// over the job's exit codes.
			o.Delete(tree.NewSym("allow_failure_criteria", tree.Meta{Deriv: options.Derivation()}))
		}
		set(b, "options", options.WithMap(o.Freeze()))
	}
	return build.WithMap(b.Freeze())
}

// feature is the feature id of a TOOL diagnostic for a construct of clause.
func (e *evaluation) feature(clause string) string {
	if e.include {
		return "include.rules"
	}
	return clause
}

// get is hash[key] where n is a Hash; nil for a null value.
func get(n *tree.Node, key string) *tree.Node {
	if n == nil || n.Kind() != tree.KindMap {
		return nil
	}
	if v, ok := n.Get(key); ok && v.Kind() != tree.KindNull {
		return v
	}
	return nil
}

func textOf(n *tree.Node) string { return tree.TextOf(n, false).String() }

// binary is an *UnsupportedError for a value that is, or holds, a non-ASCII
// !!binary String: GitLab compares it with UTF-8 text, never equal to it, and
// raises on some of the comparisons.
func (e *evaluation) binary(v *tree.Node, feature string) error {
	for _, it := range items(v) {
		if tree.TextOf(it, false).IsBinary() {
			return &UnsupportedError{Feature: e.feature(feature), What: "a clause holding a non-ASCII !!binary string", At: it}
		}
	}
	return nil
}

// items is Kernel#Array for a String, an Array or nil.
func items(v *tree.Node) []*tree.Node {
	switch {
	case v == nil || v.Kind() == tree.KindNull:
		return nil
	case v.Kind() == tree.KindSeq:
		return v.ItemSlice()
	}
	return []*tree.Node{v}
}

func stringsOf(v *tree.Node) []string {
	var out []string
	for _, it := range items(v) {
		out = append(out, textOf(it))
	}
	return out
}

func quoted(s string) string { return fmt.Sprintf("%q", s) }
