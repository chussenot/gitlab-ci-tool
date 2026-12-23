package compat

import (
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/simulate"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

const (
	pushCtx = "-- context.json --\n" + `{"schema":"gitlab-ci-tool/context/v1","pipeline":{"source":"push","branch":"main"}}` + "\n"
	dryRun  = "-- case.yaml --\nmode: dry_run\n"
)

// pipelineRec is a recording whose pipeline is body.
func pipelineRec(body string) string {
	return rec(`{"stamp":{},"valid":true,"errors":[],"warnings":[],"pipeline":` + body + `}`)
}

func TestParseDryRun(t *testing.T) {
	c, err := ParseCase(archive(dryRun+pushCtx+pipelineRec(`{"outcome":"created","errors":["w"],"jobs":[
		{"name":"a","stage":"test","when":"delayed","allow_failure":true,"failure_reason":null,"needs":null,"start_in":"1 day"},
		{"name":"b","stage":"test","when":"on_success","allow_failure":false,"failure_reason":"rules_parse_failure","needs":[],"start_in":null},
		{"name":"c","stage":"test","when":"manual","allow_failure":false,"failure_reason":null,"start_in":null,"needs":[
			{"name":"x","artifacts":true,"optional":true},{"name":"a","artifacts":true,"optional":true},
			{"name":"y","artifacts":true,"optional":false},{"name":"b","artifacts":false,"optional":false}]},
		{"name":"d","stage":"test","when":"manual","allow_failure":false,"failure_reason":null,"start_in":null,"needs":[
			{"name":"x","artifacts":false,"optional":true}]}]}`)), testPin)
	if err != nil {
		t.Fatal(err)
	}
	want := Pipeline{Outcome: "created", Errors: []string{"w"}, Jobs: []PipelineJob{
		{Name: "a", Stage: "test", When: "delayed", AllowFailure: true, StartIn: "1 day"},
		{Name: "b", Stage: "test", When: "on_success", FailureReason: "rules_parse_failure", Needs: []PipelineNeed{}},
		{
			Name: "c", Stage: "test", When: "manual", Dropped: []PipelineNeed{{Name: "x", Artifacts: true, Optional: true}},
			Needs: []PipelineNeed{{Name: "a", Artifacts: true, Optional: true, Created: true}, {Name: "y", Artifacts: true}, {Name: "b", Created: true}},
		},
		{Name: "d", Stage: "test", When: "manual", Needs: []PipelineNeed{}, Dropped: []PipelineNeed{{Name: "x", Optional: true}}},
	}}
	if d := diffPipeline(&want, c.Expected.Pipeline); d != nil || len(c.Files) != 1 {
		t.Fatalf("%v, files %v", d, c.Files)
	}
	ectx, err := c.Context()
	if err != nil || ectx.Pipeline == nil || ectx.Pipeline.Source != "push" {
		t.Fatalf("%+v %v", ectx, err)
	}

	job := func(j string) string {
		return archive(dryRun + pushCtx + pipelineRec(`{"outcome":"created","errors":[],"jobs":[`+j+`]}`))
	}
	needs := func(list string) string {
		return job(`{"name":"a","stage":"test","when":"manual","allow_failure":true,"failure_reason":null,"start_in":null,"needs":` + list + `}`)
	}
	for name, arc := range map[string][2]string{
		"no context":         {archive(dryRun), "context.json"},
		"other mode":         {archive(pushCtx), "mode dry_run only"},
		"context unread":     {archive(dryRun + "-- context.json --\n{\"schema\":\"gitlab-ci-tool/context/v1\",\"bogus\":1}\n"), "bogus"},
		"no pipeline":        {archive(dryRun + "-- context.json --\n{\"schema\":\"gitlab-ci-tool/context/v1\"}\n"), "needs a pipeline"},
		"variables":          {archive(dryRun + "variables: {A: b}\n" + pushCtx), "context.json gives them"},
		"changes":            {archive(dryRun + pushCtx + "-- external.yaml --\nchanges: [a]\n"), "external.yaml: changes"},
		"compare_to":         {archive(dryRun + pushCtx + "-- external.yaml --\ncompare_to: {main: [a]}\n"), "external.yaml: compare_to"},
		"no pipeline field":  {archive(dryRun + pushCtx + rec(okRec)), "holds a pipeline"},
		"pipeline elsewhere": {archive(pipelineRec(`{"outcome":"created","errors":[],"jobs":[]}`)), "holds a pipeline"},
		"outcome":            {archive(dryRun + pushCtx + pipelineRec(`{"outcome":"success","errors":[],"jobs":[]}`)), "one of created"},
		"missing field":      {archive(dryRun + pushCtx + pipelineRec(`{"outcome":"created","jobs":[]}`)), "3 fields"},
		"jobs of no pipeline": {archive(dryRun + pushCtx + pipelineRec(`{"outcome":"config_error","errors":["e"],"jobs":[
			{"name":"a","stage":"test","when":"manual","allow_failure":true,"failure_reason":null,"needs":null,"start_in":null}]}`)), "empty unless"},
		"job field":      {job(`{"name":"a","stage":"test","when":"manual","allow_failure":true,"failure_reason":null,"needs":null,"tags":null}`), `unknown field "tags"`},
		"job field less": {job(`{"name":"a","stage":"test","when":"manual","allow_failure":true,"failure_reason":null,"needs":null}`), "7 fields"},
		"job boolean":    {job(`{"name":"a","stage":"test","when":"manual","allow_failure":null,"failure_reason":null,"needs":null,"start_in":null}`), "boolean"},
		"job string":     {job(`{"name":"a","stage":null,"when":"manual","allow_failure":true,"failure_reason":null,"needs":null,"start_in":null}`), "strings"},
		"start_in":       {job(`{"name":"a","stage":"test","when":"delayed","allow_failure":true,"failure_reason":null,"needs":null,"start_in":5}`), "strings"},
		"needs":          {needs(`{}`), "needs must be an array or null"},
		"need":           {needs(`["b"]`), "needs[0] must be an object of 3 fields"},
		"need field":     {needs(`[{"name":"b","artifacts":true,"parallel":1}]`), `unknown field "parallel"`},
		"need less":      {needs(`[{"name":"b","artifacts":true}]`), "3 fields"},
		"need name":      {needs(`[{"name":null,"artifacts":true,"optional":true}]`), "needs[0]: want strings"},
		"need boolean":   {needs(`[{"name":"b","artifacts":true,"optional":null}]`), "needs[0].optional must be a boolean"},
	} {
		if _, err := ParseCase(arc[0], testPin); err == nil || !strings.Contains(err.Error(), arc[1]) {
			t.Errorf("%s: want %q, got %v", name, arc[1], err)
		}
	}
}

func TestComparePipeline(t *testing.T) {
	base := func() *Pipeline {
		return &Pipeline{Outcome: "created", Jobs: []PipelineJob{{Name: "a", Stage: "build", When: "on_success"}, {
			Name: "b", Stage: "test", When: "manual", StartIn: "1 day",
			Needs: []PipelineNeed{{Name: "a", Created: true}, {Name: "c"}}, Dropped: []PipelineNeed{{Name: "d", Optional: true}},
		}}}
	}
	for name, c := range map[string]struct {
		change func(*Pipeline)
		want   []string
	}{
		"same":           {func(*Pipeline) {}, nil},
		"outcome":        {func(p *Pipeline) { p.Outcome = "config_error" }, []string{`outcome: want "created", got "config_error"`}},
		"message":        {func(p *Pipeline) { p.Errors = []string{"e"} }, []string{"errors"}},
		"stage":          {func(p *Pipeline) { p.Jobs[0].Stage = "test" }, []string{`job "a": stage: want "build", got "test"`}},
		"when":           {func(p *Pipeline) { p.Jobs[1].When = "always" }, []string{`job "b": when: want "manual", got "always"`}},
		"allow_failure":  {func(p *Pipeline) { p.Jobs[1].AllowFailure = true }, []string{`job "b": allow_failure: want false, got true`}},
		"failure_reason": {func(p *Pipeline) { p.Jobs[0].FailureReason = "x" }, []string{`job "a": failure_reason: want "", got "x"`}},
		"start_in":       {func(p *Pipeline) { p.Jobs[1].StartIn = "1 hour" }, []string{`job "b": start_in: want "1 day", got "1 hour"`}},
		"no start_in":    {func(p *Pipeline) { p.Jobs[1].StartIn = "" }, []string{`start_in: want "1 day", got ""`}},
		"need lost":      {func(p *Pipeline) { p.Jobs[1].Needs = p.Jobs[1].Needs[:1] }, []string{`job "b": needs: want [{Name:a`}},
		"needs order":    {func(p *Pipeline) { slices.Reverse(p.Jobs[1].Needs) }, []string{`job "b": needs`}},
		"artifacts":      {func(p *Pipeline) { p.Jobs[1].Needs[0].Artifacts = true }, []string{`job "b": needs`}},
		"optional":       {func(p *Pipeline) { p.Jobs[1].Needs[0].Optional = true }, []string{`job "b": needs`}},
		"need created":   {func(p *Pipeline) { p.Jobs[1].Needs[1].Created = true }, []string{`job "b": needs`}},
		"empty needs":    {func(p *Pipeline) { p.Jobs[0].Needs = []PipelineNeed{} }, []string{`job "a": needs: want none, got []`}},
		"dropped lost":   {func(p *Pipeline) { p.Jobs[1].Dropped = nil }, []string{`job "b": dropped_needs: want [{Name:d`}},
		"dropped kept": {func(p *Pipeline) {
			p.Jobs[1].Needs, p.Jobs[1].Dropped = append(p.Jobs[1].Needs, p.Jobs[1].Dropped...), nil
		}, []string{"needs", "dropped_needs"}},
		"missing": {func(p *Pipeline) { p.Jobs = p.Jobs[:1] }, []string{`job "b" is missing`}},
		"extra":   {func(p *Pipeline) { p.Jobs = append(p.Jobs, PipelineJob{Name: "c"}) }, []string{`job "c" is not in the recording`}},
		"order":   {func(p *Pipeline) { slices.Reverse(p.Jobs) }, []string{"another order"}},
	} {
		got := base()
		c.change(got)
		o := Compare(&Expected{Recorded: FieldPipeline, Pipeline: base()}, Observed{Implemented: FieldPipeline, Pipeline: got})
		if len(o.Mismatches) != len(c.want) || len(c.want) == 1 && !strings.Contains(o.Mismatches[0], c.want[0]) {
			t.Errorf("%s: want %q, got %q", name, c.want, o.Mismatches)
		}
	}
	if o := Compare(&Expected{Recorded: FieldPipeline, Pipeline: base()}, Observed{Implemented: FieldPipeline}); len(o.Mismatches) != 1 {
		t.Errorf("no pipeline observed: %q", o.Mismatches)
	}
}

// A decided pipeline is compared with the recording; one that reads a fact
// context.json does not give is not, and the fact is named.
func TestDryRunCaseUndecided(t *testing.T) {
	for rule, want := range map[string]struct {
		pipeline *Pipeline
		blocked  []string
	}{
		"$CI_COMMIT_BRANCH":  {&Pipeline{Outcome: "created", Jobs: []PipelineJob{{Name: "a", Stage: "test", When: "always"}}}, nil},
		"$CI_COMMIT_MESSAGE": {nil, []string{"case.context.CI_COMMIT_MESSAGE"}},
	} {
		c, err := ParseCase(strings.Replace(archive(dryRun+pushCtx+pipelineRec(`{"outcome":"created","errors":[],"jobs":[]}`)),
			"a: 1\n", "a:\n  script: x\n  rules:\n    - if: "+rule+"\n      when: always\n", 1), testPin)
		if err != nil {
			t.Fatal(err)
		}
		o := LocalEngine{}.Run(c)
		if !reflect.DeepEqual(o.Pipeline, want.pipeline) || o.Implemented.Has(FieldPipeline) != (want.pipeline != nil) || !slices.Equal(o.Blocked, want.blocked) {
			t.Errorf("%s: pipeline %+v, claimed %v, blocked by %q", rule, o.Pipeline, o.Implemented.Has(FieldPipeline), o.Blocked)
		}
	}
}

// TestPipelineParity is observation point O4: every recorded pipeline is the
// one internal/simulate gives, or the case is not checked, for a reason logged
// here. TestCompatReplay fails on a difference; this keeps the count of cases
// compared from shrinking.
func TestPipelineParity(t *testing.T) {
	o, err := DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := Run(o, LocalEngine{})
	if err != nil {
		t.Fatal(err)
	}
	total, passed, reasons := 0, 0, map[string]int{}
	for _, r := range rep.Cases {
		if data := mustRead(t, filepath.Join(o.Root, r.Case)); !strings.Contains(data, "mode: "+ModeDryRun+"\n") {
			continue
		}
		total++
		if r.Status == StatusPass {
			passed++
			continue
		}
		t.Logf("%s: %s, %d reasons", r.Case, r.Status, len(r.BlockedBy))
		for _, why := range r.BlockedBy {
			reasons[why]++
		}
		if len(r.BlockedBy) == 0 {
			t.Errorf("%s: %s with no reason", r.Case, r.Status)
		}
	}
	for _, why := range slices.Sorted(maps.Keys(reasons)) {
		t.Logf("not checked: %s: %d", why, reasons[why])
	}
	t.Logf("O4: %d of %d recorded pipelines compared equal", passed, total)
	if passed < 216 {
		t.Errorf("%d of %d recorded pipelines pass, want at least 216", passed, total)
	}
}

// contextKinds are the kinds of pipeline the corpus covers (the
// simulation-parity spec); each has a case that shows which predefined
// variables are unset, empty or set: variables/predefined-names-<kind>.
var contextKinds = []string{"push-branch", "push-tag", "web", "api", "trigger", "schedule", "pipeline", "merge-request"}

// Each of these cases has one job per name of evalctx.Table, and of the two
// GitLab sets once the pipeline is saved. What the tool is certain of there,
// derived or given, is what GitLab answered: set, empty or unset. The values
// are not recorded, so they are not compared.
func TestPredefinedVariablesInEachContextKind(t *testing.T) {
	const root = "../../testdata/compat"
	pin, err := ParsePin(mustRead(t, "../../gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"CI_PIPELINE_ID", "CI_PIPELINE_URL"}
	for _, r := range evalctx.Table {
		names = append(names, r.Name)
	}
	slices.Sort(names)
	for _, kind := range contextKinds {
		c, err := LoadCase(root, filepath.Join(root, "variables", "predefined-names-"+kind+".txtar"), pin)
		if err != nil {
			t.Errorf("no case shows the predefined variables of a %s pipeline: %v", kind, err)
			continue
		}
		ectx, err := c.Context()
		if err != nil || c.Expected == nil || kindOf(ectx.Pipeline) != kind {
			t.Errorf("%s: the case is of another kind, or not recorded (%v)", kind, err)
			continue
		}
		var probed []string
		for _, j := range c.Expected.Jobs.Items {
			name, _ := j.Get("name")
			probed = append(probed, name.Str)
		}
		if slices.Sort(probed); !slices.Equal(probed, names) {
			t.Errorf("%s: the jobs are not the names of the table: %s", kind, diffStrings("names", names, probed))
		}
		recorded := map[string]string{}
		for _, j := range c.Expected.Pipeline.Jobs {
			recorded[j.Name] = map[string]string{"always": "set", "manual": "empty"}[j.When]
		}
		var unknown []string
		for _, r := range evalctx.Table {
			v, ok := vars.Builder{Context: ectx}.Job(vars.Job{Name: r.Name, Stage: "test", When: "on_success"}, nil).Get(r.Name)
			got := "set"
			switch {
			case !ok:
				got = ""
			case v.Need != "":
				unknown = append(unknown, r.Name)
				continue
			case v.Value == "":
				got = "empty"
			}
			if got != recorded[r.Name] {
				t.Errorf("%s: %s is %q in GitLab, and the tool is certain of %q (value %q)", kind, r.Name, recorded[r.Name], got, v.Value)
			}
		}
		t.Logf("%s: %d names compared; the context does not decide %v", kind, len(evalctx.Table)-len(unknown), unknown)
	}
}

func kindOf(p *evalctx.Pipeline) string {
	switch {
	case p.MergeRequest != nil:
		return "merge-request"
	case p.Tag != "":
		return p.Source + "-tag"
	case p.Source == "push":
		return "push-branch"
	}
	return p.Source
}

// Each simulation feature has a pair of cases: the same repository in two
// contexts for which GitLab answers differently. A feature that never passes
// whole ("never complete" in the catalogue) is one no recording can show.
func TestSimulationFeaturesHaveTwoContexts(t *testing.T) {
	const root = "../../testdata/compat"
	pin, err := ParsePin(mustRead(t, "../../gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(mustRead(t, "../../tools/compatgen/features.txt"), "## Pipeline-creation simulation")
	if !ok {
		t.Fatal("features.txt: no simulation group")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	files, err := filepath.Glob(filepath.Join(root, "*", "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	byRepository := map[string][]*Case{}
	for _, file := range files {
		if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "mode: "+ModeDryRun+"\n") {
			continue
		}
		c, err := LoadCase(root, file, pin)
		if err != nil || c.Expected == nil {
			t.Fatalf("%s: not loaded or not recorded: %v", file, err)
		}
		var key strings.Builder
		for _, f := range c.Files {
			key.WriteString(f.Name + "\x00" + f.Data + "\x00")
		}
		byRepository[key.String()] = append(byRepository[key.String()], c)
	}
	covered := map[string]bool{}
	for _, cases := range byRepository {
		for _, a := range cases {
			for _, b := range cases {
				if a.ContextFile == b.ContextFile || reflect.DeepEqual(a.Expected.Pipeline, b.Expected.Pipeline) {
					continue
				}
				for _, id := range a.Features {
					if slices.Contains(b.Features, id) {
						covered[id] = true
					}
				}
			}
		}
	}
	for _, line := range strings.Split(section, "\n") {
		id, _, ok := strings.Cut(line, " | ")
		if ok && !strings.Contains(line, "| never complete: ") && !covered[id] {
			t.Errorf("%s: no two cases of one repository in two contexts with different answers", id)
		}
	}
}

// GitLab refuses the pipeline variables of a dry_run case exactly where the
// tool says so, with the same error and no other.
func TestVariablesErrorIsTheRecordedOne(t *testing.T) {
	const root = "../../testdata/compat"
	pin, err := ParsePin(mustRead(t, "../../gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".txtar" {
			return err
		}
		c, err := LoadCase(root, file, pin)
		if err != nil || c.Mode != ModeDryRun || c.Expected == nil {
			return err
		}
		facts, err := evalctx.Parse([]byte(c.ContextFile))
		if err != nil {
			return err
		}
		p := c.Expected.Pipeline
		first := strings.Join(p.Errors, "\n")
		byGitLab := strings.HasPrefix(first, "Duplicate variable name") || strings.HasPrefix(first, "Failed to build pipeline variables")
		want, ok := simulate.Sanitize(facts.VariablesError) // as the pipeline's error passes it
		if !ok {
			t.Errorf("%s: %q is not reproduced", c.Path, facts.VariablesError)
		}
		if byGitLab != (want != "") || byGitLab && (first != want || p.Outcome != "config_error") {
			t.Errorf("%s: the tool says %q, GitLab %s %q", c.Path, want, p.Outcome, first)
		}
		if byGitLab {
			refused++
		}
		return nil
	})
	if err != nil || refused < 6 {
		t.Errorf("%d cases, %v", refused, err)
	}
}
