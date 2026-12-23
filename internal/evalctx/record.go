// Upstream: app/models/ci/build.rb
// Upstream: app/models/ci/runner.rb
// Upstream: app/models/commit.rb
// Upstream: lib/gitlab/ci/variables/builder.rb

package evalctx

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// secret are the credentials of a job. Record writes neither their names nor a
// value that holds one of theirs. The first group is Ci::Build's (its
// persisted and dependency proxy variables, and the JWTs of older versions),
// the second the runner's, the third Table's.
var secret = strings.Fields(`
	CI_JOB_TOKEN CI_REGISTRY_PASSWORD CI_REPOSITORY_URL CI_DEPLOY_PASSWORD CI_DEPENDENCY_PROXY_PASSWORD
	CI_JOB_JWT CI_JOB_JWT_V1 CI_JOB_JWT_V2
	CI_RUNNER_SHORT_TOKEN
	CI_TRIGGER_SHORT_TOKEN KUBE_TOKEN KUBE_CA_PEM KUBE_CA_PEM_FILE KUBECONFIG`)

// jobOnly are the other variables a job has once it exists (Ci::Build and
// Ci::Runner), or that the runner adds: rules see none of them, but a variable
// of the project with that name (Context.Hidden). A name the runner adds that is
// missing here is recorded by its key.
var jobOnly = strings.Fields(`
	CI_PIPELINE_ID CI_PIPELINE_URL CI_JOB_ID CI_JOB_URL CI_JOB_STARTED_AT CI_JOB_STARTED_AT_SLUG CI_JOB_RETRY_COUNT
	CI_REGISTRY_USER CI_DEPLOY_USER CI_DEPENDENCY_PROXY_USER CI_ENVIRONMENT_ID CI_ENVIRONMENT_SLUG CI_PAGES_URL
	CI_RUNNER_ID CI_RUNNER_DESCRIPTION CI_RUNNER_TAGS
	CI_RUNNER_VERSION CI_RUNNER_REVISION CI_RUNNER_EXECUTABLE_ARCH CI_SERVER CI_PROJECT_DIR CI_BUILDS_DIR
	CI_CONCURRENT_ID CI_CONCURRENT_PROJECT_ID CI_JOB_IMAGE CI_JOB_STATUS CI_JOB_TIMEOUT CI_SHARED_ENVIRONMENT
	CI_DISPOSABLE_ENVIRONMENT CI_SERVER_TLS_CA_FILE GITLAB_ENV`)

// everyJob are the names of Table that every job has, with a value that is its
// own or, for rules, not there yet.
var everyJob = strings.Fields(`CI_JOB_NAME CI_JOB_NAME_SLUG CI_JOB_GROUP_NAME CI_JOB_STAGE CI_JOB_TAGS
	CI_TRACEPARENT CI_TRACESTATE CI_NODE_TOTAL`)

// nullable are the predefined variables whose value can be null in GitLab: the
// runner writes "" for it, and `== null` is not `== ""`.
var nullable = strings.Fields(`CI_PROJECT_DESCRIPTION CI_PROJECT_CLASSIFICATION_LABEL CI_PIPELINE_SCHEDULE_DESCRIPTION
	CI_MERGE_REQUEST_DESCRIPTION CI_MERGE_REQUEST_DIFF_BASE_SHA`)

// written are the predefined variables that hold a text people write. GitLab
// marks none of them raw, and expands a `$NAME` in most; the runner does in all
// (lib/gitlab/ci/variables/collection.rb:187-198). So one can hold any variable's
// value, and nothing in it tells that it is not the text that rules read, where a
// `$NAME` is kept (Recording.inGit). The format of a project's title takes neither
// `$` nor `%` (lib/gitlab/regex.rb:14).
var written = strings.Fields(`CI_PROJECT_TITLE CI_PROJECT_DESCRIPTION CI_PROJECT_TOPICS CI_PROJECT_CLASSIFICATION_LABEL CI_PIPELINE_SCHEDULE_DESCRIPTION
	CI_COMMIT_MESSAGE CI_COMMIT_TITLE CI_COMMIT_DESCRIPTION CI_COMMIT_AUTHOR CI_COMMIT_TAG_MESSAGE
	CI_MERGE_REQUEST_TITLE CI_MERGE_REQUEST_DESCRIPTION CI_MERGE_REQUEST_MILESTONE CI_MERGE_REQUEST_LABELS GITLAB_USER_NAME`)

// fromFields are the variables whose values Record puts in the file's fields.
var fromFields = strings.Fields(`CI_SERVER_FQDN CI_PROJECT_PATH CI_COMMIT_SHA CI_DEFAULT_BRANCH CI_COMMIT_BRANCH CI_COMMIT_TAG
	CI_PIPELINE_SOURCE CI_MERGE_REQUEST_SOURCE_BRANCH_NAME CI_MERGE_REQUEST_TARGET_BRANCH_NAME`)

// late are the predefined variables GitLab sets once the pipeline exists. A
// job has them, rules do not, unless the project has a variable of that name.
var late = []string{"CI_PIPELINE_NAME", "CI_PIPELINE_CREATED_AT"}

// recordable reports whether Record writes the value of a predefined variable:
// GitLab has set it when it creates the pipeline, for every job alike.
func recordable(name string) bool {
	return !slices.Contains(secret, name) && (configNames[name] || strings.HasPrefix(name, "GITLAB_USER_") && jobNames[name])
}

// Recording is what Record does not find in a job's environment.
type Recording struct {
	// Values and Masked are the variables to record with their values, the
	// second marked masked.
	Values, Masked []string
	// ChangedPaths is the pipeline's diff; Unknown leaves it out.
	ChangedPaths Fact[[]string]
	// Commit and Tag are the git objects of the pipeline's commit and of its tag,
	// as `git cat-file -p` prints them; "" when the clone does not have them.
	Commit, Tag string
	// Head is the commit the clone has checked out, which the runner does not take
	// from a variable; "" without a clone.
	Head string
}

// inGit reports whether value, which a job has for name, is certain to be the text
// GitLab has: the git object holds it, but for spaces around it, and no `$` and no
// `%`. There is then no reference to replace, and no variable of the project.
// shortcut: a message GitLab truncates (100,000 bytes) is not recognised, so
// recorded by key; compare its start once a real one needs it.
func (r Recording) inGit(name, value string) bool {
	text := r.Commit
	if name == "CI_COMMIT_TAG_MESSAGE" {
		text = r.Tag
	}
	if text == "" || !utf8.ValidString(text) || strings.ContainsAny(text, "$%") {
		return false
	}
	header, message, _ := strings.Cut(text, "\n\n")
	message = strings.TrimSpace(message)
	title, rest, _ := strings.Cut(message, "\n")
	value = strings.TrimSpace(value)
	switch name { // app/models/commit.rb:244-268
	case "CI_COMMIT_MESSAGE":
		return value == message
	case "CI_COMMIT_TITLE":
		return value == strings.TrimSpace(title)
	case "CI_COMMIT_DESCRIPTION":
		if utf8.RuneCountInString(title) >= 100 {
			rest = message
		}
		return value == strings.TrimSpace(rest)
	case "CI_COMMIT_AUTHOR":
		_, author, _ := strings.Cut("\n"+header, "\nauthor ")
		author, _, _ = strings.Cut(author, "\n")
		return value == author[:strings.LastIndexByte(author, '>')+1]
	case "CI_COMMIT_TAG_MESSAGE":
		message, _, _ = strings.Cut(message, "-----BEGIN ") // the signature, which GitLab strips
		return value == strings.TrimSpace(message)
	}
	return false
}

// contradicted are the variables of each pair in which GitLab makes the first from
// the second, and the job has another value: either can be the project's.
func contradicted(env map[string]string) map[string]string {
	server, path, version := env["CI_SERVER_URL"], env["CI_PROJECT_PATH"], strings.FieldsFunc(env["CI_SERVER_VERSION"], func(r rune) bool { return r == '.' || r == '-' })
	version = append(version, "", "", "")
	scheme, _, _ := strings.Cut(server, "://")
	out := map[string]string{}
	for _, w := range [][3]string{
		{"CI_SERVER_URL", "CI_SERVER_FQDN", scheme + "://" + env["CI_SERVER_FQDN"]},
		{"CI_SERVER_PROTOCOL", "CI_SERVER_URL", scheme},
		{"CI_API_V4_URL", "CI_SERVER_URL", server + "/api/v4"},
		{"CI_API_GRAPHQL_URL", "CI_SERVER_URL", server + "/api/graphql"},
		{"CI_PROJECT_URL", "CI_SERVER_URL", server + "/" + path},
		{"CI_MERGE_REQUEST_PROJECT_URL", "CI_MERGE_REQUEST_PROJECT_PATH", server + "/" + env["CI_MERGE_REQUEST_PROJECT_PATH"]},
		{"CI_MERGE_REQUEST_SOURCE_PROJECT_URL", "CI_MERGE_REQUEST_SOURCE_PROJECT_PATH", server + "/" + env["CI_MERGE_REQUEST_SOURCE_PROJECT_PATH"]},
		{"CI_REGISTRY_IMAGE", "CI_REGISTRY", env["CI_REGISTRY"] + "/" + strings.ToLower(path)},
		{"CI_SERVER_VERSION_MAJOR", "CI_SERVER_VERSION", version[0]},
		{"CI_SERVER_VERSION_MINOR", "CI_SERVER_VERSION", version[1]},
		{"CI_SERVER_VERSION_PATCH", "CI_SERVER_VERSION", version[2]},
	} {
		if v, set := env[w[0]]; set && env[w[1]] != "" && v != w[2] {
			for _, name := range w[:2] {
				if out[name] == "" {
					out[name] = w[0] + " and " + w[1]
				}
			}
		}
	}
	return out
}

// disagreements are the fields of the context file, or the names of `not_known`,
// whose sources in the job do not say the same, and the names of these sources.
// The variables of the instance, the group, the project, the pipeline and the
// schedule come after the predefined ones (builder.rb:44-57), and the last of a
// name wins: any source can be one of them, and nothing tells which.
func disagreements(env map[string]string, opts Recording) map[string]string {
	out := map[string]string{}
	doubt := func(field string, names ...string) {
		if out[field] == "" {
			out[field] = strings.Join(names, " and ")
		}
	}
	// agree compares a witness that the job has with what name makes it.
	agree := func(field, name, witness, want string) {
		if v, set := env[witness]; set && v != want {
			doubt(field, name, witness)
		}
	}

	source, mr := env["CI_PIPELINE_SOURCE"], "CI_MERGE_REQUEST_IID"
	for _, w := range []struct{ name, source string }{
		{mr, "merge_request_event"}, {"CI_PIPELINE_SCHEDULE_DESCRIPTION", "schedule"}, {"CI_PIPELINE_TRIGGERED", "trigger"},
	} {
		if _, set := env[w.name]; set != (source == w.source) {
			doubt(NotKnownSource, "CI_PIPELINE_SOURCE", w.name)
			if w.name == mr {
				doubt(NotKnownRef, "CI_PIPELINE_SOURCE", mr)
			}
		}
	}
	if _, set := env["CI_UPSTREAM_PIPELINE_ID"]; set && source != "pipeline" { // a request with a job token has none
		doubt(NotKnownSource, "CI_PIPELINE_SOURCE", "CI_UPSTREAM_PIPELINE_ID")
	}
	if strings.Trim(env["CI_COMMIT_BEFORE_SHA"], "0") != "" && source != "push" && source != "merge_request_event" {
		doubt(NotKnownSource, "CI_PIPELINE_SOURCE", "CI_COMMIT_BEFORE_SHA")
	}

	name := "CI_COMMIT_BRANCH"
	switch {
	case source == "merge_request_event":
		name = "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME"
		agree(NotKnownRef, mr, "CI_MERGE_REQUEST_REF_PATH", "refs/merge-requests/"+env[mr]+"/head")
		if _, err := strconv.Atoi(env[mr]); err != nil || env["CI_MERGE_REQUEST_TARGET_BRANCH_NAME"] == "" {
			doubt(NotKnownRef, mr, "CI_MERGE_REQUEST_TARGET_BRANCH_NAME")
		}
	case env["CI_COMMIT_TAG"] != "":
		if name = "CI_COMMIT_TAG"; env["CI_COMMIT_BRANCH"] != "" {
			doubt(NotKnownRef, "CI_COMMIT_BRANCH", name)
		}
	}
	if env[name] == "" {
		doubt(NotKnownRef, name, "CI_COMMIT_REF_NAME")
	}
	agree(NotKnownRef, name, "CI_COMMIT_REF_NAME", env[name])
	agree(NotKnownRef, name, "CI_COMMIT_REF_SLUG", Slugify(env[name]))

	if v := env["CI_SERVER_FQDN"]; v != "" {
		if _, at, set := strings.Cut(env["CI_SERVER_URL"], "://"); set && at != v {
			doubt("server_fqdn", "CI_SERVER_FQDN", "CI_SERVER_URL")
		}
	}
	if v := env["CI_PROJECT_PATH"]; v != "" {
		agree("project.full_path", "CI_PROJECT_PATH", "CI_PROJECT_PATH_SLUG", Slugify(v))
		if url, set := env["CI_PROJECT_URL"]; set && !strings.HasSuffix(url, "/"+v) {
			doubt("project.full_path", "CI_PROJECT_PATH", "CI_PROJECT_URL")
		}
	}
	if v := env["CI_COMMIT_SHA"]; v != "" {
		agree("project.sha", "CI_COMMIT_SHA", "CI_COMMIT_SHORT_SHA", v[:min(8, len(v))])
		if opts.Head != "" && opts.Head != opts.Commit {
			doubt("project.sha", "CI_COMMIT_SHA", "the commit checked out")
		}
	}
	if v := env["CI_DEFAULT_BRANCH"]; v != "" {
		agree("project.default_branch", "CI_DEFAULT_BRANCH", "CI_DEFAULT_BRANCH_SLUG", Slugify(v))
		if env["CI_COMMIT_DEFAULT_BRANCH_BASE_SHA"] != "" && env["CI_COMMIT_BRANCH"] == v { // set only off the default branch
			doubt("project.default_branch", "CI_DEFAULT_BRANCH", "CI_COMMIT_DEFAULT_BRANCH_BASE_SHA")
		}
	}
	// GitLab gives these no other value.
	if v, set := env["CI_KUBERNETES_ACTIVE"]; set && v != "true" {
		doubt("project.kubernetes_active", "CI_KUBERNETES_ACTIVE", "the value GitLab gives it")
	}
	if v, set := env["CI_COMMIT_REF_PROTECTED"]; set && v != "true" && v != "false" {
		doubt("pipeline.ref_protected", "CI_COMMIT_REF_PROTECTED", "the values GitLab gives it")
	}
	return out
}

// Record is the context file of the pipeline of a job whose environment is env,
// and what it left out, by name. An error or a note holds no value of a
// variable but CI_PIPELINE_SOURCE's.
func Record(env map[string]string, opts Recording) (data []byte, notes []string, err error) {
	if env["GITLAB_CI"] != "true" || env["CI_JOB_ID"] == "" || env["CI_PIPELINE_SOURCE"] == "" {
		return nil, nil, errors.New("this is not the environment of a GitLab CI job: want GITLAB_CI, CI_JOB_ID and CI_PIPELINE_SOURCE")
	}
	if env["CI_ENVIRONMENT_NAME"] != "" {
		return nil, nil, errors.New("this job has an environment, whose variables other jobs do not see: record in a job without one")
	}
	asked := slices.Concat(opts.Values, opts.Masked)
	var byName []string // the variables recorded without their values
	for _, name := range slices.Sorted(maps.Keys(env)) {
		if !IsPredefined(name) && !slices.Contains(secret, name) && !slices.Contains(jobOnly, name) && !slices.Contains(asked, name) {
			byName = append(byName, name)
		}
	}
	// holds names a variable of names whose value is in v. GitLab masks no value
	// under 8 characters, and such a short one is in many texts by chance.
	holds := func(v string, names []string) string {
		for _, name := range names {
			if s := strings.TrimSpace(env[name]); len(s) >= 8 && strings.Contains(v, s) {
				return name
			}
		}
		return ""
	}

	source, str := env["CI_PIPELINE_SOURCE"], func(name string) *string {
		if v := env[name]; v != "" {
			return &v
		}
		return nil
	}
	schema, active := Schema, env["CI_KUBERNETES_ACTIVE"] == "true"
	f := file{
		Schema: &schema, ServerFQDN: str("CI_SERVER_FQDN"),
		Project: &fileProject{
			FullPath: env["CI_PROJECT_PATH"], SHA: env["CI_COMMIT_SHA"],
			DefaultBranch: str("CI_DEFAULT_BRANCH"), KubernetesActive: &active,
		},
		Pipeline: &filePipeline{Source: &source},
		NotKnown: &[]*string{new(NotKnownInputs), new(NotKnownScoped), new(NotKnownHidden)},
	}
	if v, set := env["CI_COMMIT_REF_PROTECTED"]; set {
		f.Pipeline.RefProtected = new(v == "true")
	}
	if source == "merge_request_event" {
		m := &fileMergeRequest{SourceBranch: str("CI_MERGE_REQUEST_SOURCE_BRANCH_NAME"), TargetBranch: str("CI_MERGE_REQUEST_TARGET_BRANCH_NAME")}
		if iid, err := strconv.Atoi(env["CI_MERGE_REQUEST_IID"]); err == nil {
			m.IID = &iid
		}
		f.Pipeline.MergeRequest = m
	} else if f.Pipeline.Tag = str("CI_COMMIT_TAG"); f.Pipeline.Tag == nil {
		f.Pipeline.Branch = str("CI_COMMIT_BRANCH")
	}
	doubts := map[string]string{}
	if slices.Contains(sources, source) { // Parse refuses any other
		doubts = disagreements(env, opts)
	}
	doubtful := slices.Sorted(maps.Keys(doubts))
	for _, field := range doubtful {
		switch field {
		case NotKnownSource:
			f.Pipeline.Source, opts.ChangedPaths = nil, Fact[[]string]{}
			*f.NotKnown = append(*f.NotKnown, new(NotKnownSource))
		case NotKnownRef:
			f.Pipeline.Branch, f.Pipeline.Tag, f.Pipeline.MergeRequest = nil, nil, nil
			opts.Tag, opts.ChangedPaths = "", Fact[[]string]{}
			*f.NotKnown = append(*f.NotKnown, new(NotKnownRef))
		case "pipeline.ref_protected":
			f.Pipeline.RefProtected = nil
		case "server_fqdn":
			f.ServerFQDN = nil
		case "project.full_path":
			f.Project.FullPath = ""
		case "project.sha":
			f.Project.SHA, opts.Commit, opts.ChangedPaths = "", "", Fact[[]string]{}
		case "project.default_branch":
			f.Project.DefaultBranch = nil
		case "project.kubernetes_active":
			f.Project.KubernetesActive = nil
		}
	}
	switch paths, state := opts.ChangedPaths.Get(); state {
	case Absent:
		f.ChangedPaths = json.RawMessage("null")
	case Given:
		if f.ChangedPaths, err = json.Marshal(append([]string{}, paths...)); err != nil {
			return nil, nil, err
		}
	}
	fields, err := json.Marshal(f)
	if err != nil {
		return nil, nil, err
	}
	paths, _ := opts.ChangedPaths.Get()
	for _, name := range fromFields {
		paths = append(slices.Clip(paths), env[name])
	}
	if name := holds(strings.Join(paths, "\n"), secret); name != "" {
		return nil, nil, fmt.Errorf("a path, a branch or a tag of this pipeline holds the value of %s: nothing is recorded", name)
	}
	c, err := Parse(fields)
	if err != nil {
		return nil, nil, fmt.Errorf("this pipeline cannot be recorded: %w", err)
	}

	// certain: the clone or the user says that a predefined variable is GitLab's.
	add := func(name string, value *string, masked, certain bool) {
		v := fileVariable{Key: &name, Value: json.RawMessage("null"), Masked: masked}
		if certain && IsPredefined(name) {
			v.Origin = new("predefined")
		}
		if value != nil {
			v.Value, _ = json.Marshal(*value) // a string
			// The runner has expanded the value; GitLab makes a predefined one what it is.
			v.Raw = !IsPredefined(name) && (masked || strings.ContainsAny(*value, "$%"))
		}
		f.Variables = append(f.Variables, v)
	}
	unvalued := func(name string) { f.Variables = append(f.Variables, fileVariable{Key: &name}) }
	note := func(format string, args ...any) { notes = append(notes, fmt.Sprintf(format, args...)) }
	for _, field := range doubtful {
		note("%s is not known: %s do not agree; a variable of the project may have the name of one, or a branch or a tag may hold a $NAME: "+
			"give the field by hand, and the project's variable with its \"origin\"", field, doubts[field])
	}
	var texts []string // of written, recorded without their values
	pairs := contradicted(env)
	for _, r := range Table {
		name := r.Name
		value, set := env[name]
		if slices.Contains(asked, name) {
			continue
		}
		if !recordable(name) {
			// Not every job has these: this one, or a variable of the project.
			if set && !slices.Contains(secret, name) && !slices.Contains(everyJob, name) && (name != "CI_PIPELINE_TRIGGERED" || source != "trigger" || value != "true" || doubts[NotKnownSource] != "") {
				unvalued(name)
				note("%s is recorded without its value: a job cannot tell a variable of the project from its own; if the project has none, remove the entry", name)
			}
			continue
		}
		derived, field := c.Derived(name)
		want, state := derived.Get()
		inside := holds(value, secret)
		if inside == "" && slices.Contains(written, name) {
			inside = holds(value, byName)
		}
		switch {
		case set && doubts[field] != "": // a note names the field
			unvalued(name)
		case set && slices.Contains(late, name):
			unvalued(name)
			note("%s is recorded without its value: a job cannot tell a variable of the project from GitLab's own, which rules do not see; if the project has none, remove the entry", name)
		case inside != "" && state == Unknown:
			note("%s is left out: it holds the value of %s", name, inside)
		case state == Given && set && value == want, state == Absent && !set:
			// the fields say it
		case state != Unknown:
			unvalued(name)
			note("%s is recorded without its value, which is not the one GitLab gives it: a variable of the project may have the same name", name)
		case !set && r.Job: // no user: nothing says so for certain
		case !set:
			add(name, nil, false, false)
		case name == "GITLAB_USER_EMAIL":
			note("GITLAB_USER_EMAIL is left out: it is a person's address; --value GITLAB_USER_EMAIL records it")
		case value == "" && slices.Contains(nullable, name):
			note("%s is left out: it is empty, and a job cannot tell an empty value from none", name)
		case opts.inGit(name, value):
			add(name, &value, false, true)
		case slices.Contains(written, name) && name != "CI_PROJECT_TITLE":
			unvalued(name)
			texts = append(texts, name)
		case pairs[name] != "":
			unvalued(name)
			note("%s is recorded without its value: %s do not agree; a variable of the project may have the name of one", name, pairs[name])
		default:
			add(name, &value, false, false)
		}
	}
	if doubts[NotKnownSource] != "" || slices.Contains(sourcesOfTriggerAPI, source) {
		for _, name := range generated {
			if _, set := env[name]; !set && (source != "trigger" || name != generated[0] || doubts[NotKnownSource] != "") {
				add(name, nil, false, false)
			}
		}
	}
	for i, name := range asked {
		value, set := env[name]
		inside := holds(value, secret)
		switch {
		case slices.Contains(asked[:i], name):
			return nil, nil, fmt.Errorf("%s is asked for twice", name)
		case slices.Contains(secret, name):
			return nil, nil, fmt.Errorf("%s is a credential, which is never recorded", name)
		case slices.Contains(jobOnly, name) || IsPredefined(name) && !recordable(name):
			return nil, nil, fmt.Errorf("%s is a variable of the job, which cannot tell a variable of the project from it: add the project's by hand, with its \"origin\"", name)
		case !set:
			return nil, nil, fmt.Errorf("%s is not set in this job", name)
		case slices.Contains(late, name):
			return nil, nil, fmt.Errorf("%s: a job cannot tell a variable of the project from GitLab's own, which rules do not see: add the project's by hand, with its \"origin\"", name)
		case inside != "":
			return nil, nil, fmt.Errorf("the value of %s holds the one of %s, which is never recorded", name, inside)
		case strings.HasSuffix(value, ".tmp/"+name): // where the runner writes it
			return nil, nil, fmt.Errorf("%s is a file variable: the job has the path of the file, and GitLab evaluates rules with its content", name)
		}
		if inside := holds(value, byName); inside != "" { // the runner expanded it
			return nil, nil, fmt.Errorf("the value of %s holds the one of %s, which is not asked for: ask for both, or for neither", name, inside)
		}
		add(name, &value, i >= len(opts.Values), true)
	}
	for _, name := range byName {
		unvalued(name)
	}
	note("a job does not see the pipeline's inputs: add them as \"inputs\" if there are any, then remove %q from \"not_known\"; until then a configuration that declares inputs is undecided", NotKnownInputs)
	note("a job does not see the variables scoped to an environment: add them if there are any, then remove %q from \"not_known\"; until then the rules of a job with an environment that read a variable are undecided", NotKnownScoped)
	note("a job cannot tell a variable of the project that has the name of one GitLab or the runner sets, such as CI_PROJECT_ID or CI_JOB_NAME: add it with its \"origin\" if there is one, then remove %q from \"not_known\"; until then a rule that reads such a name is undecided, unless a field of the file gives it (--value NAME says that one is GitLab's)", NotKnownHidden)
	if len(texts) > 0 {
		note("recorded without their values, in which a $NAME that rules read as it is may have been replaced, or that a variable of the project may have replaced (--value NAME records one that you know holds none): %s", strings.Join(texts, ", "))
	}
	if len(byName) > 0 {
		note("recorded without their values (--value NAME records one): %s", strings.Join(byName, ", "))
	}
	if data, err = json.MarshalIndent(f, "", "  "); err != nil {
		return nil, nil, err
	}
	data = append(data, '\n')
	if _, err := Parse(data); err != nil {
		return nil, nil, fmt.Errorf("this pipeline cannot be recorded: %w", err)
	}
	return data, notes, nil
}
