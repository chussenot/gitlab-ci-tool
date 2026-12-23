package cli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/explain"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/simulate"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

func runSimulate(inv *invocation) (int, error) {
	fs := newFlagSet("simulate")
	c := &config{cmd: "simulate", simulate: true}
	c.register(fs)
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	if c.format == "gitlab" {
		return 0, usagef("simulate", "--format gitlab is not available for simulate: want text or json")
	}
	format, err := c.checkFormat([]string{"text", "json"}, nil)
	if err != nil {
		return 0, err
	}
	s, err := c.run(inv, pos, prov.StageNone)
	if err != nil {
		return 0, err
	}
	if format == "json" {
		return exitFor(s), planEnvelope(inv, s, "simulate", s.planJSON(c.context))
	}
	fmt.Fprint(inv.stderr, render.Diagnostics(textDiagnostics(s.res.Diags.All()), s.names))
	fmt.Fprint(inv.stdout, s.planText(c.context))
	return exitFor(s), nil
}

// textDiagnostics rewords, for the text of simulate only, two things that read
// as more than they are; --format json keeps every message as it is.
func textDiagnostics(diags []diag.Diagnostic) []diag.Diagnostic {
	var out []diag.Diagnostic
	// The missing facts of one reader make one line.
	type group struct {
		at          int
		lacks, gets []string // does not give, does not determine; to give in variables, other
	}
	const asVariable = " in `variables`, with the value null if GitLab does not set it"
	groups := map[string]*group{}
	for _, d := range diags {
		// An error of check that simulate.Run found to be none of the pipeline.
		if d.Code == diag.KEYInvalid && d.Severity == diag.SeverityInfo {
			d.Message = "what `check` reports, not an error of this pipeline: " + d.Message
		}
		// The message is simulation.report's: "<lack>, read by <readers>: undecided; <give>".
		// shortcut: the parts are read back out of that text, upgrade when a diagnostic carries its fact as a field.
		lack, rest, ok := strings.Cut(d.Message, ", read by ")
		i := strings.LastIndex(rest, ": undecided; ")
		if d.Code != diag.RULMissingFact || d.Stage != prov.StageSimulate || !ok || i < 0 {
			out = append(out, d)
			continue
		}
		readers, give := rest[:i], rest[i+len(": undecided; "):]
		g := groups[readers]
		if g == nil {
			g = &group{at: len(out), lacks: make([]string, 2), gets: make([]string, 2)}
			groups[readers] = g
			out = append(out, d)
		} else {
			for _, r := range d.Related {
				if !slices.ContainsFunc(out[g.at].Related, func(x diag.Related) bool { return x.Label == r.Label && x.Span == r.Span }) {
					out[g.at] = out[g.at].WithRelated(r)
				}
			}
		}
		add := func(list *string, item string) {
			if *list != "" {
				*list += ", "
			}
			*list += item
		}
		if fact, ok := strings.CutPrefix(lack, "the context does not give "); ok {
			add(&g.lacks[0], fact)
		} else {
			add(&g.lacks[1], strings.TrimPrefix(lack, "the context does not determine "))
		}
		if name, ok := strings.CutSuffix(strings.TrimPrefix(give, "give "), asVariable); ok {
			add(&g.gets[0], name)
		} else if give = strings.TrimPrefix(give, "give "); !strings.Contains(g.gets[1], give) {
			add(&g.gets[1], give)
		}
		var lacks, gets []string
		for k, verb := range []string{"give ", "determine "} {
			if g.lacks[k] != "" {
				lacks = append(lacks, "does not "+verb+g.lacks[k])
			}
		}
		if g.gets[0] != "" {
			gets = append(gets, "give "+g.gets[0]+asVariable)
		}
		if g.gets[1] != "" {
			gets = append(gets, "give "+g.gets[1])
		}
		out[g.at].Message = "the context " + strings.Join(lacks, " and ") + ", read by " + readers + ": undecided; " + strings.Join(gets, "; ")
	}
	return out
}

// runWhyNot is explain --why-not JOB.
func runWhyNot(inv *invocation, q *query, name string) (int, error) {
	q.c.simulate = true
	s, err := q.c.run(inv, nil, prov.StageNone)
	if err != nil {
		return 0, err
	}
	p := s.plan
	var job *simulate.Job
	for i := range p.Jobs {
		if p.Jobs[i].Name == name {
			job = &p.Jobs[i]
		}
	}
	isJob := func(b *tree.Node) bool {
		n, _ := b.Get("name")
		return tree.TextOf(n, false).String() == name
	}
	if p.Outcome == simulate.FilteredByRules && job == nil || // rules can leave every include out
		s.res.Builds != nil && !slices.ContainsFunc(s.res.Builds.ItemSlice(), isJob) {
		return 0, failf("no such job: %s (the jobs of the configuration after parallel; a hidden job is not one)", name)
	}
	code := exitFor(s)
	if job != nil {
		// The question is about the job: it is answered unless its decision is open.
		if code = diag.ExitValid; job.Created == nil {
			code = diag.ExitIncomplete
		}
	}
	if q.format == "json" {
		all := s.planJSON(q.c.context)
		out := jsonWhyNot{Job: name, Pipeline: all.Pipeline, Workflow: all.Workflow}
		for i := range all.Jobs {
			if all.Jobs[i].Name == name {
				out.Created, out.Decision = all.Jobs[i].Created, all.Jobs[i].Decision
			}
		}
		return code, planEnvelope(inv, s, "explain", out)
	}
	emitDiagnostics(inv, s)
	fmt.Fprint(inv.stdout, s.whyNotText(name, job))
	return code, nil
}

func planEnvelope(inv *invocation, s *session, cmd string, v any) error {
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false) // expressions hold &&
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return failf("%s: %v", cmd, err)
	}
	envelope(inv, s, cmd, data.Bytes())
	return nil
}

// refText is the ref of a pipeline: "branch main".
func refText(p *evalctx.Pipeline) string {
	switch {
	case p.MergeRequest != nil:
		return fmt.Sprintf("merge request !%d from %s into %s", p.MergeRequest.IID, p.MergeRequest.SourceBranch, p.MergeRequest.TargetBranch)
	case p.Tag != "":
		return "tag " + p.Tag
	case p.Branch == "":
		return "ref not known"
	}
	return "branch " + p.Branch
}

// at is " at file:line:col", "" for a value with no position.
func (s *session) at(span prov.Span) string {
	if p := s.graph.Position(span); p != nil {
		return " at " + p.String()
	}
	return ""
}

// planText answers which jobs, and why, one line per job.
func (s *session) planText(context string) string {
	p := s.plan
	var sb strings.Builder
	fmt.Fprintf(&sb, "pipeline: %s\n", p.Outcome)
	switch {
	case p.Message != "":
		fmt.Fprintf(&sb, "  GitLab: %s\n", strings.ReplaceAll(p.Message, "\n", "\n          "))
	case p.Outcome == simulate.Crash:
		fmt.Fprintf(&sb, "  GitLab raises %s, and gives no message\n", p.Errors[0])
	case len(p.Errors) > 0:
		sb.WriteString("  certain errors (GitLab's message is not certain: it may hold more, or differ):\n")
		for _, e := range p.Errors {
			fmt.Fprintf(&sb, "    %s\n", strings.ReplaceAll(e, "\n", "\n    "))
		}
	}
	fmt.Fprintf(&sb, "context:  %s: %s, %s\n", context, cmp.Or(s.ectx.Pipeline.Source, "source not known"), refText(s.ectx.Pipeline))
	if p.Workflow != nil {
		fmt.Fprintf(&sb, "workflow: %s%s\n", p.Workflow.Outcome, s.by(p.Workflow))
	}
	if p.Jobs == nil {
		return sb.String()
	}
	if p.Workflow.Outcome != prov.OutcomeIncluded {
		fmt.Fprintf(&sb, "\nno job was evaluated: %s\n", strings.Join(jobNames(p.Jobs), ", "))
		return sb.String()
	}
	if p.Outcome == simulate.ConfigError || p.Outcome == simulate.Crash || p.Outcome == simulate.FilteredByRules {
		sb.WriteString("\nGitLab creates no pipeline. What the rules decide:\n")
	}
	if len(p.Stages) > 0 {
		sb.WriteString("\ncreated\n")
	}
	for _, stage := range p.Stages {
		fmt.Fprintf(&sb, "  %s\n", stage)
		for _, j := range p.Jobs {
			if j.Stage == stage && j.Created != nil && *j.Created {
				fmt.Fprintf(&sb, "    %s: %s%s\n", j.Name, attributes(j), s.by(j.Decision))
			}
		}
	}
	list := func(title string, keep func(simulate.Job) bool) {
		first := true
		for _, j := range p.Jobs {
			if !keep(j) {
				continue
			}
			if first {
				fmt.Fprintf(&sb, "\n%s\n", title)
				first = false
			}
			fmt.Fprintf(&sb, "  %s: %s\n", j.Name, s.reason(j.Decision))
		}
	}
	list("not created", func(j simulate.Job) bool { return j.Created != nil && !*j.Created })
	list("undecided", func(j simulate.Job) bool { return j.Created == nil })
	return sb.String()
}

func jobNames(jobs []simulate.Job) []string {
	var out []string
	for _, j := range jobs {
		out = append(out, j.Name)
	}
	return out
}

// attributes is what a created job has: "manual, allowed to fail, needs a, b".
func attributes(j simulate.Job) string {
	names := func(needs []simulate.Need) string {
		var out []string
		for _, n := range needs {
			name := n.Job
			if n.Created != nil && !*n.Created {
				name += " (not created)"
			}
			out = append(out, name)
		}
		return strings.Join(out, ", ")
	}
	out := "when " + j.When.Text
	if j.StartIn != nil {
		out += " in " + j.StartIn.Text
	}
	if j.AllowFailure != nil && j.AllowFailure.Text == "true" {
		out += ", allowed to fail"
	}
	if j.FailureReason != "" {
		out += ", already failed (" + j.FailureReason + ")"
	}
	switch {
	case len(j.Needs) > 0:
		out += ", needs " + names(j.Needs)
	case j.Needs != nil:
		out += ", needs no job of the pipeline"
	}
	if len(j.Dropped) > 0 { // the heading says they are not created
		var dropped []string
		for _, n := range j.Dropped {
			dropped = append(dropped, n.Job)
		}
		out += ", optional needs dropped: " + strings.Join(dropped, ", ")
	}
	return out
}

// by joins a decision to what it decided: ", by rules[0] at …".
func (s *session) by(d *prov.Decision) string {
	if d.Default {
		return ", " + simulate.By(d)
	}
	return ", by " + s.reason(d)
}

// reason is a decision on one line: the rule or policy that decided, its
// position and the clauses that made it, or every rule that did not match.
func (s *session) reason(d *prov.Decision) string {
	if d.Default {
		return simulate.By(d)
	}
	rule, matched := d.MatchedRule()
	last := len(d.Clauses) - 1
	single := false // one clause decided, By names it
	pos := d.Pos
	switch {
	case matched:
		single = true
	case last >= 0 && (d.Clauses[last].Result == prov.ResultUndecided || d.Outcome == prov.OutcomeExcluded && isPolicy(d.Clauses[last])):
		single, pos = true, d.Clauses[last].Pos
	}
	var clauses []string
	for i, c := range d.Clauses {
		switch {
		case matched && c.Rule != rule, single && !matched && i != last:
			continue // it did not decide
		case !single && !isPolicy(c) && c.Result == prov.ResultTrue:
			continue // another clause of its rule is false
		}
		clauses = append(clauses, s.clause(c, d.Outcome, single))
	}
	if matched && d.Outcome == prov.OutcomeExcluded {
		clauses = append(clauses, "when: never")
	}
	out := simulate.By(d) + s.at(pos)
	if len(clauses) > 0 {
		out += ": " + strings.Join(clauses, "; ")
	}
	return out
}

func isPolicy(c prov.ClauseTrace) bool {
	return c.Kind == prov.ClauseOnly || c.Kind == prov.ClauseExcept
}

// clause is one clause with its result and what it read. short leaves out the
// rule or policy and the position, which are already said.
func (s *session) clause(c prov.ClauseTrace, outcome string, short bool) string {
	text := strings.ReplaceAll(c.Expr, "\n", " ")
	switch {
	case isPolicy(c) && short:
		_, text, _ = strings.Cut(text, ": ")
	case isPolicy(c):
		text = string(c.Kind) + ":" + text
	case short:
		text = string(c.Kind) + ": " + text
	default:
		text = fmt.Sprintf("rules[%d] %s: %s", c.Rule, c.Kind, text)
	}
	if !short {
		text += s.at(c.Pos)
	}
	if outcome != prov.OutcomeUndecided && c.Result == prov.ResultUndecided { // GitLab raised
		text += " is an error"
	} else {
		text += " is " + c.Result.String()
	}
	var why []string
	if c.Reason != "" {
		why = append(why, c.Reason)
	}
	if len(c.Files) > 0 {
		files, more := c.Files, ""
		if len(files) > 3 {
			files, more = files[:3], fmt.Sprintf(" and %d more", len(files)-3)
		}
		why = append(why, "matches "+strings.Join(files, ", ")+more)
	}
	for _, v := range c.Vars {
		if v.State != prov.VarUnknown || c.Reason == "" { // else the reason says it
			why = append(why, s.variable(v))
		}
	}
	if len(why) > 0 {
		text += " (" + strings.Join(why, "; ") + ")"
	}
	return text
}

func (s *session) variable(v prov.VarRead) string {
	switch v.State {
	case prov.VarUnknown:
		return v.Name + " is not known"
	case prov.VarUndefined:
		return v.Name + " is not set"
	}
	out := fmt.Sprintf("%s=%q from %s%s", v.Name, v.Value, v.Source, s.originAt(v.Origin))
	for i, d := range v.Shadowed {
		if i == 0 {
			out += ", over "
		} else {
			out += ", "
		}
		out += d.Source + s.originAt(d.Origin)
	}
	return out
}

func (s *session) originAt(d *prov.Derivation) string {
	if p := s.originPosition(d); p != nil {
		return " at " + p.String()
	}
	return ""
}

func (s *session) originPosition(d *prov.Derivation) *explain.Position {
	if d == nil {
		return nil
	}
	for _, o := range d.Origins() {
		if span, ok := o.Pos(); ok {
			return s.graph.Position(span)
		}
	}
	return nil
}

// whyNotText is the whole decision that keeps a job out, or in; job is nil when
// the configuration is invalid or not checked.
func (s *session) whyNotText(name string, job *simulate.Job) string {
	p := s.plan
	if job == nil {
		return fmt.Sprintf("%s: not evaluated, the pipeline is %s\n", name, p.Outcome)
	}
	var sb strings.Builder
	d := job.Decision
	switch {
	case d == nil && job.Created == nil:
		d = p.Workflow
		fmt.Fprintf(&sb, "%s is undecided, as the whole pipeline is: %s\n", name, simulate.By(d))
	case d == nil:
		d = p.Workflow
		fmt.Fprintf(&sb, "%s is not created, as no job is: the pipeline is filtered by workflow:rules: %s\n", name, simulate.By(d))
	case job.Created == nil:
		fmt.Fprintf(&sb, "%s is undecided: %s\n", name, simulate.By(d))
	case !*job.Created:
		fmt.Fprintf(&sb, "%s is not created: %s\n", name, simulate.By(d))
	default:
		fmt.Fprintf(&sb, "%s is created: %s\n  decided by %s\n", name, attributes(*job), simulate.By(d))
		if p.Outcome != simulate.Created {
			fmt.Fprintf(&sb, "  but the pipeline is %s\n", p.Outcome)
		}
	}
	if d.Pos.IsValid() {
		fmt.Fprintf(&sb, "  the rule is%s", s.at(d.Pos))
		if d.Outcome == prov.OutcomeExcluded {
			sb.WriteString(", with when: never")
		}
		sb.WriteString("\n")
	}
	for _, c := range d.Clauses {
		vars := c.Vars
		c.Vars = nil
		fmt.Fprintf(&sb, "  %s\n", s.clause(c, d.Outcome, false))
		for _, x := range c.Comparisons {
			fmt.Fprintf(&sb, "    %s %s %s is %t\n", x.Left, x.Op, x.Right, x.Result)
		}
		for _, v := range vars {
			fmt.Fprintf(&sb, "    %s\n", s.variable(v))
		}
	}
	return sb.String()
}

// The JSON shapes: docs/reference/output-formats.md.
type (
	jsonPlan struct {
		Context  jsonPlanContext `json:"context"`
		Pipeline jsonPipeline    `json:"pipeline"`
		Workflow *jsonDecision   `json:"workflow"`
		Stages   []string        `json:"stages"`
		Jobs     []jsonPlanJob   `json:"jobs"`
	}
	jsonPlanContext struct {
		Label  string  `json:"label"`
		Source *string `json:"source"` // null: not known
		Ref    *string `json:"ref"`
	}
	jsonPipeline struct {
		Outcome string   `json:"outcome"`
		Message *string  `json:"message"`
		Errors  []string `json:"errors"`
	}
	jsonDecision struct {
		Outcome  string            `json:"outcome"`
		Matched  *int              `json:"matched"`
		Position *explain.Position `json:"position"`
		Default  bool              `json:"default"`
		Clauses  []jsonClause      `json:"clauses"`
	}
	jsonClause struct {
		Rule        int               `json:"rule"`
		Kind        prov.ClauseKind   `json:"kind"`
		Expression  string            `json:"expression"`
		Result      string            `json:"result"`
		Reason      *string           `json:"reason"`
		Variables   []jsonRead        `json:"variables"`
		Comparisons []jsonComparison  `json:"comparisons"`
		Files       []string          `json:"files"`
		Position    *explain.Position `json:"position"`
	}
	jsonRead struct {
		Name     string            `json:"name"`
		State    string            `json:"state"`
		Value    *string           `json:"value"`
		Source   *string           `json:"source"`
		Position *explain.Position `json:"position"`
		Shadowed []jsonShadowed    `json:"shadowed"`
	}
	jsonShadowed struct {
		Source   string            `json:"source"`
		Position *explain.Position `json:"position"`
	}
	jsonComparison struct {
		Left   jsonOperand `json:"left"`
		Op     string      `json:"op"`
		Right  jsonOperand `json:"right"`
		Offset int         `json:"offset"`
		AsText bool        `json:"as_text"`
		Result bool        `json:"result"`
	}
	jsonOperand struct {
		Kind     prov.OperandKind `json:"kind"`
		Value    *string          `json:"value"`
		Variable *string          `json:"variable"`
	}
	jsonPlanJob struct {
		Name         string            `json:"name"`
		Stage        string            `json:"stage"`
		Position     *explain.Position `json:"position"`
		Created      *bool             `json:"created"`
		Decision     *jsonDecision     `json:"decision"`
		When         *jsonValue        `json:"when,omitempty"`
		AllowFailure *jsonFlag         `json:"allow_failure,omitempty"`
		StartIn      *jsonValue        `json:"start_in,omitempty"`
		Needs        []jsonNeed        `json:"needs,omitzero"`
		Dropped      []jsonNeed        `json:"dropped_needs,omitempty"`
		Failure      string            `json:"failure_reason,omitempty"`
	}
	jsonValue struct {
		Value    string            `json:"value"`
		Position *explain.Position `json:"position"`
	}
	jsonFlag struct {
		Value    bool              `json:"value"`
		Position *explain.Position `json:"position"`
	}
	jsonNeed struct {
		Job       string            `json:"job"`
		Artifacts bool              `json:"artifacts"`
		Optional  bool              `json:"optional"`
		Created   *bool             `json:"created"`
		Position  *explain.Position `json:"position"`
	}
	jsonWhyNot struct {
		Job      string        `json:"job"`
		Created  *bool         `json:"created"`
		Decision *jsonDecision `json:"decision"`
		Pipeline jsonPipeline  `json:"pipeline"`
		Workflow *jsonDecision `json:"workflow"`
	}
)

func (s *session) planJSON(context string) jsonPlan {
	p, pipe := s.plan, s.ectx.Pipeline
	ref := pipe.Branch + pipe.Tag
	if m := pipe.MergeRequest; m != nil {
		ref = fmt.Sprintf("refs/merge-requests/%d/head", m.IID)
	}
	out := jsonPlan{
		Context:  jsonPlanContext{Label: context, Source: orNull(pipe.Source), Ref: orNull(ref)},
		Pipeline: jsonPipeline{Outcome: p.Outcome, Message: orNull(p.Message), Errors: p.Errors},
		Workflow: s.decisionJSON(p.Workflow), Stages: p.Stages,
	}
	for _, j := range p.Jobs {
		o := jsonPlanJob{
			Name: j.Name, Stage: j.Stage, Position: s.graph.Position(j.Pos), Created: j.Created, Decision: s.decisionJSON(j.Decision),
			When: s.valueJSON(j.When), StartIn: s.valueJSON(j.StartIn), Needs: s.needsJSON(j.Needs), Dropped: s.needsJSON(j.Dropped), Failure: j.FailureReason,
		}
		if a := j.AllowFailure; a != nil {
			o.AllowFailure = &jsonFlag{Value: a.Text == "true", Position: s.graph.Position(a.Pos)}
		}
		out.Jobs = append(out.Jobs, o)
	}
	return out
}

func (s *session) valueJSON(v *simulate.Value) *jsonValue {
	if v == nil {
		return nil
	}
	return &jsonValue{Value: v.Text, Position: s.graph.Position(v.Pos)}
}

func (s *session) needsJSON(needs []simulate.Need) []jsonNeed {
	if needs == nil {
		return nil
	}
	out := []jsonNeed{}
	for _, n := range needs {
		out = append(out, jsonNeed{Job: n.Job, Artifacts: n.Artifacts, Optional: n.Optional, Created: n.Created, Position: s.graph.Position(n.Pos)})
	}
	return out
}

func operandJSON(o prov.Operand) jsonOperand {
	out := jsonOperand{Kind: o.Kind, Variable: orNull(o.Variable)}
	if o.Kind != prov.OperandNil {
		out.Value = &o.Value
	}
	return out
}

func (s *session) decisionJSON(d *prov.Decision) *jsonDecision {
	if d == nil {
		return nil
	}
	out := &jsonDecision{Outcome: d.Outcome, Matched: d.Matched, Position: s.graph.Position(d.Pos), Default: d.Default, Clauses: []jsonClause{}}
	for _, c := range d.Clauses {
		j := jsonClause{
			Rule: c.Rule, Kind: c.Kind, Expression: c.Expr, Result: c.Result.String(), Reason: orNull(c.Reason),
			Variables: []jsonRead{}, Comparisons: []jsonComparison{}, Files: append([]string{}, c.Files...), Position: s.graph.Position(c.Pos),
		}
		for _, v := range c.Vars {
			r := jsonRead{Name: v.Name, State: v.State.String(), Source: orNull(v.Source), Position: s.originPosition(v.Origin), Shadowed: []jsonShadowed{}}
			if v.State == prov.VarDefined {
				r.Value = &v.Value
			}
			for _, sh := range v.Shadowed {
				r.Shadowed = append(r.Shadowed, jsonShadowed{Source: sh.Source, Position: s.originPosition(sh.Origin)})
			}
			j.Variables = append(j.Variables, r)
		}
		for _, x := range c.Comparisons {
			j.Comparisons = append(j.Comparisons, jsonComparison{Left: operandJSON(x.Left), Op: x.Op, Right: operandJSON(x.Right), Offset: x.Offset, AsText: x.AsText, Result: x.Result})
		}
		out.Clauses = append(out.Clauses, j)
	}
	return out
}
