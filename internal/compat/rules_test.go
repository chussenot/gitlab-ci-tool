package compat

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// TestRulesDecisions evaluates workflow:rules and every job of every dry_run
// case with internal/rules. Each decision must name its rule, the clause that
// decided and what it read; and where the rules alone decide, it must be the
// recorded one: which jobs the pipeline has, with their when and
// allow_failure. It reads whatever cases there are.
func TestRulesDecisions(t *testing.T) {
	const root = "../../testdata/compat"
	pin, err := ParsePin(mustRead(t, "../../gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	cases, jobs := 0, 0
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".txtar" {
			return err
		}
		c, err := LoadCase(root, file, pin)
		if err != nil {
			return err
		}
		if c.Mode != ModeDryRun || c.Expected == nil {
			return nil
		}
		cases++
		t.Run(strings.TrimSuffix(c.Path, ".txtar"), func(t *testing.T) { jobs += checkRules(t, c) })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if cases < 117 || jobs < 1200 {
		t.Errorf("%d cases and %d jobs compared", cases, jobs)
	}
	t.Logf("%d cases, %d jobs compared", cases, jobs)
}

// checkRules returns the number of jobs compared with the recording.
func checkRules(t *testing.T, c *Case) int {
	external, cleanup, err := c.LockedSource()
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	opts, why := c.engineOptions(external)
	if why != "" {
		t.Fatal(why)
	}
	res := engine.Run(context.Background(), opts)
	want := c.Expected.Pipeline
	if res.Builds == nil {
		// Nothing to evaluate: GitLab refuses the configuration, or the tool
		// does not know it to be valid.
		t.Logf("left out: no builds (exit %d, outcome %s)", res.ExitCode, want.Outcome)
		return 0
	}

	facts := *opts.Context
	ctx := rules.Context{Facts: facts, Label: "--context", Files: func() ([]string, error) {
		if facts.ExistingFiles != nil {
			return slices.Sorted(slices.Values(facts.ExistingFiles)), nil
		}
		files, err := opts.Resolver.(source.Lister).ListLocal(context.Background())
		return slices.Sorted(slices.Values(files)), err
	}}
	b := vars.Builder{Context: facts, Label: ctx.Label}
	composed := res.Composed()
	rootNode, _ := composed.Get("variables")
	workflow, _ := composed.Get("workflow")
	rootVars := vars.FromYAML(rootNode, "global variables")
	ctx.Variables = b.Workflow(rootVars)
	w := rules.Workflow(workflow, ctx)
	checkDecision(t, "workflow", w, ctx)
	switch w.Decision.Outcome {
	case prov.OutcomeUndecided:
		t.Logf("left out: the workflow is undecided: %v", w.Err)
		return 0
	case prov.OutcomeExcluded:
		if want.Outcome != "filtered_by_workflow_rules" {
			t.Errorf("the workflow is %s, GitLab's outcome is %s", w.Decision.Outcome, want.Outcome)
		}
		return 0
	}
	if want.Outcome == "filtered_by_workflow_rules" {
		t.Errorf("the workflow is %s, GitLab filters the pipeline", w.Decision.Outcome)
	}
	rootVars = vars.Merge(rootVars, w.Variables)

	recorded := map[string]PipelineJob{}
	for _, j := range want.Jobs {
		recorded[j.Name] = j
	}
	compared, failed := 0, 0
	created := map[string]bool{} // by stage
	for _, build := range res.Builds.ItemSlice() {
		nameNode, _ := build.Get("name")
		name, _ := nameNode.Text()
		own, _ := build.Get("job_variables")
		yaml := vars.Inherit(rootVars, vars.FromYAML(own, "job variables"), vars.InheritanceOf(build))
		ctx.Variables = b.Job(vars.JobOf(build), yaml)
		r := rules.Job(build, ctx)
		checkDecision(t, name, r.Result, ctx)
		if (r.Attributes != nil) != strings.HasPrefix(r.Decision.Outcome, "when:") {
			t.Errorf("%s is %s and its attributes are %v", name, r.Decision.Outcome, r.Attributes)
		}
		if r.Attributes != nil && r.Rule != nil {
			if err := checkDerivations(r.Attributes); err != nil {
				t.Errorf("%s: attributes: %v", name, err)
			}
		}
		rec, inPipeline := recorded[name]
		switch out := r.Decision.Outcome; out {
		case prov.OutcomeUndecided:
			t.Logf("left out: %s is undecided: %v", name, r.Err)
			continue
		case prov.OutcomeFailed:
			// GitLab creates the job as failed, or refuses the pipeline.
			failed++
			if want.Outcome == "created" && (!inPipeline || rec.FailureReason != "rules_parse_failure") {
				t.Errorf("%s failed (%v), GitLab: in the pipeline %v, %+v", name, r.Err, inPipeline, rec)
			}
			if want.Outcome == "config_error" && !slices.ContainsFunc(want.Errors, func(e string) bool { return strings.Contains(e, r.Err.Error()) }) {
				t.Errorf("%s failed with %q, GitLab says %q", name, r.Err, want.Errors)
			}
		case prov.OutcomeExcluded:
			if inPipeline {
				t.Errorf("%s is excluded, GitLab creates it: %+v", name, r.Decision)
			}
		default:
			stage, _ := build.Get("stage")
			s, _ := stage.Text()
			created[s] = true
			if want.Outcome != "created" {
				break
			}
			if !inPipeline {
				t.Errorf("%s is %s, GitLab does not create it: %+v", name, out, r.Decision)
				break
			}
			when, _ := r.Attributes.Get("when")
			allow, _ := r.Attributes.Get("allow_failure")
			whenText, _ := when.Text()
			allowed, _ := allow.Bool()
			if out != "when:"+rec.When || whenText != rec.When || allowed != rec.AllowFailure {
				t.Errorf("%s is %s, when %s, allow_failure %v; GitLab has %+v", name, out, whenText, allowed, rec)
			}
		}
		compared++
	}
	delete(created, ".pre")
	delete(created, ".post")
	switch want.Outcome {
	case "created":
		if len(want.Jobs) > res.Builds.Len() {
			t.Errorf("GitLab has %d jobs, the configuration %d", len(want.Jobs), res.Builds.Len())
		}
	case "filtered_by_rules":
		// Jobs created failed do not fill a pipeline (simulate/only-failed-job).
		if len(created) > 0 {
			t.Errorf("jobs are created in %v, GitLab has none", created)
		}
	case "config_error":
		if failed == 0 {
			// What fails is checked after the rules: the needs of a job.
			t.Logf("which jobs GitLab would have created is left out: %q", want.Errors)
			return 0
		}
	}
	return compared
}

// checkDecision checks what a decision must say (tasks 7.5, ADR-0015).
func checkDecision(t *testing.T, name string, r rules.Result, ctx rules.Context) {
	t.Helper()
	d := r.Decision
	bad := func(format string, a ...any) {
		t.Errorf("%s: %s\n%+v", name, fmt.Sprintf(format, a...), d)
	}
	if d.Subject.String() == "" || d.Context.Label != ctx.Label {
		bad("subject %q, label %q", d.Subject, d.Context.Label)
	}
	open := r.Err != nil // the last clause gave no result
	var parse *rules.ParseError
	want := prov.OutcomeUndecided
	if errors.As(r.Err, &parse) {
		want = prov.OutcomeFailed
		if name == "workflow" {
			want = prov.OutcomeExcluded // GitLab filters the pipeline
		}
	}
	if open && d.Outcome != want || !open && (d.Outcome == prov.OutcomeUndecided || d.Outcome == prov.OutcomeFailed) {
		bad("the error is %v", r.Err)
	}
	last := len(d.Clauses) - 1
	if d.Default && last >= 0 {
		bad("a default decision has clauses")
	}
	if i, ok := d.MatchedRule(); ok != (r.Rule != nil) || ok && (open || d.Pos != r.Rule.Span() || !d.Pos.IsValid()) {
		bad("matched %d at %v", i, d.Pos)
	}
	for i, c := range d.Clauses {
		policy := c.Kind == prov.ClauseOnly || c.Kind == prov.ClauseExcept
		// What a clause's result says of the rest of the trace.
		decides := i == last || d.Clauses[i+1].Rule != c.Rule || d.Clauses[i+1].Kind != c.Kind && policy
		switch {
		case (c.Result == prov.ResultUndecided) != (open && i == last):
			bad("clause %d is %s", i, c.Result)
		case open && i == last && c.Reason != r.Err.Error():
			bad("clause %d says %q, the error %v", i, c.Reason, r.Err)
		case open && i == last, policy:
		case !decides && c.Result != prov.ResultTrue:
			bad("clause %d of rule %d is false and the rule goes on", i, c.Rule)
		case decides && (c.Result == prov.ResultTrue) != (d.Matched != nil && *d.Matched == c.Rule):
			bad("clause %d ends rule %d with %s", i, c.Rule, c.Result)
		}
		// GitLab's default only, next to a written except, is written nowhere.
		if c.Expr == "" || !c.Pos.IsValid() && (c.Kind != prov.ClauseOnly || c.Expr != "refs: branches, tags") {
			bad("clause %d has no text or no place", i)
		}
		// The values read: variables, files, or a reason.
		if len(c.Vars) == 0 && len(c.Files) == 0 && c.Reason == "" && (c.Kind != prov.ClauseIf || strings.Contains(c.Expr, "$")) {
			bad("clause %d does not say why", i)
		}
		if !slices.IsSorted(c.Files) {
			bad("clause %d: files %q", i, c.Files)
		}
		// A comparison belongs to an expression, and in an if it says where.
		for _, cmp := range c.Comparisons {
			if c.Kind == prov.ClauseChanges || c.Kind == prov.ClauseExists || c.Kind == prov.ClauseIf && !strings.HasPrefix(c.Expr[min(cmp.Offset, len(c.Expr)):], cmp.Op) {
				bad("clause %d has the comparison %+v", i, cmp)
			}
		}
		for _, v := range c.Vars {
			if v.Name == "" || v.State == prov.VarDefined && v.Source == "" {
				bad("clause %d reads %+v", i, v)
			}
			if v.Origin != nil {
				if err := v.Origin.Check(); err != nil {
					bad("$%s: %v", v.Name, err)
				}
			} else if !slices.ContainsFunc(d.Context.Read, func(x prov.VarRead) bool { return x.Name == v.Name }) {
				bad("%s is not among the values of the context", v.Name)
			}
		}
	}
	if policies := d.Clauses; !open && !d.Default && last >= 0 && (policies[last].Kind == prov.ClauseOnly || policies[last].Kind == prov.ClauseExcept) {
		c := policies[last]
		if excluded := (c.Result == prov.ResultTrue) == (c.Kind == prov.ClauseExcept); excluded != (d.Outcome == prov.OutcomeExcluded) {
			bad("the last policy is %s", c.Result)
		}
	}
	for _, v := range r.Variables {
		if v.Origin == nil || v.Origin.Check() != nil {
			bad("the rule's variable %s has no valid derivation", v.Key)
		}
	}
}

// checkDerivations checks the derivation of every value of n.
func checkDerivations(n *tree.Node) error {
	if err := n.Derivation().Check(); err != nil {
		return err
	}
	switch n.Kind() {
	case tree.KindMap:
		for k, v := range n.Map().All() {
			if err := errors.Join(checkDerivations(k), checkDerivations(v)); err != nil {
				return err
			}
		}
	case tree.KindSeq:
		for _, v := range n.ItemSlice() {
			if err := checkDerivations(v); err != nil {
				return err
			}
		}
	}
	return nil
}
