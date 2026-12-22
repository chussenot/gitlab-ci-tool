package simulate

import (
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/expr"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// Decision is a decision record with the comparisons of its clauses. Masked
// values are masked in all of it.
type Decision struct {
	prov.Decision
	// Comparisons are, for each clause, the comparisons its expression made.
	Comparisons [][]Comparison
}

// Comparison is one comparison of an expression: its operands as GitLab would
// inspect them, and the offset of the operator in the expression.
type Comparison struct {
	Left, Op, Right string
	Offset          int
	// AsText: the right operand of =~ or !~ is not a pattern, and the left one
	// was looked for in its text.
	AsText bool
	Result bool
}

// By names what decided, as the configuration spells it: a rule, a policy, or
// that nothing matched.
func (d *Decision) By() string {
	prefix, job := "", true
	if d.Subject.String() == "workflow" {
		prefix, job = "workflow:", false
	}
	var last prov.ClauseTrace
	if n := len(d.Clauses); n > 0 {
		last = d.Clauses[n-1]
	}
	policy := last.Kind == prov.ClauseOnly || last.Kind == prov.ClauseExcept
	switch i, matched := d.MatchedRule(); {
	case d.Default && d.Outcome == prov.OutcomeExcluded:
		return "GitLab's default `only: [branches, tags]`"
	case d.Default && !job:
		return "no workflow:rules"
	case d.Default:
		return "no rules, only or except"
	case matched:
		return fmt.Sprintf("%srules[%d]", prefix, i)
	case policy && strings.HasPrefix(d.Outcome, "when:"):
		return "its only and except"
	case policy:
		name, _, _ := strings.Cut(last.Expr, ":")
		return string(last.Kind) + ":" + name
	case d.Outcome == prov.OutcomeExcluded:
		return "no rule of its " + prefix + "rules matched"
	}
	return fmt.Sprintf("%srules[%d]", prefix, last.Rule)
}

// decision copies r's record with every masked value masked. The variables of
// s.ctx are those it read.
func (s *simulation) decision(r rules.Result) *Decision {
	d := &Decision{Decision: r.Decision}
	secret := func(name string) bool {
		v, ok := s.ctx.Variables.Get(name)
		return ok && v.Masked
	}
	reads := func(in []prov.VarRead) []prov.VarRead {
		var out []prov.VarRead
		for _, v := range in {
			if v.Source == "predefined" {
				v.Source = s.source(v.Name)
			}
			v.Name = s.scrub(v.Name) // diffs["ref"]
			if v.Value = s.scrub(v.Value); secret(v.Name) && v.Value != "" {
				v.Value = vars.MaskedString
			}
			out = append(out, v)
		}
		return out
	}
	operand := func(v expr.Value) string {
		if v.Variable() != "" && secret(v.Variable()) && v.Kind() != expr.Nil {
			return vars.MaskedString
		}
		return s.scrub(v.String())
	}
	d.Clauses = nil
	for i, c := range r.Decision.Clauses {
		c.Expr, c.Reason, c.Vars = s.scrub(c.Expr), s.scrub(c.Reason), reads(c.Vars)
		files := c.Files
		c.Files = nil
		for _, f := range files {
			c.Files = append(c.Files, s.scrub(f))
		}
		d.Clauses = append(d.Clauses, c)
		var cs []Comparison
		for _, x := range r.Comparisons[i] {
			cs = append(cs, Comparison{Left: operand(x.Left), Op: x.Op, Right: operand(x.Right), Offset: x.Offset, AsText: x.AsText, Result: x.Result})
		}
		d.Comparisons = append(d.Comparisons, cs)
	}
	d.Context.Read = reads(d.Context.Read)
	return d
}

// source says where the predefined variable name comes from: the entry or the
// field of the context that determines it, "predefined" when none does.
func (s *simulation) source(name string) string {
	for _, v := range s.opts.Context.Variables {
		if v.Name == name && v.Origin == "predefined" {
			return s.opts.Label + ": variables"
		}
	}
	if _, field := s.opts.Context.Derived(name); field != "" {
		return s.opts.Label + ": " + field
	}
	return "predefined"
}

func (s *simulation) scrub(text string) string { return vars.Scrub(text, s.secrets) }
