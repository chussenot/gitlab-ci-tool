package compat

import (
	"context"
	"regexp"
	"sort"
	"strconv"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/entryrewrite"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// LocalEngine is the real engine (internal/engine, stages 1–5: load, local
// includes, extends, !reference, edge stages) behind the Engine interface.
//
// It claims a field only when the engine computes it:
//
//   - When a stage 1–5 error is in the GitLab view, GitLab's Config raises it
//     and YamlProcessor returns that one error with no configuration: every
//     field is computed (valid false, the error, no warnings, merged, stages,
//     jobs and includes null, yaml_error from the error when it is a syntax
//     error).
//   - Otherwise merged (Config#to_hash after edge stages, with the in-place
//     rewrites of the entries Config#jobs reads, from running Entry::Root on
//     it: keyword.InPlace), includes and yaml_error (null: stage 1 is the
//     only source of syntax errors) are computed. A rewritten path the entry
//     stage does not settle (a TOOL diagnostic at or above it) is masked. valid, errors, warnings, stages and jobs are not: typed
//     composition (Entry::Root#compose!) may still reject the configuration
//     or warn, and composes the stages and jobs.
//
// A case that sets variables or feature flags, a result the engine reports
// incomplete (an unsupported feature, an unreadable source, an internal error)
// and a merged value render cannot write are Unsupported.
type LocalEngine struct{}

// syntaxPosition is the end of a Psych syntax error message.
var syntaxPosition = regexp.MustCompile(`at line (\d+) column (\d+)$`)

// Run runs the engine on the case's files.
func (LocalEngine) Run(c *Case) Observed {
	unsupported := Observed{Unsupported: true}
	if len(c.FeatureFlags) > 0 || len(c.Variables) > 0 {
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
			return unsupported
		}
	}
	mode, err := include.ParseMode(c.Mode)
	if err != nil {
		return unsupported
	}
	res := engine.Run(context.Background(), engine.Options{Entry: c.Entry, Mode: mode, Resolver: fs, Profile: prof})
	if !res.Complete {
		return unsupported
	}

	if res.Failed() {
		obs := Observed{
			Implemented: FieldValid | FieldErrors | FieldWarnings | FieldYAMLError | FieldMerged | FieldStages | FieldJobs | FieldIncludes,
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

	merged := res.Merged()
	if merged == nil {
		return unsupported
	}
	// The engine does not run the entry stage yet (gct-mn1): run Root here for
	// the rewrites GitLab's entries make in merged, and mask what it cannot
	// settle.
	er := entry.Run(keyword.Root, merged, entry.Options{Profile: prof})
	var tools []prov.Path
	for _, d := range er.Tools {
		tools = append(tools, d.Path)
	}
	masked := entryrewrite.Unsettled(merged, tools)
	mv, ok := treeValue(keyword.InPlace(merged, er), prof)
	if !ok {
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
	return Observed{
		Implemented: claimed,
		Merged:      mv,
		MaskedPaths: masked,
		Includes:    NewArray(items...),
	}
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
