// Upstream: lib/gitlab/ci/pipeline/chain/config/process.rb
// Upstream: lib/gitlab/ci/pipeline/chain/evaluate_workflow_rules.rb
// Upstream: lib/gitlab/ci/pipeline/chain/seed.rb
// Upstream: lib/gitlab/ci/pipeline/chain/populate.rb
// Upstream: lib/gitlab/ci/pipeline/chain/populate_metadata.rb
// Upstream: lib/gitlab/ci/pipeline/seed/pipeline.rb
// Upstream: lib/gitlab/ci/pipeline/seed/stage.rb

// Package simulate answers which pipeline GitLab would create for a composed
// configuration in the context of one pipeline, and why: the outcome, the
// decision of `workflow:rules`, and for every job whether the pipeline has it,
// by which rule, with what `when`, `allow_failure` and `needs`. It follows
// GitLab's creation chain (Config::Process, EvaluateWorkflowRules, Seed,
// Populate); internal/rules makes the decisions.
//
// A decision that reads a fact the context does not give is undecided, and so
// is the pipeline, unless an error of the decided jobs is certain whatever the
// others do. What the tool does not reproduce is a TOOL diagnostic. No masked
// value is in a Plan or in the diagnostics it adds.
//
// It is layer L4.
package simulate

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/sanitize"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// The outcomes of a pipeline: created, or GitLab's failure reasons, or a crash,
// or undecided.
const (
	Created            = "created"
	FilteredByWorkflow = "filtered_by_workflow_rules"
	FilteredByRules    = "filtered_by_rules"
	ConfigError        = "config_error"
	// Crash: GitLab raises while it seeds the jobs, and nothing rescues it.
	// There is no pipeline, not even a failed one, and no message.
	Crash     = "crash"
	Undecided = "undecided"
)

const (
	workflowMessage = "The pipeline did not run. Review the workflow:rules configuration for the pipeline."
	rulesMessage    = "The resulting pipeline would have been empty. Review the rules configuration."
	noVisibleJobs   = "should contain at least one visible job"
	// parseFailure is the failure reason of a job GitLab creates failed.
	parseFailure = "rules_parse_failure"
)

// Options is what a simulation reads besides the configuration.
type Options struct {
	// Context has the pipeline; it is the one the engine ran with.
	Context evalctx.Context
	// Label names the context in the decisions, e.g. "--context push.json".
	Label string
	// Files lists the repository's files, sorted, for `exists`.
	Files func() ([]string, error)
}

// Plan is the pipeline GitLab would create.
type Plan struct {
	Outcome string
	// Message is the pipeline's error in GitLab, for every outcome but created;
	// "" when the outcome is undecided or a crash, when GitLab's text is not reproduced
	// (a TOOL diagnostic says so), or when it is not certain: something else is
	// undecided or not checked, and may add an error to it.
	Message string
	// Errors are the certain errors Message joins, in GitLab's order; GitLab may
	// have others when Message is "" because it is not certain. For a crash, the
	// Ruby error alone.
	Errors []string
	// Workflow is the decision of workflow:rules, nil when it was not made.
	Workflow *prov.Decision
	// Stages are the stages holding a created job.
	Stages []string
	// Jobs are the normalised jobs, by stage, then in the order of the
	// configuration; nil when the configuration is invalid or not checked.
	Jobs []Job
	// Missing are the facts the context does not give and a decision needs.
	Missing []string
}

// Job is one job of the configuration. Its fields from When on are set only
// when Created is true.
type Job struct {
	Name, Stage string
	// Pos is where the job is written.
	Pos prov.Span
	// Created says whether the rules leave the job in the pipeline, nil when
	// undecided, and when GitLab can crash while it creates the job or cannot
	// save it. With the outcomes config_error, crash and filtered_by_rules GitLab
	// creates no pipeline, whatever the jobs left in it.
	Created *bool
	// Decision is nil when the job was not evaluated: the pipeline is filtered
	// by workflow:rules, or they are undecided.
	Decision *prov.Decision
	// When, AllowFailure and StartIn are nil when not set. Those of a job
	// created failed are GitLab's own.
	When, AllowFailure, StartIn *Value
	// Needs is what the pipeline would hold, nil when the job is ordered by its
	// stage, and empty when it is ordered by needs and waits for no job of the
	// pipeline; Dropped are the optional needs of jobs that are not created.
	Needs, Dropped []Need
	// FailureReason is set for a job GitLab creates already failed.
	FailureReason string
}

// Value is an attribute of a job and where it is written: the zero span when
// GitLab gives it.
type Value struct {
	Text string
	Pos  prov.Span
}

// Need is one job a job needs.
type Need struct {
	Job                 string
	Artifacts, Optional bool
	// Created is that job's.
	Created *bool
	Pos     prov.Span
}

// simulation is one run.
type simulation struct {
	res       *engine.Result
	opts      Options
	plan      *Plan
	secrets   vars.Collection // the masked variables
	ctx       rules.Context
	jobs      []*job
	unset     []string
	errs      []problem
	swallowed *rules.ParseError // workflow:rules raised, and GitLab does not say so
	facts     []fact
	tools     []diag.Diagnostic
	crash     string // the Ruby error GitLab certainly raises while it seeds the jobs; errs then says why
	raises    bool   // GitLab can raise while it seeds the jobs: it then gives none of errs
}

// problem is one of GitLab's errors while it seeds the jobs.
type problem struct {
	message string
	diag    diag.Diagnostic
}

// fact is a fact the context does not give, and what reads it.
type fact struct {
	name, need string
	readers    []reader
}

type reader struct {
	what string
	path prov.Path
	pos  prov.Span
}

// Run simulates the pipeline of opts.Context on res, the engine's result in
// pipeline mode. It adds its diagnostics to res.Diags, takes from it what is no
// error of the pipeline, and updates res.Last, res.Complete and res.ExitCode (see
// package engine): the exit code is 0 when everything was decided.
func Run(res *engine.Result, opts Options) *Plan {
	s := &simulation{res: res, opts: opts, plan: &Plan{Outcome: Undecided, Errors: []string{}, Stages: []string{}}}
	for _, v := range opts.Context.Variables {
		if v.Masked {
			s.secrets = append(s.secrets, vars.Variable{Key: v.Name, Value: v.Value, Masked: true})
		}
	}
	switch e := opts.Context.VariablesError; {
	case e != "":
		s.refused(e)
	case res.ExitCode == diag.ExitInvalid:
		s.invalid()
	case res.ExitCode == diag.ExitValid && res.Builds != nil:
		s.pipeline()
	}
	s.report()
	res.Last = prov.StageSimulate
	res.Complete = res.Complete && !res.Diags.Incomplete()
	res.ExitCode = res.Diags.ExitCode(res.Complete)
	return s.plan
}

// refused is Build::Associations refusing the pipeline's variables, before the
// configuration is read: its error comes first, so that nothing the engine found
// is in the GitLab view, and replaces the engine's TOOL001 about the variables.
func (s *simulation) refused(e string) {
	found := s.res.Diags.All()
	*s.res.Diags = diag.List{}
	s.errs = []problem{{message: e, diag: diag.New(diag.RULVariablesRefused, prov.Path{}, nil)}}
	s.fail([]string{e})
	s.report()
	s.errs, s.tools = nil, nil // recorded
	for _, d := range found {
		if d.Code != diag.TOOLUnsupported || d.Feature != "simulate" {
			s.res.Diags.Add(d)
		}
	}
}

// invalid is Config::Process on a result with errors: GitLab keeps the first.
// A missing visible job may be no error of the pipeline, which is then only
// filtered (empty_because_includes_filtered?).
func (s *simulation) invalid() {
	var errs, certain []diag.Diagnostic
	for _, d := range s.res.Diags.GitLabView() {
		if d.IsError() {
			errs = append(errs, d)
			if d.Certain {
				certain = append(certain, d)
			}
		}
	}
	if len(certain) == 0 {
		s.tool("simulate", "the configuration is invalid, and no certain error says why: the pipeline is not simulated", prov.Path{}, prov.Span{})
		return
	}
	if len(certain) == 1 && s.res.IncludesFiltered && strings.HasSuffix(certain[0].GitLab, noVisibleJobs) {
		if len(errs) > 1 || !s.res.Complete { // GitLab filters only when it has no other error
			s.recast(func(d *diag.Diagnostic) { d.Certain = false })
			return
		}
		s.plan.Outcome, s.plan.Message = FilteredByRules, rulesMessage
		s.recast(func(d *diag.Diagnostic) { d.Severity = diag.SeverityInfo })
		return
	}
	s.plan.Outcome = ConfigError
	// The entry stage collects its errors: what it did not check may have one before.
	if first := errs[0]; first.Certain && (first.Fatal() || s.res.Complete) {
		if s.mayHoldMasked(first) {
			at := reader{what: "GitLab's error, which hides the value of a masked variable in the location it quotes", path: first.Path}
			if first.Span != nil {
				at.pos = *first.Span
			}
			s.missing(evalctx.Masked, "variables", at)
			s.recast(func(d *diag.Diagnostic) { d.GitLab, d.GitLabBinary = "", false })
			s.fail(nil)
			return
		}
		text := first.GitLab
		if first.GitLabBinary {
			text = latin1(text)
		}
		s.fail([]string{text})
	}
}

// quoted is the text an error quotes, and unspaced one that Ci::Maskable accepts
// (MASK_AND_RAW_REGEX) as a value.
var (
	quoted   = regexp.MustCompile("(?s)`.*`")
	unspaced = regexp.MustCompile(`[^ \t\n\v\f\r]{8}`)
)

// mayHoldMasked reports whether GitLab may have hidden a part of d's text
// (Context#mask_variables_from), or raised on it: d quotes the location of a
// file, and an entry of the context leaves open whether its variable is masked.
func (s *simulation) mayHoldMasked(d diag.Diagnostic) bool {
	return s.opts.Context.MaskedNotKnown() && d.Stage <= prov.StageIncluded &&
		(d.GitLabBinary || unspaced.MatchString(quoted.FindString(d.GitLab)))
}

// recast changes the certain errors of the GitLab view, and records the list
// again so that its marks follow.
func (s *simulation) recast(change func(*diag.Diagnostic)) {
	found := s.res.Diags.All()
	*s.res.Diags = diag.List{}
	for _, d := range found {
		if d.Reported && d.Certain && d.IsError() {
			change(&d)
		}
		s.res.Diags.Add(d)
	}
}

// fail is Chain::Helpers#error with errs joined. What is undecided or not
// simulated may have an error too, so the joined text is then not certain.
func (s *simulation) fail(errs []string) {
	s.plan.Outcome = ConfigError
	for _, e := range errs {
		s.plan.Errors = append(s.plan.Errors, s.scrub(e))
	}
	text := strings.Join(errs, "\n")
	if _, ok := sanitize.Sanitize(text); !ok {
		s.tool("simulate", "GitLab removes what looks like HTML from the pipeline's error: its text is not reproduced", prov.Path{}, prov.Span{})
	}
	if len(s.facts)+len(s.tools) == 0 {
		s.plan.Message, _ = sanitize.Sanitize(s.scrub(text)) // in this order: sanitize escapes what a raw value may hold
	}
}

func (s *simulation) pipeline() {
	facts := s.opts.Context
	for _, v := range facts.Variables {
		if strings.Contains(v.Value, "\x00") {
			s.tool("simulate", "the variable "+v.Name+" of the context holds a null byte: the pipeline is not simulated", prov.Path{}, prov.Span{})
			return
		}
	}
	s.ctx = rules.Context{Facts: facts, Label: s.opts.Label, Files: s.opts.Files, Unset: func(name string) {
		if !facts.NullForCertain(name) && !slices.Contains(s.unset, name) {
			s.unset = append(s.unset, name)
		}
	}}
	b := vars.Builder{Context: facts, Label: s.opts.Label}
	composed := s.res.Composed()
	workflow := get(composed, "workflow")
	root := vars.FromYAML(get(composed, "variables"), "global variables")
	s.ctx.Variables = b.Workflow(root)
	w := rules.Workflow(workflow, s.ctx)
	s.plan.Workflow = s.decision(w)
	errors.As(w.Err, &s.swallowed)
	s.listJobs(get(composed, "stages"))
	defer func() { // the plan's, once each job is filled in
		for _, j := range s.jobs {
			s.plan.Jobs = append(s.plan.Jobs, j.Job)
		}
	}()
	switch w.Decision.Outcome {
	case prov.OutcomeUndecided:
		s.open(w.Err, By(s.plan.Workflow), prov.KeyPath("workflow", "rules"))
		return
	case prov.OutcomeExcluded:
		s.plan.Outcome, s.plan.Message = FilteredByWorkflow, workflowMessage
		for _, j := range s.jobs {
			j.Created = boolPtr(false)
		}
		return
	}
	root = vars.Merge(root, w.Variables)
	for _, j := range s.jobs {
		j.yaml = vars.Inherit(root, vars.FromYAML(get(j.build, "job_variables"), "job variables"), vars.InheritanceOf(j.build))
		j.vars = b.Job(vars.JobOf(j.build), j.yaml)
		if slices.ContainsFunc(j.yaml, func(v vars.Variable) bool { return strings.Contains(v.Value, "\x00") }) { // the entry accepts none in the name itself
			name, known := b.Environment(vars.JobOf(j.build), j.yaml)
			j.nullName = strings.Contains(name, "\x00")
			j.mayNullName = j.nullName || !known
		}
		markBinary(j)
		s.ctx.Variables = j.vars
		j.result = rules.Job(j.build, s.ctx)
		j.Decision = s.decision(j.result.Result)
	}
	s.seed()
	s.outcome(root, b, workflow)
}

// outcome is Chain::Seed, Chain::Populate and Chain::PopulateMetadata.
func (s *simulation) outcome(root []vars.Variable, b vars.Builder, workflow *tree.Node) {
	filled := false
	for _, j := range s.jobs {
		if j.Created == nil || !*j.Created {
			continue
		}
		if !slices.Contains(s.plan.Stages, j.Stage) {
			s.plan.Stages = append(s.plan.Stages, j.Stage)
		}
		filled = filled || j.FailureReason == "" && j.Stage != ".pre" && j.Stage != ".post"
	}
	switch {
	case s.crash != "":
		s.plan.Outcome, s.plan.Errors = Crash, []string{s.crash}
	case len(s.errs) > 0:
		var errs []string
		for _, e := range s.errs {
			errs = append(errs, e.message)
		}
		s.fail(errs)
	case len(s.facts)+len(s.tools) > 0:
	case !filled:
		s.plan.Outcome, s.plan.Message = FilteredByRules, rulesMessage
	default:
		expanded, _ := b.Workflow(root).SortAndExpand()
		name, _ := vars.Expand(textOf(get(workflow, "name")), expanded)
		if strings.Contains(name, "\x00") {
			s.tool("simulate", "a workflow:name that holds a null byte: the pipeline is not simulated", prov.KeyPath("workflow", "name"), get(workflow, "name").Span())
			return
		}
		if v := binaryVariable(root); v != nil && get(workflow, "name") != nil { // whether the name or a job reads it or not
			s.tool("simulate", "a workflow:name beside a global variable that is not valid UTF-8, on which GitLab can crash (HTTP 500) while it names the pipeline: the pipeline is not simulated",
				prov.KeyPath("workflow", "name"), originPos(*v))
			return
		}
		if !utf8.ValidString(name) {
			s.notSaved("the workflow:name", prov.KeyPath("workflow", "name"), get(workflow, "name").Span())
			return
		}
		s.plan.Outcome = Created
	}
}

// open records why a decision is undecided; what names its rule or policy.
func (s *simulation) open(err error, what string, path prov.Path) {
	var u *rules.UnsupportedError
	if errors.As(err, &u) {
		s.tool(u.Feature, u.Error()+": "+what+" is undecided", path, u.At.Span())
		return
	}
	var m *rules.UndecidedError
	if !errors.As(err, &m) {
		s.tool("simulate", fmt.Sprintf("%s is undecided for a reason the tool does not know: %v", what, err), path, prov.Span{})
		return
	}
	if m.Need == vars.NeedBinary {
		s.tool("expr", "$"+m.Fact+" is a non-ASCII !!binary string: "+what+" is undecided", path, m.At.Span())
		return
	}
	s.missing(m.Fact, m.Need, reader{what: what, path: path, pos: m.At.Span()})
}

// missing records a reader of a fact the context does not give; a place that
// several jobs share (parallel, extends) counts once.
func (s *simulation) missing(name, need string, r reader) {
	if need == "" {
		_, need = s.opts.Context.Derived(name)
	}
	i := slices.IndexFunc(s.facts, func(f fact) bool { return f.name == name })
	if i < 0 {
		i = len(s.facts)
		s.facts = append(s.facts, fact{name: name, need: need})
	}
	f := &s.facts[i]
	if !slices.ContainsFunc(f.readers, func(x reader) bool { return x.pos == r.pos }) {
		f.readers = append(f.readers, r)
	}
}

func (s *simulation) tool(feature, message string, path prov.Path, pos prov.Span) {
	d := diag.Unsupported(feature, prov.StageSimulate, path, spanPtr(pos)).WithMessage(s.scrub(message))
	if !slices.ContainsFunc(s.tools, func(x diag.Diagnostic) bool {
		return x.Message == d.Message && (x.Span == nil) == (d.Span == nil) && (x.Span == nil || *x.Span == *d.Span)
	}) {
		s.tools = append(s.tools, d)
	}
}

// report records the diagnostics: the certain errors first, so that what is
// undecided does not make them uncertain.
func (s *simulation) report() {
	add := s.res.Diags.Add
	for i, e := range s.errs {
		d := e.diag.WithMessage(s.scrub(e.message))
		if s.plan.Message != "" { // else GitLab's text is not known, nor what is left in it of each error
			own, _ := sanitize.Sanitize(s.scrub(e.message))
			d = d.WithGitLab(own)
			if i == 0 { // GitLab's one error; the List leaves the others to the extended view
				d = d.WithGitLab(s.plan.Message)
			}
		}
		d.Reported = true
		add(d)
	}
	if w := s.plan.Workflow; s.swallowed != nil {
		c := w.Clauses[len(w.Clauses)-1]
		add(diag.New(diag.RULWorkflowParse, prov.KeyPath("workflow", "rules").Index(c.Rule), spanPtr(c.Pos)).
			WithMessagef("workflow:rules[%d] cannot be evaluated: %s; GitLab filters the pipeline and does not say why", c.Rule, c.Reason))
	}
	if len(s.unset) > 0 {
		add(diag.New(diag.LINTUnsetVariables, prov.Path{}, nil).WithStage(prov.StageSimulate).
			WithMessagef("variables the rules read and nothing sets, so null: %s", strings.Join(s.unset, ", ")))
	}
	for _, f := range s.facts {
		s.plan.Missing = append(s.plan.Missing, s.scrub(f.name))
		var what []string
		first := f.readers[0]
		d := diag.New(diag.RULMissingFact, first.path, spanPtr(first.pos))
		for i, r := range f.readers {
			what = append(what, r.what)
			if i > 0 && r.pos.IsValid() {
				d = d.WithRelated(diag.Related{Label: "also read by " + s.scrub(r.what), Span: r.pos, Path: r.path})
			}
		}
		lack, give := evalctx.Missing(f.name, f.need)
		add(d.WithMessage(s.scrub(lack + ", read by " + strings.Join(what, ", ") + ": undecided; " + give)))
	}
	for _, d := range s.tools {
		add(d)
	}
}

func boolPtr(b bool) *bool { return &b }

func spanPtr(s prov.Span) *prov.Span {
	if !s.IsValid() {
		return nil
	}
	return &s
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

func items(n *tree.Node) []*tree.Node {
	if n == nil || n.Kind() != tree.KindSeq {
		return nil
	}
	return n.ItemSlice()
}

func textOf(n *tree.Node) string { return tree.TextOf(n, false).String() }
