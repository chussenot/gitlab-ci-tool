package compat

import (
	"context"
	"regexp"
	"slices"
	"sort"
	"strconv"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entryrewrite"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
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
//
// A case that sets variables or feature flags, a result stages 1–5 report
// incomplete (an unsupported feature, an unreadable source, an internal
// error) and a value render cannot write are Unsupported. Observed.Blocked
// names why, for every case it does not claim in full.
type LocalEngine struct{}

// syntaxPosition is the end of a Psych syntax error message.
var syntaxPosition = regexp.MustCompile(`at line (\d+) column (\d+)$`)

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
	unsupported := Observed{Unsupported: true}
	if len(c.FeatureFlags) > 0 {
		unsupported.Blocked = []string{"case.feature-flags"}
		return unsupported
	}
	if len(c.Variables) > 0 {
		unsupported.Blocked = []string{"case.variables"}
		return unsupported
	}
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	prof := gitlabversion.DefaultProfile()
	if c.Ruby != "" {
		var err error
		if prof, err = prof.WithSetting(gitlabversion.SettingRuby, c.Ruby); err != nil {
			unsupported.Blocked = []string{"case.settings"}
			return unsupported
		}
	}
	keys := make([]string, 0, len(c.Settings))
	for k := range c.Settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var err error
		if prof, err = prof.WithSetting(k, c.Settings[k]); err != nil {
			unsupported.Blocked = []string{"case.settings"}
			return unsupported
		}
	}
	mode, err := include.ParseMode(c.Mode)
	if err != nil {
		unsupported.Blocked = []string{"case.mode"}
		return unsupported
	}
	res := engine.Run(context.Background(), engine.Options{Entry: c.Entry, Mode: mode, Resolver: fs, Profile: prof})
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
			if d.Code == diag.YAMLSyntax && obs.YAMLError == nil {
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
		jobs, ok := treeValue(res.Builds, prof)
		if !ok {
			return unsupported
		}
		sn, _ := res.Composed().Get("stages")
		obs.Stages = []string{}
		for _, s := range sn.ItemSlice() {
			t, _ := s.Text()
			obs.Stages = append(obs.Stages, t)
		}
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
