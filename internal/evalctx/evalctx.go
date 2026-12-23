// Upstream: app/models/concerns/ci/maskable.rb
// Upstream: app/models/project.rb
// Upstream: app/models/ci/pipeline.rb
// Upstream: app/models/merge_request.rb

// Package evalctx defines the evaluation context: everything outside the YAML
// that GitLab consults while composing a configuration. It is layer L0.
//
// The facts come from the `--context` file (Parse), never from the
// environment (Record writes such a file from that of a CI job): the
// variables, the pipeline inputs, the project, the simulated pipeline and its
// diffs. A fact is given, absent or unknown (Fact); Variable
// and IncludeVariables answer for what include locations and include:rules
// read (GitLab's config_variables).
package evalctx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
)

// Null reports whether an entry says the predefined name is not set.
func (c Context) Null(name string) bool { return c.nulls[name] }

// Schema is the `schema` a context file must declare.
const Schema = "gitlab-ci-tool/context/v1"

// The names `not_known` can hold.
const (
	NotKnownInputs = "inputs"
	NotKnownScoped = "environment_scoped_variables"
	NotKnownHidden = "variables_named_like_job_variables"
	// The file then has no pipeline.source, or none of pipeline.branch,
	// pipeline.tag and pipeline.merge_request.
	NotKnownSource = "pipeline_source"
	NotKnownRef    = "pipeline_ref"
)

// DefaultServerFQDN is the server name when the context gives none.
const DefaultServerFQDN = "gitlab.com"

// Variable is one configuration variable. Order is significant: the list is
// ordered lowest precedence first, a later entry of the same name winning.
type Variable struct {
	Name  string
	Value string
	// Masked values are replaced in GitLab's messages (MaskSecret).
	Masked bool
	// File marks a file variable; Value is then the file's content.
	File bool
	// Origin is where GitLab would have it from (the context file's origin).
	Origin string
	// Raw: references in the value are not expanded.
	Raw bool
	// Protected: the variable exists only on a protected ref.
	Protected bool
	// Scope is the environment scope; "" and "*" are every environment.
	Scope string
}

// Pipeline says which pipeline is simulated. Exactly one of Branch, Tag and
// MergeRequest is set, or none when `not_known` names the ref; Source is ""
// when it names the source.
type Pipeline struct {
	Source       string
	Branch, Tag  string
	MergeRequest *MergeRequest
	RefProtected Fact[bool]
}

// RefKnown reports whether the context gives the ref.
func (p Pipeline) RefKnown() bool { return p.Branch != "" || p.Tag != "" || p.MergeRequest != nil }

// MergeRequest is the merge request of a merge request pipeline.
type MergeRequest struct {
	IID                        int
	SourceBranch, TargetBranch string
	EventType, Title           Fact[string]
	Draft                      Fact[bool]
	Labels                     Fact[[]string]
}

// Context is the input environment of one composition run.
type Context struct {
	// Profile is the pinned GitLab limits, settings and feature flags.
	Profile gitlabversion.Profile
	// Variables are the configuration variables, lowest precedence first;
	// Parse puts the CI_SERVER_FQDN a given server_fqdn determines before them.
	Variables []Variable
	// Inputs are the pipeline inputs given to the entry's header in pipeline
	// mode: the JSON object as written (its key order and number literals
	// matter), nil when none.
	Inputs json.RawMessage
	// File is the context file as Parse read it, and InputsAt the byte offset
	// of Inputs in it. Path is the name the file is shown with; Parse does not
	// know it.
	File     []byte
	InputsAt int
	Path     string
	// Project is the project path, e.g. "group/project"; empty when unknown.
	Project string
	// Ref is the branch or tag name; empty when unknown.
	Ref string
	// SHA is the commit the configuration is read at; empty when unknown.
	SHA string
	// InputsNotKnown and ScopedNotKnown: `not_known` names the pipeline inputs,
	// and the variables of an environment scope: the file may lack some.
	InputsNotKnown, ScopedNotKnown bool
	// HiddenNotKnown: `not_known` names the variables of the project that have
	// the name of one GitLab or the runner sets (Hidden).
	HiddenNotKnown bool
	// ServerFQDN is the instance's host (with a non-default port and relative
	// URL root); DefaultServerFQDN when the context gives none.
	ServerFQDN string
	// ChangedPaths are the pipeline's changed files: Absent means GitLab has
	// no diff, an empty Given list that nothing changed.
	ChangedPaths Fact[[]string]
	// Diffs are the changes against other refs, for changes:compare_to; a
	// ref not listed is unknown (Diff).
	Diffs map[string]Fact[[]string]
	// RefsComplete: Diffs lists every ref of the repository, so a ref it does
	// not list does not resolve. The context file cannot say so; the compat
	// harness does, as the oracle's repository holds only what a case declares.
	RefsComplete bool
	// ExistingFiles are the repository's files at the pipeline's commit; nil
	// when not given, the working tree's then.
	ExistingFiles []string
	// Pipeline is the simulated pipeline; nil when the file has none.
	Pipeline *Pipeline
	// DefaultBranch and KubernetesActive are the project's.
	DefaultBranch    Fact[string]
	KubernetesActive Fact[bool]
	// VariablesError is GitLab's error when it creates no pipeline with the
	// variables of origin pipeline, whatever the configuration; "" otherwise. It
	// is as raised, not yet sanitized (sanitize.Sanitize).
	VariablesError string
	// nulls are the names an entry says are not set.
	nulls map[string]bool
	// unknown are the names an entry gives without a value (NotGiven).
	unknown []string
	// unsettled are the predefined names an entry gives without saying its origin,
	// and that no field gives: with HiddenNotKnown they may be the project's (Hidden).
	unsettled []string
	// fqdnGiven: the file gives server_fqdn, so CI_SERVER_FQDN is derived.
	fqdnGiven bool
}

// New returns a Context with the default profile and no project data.
func New() Context {
	return Context{Profile: gitlabversion.DefaultProfile(), ServerFQDN: DefaultServerFQDN, ChangedPaths: None[[]string]()}
}

// maskable and maskableRaw are Ci::Maskable::REGEX and MASK_AND_RAW_REGEX
// (app/models/concerns/ci/maskable.rb:14 and 19), what GitLab requires of a
// masked variable: the first of one that is expanded, the second of a raw one
// (:23-24). Ruby's \S is every character but these six, the other Unicode spaces
// included; Go's also takes \v.
var (
	maskable    = regexp.MustCompile(`\A[a-zA-Z0-9_+=/@:.~-]{8,}\z`)
	maskableRaw = regexp.MustCompile(`\A[^ \t\n\v\f\r]{8,}\z`)
)

// file is the JSON form of a context file (evaluation-context spec). The tags
// make it round-trip: a field left out stays out, a null stays null. The items of
// a list are pointers so that listOf can tell a null from an empty string.
type file struct {
	Schema       *string               `json:"schema,omitempty"`
	ServerFQDN   *string               `json:"server_fqdn,omitempty"`
	Project      *fileProject          `json:"project,omitempty"`
	Pipeline     *filePipeline         `json:"pipeline,omitempty"`
	ChangedPaths json.RawMessage       `json:"changed_paths,omitempty"`
	Diffs        map[string]*[]*string `json:"diffs,omitempty"`
	Files        *[]*string            `json:"existing_files,omitempty"`
	Inputs       json.RawMessage       `json:"inputs,omitempty"`
	NotKnown     *[]*string            `json:"not_known,omitempty"`
	Variables    []fileVariable        `json:"variables,omitempty"`
}

type fileProject struct {
	FullPath         string  `json:"full_path,omitempty"`
	SHA              string  `json:"sha,omitempty"`
	DefaultBranch    *string `json:"default_branch,omitempty"`
	KubernetesActive *bool   `json:"kubernetes_active,omitempty"`
}

type filePipeline struct {
	Source       *string           `json:"source,omitempty"`
	RefProtected *bool             `json:"ref_protected,omitempty"`
	Branch       *string           `json:"branch,omitempty"`
	Tag          *string           `json:"tag,omitempty"`
	MergeRequest *fileMergeRequest `json:"merge_request,omitempty"`
}

type fileMergeRequest struct {
	IID          *int       `json:"iid,omitempty"`
	SourceBranch *string    `json:"source_branch,omitempty"`
	TargetBranch *string    `json:"target_branch,omitempty"`
	EventType    *string    `json:"event_type,omitempty"`
	Title        *string    `json:"title,omitempty"`
	Draft        *bool      `json:"draft,omitempty"`
	Labels       *[]*string `json:"labels,omitempty"`
}

type fileVariable struct {
	Key *string `json:"key,omitempty"`
	// Value is raw: a null value differs from a missing one.
	Value     json.RawMessage `json:"value,omitempty"`
	Origin    *string         `json:"origin,omitempty"`
	Protected *bool           `json:"protected,omitempty"`
	Scope     *string         `json:"environment_scope,omitempty"`
	Raw       bool            `json:"raw,omitempty"`
	Masked    bool            `json:"masked,omitempty"`
	File      bool            `json:"file,omitempty"`
}

// sources are the pipeline sources that are simulated; diffless are those
// GitLab creates without a previous commit (`before`), so that
// Ci::Pipeline#changed_paths is nil: only a push to a branch and a merge request
// have changes.
var (
	sources  = []string{"push", "web", "trigger", "schedule", "api", "pipeline", "merge_request_event"}
	diffless = []string{"web", "api", "trigger", "schedule", "pipeline"}
	origins  = []string{"predefined", "instance", "group", "project", "pipeline", "schedule"}
)

// Parse reads a context file into a Context with the default profile. A file
// that is not one JSON object, has another schema, holds a field the spec does
// not define or contradicts itself is an error naming the field.
func Parse(data []byte) (Context, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var f file
	if err := dec.Decode(&f); err != nil {
		return Context{}, err
	}
	// Not dec.More(), which is false before a stray } or ].
	if _, err := dec.Token(); err != io.EOF {
		return Context{}, errors.New("more than one JSON value")
	}
	if err := CheckNames(data); err != nil {
		return Context{}, err
	}
	if f.Schema == nil || *f.Schema != Schema {
		return Context{}, fmt.Errorf("field \"schema\": want %q", Schema)
	}
	c := New()
	// predefined_ci_server_variables: CI_SERVER_FQDN is the setting itself, and
	// first, so that a variable of the file wins. The default server name is a
	// guess, not a fact of the file: it sets nothing.
	if f.ServerFQDN != nil && *f.ServerFQDN != "" {
		c.fqdnGiven = true
		c.Variables = append(c.Variables, Variable{Name: "CI_SERVER_FQDN", Value: *f.ServerFQDN, Origin: "predefined"})
	}
	if f.ServerFQDN != nil {
		c.ServerFQDN = *f.ServerFQDN
	}
	if p := f.Project; p != nil {
		c.Project, c.SHA = p.FullPath, p.SHA
		c.DefaultBranch, c.KubernetesActive = optional(p.DefaultBranch), optional(p.KubernetesActive)
	}
	var notKnown []string
	if f.NotKnown != nil {
		var err error
		if notKnown, err = listOf("not_known", f.NotKnown); err != nil {
			return Context{}, err
		}
	}
	if f.Pipeline != nil {
		p, err := parsePipeline(f.Pipeline, notKnown)
		if err != nil {
			return Context{}, err
		}
		c.Pipeline = p
	}
	if err := c.parseDiffs(f); err != nil {
		return Context{}, err
	}
	if f.Files != nil {
		files, err := listOf("existing_files", f.Files)
		if err != nil {
			return Context{}, err
		}
		c.ExistingFiles = files
	}
	for i, name := range notKnown {
		given := ""
		switch p := f.Pipeline; {
		case name == NotKnownInputs && len(f.Inputs) > 0:
			given = "inputs"
		case name == NotKnownSource && p != nil && p.Source != nil:
			given = "pipeline.source"
		case name == NotKnownRef && c.Pipeline != nil && c.Pipeline.RefKnown():
			given = "pipeline.branch, pipeline.tag or pipeline.merge_request"
		case name == NotKnownInputs:
			c.InputsNotKnown = true
		case name == NotKnownScoped:
			c.ScopedNotKnown = true
		case name == NotKnownHidden:
			c.HiddenNotKnown = true
		case name != NotKnownSource && name != NotKnownRef:
			return Context{}, fmt.Errorf("field \"not_known[%d]\": want %q, %q, %q, %q or %q, got %q", i, NotKnownInputs, NotKnownScoped, NotKnownHidden, NotKnownSource, NotKnownRef, name)
		}
		if given != "" {
			return Context{}, fmt.Errorf("field \"not_known[%d]\": the file has the field %q; remove one of the two", i, given)
		}
	}
	var keys []string // of the pipeline variables, as written
	for i, v := range f.Variables {
		origin, err := c.parseVariable(i, v)
		if err != nil {
			return Context{}, err
		}
		if origin == "pipeline" {
			keys = append(keys, *v.Key)
		}
	}
	c.VariablesError = variablesError(keys)
	// config_variables concats the predefined variables, then instance, group,
	// project, pipeline and schedule ones, and the last of a key wins: origins
	// is in that order. File order holds within one origin.
	slices.SortStableFunc(c.Variables, func(a, b Variable) int {
		return slices.Index(origins, a.Origin) - slices.Index(origins, b.Origin)
	})
	if t := bytes.TrimSpace(f.Inputs); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		if t[0] != '{' {
			return Context{}, errors.New(`field "inputs": want an object`)
		}
		c.Inputs, c.File, c.InputsAt = f.Inputs, data, inputsOffset(data)
	}
	return c, nil
}

// inputsOffset is where the value of the `inputs` field starts in data,
// a file Parse decoded: encoding/json does not say where a field was.
func inputsOffset(data []byte) int {
	dec := json.NewDecoder(bytes.NewReader(data))
	_, _ = dec.Token() // {
	at := 0
	for dec.More() {
		key, _ := dec.Token()
		var v json.RawMessage
		if dec.Decode(&v) != nil {
			break
		}
		if name, _ := key.(string); name == "inputs" {
			at = int(dec.InputOffset()) - len(v)
		}
	}
	return at
}

// CheckNames refuses a field name given twice in one object, at any depth
// (encoding/json merges the two, the recorder's JSON.parse keeps the last), and
// a field name that is not written as defined: encoding/json, which has already
// refused the unknown ones, matches a name whatever its case.
func CheckNames(data []byte) error {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // a number no float64 holds is still a token
	// defined: the names of the value are the file's own, not a ref or an input.
	var walk func(at string, defined bool) error
	walk = func(at string, defined bool) error {
		open, _ := dec.Token() // the file decoded: no token is an error
		if open != json.Delim('{') && open != json.Delim('[') {
			return nil
		}
		seen := map[string]bool{}
		for i := 0; dec.More(); i++ {
			if open == json.Delim('[') {
				if err := walk(fmt.Sprintf("%s[%d]", at, i), defined); err != nil {
					return err
				}
				continue
			}
			token, _ := dec.Token()
			name, _ := token.(string)
			field := strings.TrimPrefix(at+"."+name, ".")
			if defined && strings.Trim(name, "abcdefghijklmnopqrstuvwxyz_") != "" {
				return fmt.Errorf("field %q: unknown name: every field name is in lower case", field)
			}
			if seen[name] {
				return fmt.Errorf("field %q: repeated: a field name is written once", field)
			}
			seen[name] = true
			if err := walk(field, defined && slices.Contains([]string{"project", "pipeline", "merge_request", "variables"}, name)); err != nil {
				return err
			}
		}
		_, _ = dec.Token()
		return nil
	}
	return walk("", true)
}

// listOf is the strings of the list given as field.
func listOf(field string, items *[]*string) ([]string, error) {
	out := make([]string, len(*items))
	for i, s := range *items {
		if s == nil {
			return nil, fmt.Errorf("field %q: want a string, got null", fmt.Sprintf("%s[%d]", field, i))
		}
		out[i] = *s
	}
	return out, nil
}

// optional is the fact of a field that is given or not said.
func optional[T any](v *T) Fact[T] {
	if v == nil {
		return Fact[T]{}
	}
	return Value(*v)
}

// draftTitle is MergeRequest::DRAFT_REGEX, as far as it decides `draft?`.
var draftTitle = regexp.MustCompile(`\A(?i:\[draft\]|\(draft\)|draft:)`)

func parsePipeline(f *filePipeline, notKnown []string) (*Pipeline, error) {
	source := "" // not known
	if f.Source != nil {
		source = *f.Source
	} else if !slices.Contains(notKnown, NotKnownSource) {
		return nil, errors.New(`field "pipeline.source": want a string`)
	}
	if source == "webide" {
		return nil, errors.New(`field "pipeline.source": pipelines of source "webide" are not simulated: GitLab builds a Web IDE pipeline from its own terminal configuration, not from .gitlab-ci.yml`)
	}
	if f.Source != nil && !slices.Contains(sources, source) {
		return nil, fmt.Errorf("field \"pipeline.source\": pipelines of source %q are not simulated (simulated: %s)", source, strings.Join(sources, ", "))
	}
	p := &Pipeline{Source: source, RefProtected: optional(f.RefProtected)}
	var refs []string
	for _, r := range []struct {
		name string
		set  bool
	}{{"pipeline.branch", f.Branch != nil}, {"pipeline.tag", f.Tag != nil}, {"pipeline.merge_request", f.MergeRequest != nil}} {
		if r.set {
			refs = append(refs, r.name)
		}
	}
	if len(refs) == 0 && slices.Contains(notKnown, NotKnownRef) {
		return p, nil
	}
	if len(refs) != 1 {
		got := "none"
		if len(refs) > 1 {
			got = strings.Join(refs, " and ")
		}
		return nil, fmt.Errorf("field \"pipeline\": want exactly one of pipeline.branch, pipeline.tag and pipeline.merge_request, got %s", got)
	}
	if (f.MergeRequest != nil) != (p.Source == "merge_request_event") {
		return nil, errors.New(`field "pipeline.merge_request": it is given exactly when pipeline.source is "merge_request_event"`)
	}
	switch {
	case f.Branch != nil:
		p.Branch = *f.Branch
	case f.Tag != nil:
		p.Tag = *f.Tag
	default:
		m := f.MergeRequest
		if m.IID == nil || m.SourceBranch == nil || *m.SourceBranch == "" || m.TargetBranch == nil || *m.TargetBranch == "" {
			return nil, errors.New(`field "pipeline.merge_request": want iid, source_branch and target_branch`)
		}
		if m.EventType != nil && *m.EventType != "detached" && *m.EventType != "merged_result" {
			return nil, errors.New(`field "pipeline.merge_request.event_type": want "detached" or "merged_result"`)
		}
		if m.Title != nil && m.Draft != nil && *m.Draft != draftTitle.MatchString(*m.Title) {
			return nil, fmt.Errorf("field \"pipeline.merge_request.draft\": GitLab reads it from the title, which says %t", !*m.Draft)
		}
		p.MergeRequest = &MergeRequest{IID: *m.IID, SourceBranch: *m.SourceBranch, TargetBranch: *m.TargetBranch,
			EventType: optional(m.EventType), Title: optional(m.Title), Draft: optional(m.Draft)}
		if m.Labels != nil {
			labels, err := listOf("pipeline.merge_request.labels", m.Labels)
			if err != nil {
				return nil, err
			}
			p.MergeRequest.Labels = Value(labels)
		}
		return p, nil
	}
	if p.Branch == "" && p.Tag == "" {
		return nil, fmt.Errorf("field %q: want a non-empty string", refs[0])
	}
	return p, nil
}

// parseDiffs reads changed_paths and diffs: with a pipeline, an absent
// changed_paths is "no diff" only where GitLab creates the pipeline without a
// previous commit.
func (c *Context) parseDiffs(f file) error {
	diffless := c.Pipeline != nil && (c.Pipeline.Tag != "" || slices.Contains(diffless, c.Pipeline.Source))
	if len(f.ChangedPaths) == 0 {
		if c.Pipeline != nil && !diffless {
			c.ChangedPaths = Fact[[]string]{}
		}
	} else {
		var paths *[]*string
		if err := json.Unmarshal(f.ChangedPaths, &paths); err != nil {
			return errors.New(`field "changed_paths": want an array of strings or null`)
		}
		if paths != nil {
			if diffless {
				return fmt.Errorf("field \"changed_paths\": a pipeline of source %q for this ref has no diff; leave it out or give null", c.Pipeline.Source)
			}
			list, err := listOf("changed_paths", paths)
			if err != nil {
				return err
			}
			c.ChangedPaths = Value(list)
		} else if c.Pipeline != nil && c.Pipeline.MergeRequest != nil {
			return errors.New(`field "changed_paths": a merge request always has a diff; give its files, or leave it out`)
		}
	}
	must := c.resolvingRefs()
	for _, ref := range slices.Sorted(maps.Keys(f.Diffs)) {
		paths := f.Diffs[ref]
		if c.Diffs == nil {
			c.Diffs = map[string]Fact[[]string]{}
		}
		if paths == nil {
			if what, ok := must[ref]; ok {
				return fmt.Errorf("field \"diffs.%s\": %s; give its changed files", ref, what)
			}
			c.Diffs[ref] = None[[]string]()
			continue
		}
		list, err := listOf("diffs."+ref, paths)
		if err != nil {
			return err
		}
		c.Diffs[ref] = Value(list)
	}
	return nil
}

// resolvingRefs maps each name of a ref that diffs cannot say is gone to why.
// GitLab creates no pipeline for a ref that does not resolve (Validate::Repository).
// No branch is assumed to be the default one: without project.default_branch only HEAD is it.
func (c *Context) resolvingRefs() map[string]string {
	must := map[string]string{}
	add := func(why string, refs ...string) {
		for _, ref := range refs {
			must[ref] = why
		}
	}
	if p := c.Pipeline; p != nil {
		const own = "the pipeline's own ref always resolves"
		if p.Branch != "" {
			add(own, p.Branch, "refs/heads/"+p.Branch)
		}
		if p.Tag != "" {
			add(own, p.Tag, "refs/tags/"+p.Tag)
		}
		if m := p.MergeRequest; m != nil {
			add(own, fmt.Sprintf("refs/merge-requests/%d/head", m.IID))
		}
	}
	const def = "the default branch always resolves"
	add(def, "HEAD")
	if b, s := c.DefaultBranch.Get(); s == Given {
		add(def, b, "refs/heads/"+b)
	}
	return must
}

// parseVariable adds an entry and returns its origin, "" when it only says that
// the variable is not set.
func (c *Context) parseVariable(i int, v fileVariable) (string, error) {
	var value *string
	if v.Key != nil && reflect.DeepEqual(v, fileVariable{Key: v.Key}) {
		c.unknown = append(c.unknown, *v.Key)
		return "", nil
	}
	if v.Key == nil || len(v.Value) == 0 || json.Unmarshal(v.Value, &value) != nil {
		return "", fmt.Errorf("field \"variables[%d]\": want a string key and value (or only a key: the value is then not known)", i)
	}
	key := *v.Key
	at := fmt.Sprintf("field \"variables[%d]\": %s", i, key)
	origin := "project"
	switch {
	case IsPredefined(key):
		origin = "predefined"
	case c.maybeGenerated(key):
		origin = "pipeline"
	}
	if v.Origin != nil {
		if origin = *v.Origin; !slices.Contains(origins, origin) {
			return "", fmt.Errorf("%s: origin: want one of %s", at, strings.Join(origins, ", "))
		}
		if origin == "predefined" && !IsPredefined(key) {
			return "", fmt.Errorf("%s: origin predefined: it is not a predefined variable", at)
		}
	}
	if p := c.Pipeline; p != nil && p.Source != "" && (origin == "schedule" && p.Source != "schedule" || origin == "pipeline" && p.Source == "schedule") {
		return "", fmt.Errorf("%s: origin: a pipeline of source %q has no %s variables", at, p.Source, origin)
	}
	if v.Protected != nil && origin != "instance" && origin != "group" && origin != "project" {
		return "", fmt.Errorf("%s: protected is not accepted for the origin %s", at, origin)
	}
	if v.Scope != nil && origin != "group" && origin != "project" {
		return "", fmt.Errorf("%s: environment_scope is not accepted for the origin %s", at, origin)
	}
	if value == nil && origin != "predefined" {
		if origin != "pipeline" || !c.maybeGenerated(key) {
			return "", fmt.Errorf("%s: only a predefined variable may have the value null", at)
		}
		if c.Pipeline.Source == "trigger" && key == generated[0] {
			return "", fmt.Errorf("%s contradicts the field \"pipeline.source\": the trigger API sets it", at)
		}
	}
	if origin == "predefined" && (key == "CI_PIPELINE_NAME" || key == "CI_PIPELINE_CREATED_AT") {
		return "", nil // the pipeline will have it, but nothing the tool evaluates reads it yet
	}
	if origin == "predefined" {
		if want, from := c.Derived(key); want.state != Unknown {
			if (want.state == Given) != (value != nil) || value != nil && *value != want.value {
				return "", fmt.Errorf("%s contradicts the field %q", at, from)
			}
		} else if v.Origin == nil && value != nil {
			c.unsettled = append(c.unsettled, key)
		}
	}
	if value == nil {
		// Within one origin the later entry wins.
		c.Variables = slices.DeleteFunc(c.Variables, func(x Variable) bool { return x.Name == key && x.Origin == "predefined" })
		if c.nulls == nil {
			c.nulls = map[string]bool{}
		}
		c.nulls[key] = true
		return "", nil
	}
	accepts, want := maskable, "from A-Z a-z 0-9 _ + = / @ : . ~ - (any but spaces with raw: true)"
	if v.Raw {
		accepts, want = maskableRaw, "that are not spaces, for a raw variable"
	}
	if v.Masked && !accepts.MatchString(*value) {
		return "", fmt.Errorf("field \"variables[%d]\": the value of %s cannot be masked: GitLab masks only a value of at least 8 characters %s", i, key, want)
	}
	if origin == "pipeline" {
		key = strings.Trim(key, rubySpace) // Ci::PipelineVariableItem#key=
	}
	out := Variable{Name: key, Value: *value, Masked: v.Masked, File: v.File, Origin: origin, Raw: v.Raw}
	if v.Protected != nil {
		out.Protected = *v.Protected
	}
	if v.Scope != nil {
		out.Scope = *v.Scope
	}
	c.Variables = append(c.Variables, out)
	return origin, nil
}
