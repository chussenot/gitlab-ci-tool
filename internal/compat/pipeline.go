package compat

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// ModeDryRun is the mode of a case that says which jobs a pipeline would
// have (observation point O4): its context.json is the `--context` file both
// the tool and the oracle read, and its recording holds a pipeline.
const ModeDryRun = "dry_run"

// Pipeline is what GitLab's pipeline creation answered: the `pipeline` field
// of a dry_run recording.
type Pipeline struct {
	Outcome string        // one of outcomes
	Errors  []string      // the pipeline's messages, in order
	Jobs    []PipelineJob // in stage order; none unless created
}

// PipelineJob is one created job.
type PipelineJob struct {
	Name, Stage, When string
	AllowFailure      bool
	// FailureReason is set on a job GitLab creates already failed.
	FailureReason string
}

var outcomes = []string{"created", "filtered_by_workflow_rules", "filtered_by_rules", "config_error"}

// checkDryRun checks what only a dry_run case has, and that no other has it.
func (c *Case) checkDryRun() error {
	if c.Mode != ModeDryRun {
		if c.ContextFile != "" {
			return errors.New("context.json is read in mode dry_run only")
		}
		return nil
	}
	if len(c.Variables) > 0 {
		return errors.New("case.yaml: variables: in mode dry_run, context.json gives them")
	}
	ectx, err := evalctx.Parse([]byte(c.ContextFile))
	if err != nil {
		return fmt.Errorf("context.json (required in mode dry_run): %w", err)
	}
	if ectx.Pipeline == nil {
		return errors.New("context.json: mode dry_run needs a pipeline")
	}
	if doc, _ := yamlx.Construct([]byte(c.External), yamlx.Options{}); doc != nil {
		for _, k := range []string{"changes", "compare_to"} {
			if _, ok := field(doc.Raw(), k); ok {
				return fmt.Errorf("external.yaml: %s: in mode dry_run, changed_paths and diffs of context.json give it", k)
			}
		}
	}
	return nil
}

func parsePipeline(v Value) (*Pipeline, error) {
	var p Pipeline
	jobs := Value{}
	if err := eachMember(v, "pipeline", map[string]func(Value) error{
		"outcome": func(v Value) error { p.Outcome = v.Str; return nil },
		"errors":  func(v Value) (err error) { p.Errors, err = stringList(v, "pipeline.errors"); return err },
		"jobs":    func(v Value) error { jobs = v; return nil },
	}); err != nil {
		return nil, err
	}
	if !slices.Contains(outcomes, p.Outcome) {
		return nil, fmt.Errorf("pipeline.outcome must be one of %s, got %q", strings.Join(outcomes, ", "), p.Outcome)
	}
	if jobs.Kind != Array || len(jobs.Items) > 0 && p.Outcome != "created" {
		return nil, errors.New("pipeline.jobs must be an array, empty unless the outcome is created")
	}
	for i, it := range jobs.Items {
		var j PipelineJob
		where := fmt.Sprintf("pipeline.jobs[%d]", i)
		str := func(to *string) func(Value) error {
			return func(v Value) error {
				if v.Kind != String {
					return fmt.Errorf("%s: want strings", where)
				}
				*to = v.Str
				return nil
			}
		}
		if err := eachMember(it, where, map[string]func(Value) error{
			"name": str(&j.Name), "stage": str(&j.Stage), "when": str(&j.When),
			"allow_failure": func(v Value) error {
				if j.AllowFailure = v.Bool; v.Kind != Bool {
					return fmt.Errorf("%s.allow_failure must be a boolean", where)
				}
				return nil
			},
			"failure_reason": func(v Value) error {
				if v.Kind == Null {
					return nil
				}
				return str(&j.FailureReason)(v)
			},
		}); err != nil {
			return nil, err
		}
		p.Jobs = append(p.Jobs, j)
	}
	return &p, nil
}

// eachMember reads an object that has exactly the members of read.
func eachMember(v Value, where string, read map[string]func(Value) error) error {
	if v.Kind != Object || len(v.Members) != len(read) {
		return fmt.Errorf("%s must be an object of %d fields", where, len(read))
	}
	for _, m := range v.Members {
		f := read[m.Key]
		if f == nil {
			return fmt.Errorf("%s: unknown field %q", where, m.Key)
		}
		if err := f(m.Value); err != nil {
			return err
		}
	}
	return nil
}

// diffPipeline lists every difference between the recorded and the observed
// pipeline: outcome, messages, then each job by name, and the jobs' order
// when nothing else differs.
func diffPipeline(want, got *Pipeline) []string {
	if want == nil || got == nil {
		if want == got {
			return nil
		}
		return []string{fmt.Sprintf("pipeline: want %+v, got %+v", want, got)}
	}
	var out []string
	add := func(format string, a ...any) { out = append(out, "pipeline: "+fmt.Sprintf(format, a...)) }
	if want.Outcome != got.Outcome {
		add("outcome: want %q, got %q", want.Outcome, got.Outcome)
	}
	if d := diffStrings("errors", want.Errors, got.Errors); d != "" {
		add("%s", d)
	}
	find := func(jobs []PipelineJob, name string) (PipelineJob, bool) {
		i := slices.IndexFunc(jobs, func(j PipelineJob) bool { return j.Name == name })
		if i < 0 {
			return PipelineJob{}, false
		}
		return jobs[i], true
	}
	for _, w := range want.Jobs {
		g, ok := find(got.Jobs, w.Name)
		if !ok {
			add("job %q is missing", w.Name)
			continue
		}
		for _, f := range []struct {
			name      string
			want, got any
		}{{"stage", w.Stage, g.Stage}, {"when", w.When, g.When}, {"allow_failure", w.AllowFailure, g.AllowFailure}, {"failure_reason", w.FailureReason, g.FailureReason}} {
			if f.want != f.got {
				add("job %q: %s: want %#v, got %#v", w.Name, f.name, f.want, f.got)
			}
		}
	}
	for _, g := range got.Jobs {
		if _, ok := find(want.Jobs, g.Name); !ok {
			add("job %q is not in the recording", g.Name)
		}
	}
	if len(out) == 0 && !slices.Equal(want.Jobs, got.Jobs) {
		add("the jobs are in another order: want %+v, got %+v", want.Jobs, got.Jobs)
	}
	return out
}
