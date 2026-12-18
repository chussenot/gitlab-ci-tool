// Upstream: lib/api/entities/ci/lint/result.rb

package cli

import (
	"encoding/json"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// lintResult is API::Entities::Ci::Lint::Result, in its key order, with
// `jobs` as the API prints it under include_jobs, plus the tool's own
// not_checked, present only when the analysis is incomplete (design D10), and
// uncertain_errors, the GitLab-view errors that are not certain, present only
// when not empty (slice 3 design D8): errors holds certain errors only.
// jobs is absent on exit 2, where the tool cannot know GitLab's (slice 3 design D10).
type lintResult struct {
	Valid           bool           `json:"valid"`
	Errors          []string       `json:"errors"`
	Warnings        []string       `json:"warnings"`
	MergedYAML      *string        `json:"merged_yaml"`
	Includes        *[]lintInclude `json:"includes"`
	Jobs            *[]lintJob     `json:"jobs,omitempty"`
	NotChecked      *[]string      `json:"not_checked,omitempty"`
	UncertainErrors []string       `json:"uncertain_errors,omitempty"`
}

// lintInclude is API::Entities::Ci::Lint::Result::Include (result/include.rb).
// blob, raw, context_project and context_sha name the GitLab instance, the
// project and the commit, which the tool does not know offline: they are
// null, never invented.
type lintInclude struct {
	Type           string          `json:"type"`
	Location       string          `json:"location"`
	Blob           *string         `json:"blob"`
	Raw            *string         `json:"raw"`
	Extra          json.RawMessage `json:"extra"`
	ContextProject *string         `json:"context_project"`
	ContextSHA     *string         `json:"context_sha"`
}

// lintJob is one hash of Gitlab::Ci::Lint#yaml_processor_result_to_jobs
// (lib/gitlab/ci/lint.rb), the static check's, in its key order.
type lintJob struct {
	Name         json.RawMessage `json:"name"`
	Stage        json.RawMessage `json:"stage"`
	BeforeScript json.RawMessage `json:"before_script"`
	Script       json.RawMessage `json:"script"`
	AfterScript  json.RawMessage `json:"after_script"`
	TagList      json.RawMessage `json:"tag_list"`
	Only         json.RawMessage `json:"only"`
	Except       json.RawMessage `json:"except"`
	Environment  json.RawMessage `json:"environment"`
	When         json.RawMessage `json:"when"`
	AllowFailure json.RawMessage `json:"allow_failure"`
	Needs        json.RawMessage `json:"needs"`
}

// lintJobs is yaml_processor_result_to_jobs of a valid result: the builds
// stage by stage, in the order of `stages` (a stage listed twice gives its
// jobs twice, as GitLab does).
func lintJobs(s *session) ([]lintJob, error) {
	jobs := []lintJob{}
	var err error
	// nilAs is what a nil prints as: "[]" for the keys GitLab calls .to_a on.
	val := func(build *tree.Node, nilAs string, path ...string) json.RawMessage {
		n := build
		for _, k := range path {
			if n == nil || n.Kind() != tree.KindMap {
				return json.RawMessage(nilAs)
			}
			n, _ = n.Map().Get(k)
		}
		if n == nil || n.Kind() == tree.KindNull {
			return json.RawMessage(nilAs)
		}
		// shortcut: a Symbol value would print as {"$sym":…} where to_json prints a String; none reaches these keys in the corpus (TestLintEqualsRecordings), convert here if one does.
		b, e := render.MergedJSON(n, s.prof)
		if e != nil && err == nil {
			err = failf("cannot render jobs: %v", e)
		}
		return b
	}
	for _, stage := range s.res.Entry.Root.Child("stages").Value().ItemSlice() {
		for _, b := range s.res.Builds.ItemSlice() {
			if st, _ := b.Map().Get("stage"); st == nil || !tree.Equal(st, stage) {
				continue
			}
			jobs = append(jobs, lintJob{
				Name: val(b, "null", "name"), Stage: val(stage, "null"),
				BeforeScript: val(b, "[]", "options", "before_script"),
				Script:       val(b, "[]", "options", "script"),
				AfterScript:  val(b, "[]", "options", "after_script"),
				TagList:      val(b, "[]", "tag_list"),
				Only:         val(b, "null", "only"), Except: val(b, "null", "except"),
				Environment: val(b, "null", "environment"), When: val(b, "null", "when"),
				AllowFailure: val(b, "null", "allow_failure"), Needs: val(b, "null", "needs_attributes"),
			})
		}
	}
	return jobs, err
}

// lintAnswer builds the CI Lint answer of a check run that exits code.
func lintAnswer(s *session, code int) ([]byte, error) {
	r := lintResult{Valid: code == diag.ExitValid, Errors: []string{}, Warnings: []string{}}
	for _, d := range s.res.Diags.GitLabView() {
		switch {
		case d.IsError() && !d.Certain:
			r.UncertainErrors = append(r.UncertainErrors, d.GitLab)
		case d.IsError():
			r.Errors = append(r.Errors, d.GitLab)
		case len(r.Warnings) < gitlabversion.DefaultProfile().MaxWarnings: // Lint takes MAX_LIMIT warnings
			r.Warnings = append(r.Warnings, d.GitLab)
		}
	}
	// GitLab has no merged configuration nor include metadata once Config raised.
	if merged := s.res.Merged(); merged != nil {
		y, err := render.MergedYAML(merged, s.prof)
		if err != nil {
			return nil, failf("cannot render merged_yaml: %v", err)
		}
		r.MergedYAML = &y
		incs := []lintInclude{}
		for _, in := range s.res.Graph.Includes() {
			extra := []byte("{}")
			if in.Extra != nil {
				if extra, err = render.MergedJSON(tree.NewMap(in.Extra, tree.Meta{Deriv: merged.Derivation()}), s.prof); err != nil {
					return nil, failf("cannot render the include metadata: %v", err)
				}
			}
			typ := in.Type
			if typ == "project" { // the REST API keeps calling it file
				typ = "file"
			}
			incs = append(incs, lintInclude{Type: typ, Location: in.Location, Extra: extra})
		}
		r.Includes = &incs
	}
	// GitLab prints [] for an invalid result; on exit 2 its jobs are unknown.
	switch {
	case code == diag.ExitValid && s.res.Builds != nil:
		jobs, err := lintJobs(s)
		if err != nil {
			return nil, err
		}
		r.Jobs = &jobs
	case code == diag.ExitInvalid:
		r.Jobs = &[]lintJob{}
	}
	// Also on exit 1: errors is then a subset of GitLab's, and must say so.
	if code == diag.ExitIncomplete || !s.res.Complete || s.res.Diags.Incomplete() {
		nc := notChecked(s)
		r.NotChecked = &nc
	}
	return json.Marshal(r)
}
