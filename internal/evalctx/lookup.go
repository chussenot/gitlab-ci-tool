// Upstream: lib/gitlab/ci/variables/builder.rb
// Upstream: lib/gitlab/ci/variables/builder/pipeline.rb
// Upstream: app/models/merge_request.rb

package evalctx

import (
	"slices"
	"strings"
)

// derivedNames are the variables Parse's other fields determine, in the order
// IncludeVariables lists them. Group 5 extends this.
var derivedNames = []string{"CI_SERVER_FQDN", "CI_PIPELINE_SOURCE", "CI_COMMIT_REF_NAME",
	"CI_COMMIT_BRANCH", "CI_COMMIT_TAG", "CI_DEFAULT_BRANCH", "CI_MERGE_REQUEST_LABELS"}

// derived is what the pipeline and the fields beside it determine about a
// predefined variable, and the field that does; Unknown when they do not.
// Without a pipeline nothing is derived.
func (c Context) derived(name string) (Fact[string], string) {
	p := c.Pipeline
	if p == nil {
		return Fact[string]{}, ""
	}
	ref, refField := p.Branch, "pipeline.branch"
	switch {
	case p.Tag != "":
		ref, refField = p.Tag, "pipeline.tag"
	case p.MergeRequest != nil:
		ref, refField = p.MergeRequest.SourceBranch, "pipeline.merge_request.source_branch"
	}
	switch {
	case name == "CI_SERVER_FQDN" && c.fqdnGiven: // the default is a guess
		return Value(c.ServerFQDN), "server_fqdn"
	case name == "CI_PIPELINE_SOURCE":
		return Value(p.Source), "pipeline.source"
	case name == "CI_COMMIT_REF_NAME":
		return Value(ref), refField
	case name == "CI_COMMIT_BRANCH":
		if p.Branch == "" {
			return None[string](), refField
		}
		return Value(p.Branch), refField
	case name == "CI_COMMIT_TAG" || name == "CI_COMMIT_TAG_MESSAGE" && p.Tag == "":
		if p.Tag == "" {
			return None[string](), refField
		}
		return Value(p.Tag), refField
	case name == "CI_DEFAULT_BRANCH":
		if v, s := c.DefaultBranch.Get(); s == Given {
			return Value(v), "project.default_branch"
		}
	case strings.HasPrefix(name, "CI_MERGE_REQUEST_") && IsPredefined(name):
		if p.MergeRequest == nil {
			return None[string](), refField
		}
		if name == "CI_MERGE_REQUEST_LABELS" {
			switch labels, s := p.MergeRequest.Labels.Get(); {
			case s != Given:
			case len(labels) == 0: // `if labels.present?`
				return None[string](), "pipeline.merge_request.labels"
			default:
				return Value(strings.Join(labels, ",")), "pipeline.merge_request.labels"
			}
		}
	}
	return Fact[string]{}, ""
}

// entry is the variables entry GitLab's config_variables would take name
// from: the last one that applies. Unknown: it is protected and the context
// does not say whether the ref is.
func (c Context) entry(name string) (Variable, State) {
	var protected bool
	var known State
	if c.Pipeline != nil {
		protected, known = c.Pipeline.RefProtected.Get()
	}
	for _, v := range slices.Backward(c.Variables) {
		switch {
		case v.Name != name, v.Scope != "" && v.Scope != "*": // no environment here
		case !v.Protected, known == Given && protected:
			return v, Given
		case known != Given:
			return Variable{}, Unknown
		}
	}
	return Variable{}, Absent
}

// Variable is what include locations and include:rules read for name: Given;
// Absent (null in GitLab, or nothing sets it); or Unknown.
func (c Context) Variable(name string) Fact[string] {
	v, s := c.entry(name)
	switch {
	case s == Given:
		return Value(v.Value)
	case s == Unknown:
		return Fact[string]{}
	case c.nulls[name], c.Pipeline == nil, jobNames[name]:
		return None[string]()
	}
	if f, _ := c.derived(name); f.state != Unknown {
		return f
	}
	if configNames[name] {
		return Fact[string]{}
	}
	return None[string]()
}

// NullForCertain reports whether name, when Absent, is null because GitLab
// does not set it (or an entry says so), rather than because nothing sets it:
// only the latter is worth listing as unset.
func (c Context) NullForCertain(name string) bool {
	return c.nulls[name] || c.Pipeline != nil && IsPredefined(name)
}

// IncludeVariables are the variables include locations, include:rules and
// expand_vars read, lowest precedence first: the derived ones, then the
// file's that apply without an environment.
func (c Context) IncludeVariables() []Variable {
	var out []Variable
	for _, name := range derivedNames {
		if name == "CI_SERVER_FQDN" {
			continue // the first of c.Variables already
		}
		if f, _ := c.derived(name); f.state == Given {
			out = append(out, Variable{Name: name, Value: f.value, Origin: "predefined"})
		}
	}
	for _, v := range c.Variables {
		e, s := c.entry(v.Name)
		if s == Given && (v.Scope == "" || v.Scope == "*") && (!v.Protected || e.Protected) {
			out = append(out, v)
		}
	}
	return out
}

// Diff is the changes against ref, as compare_to names it after expansion:
// Absent when the ref does not resolve, Unknown when the context does not
// list it (Absent then too, when RefsComplete).
func (c Context) Diff(ref string) Fact[[]string] {
	if f, ok := c.Diffs[ref]; ok || !c.RefsComplete {
		return f
	}
	return None[[]string]()
}

// WithoutPipeline is c as lint mode reads it: CI Lint simulates no pipeline
// and has no push to diff. The diffs stay: it evaluates compare_to.
func (c Context) WithoutPipeline() Context {
	c.Pipeline, c.ChangedPaths = nil, None[[]string]()
	return c
}
