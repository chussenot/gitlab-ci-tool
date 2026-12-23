// Upstream: lib/gitlab/ci/variables/builder.rb
// Upstream: lib/gitlab/ci/variables/builder/pipeline.rb
// Upstream: app/models/merge_request.rb
// Upstream: app/models/project.rb
// Upstream: gems/gitlab-utils/lib/gitlab/utils.rb

package evalctx

import (
	"slices"
	"strconv"
	"strings"
)

// Derived is what the context's fields, or the pin itself, determine about the
// predefined variable name: Given; Absent (GitLab does not set it in such a
// pipeline); or Unknown. field names the context field that does, or would.
// Without a pipeline nothing is derived. The names of a job are internal/vars'.
func (c Context) Derived(name string) (value Fact[string], field string) {
	if slices.Contains(c.Hidden(), name) {
		return Fact[string]{}, NotKnownHidden
	}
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
	case p.Source == "" && (name == "CI_PIPELINE_SOURCE" || name == "CI_PIPELINE_SCHEDULE_DESCRIPTION" || strings.HasPrefix(name, "CI_UPSTREAM_") && IsPredefined(name)):
		return Fact[string]{}, NotKnownSource
	case !p.RefKnown() && slices.Contains(ofRef, name):
		return Fact[string]{}, NotKnownRef
	}
	no := None[string]()
	only := func(set bool, v, field string) (Fact[string], string) {
		if !set {
			return no, field
		}
		return Value(v), field
	}
	switch name {
	// app/models/project.rb: predefined_ci_server_variables.
	case "CI", "GITLAB_CI":
		return Value("true"), ""
	case "CI_SERVER_NAME":
		return Value("GitLab"), ""
	case "CI_SERVER_FQDN", "CI_SERVER_HOST", "CI_SERVER_PORT":
		return c.server(name)
	case "CI_PIPELINE_SOURCE":
		return Value(p.Source), "pipeline.source"
	case "CI_PIPELINE_NAME", "CI_PIPELINE_CREATED_AT": // set once the rules are evaluated
		return no, ""
	case "CI_PIPELINE_SCHEDULE_DESCRIPTION":
		if p.Source != "schedule" {
			return no, "pipeline.source"
		}
	case "CI_COMMIT_SHA", "CI_COMMIT_SHORT_SHA":
		if c.SHA == "" {
			return Fact[string]{}, "project.sha"
		}
		if name == "CI_COMMIT_SHORT_SHA" {
			return Value(c.SHA[:min(8, len(c.SHA))]), "project.sha" // Ci::Pipeline.truncate_sha
		}
		return Value(c.SHA), "project.sha"
	case "CI_COMMIT_REF_NAME":
		return Value(ref), refField
	case "CI_COMMIT_REF_SLUG":
		return Value(Slugify(ref)), refField
	case "CI_COMMIT_BRANCH":
		return only(p.Branch != "", p.Branch, refField)
	case "CI_COMMIT_TAG":
		return only(p.Tag != "", p.Tag, refField)
	case "CI_COMMIT_TAG_MESSAGE":
		if p.Tag == "" {
			return no, refField
		}
	case "CI_COMMIT_REF_PROTECTED":
		if v, s := p.RefProtected.Get(); s == Given {
			return Value(strconv.FormatBool(v)), "pipeline.ref_protected"
		}
		return Fact[string]{}, "pipeline.ref_protected"
	case "CI_COMMIT_DEFAULT_BRANCH_BASE_SHA":
		if v, s := c.DefaultBranch.Get(); p.Branch == "" || s == Given && v == p.Branch {
			return no, refField
		}
	case "CI_DEFAULT_BRANCH", "CI_DEFAULT_BRANCH_SLUG":
		v, s := c.DefaultBranch.Get()
		if s != Given {
			return Fact[string]{}, "project.default_branch"
		}
		if name == "CI_DEFAULT_BRANCH_SLUG" {
			v = Slugify(v)
		}
		return Value(v), "project.default_branch"
	case "CI_PROJECT_NAME", "CI_PROJECT_PATH", "CI_PROJECT_PATH_SLUG", "CI_PROJECT_NAMESPACE",
		"CI_PROJECT_NAMESPACE_SLUG", "CI_PROJECT_ROOT_NAMESPACE", "CI_PROJECT_ROOT_NAMESPACE_SLUG":
		return c.project(name)
	case "CI_KUBERNETES_ACTIVE":
		v, s := c.KubernetesActive.Get()
		if s != Given {
			return Fact[string]{}, "project.kubernetes_active"
		}
		return only(v, "true", "project.kubernetes_active")
	case "CI_UPSTREAM_PIPELINE_ID", "CI_UPSTREAM_PROJECT_ID", "CI_UPSTREAM_JOB_ID":
		if p.Source != "pipeline" {
			return no, "pipeline.source"
		}
	default:
		switch {
		case strings.HasPrefix(name, "CI_EXTERNAL_PULL_REQUEST_") && IsPredefined(name):
			return no, "pipeline.source" // no simulated source is external_pull_request_event
		case strings.HasPrefix(name, "CI_MERGE_REQUEST_") && IsPredefined(name):
			return c.mergeRequest(name, refField)
		}
	}
	return Fact[string]{}, ""
}

// ofRef are the variables of a commit or a tag that Derived gives from the ref.
var ofRef = strings.Fields(`CI_COMMIT_REF_NAME CI_COMMIT_REF_SLUG CI_COMMIT_BRANCH CI_COMMIT_TAG CI_COMMIT_TAG_MESSAGE
	CI_COMMIT_DEFAULT_BRANCH_BASE_SHA`)

// server splits server_fqdn (host, non-default port, relative URL root).
func (c Context) server(name string) (Fact[string], string) {
	if !c.fqdnGiven { // the default is a guess
		return Fact[string]{}, "server_fqdn"
	}
	host, _, _ := strings.Cut(c.ServerFQDN, "/")
	host, port, hasPort := strings.Cut(host, ":")
	switch {
	case name == "CI_SERVER_FQDN":
		return Value(c.ServerFQDN), "server_fqdn"
	case name == "CI_SERVER_HOST":
		return Value(host), "server_fqdn"
	case hasPort:
		return Value(port), "server_fqdn"
	}
	return Fact[string]{}, "" // 443 or 80: the protocol is not given
}

// project is predefined_project_variables' names and slugs of the full path.
func (c Context) project(name string) (Fact[string], string) {
	const field = "project.full_path"
	i := strings.LastIndexByte(c.Project, '/')
	if i < 0 { // not given; a project always has a namespace
		return Fact[string]{}, field
	}
	namespace := c.Project[:i]
	root, _, _ := strings.Cut(namespace, "/")
	return Value(map[string]string{
		"CI_PROJECT_NAME": c.Project[i+1:], "CI_PROJECT_PATH": c.Project,
		"CI_PROJECT_PATH_SLUG": Slugify(c.Project), "CI_PROJECT_NAMESPACE": namespace,
		"CI_PROJECT_NAMESPACE_SLUG": Slugify(namespace), "CI_PROJECT_ROOT_NAMESPACE": root,
		"CI_PROJECT_ROOT_NAMESPACE_SLUG": Slugify(root),
	}[name]), field
}

// mergeRequest is MergeRequest#predefined_variables and the pipeline's
// predefined_merge_request_variables, as far as the context gives them.
func (c Context) mergeRequest(name, refField string) (Fact[string], string) {
	m := c.Pipeline.MergeRequest
	if s := c.Pipeline.Source; !c.Pipeline.RefKnown() && (s == "" || s == "merge_request_event") {
		switch name {
		case "CI_MERGE_REQUEST_IID", "CI_MERGE_REQUEST_REF_PATH", "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME", "CI_MERGE_REQUEST_TARGET_BRANCH_NAME":
			return Fact[string]{}, NotKnownRef
		}
		return Fact[string]{}, ""
	}
	if m == nil {
		return None[string](), refField
	}
	const at = "pipeline.merge_request."
	switch name {
	case "CI_MERGE_REQUEST_IID":
		return Value(strconv.Itoa(m.IID)), at + "iid"
	case "CI_MERGE_REQUEST_REF_PATH":
		return Value("refs/merge-requests/" + strconv.Itoa(m.IID) + "/head"), at + "iid"
	case "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME":
		return Value(m.SourceBranch), at + "source_branch"
	case "CI_MERGE_REQUEST_TARGET_BRANCH_NAME":
		return Value(m.TargetBranch), at + "target_branch"
	case "CI_MERGE_REQUEST_EVENT_TYPE":
		return m.EventType, at + "event_type"
	case "CI_MERGE_REQUEST_TITLE":
		return m.Title, at + "title"
	case "CI_MERGE_REQUEST_DRAFT":
		v, s := m.Draft.Get()
		if s != Given {
			return Fact[string]{}, at + "draft"
		}
		return Value(strconv.FormatBool(v)), at + "draft"
	case "CI_MERGE_REQUEST_LABELS":
		labels, s := m.Labels.Get()
		switch {
		case s != Given:
			return Fact[string]{}, at + "labels"
		case len(labels) == 0: // `if labels.present?`
			return None[string](), at + "labels"
		case len(labels) > 1:
			// label_names is `labels.order('title ASC')`: the order is the one of the
			// instance's database collation, which no field of the context gives.
			return Fact[string]{}, ""
		}
		return Value(labels[0]), at + "labels"
	}
	return Fact[string]{}, ""
}

// Slugify is Gitlab::Utils.slugify (gems/gitlab-utils/lib/gitlab/utils.rb).
func Slugify(s string) string {
	s = strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, strings.ToLower(strings.ReplaceAll(s, "İ", "i̇"))) // Ruby's full mapping: İ keeps its dot
	return strings.Trim(s[:min(63, len(s))], "-")
}

// entry is the variables entry GitLab's config_variables would take name
// from: the last one that applies. Unknown: it is protected and the context
// does not say whether the ref is, or its value is not given (NotGiven), or a
// variable of the project may give it (Hidden).
func (c Context) entry(name string) (Variable, State) {
	if slices.Contains(c.NotGiven(), name) {
		return Variable{}, Unknown
	}
	var protected bool
	var known State
	if c.Pipeline != nil {
		protected, known = c.Pipeline.RefProtected.Get()
	}
	hidden := slices.Contains(c.Hidden(), name)
	for _, v := range slices.Backward(c.Variables) {
		switch {
		case hidden && v.Origin != "pipeline" && v.Origin != "schedule": // the project's wins over the rest
			return Variable{}, Unknown
		case v.Name != name, v.Scope != "" && v.Scope != "*", !inConfig(v): // no environment here
		case !v.Protected, known == Given && protected:
			return v, Given
		case known != Given:
			return Variable{}, Unknown
		}
	}
	if hidden {
		return Variable{}, Unknown
	}
	return Variable{}, Absent
}

// inConfig reports whether config_variables hold the entry: a predefined one
// of a job's name is not there, and CI_PIPELINE_IID is empty there.
func inConfig(v Variable) bool {
	return v.Origin != "predefined" || !jobNames[v.Name] && v.Name != "CI_PIPELINE_IID"
}

// Variable is what include locations and include:rules read for name: Given;
// Absent (null in GitLab, or nothing sets it); or Unknown.
func (c Context) Variable(name string) Fact[string] {
	v, s := c.entry(name)
	switch {
	// config_variables has no iid yet: `pipeline.iid.to_s` is "" (design D6).
	case name == "CI_PIPELINE_IID" && c.Pipeline != nil && s == Absent && !c.nulls[name]:
		return Value("")
	case s == Given:
		return Value(v.Value)
	case s == Unknown:
		return Fact[string]{}
	case c.nulls[name], c.Pipeline == nil, jobNames[name]:
		return None[string]()
	}
	if f, _ := c.Derived(name); f.state != Unknown {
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
	notGiven := c.NotGiven()
	for _, r := range Table {
		if slices.Contains(notGiven, r.Name) || r.Job || r.Name == "CI_SERVER_FQDN" || c.nulls[r.Name] { // FQDN is the first of c.Variables
			continue
		}
		f, _ := c.Derived(r.Name)
		if r.Name == "CI_PIPELINE_IID" && c.Pipeline != nil {
			f = Value("")
		}
		if f.state == Given {
			out = append(out, Variable{Name: r.Name, Value: f.value, Origin: "predefined"})
		}
	}
	for _, v := range c.Variables {
		e, s := c.entry(v.Name)
		if s == Given && inConfig(v) && (v.Scope == "" || v.Scope == "*") && (!v.Protected || e.Protected) {
			out = append(out, v)
		}
	}
	return out
}

// Masked is the fact that an entry with only a key does not give.
const Masked = "whether its variables are masked"

// Missing says that the context does not give a fact, a variable or a field,
// and how to give it. field is what determines the variable
// (vars.Variable.Need): a context field, or "" or "variables" when only an
// entry does.
func Missing(fact, field string) (lack, give string) {
	lack = "the context does not give " + fact
	switch {
	case fact == NotKnownInputs:
		return lack, "give `inputs` (`{}` if there are none) and remove it from `not_known`"
	case fact == Masked:
		return lack, "give each variable that has only a `key` its value, and `masked` when GitLab masks it, and remove `" + NotKnownHidden + "` from `not_known`"
	case field == NotKnownHidden:
		return "the context does not determine " + fact,
			"give the variable of the project with that name and its `origin`, if there is one, then remove `" + NotKnownHidden + "` from `not_known`"
	case fact == NotKnownSource || field == NotKnownSource:
		return "the context does not determine " + fact, "give `pipeline.source` and remove `" + NotKnownSource + "` from `not_known`"
	case fact == NotKnownRef || field == NotKnownRef:
		return "the context does not determine " + fact,
			"give `pipeline.branch`, `pipeline.tag` or `pipeline.merge_request` and remove `" + NotKnownRef + "` from `not_known`"
	case field == NotKnownScoped:
		return "the context does not determine " + fact,
			"give the variables of the environment scopes, if there are any, then remove `" + NotKnownScoped + "` from `not_known`"
	case field != "" && field != "variables" && field != fact:
		lack = "the context does not determine " + fact
		if strings.Contains(field, " ") { // not a field: vars.NeedEnvironment
			return lack, "give what determines " + field
		}
		return lack, "give `" + field + "`"
	case slices.Contains(generated, fact):
		return lack, "give `" + fact + "` in `variables`"
	case !IsPredefined(fact):
		return lack, "give `" + fact + "`"
	}
	return lack, "give `" + fact + "` in `variables`, with the value null if GitLab does not set it"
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
	c.Pipeline, c.ChangedPaths, c.VariablesError = nil, None[[]string](), ""
	return c
}
