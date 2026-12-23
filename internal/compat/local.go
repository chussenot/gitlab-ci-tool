package compat

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entryrewrite"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/simulate"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// LocalEngine is the real engine (internal/engine: stages 1–5, the entry
// stage, the normaliser, the logical checks and Result#builds) behind the
// Engine interface.
//
// It claims a field only when the engine computes it:
//
//   - When GitLab's Config raises (a stage 1–5 error in the GitLab view, or
//     the entry stage's InheritError), YamlProcessor returns that one error
//     with no configuration: every field is computed (valid false, the
//     error, no warnings, merged, stages, jobs, composed and includes null,
//     yaml_error from the error when it is a syntax error).
//   - Otherwise merged (Config#to_hash after edge stages, with the in-place
//     rewrites of the entries Config#jobs reads), includes and yaml_error
//     (null: stage 1 is the only source of syntax errors) are computed. A
//     rewritten path the entry stage does not settle (a TOOL diagnostic at
//     or above it) is masked.
//   - When the entry stage met nothing out of scope (no TOOL), warnings and
//     composed ({stages, jobs}, null when the entry stage has an error) are
//     computed too, and valid, errors, stages and jobs when the verdict is
//     certain: check exits 0 (valid, no error; stages is Config#stages and
//     jobs the engine's Result#builds, observation point O3) or 1 (invalid,
//     the GitLab view's errors: the entry stage's, the normaliser's or the
//     first logical error; stages and jobs null).
//   - A dry_run case's pipeline is computed when internal/simulate decides it.
//
// A case's variables are the context's variables (GitLab's config_variables)
// and external.yaml's `changes` its changed paths; its feature flags are
// the profile's (one the profile does not list, or a value that is not a
// boolean, is case.feature-flags). A result stages 1–5 report
// incomplete (an unsupported feature, an unreadable source, an internal
// error) and a value render cannot write are Unsupported. Observed.Blocked
// names why, for every case it does not claim in full.
type LocalEngine struct{}

// syntaxPosition is a Psych syntax error message, bare, after the names of the files, or
// (a spec:include file's) before the errors about the inputs.
var syntaxPosition = regexp.MustCompile(`\(<unknown>\): .*? at line (\d+) column (\d+)(?:, |$)`)

// blockedFeatures are the feature ids of the TOOL diagnostics of a run, sorted.
func blockedFeatures(res *engine.Result) []string {
	seen := map[string]bool{}
	add := func(ds []diag.Diagnostic) {
		for _, d := range ds {
			if d.Code == diag.TOOLUnsupported && d.Feature != "" {
				seen[d.Feature] = true
			}
		}
	}
	add(res.Diags.All())
	if res.Entry != nil {
		add(res.Entry.Tools)
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// Run runs the engine on the case's files.
func (LocalEngine) Run(c *Case) Observed {
	res, opts, why := c.Replay()
	if why != "" {
		return Observed{Unsupported: true, Blocked: []string{why}}
	}
	obs := observe(res, opts.Profile)
	if c.Mode == ModeDryRun {
		obs.simulate(res, opts)
	}
	return obs
}

// Replay runs the engine on the case: its files, settings, context and locked
// external includes. why names what the case sets that the engine cannot take
// (case.*), "" when nothing; res is nil otherwise. A dry_run case is not
// simulated: see Simulate.
func (c *Case) Replay() (res *engine.Result, opts engine.Options, why string) {
	external, cleanup, err := c.LockedSource()
	if err != nil {
		return nil, opts, "case.external"
	}
	defer cleanup()
	if opts, why = c.engineOptions(external); why != "" {
		return nil, opts, why
	}
	return engine.Run(context.Background(), opts), opts, ""
}

// Simulate runs the simulation of a dry_run case on its Replay, adding the
// simulation's diagnostics to res.
func Simulate(res *engine.Result, opts engine.Options) *simulate.Plan {
	files := opts.Context.ExistingFiles
	if files == nil {
		files, _ = opts.Resolver.(source.Lister).ListLocal(context.Background()) // MemFS has no error
	}
	return simulate.Run(res, simulate.Options{Context: *opts.Context, Label: "--context", Files: func() ([]string, error) {
		return slices.Sorted(slices.Values(files)), nil
	}})
}

// observe claims what the engine computed.
func observe(res *engine.Result, prof gitlabversion.Profile) Observed {
	unsupported := Observed{Unsupported: true}
	blocked := blockedBy(res.Diags)
	for _, f := range blockedFeatures(res) { // the entry stage's own TOOLs
		if !slices.Contains(blocked, f) {
			blocked = append(blocked, f)
		}
	}
	unsupported.Blocked = blocked
	if res.ExitCode == diag.ExitError {
		return unsupported
	}
	for _, d := range res.Diags.All() {
		if d.Stage <= prov.StageMerged && d.Code.Info().Incomplete {
			return unsupported
		}
	}
	if slices.Contains(blocked, "yaml.tags") || slices.Contains(blocked, "keyword.release") || slices.Contains(blocked, "keyword.trigger") ||
		slices.Contains(blocked, "keyword.inputs") {
		// After the merge, these are a crash of GitLab (diag.YAMLBinaryJoin, KEYReleaseCrash, LOGTriggerJobCrash,
		// KEYInputOptionsCrash) the
		// tool is not certain of, or one of the CI Lint: there may be no merged configuration.
		// shortcut: keyed on the feature id; a case with a released_at whose ISO 8601 form the tool does not parse compares nothing; give what is not a crash its own id to compare it.
		return unsupported
	}

	if res.Failed() {
		obs := Observed{
			Implemented: FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldStages | FieldJobs | FieldIncludes | FieldComposed,
			Warnings:    []string{},
		}
		for _, d := range res.Diags.GitLabView() {
			if !d.IsError() {
				continue
			}
			obs.Errors = append(obs.Errors, d.GitLab)
			// INPHeaderInclude carries the error of a spec:include file, whatever it is.
			if (d.Code == diag.YAMLSyntax || d.Code == diag.INPHeaderInclude) && obs.YAMLError == nil {
				if m := syntaxPosition.FindStringSubmatch(d.GitLab); m != nil {
					line, _ := strconv.Atoi(m[1])
					col, _ := strconv.Atoi(m[2])
					obs.YAMLError = &YAMLError{Line: line, Column: col}
				}
			}
		}
		return obs
	}

	merged, er := res.Merged(), res.Entry
	if merged == nil || er == nil {
		return unsupported
	}
	var tools []prov.Path
	for _, d := range er.Tools {
		tools = append(tools, d.Path)
	}
	stage5, _ := res.Snapshot(prov.StageMerged)
	masked := entryrewrite.Unsettled(stage5, tools)
	mv, ok := treeValue(merged, prof)
	if !ok {
		unsupported.Blocked = append(slices.Clip(blocked), "render.merged")
		return unsupported
	}
	claimed := FieldYAMLError | FieldMerged | FieldIncludes
	incs := res.Graph.Includes()
	items := make([]Value, len(incs))
	str := func(s string) Value {
		if s == "" {
			return Value{}
		}
		return NewString(s)
	}
	for i, in := range incs {
		extra := NewObject()
		if in.Extra != nil {
			if extra, ok = treeValue(tree.NewMap(in.Extra, tree.Meta{Deriv: merged.Derivation()}), prof); !ok {
				return unsupported
			}
		}
		items[i] = NewObject(
			Member{"type", NewSym(in.Type)},
			Member{"context_project", str(in.ContextProject)},
			Member{"context_sha", str(in.ContextSHA)},
			Member{"location", NewString(in.Location)},
			Member{"blob", str(in.Blob)},
			Member{"raw", str(in.Raw)},
			Member{"extra", extra},
		)
	}
	obs := Observed{
		Implemented: claimed,
		Blocked:     blocked,
		Merged:      mv,
		MaskedPaths: masked,
		Includes:    NewArray(items...),
	}
	if !er.Complete() {
		return obs
	}
	obs.Implemented |= FieldWarnings | FieldComposed
	obs.Warnings = er.WarningMessages()
	if len(er.Errors) == 0 {
		comp := res.Composed()
		sn, _ := comp.Get("stages")
		jn, _ := comp.Get("jobs")
		stages, ok1 := treeValue(sn, prof)
		jobs, ok2 := treeValue(jn, prof)
		if !ok1 || !ok2 {
			return unsupported
		}
		obs.Composed = NewObject(Member{"stages", stages}, Member{"jobs", jobs})
	}
	switch res.ExitCode {
	case diag.ExitValid:
		obs.Implemented |= FieldValid | FieldErrors
		obs.Valid, obs.Errors = true, []string{}
		if res.Builds == nil {
			break
		}
		sn, _ := res.Composed().Get("stages")
		stages, ok1 := treeValue(sn, prof)
		jobs, ok2 := treeValue(res.Builds, prof)
		if !ok1 || !ok2 {
			return unsupported
		}
		obs.Stages = stages
		obs.Implemented |= FieldStages | FieldJobs
		obs.Jobs = jobs
	case diag.ExitInvalid:
		// GitLab's Result has no stages and no jobs when it has errors.
		obs.Implemented |= FieldValid | FieldErrors | FieldStages | FieldJobs
		for _, d := range res.Diags.GitLabView() {
			if d.IsError() {
				obs.Errors = append(obs.Errors, d.GitLab)
			}
		}
	}
	return obs
}

// simulate claims the pipeline (O4) when internal/simulate decides it, and
// otherwise names what it is blocked by: a feature of a TOOL diagnostic, or
// `case.context.<fact>` for each fact context.json does not give.
func (o *Observed) simulate(res *engine.Result, opts engine.Options) {
	before := res.Diags.Len()
	plan := Simulate(res, opts)
	for _, name := range plan.Missing {
		o.Blocked = append(slices.Clip(o.Blocked), "case.context."+name)
	}
	for _, d := range res.Diags.All()[before:] {
		if d.Feature != "" && !slices.Contains(o.Blocked, d.Feature) {
			o.Blocked = append(slices.Clip(o.Blocked), d.Feature)
		}
	}
	if plan.Outcome == simulate.Undecided || plan.Outcome != simulate.Created && plan.Outcome != simulate.Crash && plan.Message == "" {
		return
	}
	if opts.Context.VariablesError != "" { // the configuration is not read
		*o = Observed{
			Implemented: FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldStages | FieldJobs | FieldIncludes | FieldComposed,
			Errors:      []string{plan.Message}, Warnings: []string{},
		}
	}
	p := &Pipeline{Outcome: plan.Outcome}
	switch {
	case plan.Outcome == simulate.Crash:
		p.Errors = plan.Errors
	case plan.Message != "":
		p.Errors = []string{plan.Message}
	}
	for _, j := range plan.Jobs {
		if plan.Outcome == simulate.Created && *j.Created {
			job := PipelineJob{
				Name: j.Name, Stage: j.Stage, When: j.When.Text, AllowFailure: j.AllowFailure != nil && j.AllowFailure.Text == "true", FailureReason: j.FailureReason,
				Needs: pipelineNeeds(j.Needs), Dropped: pipelineNeeds(j.Dropped),
			}
			if j.StartIn != nil {
				job.StartIn = j.StartIn.Text
			}
			p.Jobs = append(p.Jobs, job)
		}
	}
	o.Pipeline = p
	o.Implemented |= FieldPipeline
	o.Unsupported = false
}

func pipelineNeeds(needs []simulate.Need) []PipelineNeed {
	if needs == nil {
		return nil
	}
	out := []PipelineNeed{}
	for _, n := range needs {
		out = append(out, PipelineNeed{Name: n.Job, Artifacts: n.Artifacts, Optional: n.Optional, Created: *n.Created})
	}
	return out
}

// Context is the evaluation context the case stands for: its variables
// (GitLab's config_variables, in key order: the keys are distinct, so the
// order changes nothing) and the push's changed paths, external.yaml's
// top-level `changes: [...]` (nil without one). The rest of external.yaml
// (remote responses, other projects) is ExternalSource's. A dry_run case's
// context is its context.json, as `--context` reads it.
func (c *Case) Context() (evalctx.Context, error) {
	if c.Mode == ModeDryRun {
		return evalctx.Parse([]byte(c.ContextFile))
	}
	ectx := evalctx.New()
	keys := make([]string, 0, len(c.Variables))
	for k := range c.Variables {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		ectx.Variables = append(ectx.Variables, evalctx.Variable{Name: k, Value: c.Variables[k]})
	}
	for _, line := range strings.Split(c.External, "\n") {
		rest, ok := strings.CutPrefix(stripComment(line), "changes:")
		if !ok {
			continue
		}
		n, err := parseNode(strings.TrimSpace(rest))
		if err != nil || n.kind != nodeList {
			return ectx, fmt.Errorf("external.yaml: changes: want a flow list of paths")
		}
		ectx.ChangedPaths = evalctx.Value(append([]string{}, n.list...))
	}
	// The oracle's repository (tools/oracle/lib/fake_project.rb) resolves its
	// own branch, HEAD and the refs compare_to declares, and nothing else.
	// shortcut: the pipeline's own commit SHA is not listed, add it when a case compares to it.
	ectx.RefsComplete = true
	ectx.DefaultBranch = evalctx.Value("main")
	ectx.Diffs = map[string]evalctx.Fact[[]string]{"main": evalctx.Value([]string{}), "HEAD": evalctx.Value([]string{})}
	if strings.TrimSpace(c.External) == "" {
		return ectx, nil
	}
	doc, _ := yamlx.Construct([]byte(c.External), yamlx.Options{})
	if doc == nil {
		return ectx, nil // parseWorld reports it
	}
	refs, _ := field(doc.Raw(), "compare_to")
	err := eachString("compare_to", refs, func(ref string, paths *tree.Node) error {
		list := []string{}
		for _, p := range paths.ItemSlice() {
			s, ok := p.Str()
			if !ok {
				return fmt.Errorf("external.yaml: compare_to: %s: want a list of paths", ref)
			}
			list = append(list, s)
		}
		ectx.Diffs[ref] = evalctx.Value(list)
		return nil
	})
	return ectx, err
}

// blockedBy names what keeps a run from a certain, complete result: the
// feature id of each TOOL diagnostic and the code of every other
// incomplete one (an unreadable source, an internal error), in order of
// first occurrence.
func blockedBy(ds *diag.List) []string {
	var out []string
	for _, d := range ds.All() {
		why := d.Feature
		if d.Code != diag.TOOLUnsupported {
			if !d.Code.Info().Incomplete && d.Code != diag.TOOLInternal {
				continue
			}
			why = string(d.Code)
		}
		if !slices.Contains(out, why) {
			out = append(out, why)
		}
	}
	return out
}

// treeValue renders n as the oracle writes values (render.MergedJSON), false
// when render cannot.
func treeValue(n *tree.Node, prof gitlabversion.Profile) (Value, bool) {
	b, err := render.MergedJSON(n, prof)
	if err != nil {
		return Value{}, false
	}
	v, err := ParseValue(b)
	return v, err == nil
}

// engineOptions are the engine's options for the case's files, settings and
// context, reading external includes from external. why names what the
// case sets that the engine cannot take (case.*), "" when nothing.
func (c *Case) engineOptions(external lock.Source) (opts engine.Options, why string) {
	ectx, err := c.Context()
	if err != nil {
		return opts, "case.external"
	}
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	prof := gitlabversion.DefaultProfile()
	if c.Ruby != "" {
		if prof, err = prof.WithSetting(gitlabversion.SettingRuby, c.Ruby); err != nil {
			return opts, "case.settings"
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c.Settings)) {
		if prof, err = prof.WithSetting(k, c.Settings[k]); err != nil {
			return opts, "case.settings"
		}
	}
	for _, k := range slices.Sorted(maps.Keys(c.FeatureFlags)) {
		on, err := strconv.ParseBool(c.FeatureFlags[k])
		if _, known := prof.FeatureFlags[k]; !known || err != nil {
			return opts, "case.feature-flags"
		}
		prof = prof.WithFeatureFlag(k, on)
	}
	mode := include.ModePipeline
	if c.Mode != ModeDryRun {
		if mode, err = include.ParseMode(c.Mode); err != nil {
			return opts, "case.mode"
		}
	}
	return engine.Options{Entry: c.Entry, Mode: mode, Resolver: fs, Profile: prof, Context: &ectx, External: external}, ""
}
