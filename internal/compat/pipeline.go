package compat

import (
	"errors"
	"fmt"
	"reflect"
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
	// StartIn is the job's options[:start_in]; GitLab refuses an empty one, so
	// "" is none.
	StartIn string
	// Needs is nil for a job ordered by its stage, and empty for one ordered by
	// its needs that waits for no job (`needs: []`). A recording lists every need
	// GitLab keeps a record of; the optional ones of jobs that are not in the
	// pipeline are moved to Dropped, as the tool's dropped_needs.
	Needs, Dropped []PipelineNeed
}

// PipelineNeed is one job a created job needs.
type PipelineNeed struct {
	Name                string
	Artifacts, Optional bool
	// Created says that the pipeline has that job. GitLab does not check the
	// needs of a rule, nor those of a job created failed: one that is not
	// optional can be of a job the pipeline does not have.
	Created bool
}

var outcomes = []string{"created", "filtered_by_workflow_rules", "filtered_by_rules", "config_error", "crash"}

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
		if err := eachMember(it, where, map[string]func(Value) error{
			"name": readString(&j.Name, where), "stage": readString(&j.Stage, where), "when": readString(&j.When, where),
			"allow_failure":  readBool(&j.AllowFailure, where+".allow_failure"),
			"failure_reason": orNull(readString(&j.FailureReason, where)), "start_in": orNull(readString(&j.StartIn, where)),
			"needs": func(v Value) (err error) { j.Needs, err = parseNeeds(v, where+".needs"); return err },
		}); err != nil {
			return nil, err
		}
		p.Jobs = append(p.Jobs, j)
	}
	for i := range p.Jobs {
		p.Jobs[i].dropNeeds(p.Jobs)
	}
	return &p, nil
}

func parseNeeds(v Value, where string) ([]PipelineNeed, error) {
	if v.Kind == Null {
		return nil, nil
	}
	if v.Kind != Array {
		return nil, fmt.Errorf("%s must be an array or null", where)
	}
	needs := make([]PipelineNeed, len(v.Items))
	for i, it := range v.Items {
		n, where := &needs[i], fmt.Sprintf("%s[%d]", where, i)
		if err := eachMember(it, where, map[string]func(Value) error{
			"name": readString(&n.Name, where), "artifacts": readBool(&n.Artifacts, where+".artifacts"), "optional": readBool(&n.Optional, where+".optional"),
		}); err != nil {
			return nil, err
		}
	}
	return needs, nil
}

// dropNeeds sets Created on j's needs, for a pipeline of jobs, and moves the
// optional ones of other jobs to j.Dropped.
func (j *PipelineJob) dropNeeds(jobs []PipelineJob) {
	kept := j.Needs[:0:0] // nil when j.Needs is
	for _, n := range j.Needs {
		n.Created = slices.ContainsFunc(jobs, func(k PipelineJob) bool { return k.Name == n.Name })
		if n.Optional && !n.Created {
			j.Dropped = append(j.Dropped, n)
		} else {
			kept = append(kept, n)
		}
	}
	j.Needs = kept
}

func readString(to *string, where string) func(Value) error {
	return func(v Value) error {
		if *to = v.Str; v.Kind != String {
			return fmt.Errorf("%s: want strings", where)
		}
		return nil
	}
}

func orNull(read func(Value) error) func(Value) error {
	return func(v Value) error {
		if v.Kind == Null {
			return nil
		}
		return read(v)
	}
}

func readBool(to *bool, where string) func(Value) error {
	return func(v Value) error {
		if *to = v.Bool; v.Kind != Bool {
			return fmt.Errorf("%s must be a boolean", where)
		}
		return nil
	}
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

// show is %#v, and for a list of needs what the messages need of it.
func show(v any) string {
	if needs, ok := v.([]PipelineNeed); ok && needs != nil {
		return fmt.Sprintf("%+v", needs)
	} else if ok {
		return "none"
	}
	return fmt.Sprintf("%#v", v)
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
		}{{"stage", w.Stage, g.Stage}, {"when", w.When, g.When}, {"allow_failure", w.AllowFailure, g.AllowFailure}, {"failure_reason", w.FailureReason, g.FailureReason},
			{"start_in", w.StartIn, g.StartIn}, {"needs", w.Needs, g.Needs}, {"dropped_needs", w.Dropped, g.Dropped}} {
			if !reflect.DeepEqual(f.want, f.got) { // a nil list is not an empty one
				add("job %q: %s: want %s, got %s", w.Name, f.name, show(f.want), show(f.got))
			}
		}
	}
	for _, g := range got.Jobs {
		if _, ok := find(want.Jobs, g.Name); !ok {
			add("job %q is not in the recording", g.Name)
		}
	}
	if len(out) == 0 && !reflect.DeepEqual(want.Jobs, got.Jobs) {
		add("the jobs are in another order: want %+v, got %+v", want.Jobs, got.Jobs)
	}
	return out
}
