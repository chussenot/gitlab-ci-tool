// Upstream: lib/api/entities/ci/lint/result.rb

package cli

import (
	"encoding/json"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// lintResult is API::Entities::Ci::Lint::Result, in its key order, without
// `jobs` (Result#builds, slice 3), plus the tool's own not_checked, present
// only when the analysis is incomplete (design D10), and uncertain_errors,
// the GitLab-view errors that are not certain, present only when not empty
// (slice 3 design D8): errors holds certain errors only.
type lintResult struct {
	Valid           bool           `json:"valid"`
	Errors          []string       `json:"errors"`
	Warnings        []string       `json:"warnings"`
	MergedYAML      *string        `json:"merged_yaml"`
	Includes        *[]lintInclude `json:"includes"`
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
	// Also on exit 1: errors is then a subset of GitLab's, and must say so.
	if code == diag.ExitIncomplete || !s.res.Complete || s.res.Diags.Incomplete() {
		nc := notChecked(s)
		r.NotChecked = &nc
	}
	return json.Marshal(r)
}
