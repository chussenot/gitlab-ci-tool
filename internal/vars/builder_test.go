package vars

import (
	"slices"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// push is the context of a push of main, with more fields of the context file
// (`,"variables":[...]`, or a whole "pipeline" after "nopipeline").
func push(t *testing.T, more string) evalctx.Context {
	t.Helper()
	return context(t, `"pipeline":{"source":"push","branch":"main"}`+more)
}

func context(t *testing.T, fields string) evalctx.Context {
	t.Helper()
	c, err := evalctx.Parse([]byte(`{"schema":"` + evalctx.Schema + `",` + fields + `}`))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// read is "state value" of name in c.
func read(c Collection, name string) string {
	r := c.Read(name)
	if r.State == prov.VarDefined {
		return "=" + r.Value
	}
	return r.State.String()
}

func check(t *testing.T, label string, c Collection, want map[string]string) {
	t.Helper()
	for name, w := range want {
		if got := read(c, name); got != w {
			t.Errorf("%s: %s is %q, want %q", label, name, got, w)
		}
	}
}

func yaml(source string, kv ...string) []Variable {
	var out []Variable
	for i := 0; i < len(kv); i += 2 {
		out = append(out, Variable{Key: kv[i], Value: kv[i+1], Source: source})
	}
	return out
}

func TestPrecedence(t *testing.T) {
	b := Builder{Context: push(t, `,"variables":[
		{"key":"A","value":"server"},
		{"key":"B","value":"pipeline","origin":"pipeline"},
		{"key":"B","value":"group","origin":"group"},
		{"key":"C","value":"instance","origin":"instance"},
		{"key":"GITLAB_USER_LOGIN","value":"me"}]`)}
	c := b.Job(Job{Name: "j"}, yaml("job variables", "A", "job", "B", "job", "C", "job",
		"CI_COMMIT_BRANCH", "other", "GITLAB_USER_LOGIN", "yaml", "GITLAB_USER_ID", "yaml"))
	check(t, "job", c, map[string]string{
		"A": "=server", "B": "=pipeline", "C": "=instance",
		"CI_COMMIT_BRANCH": "=other", "GITLAB_USER_LOGIN": "=me",
		// The user's own variable is above the configuration's, and unknown.
		"GITLAB_USER_ID": "unknown", "NOPE": "undefined",
	})
	b = Builder{Context: context(t, `"pipeline":{"source":"schedule","branch":"main"},"variables":[
		{"key":"D","value":"schedule","origin":"schedule"},{"key":"D","value":"project"}]`)}
	check(t, "schedule", b.Job(Job{Name: "j"}, nil), map[string]string{"D": "=schedule"})
}

// The variables the trigger API adds are above every other but an entry of
// origin pipeline, in the three collections.
func TestTriggerVariables(t *testing.T) {
	yamls := yaml("global variables", "TRIGGER_PAYLOAD", "yaml")
	for _, tc := range []struct{ source, entry, include, others string }{
		{"trigger", "", "undefined", "unknown"}, // the include stage asks Context.Variable first
		{"pipeline", "", "undefined", "unknown"},
		{"trigger", `,"variables":[{"key":"TRIGGER_PAYLOAD","value":"p","origin":"project"}]`, "undefined", "unknown"},
		{"trigger", `,"variables":[{"key":"TRIGGER_PAYLOAD","value":"{}","origin":"pipeline"}]`, "={}", "={}"},
		{"pipeline", `,"variables":[{"key":"TRIGGER_PAYLOAD","value":null}]`, "undefined", "=yaml"},
		{"push", "", "undefined", "=yaml"},
	} {
		b := Builder{Context: context(t, `"pipeline":{"source":"`+tc.source+`","branch":"main"}`+tc.entry)}
		label := tc.source + tc.entry
		check(t, label+" include", b.Include(), map[string]string{"TRIGGER_PAYLOAD": tc.include})
		check(t, label+" workflow", b.Workflow(yamls), map[string]string{"TRIGGER_PAYLOAD": tc.others})
		check(t, label+" job", b.Job(Job{Name: "j"}, yamls), map[string]string{"TRIGGER_PAYLOAD": tc.others})
	}
}

// workflow:rules never see the trigger's token, job rules do
// (testdata/compat/workflow-rules/trigger).
func TestTriggerShortToken(t *testing.T) {
	for entry, job := range map[string]string{"": "unknown", `,"variables":[{"key":"CI_TRIGGER_SHORT_TOKEN","value":"abcd"}]`: "=abcd"} {
		b := Builder{Context: context(t, `"pipeline":{"source":"trigger","branch":"main"}`+entry)}
		check(t, "workflow"+entry, b.Workflow(nil), map[string]string{"CI_TRIGGER_SHORT_TOKEN": "undefined", "CI_PIPELINE_TRIGGERED": "=true"})
		check(t, "job"+entry, b.Job(Job{Name: "j"}, nil), map[string]string{"CI_TRIGGER_SHORT_TOKEN": job, "CI_PIPELINE_TRIGGERED": "=true"})
	}
}

func TestInherit(t *testing.T) {
	root := yaml("global variables", "A", "root", "B", "root", "C", "root")
	workflow := yaml("workflow rules", "B", "workflow")
	merged := Merge(root, workflow)
	job := yaml("job variables", "C", "job")
	for name, tc := range map[string]struct {
		in   Inheritance
		want map[string]string
	}{
		"true":  {Inheritance{All: true}, map[string]string{"A": "=root", "B": "=workflow", "C": "=job"}},
		"false": {Inheritance{}, map[string]string{"A": "undefined", "B": "undefined", "C": "=job"}},
		"list":  {Inheritance{Only: []string{"A"}}, map[string]string{"A": "=root", "B": "undefined", "C": "=job"}},
	} {
		check(t, name, Collection(Inherit(merged, job, tc.in)), tc.want)
	}
}

// The golden simulate-shadowed-variable is gct-dqc's; this is its record.
func TestShadowed(t *testing.T) {
	b := Builder{Context: push(t, `,"variables":[{"key":"A","value":"server"}]`), Label: "--context push.json"}
	yamls := Inherit(yaml("global variables", "A", "root"), yaml("job variables", "A", "job"), Inheritance{All: true})
	r := b.Job(Job{Name: "j"}, yamls).Read("A")
	want := []prov.VarDef{{Source: "job variables"}, {Source: "global variables"}}
	if r.Value != "server" || r.Source != "--context push.json: project" || !slices.Equal(r.Shadowed, want) {
		t.Errorf("read %+v", r)
	}
}

func TestProtectedAndScoped(t *testing.T) {
	const vars = `,"variables":[
		{"key":"P","value":"s","protected":true},
		{"key":"URL","value":"all","environment_scope":"*"},
		{"key":"URL","value":"exact","environment_scope":"prod/eu"},
		{"key":"URL","value":"glob","environment_scope":"prod/*"},
		{"key":"S","value":"s","environment_scope":"prod/*"},
		{"key":"L","value":"s","environment_scope":"prod_%*"}]`
	env := func(name string) Job { return Job{Name: "j", Environment: &Environment{Name: name}} }
	job := Job{Name: "j"}
	protected := func(v string) Builder {
		return Builder{Context: context(t, `"pipeline":{"source":"push","branch":"main"`+v+`}`+vars)}
	}
	check(t, "unprotected", protected(`,"ref_protected":false`).Job(job, nil), map[string]string{"P": "undefined"})
	check(t, "protected", protected(`,"ref_protected":true`).Job(job, nil), map[string]string{"P": "=s", "URL": "=all", "S": "undefined"})
	b := protected("")
	c := b.Job(job, nil)
	check(t, "not given", c, map[string]string{"P": "unknown"})
	if v, _ := c.Get("P"); v.Need != "pipeline.ref_protected" {
		t.Errorf("need %q", v.Need)
	}
	check(t, "exact", b.Job(env("prod/eu"), nil), map[string]string{"URL": "=exact", "S": "=s", "L": "undefined"})
	check(t, "glob", b.Job(env("prod/us"), nil), map[string]string{"URL": "=glob"})
	// The name is expanded with the job's variables; _ and % are literal.
	check(t, "expanded", b.Job(env("prod/$R"), yaml("job variables", "R", "eu")), map[string]string{"URL": "=exact", "CI_ENVIRONMENT_NAME": "=prod/eu"})
	check(t, "unknown name", b.Job(env("prod/$CI_COMMIT_MESSAGE"), nil), map[string]string{"URL": "unknown", "S": "unknown", "CI_ENVIRONMENT_NAME": "unknown"})
	check(t, "empty name", b.Job(env("$NOPE"), nil), map[string]string{"URL": "=all", "CI_ENVIRONMENT_NAME": "undefined"})
}

func TestPredefined(t *testing.T) {
	const project = `"project":{"full_path":"Group/Sub/My.App","sha":"0123456789abcdef","default_branch":"main"},`
	merge := Builder{Context: context(t, project+`"pipeline":{"source":"merge_request_event",
		"merge_request":{"iid":7,"source_branch":"feature","target_branch":"main"}}`)}
	check(t, "merge request", merge.Job(Job{Name: "test 1/2", Stage: "test", Instance: 1, Parallel: 2}, nil), map[string]string{
		"CI_COMMIT_REF_NAME": "=feature", "CI_MERGE_REQUEST_SOURCE_BRANCH_NAME": "=feature", "CI_COMMIT_BRANCH": "undefined",
		"CI_MERGE_REQUEST_IID": "=7", "CI_MERGE_REQUEST_TITLE": "unknown",
		"CI_PROJECT_PATH_SLUG": "=group-sub-my-app", "CI_PROJECT_NAMESPACE": "=Group/Sub", "CI_PROJECT_NAME": "=My.App",
		"CI_PROJECT_ROOT_NAMESPACE_SLUG": "=group", "CI_COMMIT_SHORT_SHA": "=01234567",
		"CI_JOB_NAME": "=test 1/2", "CI_JOB_GROUP_NAME": "=test", "CI_JOB_STAGE": "=test", "CI_NODE_INDEX": "=1", "CI_NODE_TOTAL": "=2",
		"CI_ENVIRONMENT_NAME": "undefined", "CI_JOB_TAGS": "undefined",
	})
	tag := Builder{Context: context(t, `"pipeline":{"source":"push","tag":"v1"}`)}
	check(t, "tag", tag.Job(Job{Name: "j"}, nil), map[string]string{
		"CI_COMMIT_TAG": "=v1", "CI_COMMIT_BRANCH": "undefined", "CI_COMMIT_SHA": "unknown", "CI_PROJECT_PATH": "unknown",
		"CI_RELEASE_NAME": "unknown", "CI_NODE_TOTAL": "=1", "CI_NODE_INDEX": "undefined", "CI": "=true",
	})
}

// The goldens simulate-undecided-*, simulate-unset-listed and
// simulate-pages-domain-given are gct-dqc's.
func TestStates(t *testing.T) {
	b := Builder{Context: push(t, `,"variables":[{"key":"CI_PAGES_DOMAIN","value":"pages.example.com"}]`)}
	c := b.Job(Job{Name: "j"}, nil)
	check(t, "job", c, map[string]string{
		"DEPLOY_ENABLED": "undefined", "CI_COMMIT_MESSAGE": "unknown", "CI_COMMIT_TAG": "undefined",
		"CI_PIPELINE_IID": "unknown", "CI_PAGES_DOMAIN": "=pages.example.com", "CI_PAGES_HOSTNAME": "unknown",
		"CI_PROJECT_REPOSITORY_LANGUAGES": "unknown",
	})
	check(t, "workflow", b.Workflow(yaml("global variables", "CI_JOB_X", "y")), map[string]string{
		"CI_PIPELINE_IID": "=", "CI_PAGES_HOSTNAME": "unknown", "CI_JOB_NAME": "undefined", "CI_JOB_X": "undefined",
		"CI_NODE_TOTAL": "=1", "GITLAB_USER_LOGIN": "unknown",
	})
	check(t, "include", b.Include(), map[string]string{
		"CI_PIPELINE_IID": "=", "CI_PAGES_DOMAIN": "=pages.example.com", "CI_COMMIT_BRANCH": "=main",
		"CI_JOB_NAME": "undefined",
	})
}

// A given iid is a job's alone: GitLab has none yet at config and workflow time.
func TestGivenIID(t *testing.T) {
	b := Builder{Context: push(t, `,"variables":[{"key":"CI_PIPELINE_IID","value":"5"},{"key":"CI_JOB_NAME","value":"x"}]`)}
	check(t, "job", b.Job(Job{Name: "j"}, nil), map[string]string{"CI_PIPELINE_IID": "=5", "CI_JOB_NAME": "=x"})
	check(t, "workflow", b.Workflow(nil), map[string]string{"CI_PIPELINE_IID": "=", "CI_JOB_NAME": "undefined"})
	check(t, "include", b.Include(), map[string]string{"CI_PIPELINE_IID": "=", "CI_JOB_NAME": "undefined"})
}

// A `$` in a variable GitLab appends as a lazy item is neither expanded nor
// followed, in the include and the job collections; an entry of another origin
// is a variable like any other (testdata/compat/variables/lazy-tag-*).
func TestLazyVariables(t *testing.T) {
	for _, name := range lazy {
		if !evalctx.IsPredefined(name) {
			t.Errorf("%s is not in the table", name)
		}
	}
	tag := Builder{Context: context(t, `"pipeline":{"source":"push","tag":"v$Z"},"variables":[
		{"key":"A","value":"$CI_COMMIT_TAG"},{"key":"M","value":"$CI_COMMIT_TITLE"},{"key":"CI_COMMIT_TITLE","value":"t$M"},
		{"key":"CI_COMMIT_AUTHOR","value":"$Z-","origin":"project"}]`)}
	for label, c := range map[string]Collection{"include": tag.Include(), "job": tag.Job(Job{Name: "j"}, nil)} {
		out, message := c.SortAndExpand()
		if message != "" {
			t.Errorf("%s: %s", label, message)
		}
		check(t, label, out, map[string]string{"A": "=v$Z", "CI_COMMIT_TAG": "=v$Z", "CI_COMMIT_REF_NAME": "=v", "M": "=t$M", "CI_COMMIT_AUTHOR": "=-"})
	}
}

// GitLab names a circle from the first variable that leads to it, in the order
// its builder appends them (testdata/compat/variables/cycle-*).
func TestCycleOrder(t *testing.T) {
	for _, tc := range []struct{ context, job, a, b, want string }{
		{`"pipeline":{"source":"push","branch":"b$A"}`, "j", "$CI_COMMIT_REF_NAME", "", `["A", "CI_COMMIT_REF_NAME"]`},
		{`"pipeline":{"source":"push","tag":"v$A"}`, "j", "$CI_COMMIT_REF_NAME", "", `["A", "CI_COMMIT_REF_NAME"]`},
		{`"pipeline":{"source":"push","branch":"b$B"}`, "j$A", "$B", "$A", `["A", "B"]`},
		{`"pipeline":{"source":"push","branch":"b$B"}`, "j", "$B", "$A", `["B", "A"]`},
		// An entry stands where GitLab appends the variable, not after the others.
		{`"pipeline":{"source":"push","branch":"b$A"},"variables":[{"key":"CI_PROJECT_TITLE","value":"$B"}]`, "j", "$B", "$A", `["B", "A"]`},
	} {
		_, got := Builder{Context: context(t, tc.context)}.Job(Job{Name: tc.job}, yaml("job variables", "A", tc.a, "B", tc.b)).SortAndExpand()
		if want := "circular variable reference detected: " + tc.want; got != want {
			t.Errorf("%s, job %s: %s, want %s", tc.context, tc.job, got, want)
		}
	}
}

// An entry with only a key is not known for rules either, above every origin.
func TestKeyAlone(t *testing.T) {
	c, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "schedule", "branch": "main"},
		"variables": [{"key": "A"}, {"key": "A", "value": "1", "origin": "schedule"}, {"key": "CI_COMMIT_BRANCH"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, vs := range []Collection{(Builder{Context: c}).Workflow(nil), (Builder{Context: c}).Job(Job{Name: "j"}, nil)} {
		for _, name := range []string{"A", "CI_COMMIT_BRANCH"} {
			if v, ok := vs.Get(name); !ok || v.Need != "variables" || v.Source != "--context: value not given" {
				t.Errorf("%s: %+v", name, v)
			}
		}
	}
}

// The variables that may be scoped hide those of the project and below, before
// and after the expansion, which changes the order.
func TestScopedNotKnown(t *testing.T) {
	ectx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "push", "branch": "main"},
		"not_known": ["environment_scoped_variables"], "variables": [
		{"key": "P", "value": "1"}, {"key": "Q", "value": "2", "origin": "pipeline"}, {"key": "R", "value": "$P", "origin": "pipeline"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	yaml := []Variable{{Key: "Y", Value: "$Q"}}
	c := Builder{Context: ectx}.Job(Job{Name: "j", Environment: &Environment{Name: "prod"}}, yaml)
	sorted, message := c.SortAndExpand()
	if message != "" {
		t.Fatal(message)
	}
	for name, want := range map[string]struct{ raw, expanded string }{
		"CI_COMMIT_BRANCH": {NeedScoped, NeedScoped}, "P": {NeedScoped, NeedScoped}, "Y": {NeedScoped, NeedScoped}, "NOPE": {NeedScoped, NeedScoped},
		"Q": {"", ""}, "R": {"", NeedScoped},
	} {
		v, _ := c.Get(name)
		x, _ := sorted.Get(name)
		if v.Key != name || v.Need != want.raw || x.Need != want.expanded || c.Read(name).State != map[bool]prov.VarState{true: prov.VarDefined, false: prov.VarUnknown}[v.Need == ""] {
			t.Errorf("%s: %+v, expanded %+v, want %v", name, v, x, want)
		}
	}
	if v, _ := sorted.Get("Q"); v.Value != "2" {
		t.Errorf("Q is %q", v.Value)
	}
	if (Builder{Context: ectx}).Job(Job{Name: "j"}, yaml).MayBeScoped() || (Builder{Context: ectx}).Workflow(yaml).MayBeScoped() {
		t.Error("without an environment")
	}
}

// A variable of the project named like one of a job hides those below it, and no
// other name; one of the pipeline, or the project's own, settles the name.
func TestHiddenNotKnown(t *testing.T) {
	ectx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "push", "branch": "main"},
		"not_known": ["variables_named_like_job_variables"], "variables": [
		{"key": "CI_JOB_STAGE", "value": "1", "origin": "group"}, {"key": "CI_JOB_ID", "value": "2", "origin": "project"},
		{"key": "CI_RUNNER_ID", "value": "3", "origin": "pipeline"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	yaml := []Variable{{Key: "CI_REGISTRY_USER", Value: "y"}, {Key: "Y", Value: "$CI_PROJECT_DIR/$CI_JOB_NAME"}}
	c := Builder{Context: ectx}.Job(Job{Name: "j"}, yaml)
	sorted, message := c.SortAndExpand()
	if message != "" {
		t.Fatal(message)
	}
	for name, want := range map[string]struct{ raw, expanded string }{
		"CI_JOB_NAME": {NeedHidden, NeedHidden}, "CI_JOB_STAGE": {NeedHidden, NeedHidden}, "CI_REGISTRY_USER": {NeedHidden, NeedHidden},
		"CI_JOB_TOKEN": {NeedHidden, NeedHidden}, "Y": {"", NeedHidden},
		"CI_JOB_ID": {"", ""}, "CI_RUNNER_ID": {"", ""}, "CI_COMMIT_BRANCH": {"", ""},
	} {
		v, _ := c.Get(name)
		x, _ := sorted.Get(name)
		if v.Key != name || v.Need != want.raw || x.Need != want.expanded {
			t.Errorf("%s: %+v, expanded %+v, want %v", name, v, x, want)
		}
	}
	w := Builder{Context: ectx}.Workflow(yaml)
	if _, ok := w.Get("CI_JOB_NAME"); ok { // GitLab removes it, whoever sets it
		t.Error("workflow:rules see CI_JOB_NAME")
	}
	if v, _ := w.Get("CI_PIPELINE_ID"); v.Need != NeedHidden {
		t.Errorf("CI_PIPELINE_ID: %+v", v)
	}
}
