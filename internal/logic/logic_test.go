package logic_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/inject"
	"github.com/chussenot/gitlab-ci-tool/internal/logic"
	"github.com/chussenot/gitlab-ci-tool/internal/normalize"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

// run composes yaml and runs stage 8 on it.
func run(t *testing.T, yaml string, prof gitlabversion.Profile) (*entry.Result, []diag.Diagnostic) {
	t.Helper()
	res := engine.Run(context.Background(), engine.Options{Resolver: source.MemFS{".gitlab-ci.yml": []byte(yaml)}, Profile: prof})
	if res.Merged() == nil {
		t.Fatalf("stages 1-5 failed on %q", yaml)
	}
	er := entry.Run(keyword.Root, res.Merged(), entry.Options{Profile: prof})
	if er.Raised || len(er.Errors) > 0 {
		return er, logic.Validate(er, nil, nil)
	}
	nr := normalize.Run(er.Root.Child("jobs").Value(), prof)
	if len(nr.Errors) > 0 {
		t.Fatalf("normaliser errors %v", nr.Errors)
	}
	return er, logic.Validate(er, nr.Jobs, nr.Shared)
}

func messages(ds []diag.Diagnostic) []string {
	var out []string
	for _, d := range ds {
		if d.Code.Mnemonic() == "LOG" {
			out = append(out, d.GitLab)
		}
	}
	return out
}

// TestInjectedReservedStage: a reserved stage is not checked when an injection
// gives it, and refused when the project does.
func TestInjectedReservedStage(t *testing.T) {
	const project = `{stages: [build], a: {stage: build, script: [x], needs: [{job: p, optional: true}]}, b: {stage: build, script: [x]}}`
	for _, c := range []struct{ name, yaml, merge, content, want string }{
		{"pre listed", project, "over", `{stages: [.pipeline-policy-pre, build], p: {stage: .pipeline-policy-pre, script: [x]}}`, "TOOL001 p"},
		{"post unlisted", project, "over", `{p: {stage: .pipeline-policy-post, script: [x], needs: [b]}}`, "TOOL001 p"},
		{"replaces the project's stage", project, "over", `{b: {stage: .pipeline-policy-pre}}`, "TOOL001 b"},
		{"the project's own", `{stages: [.pipeline-policy-pre], b: {stage: .pipeline-policy-pre, script: [x]}}`, "under",
			`{b: {stage: .pipeline-policy-post}}`, "LOG002 b"},
		{"the project's own, unlisted", `{stages: [build], b: {stage: .pipeline-policy-pre, script: [x]}}`, "over", `{image: i}`, "LOG001 b"},
		{"undefined need", project, "over", `{p: {stage: .pipeline-policy-pre, script: [x], needs: [ghost]}}`, "TOOL001 p|LOG003? p"},
	} {
		t.Run(c.name, func(t *testing.T) {
			file, err := json.Marshal(map[string]any{"schema": inject.Schema, "injections": []map[string]string{
				{"kind": "execution_policy", "source": "s", "merge": c.merge, "content": c.content}}})
			if err != nil {
				t.Fatal(err)
			}
			injections, err := inject.Parse(file, gitlabversion.DefaultProfile())
			if err != nil {
				t.Fatal(err)
			}
			res := engine.Run(context.Background(), engine.Options{Resolver: source.MemFS{".gitlab-ci.yml": []byte(c.yaml)},
				Profile: gitlabversion.DefaultProfile(), Injections: injections})
			var got []string
			for _, d := range res.Diags.All() {
				if d.Code == diag.TOOLUnsupported || d.IsError() {
					s := string(d.Code)
					if !d.Certain {
						s += "?"
					}
					name, _, _ := strings.Cut(d.Message, " job: ")
					got = append(got, s+" "+name)
				}
			}
			if g := strings.Join(got, "|"); g != c.want {
				t.Errorf("got %q, want %q", g, c.want)
			}
		})
	}
}

// TestScenarios are the scenarios of the logical-validation spec: every
// logical error, the first being GitLab's.
func TestScenarios(t *testing.T) {
	for _, c := range []struct{ name, yaml, want string }{
		{"valid", `{stages: [build, test, deploy], build: {stage: build, script: [x]}, test: {script: [x], needs: [build, {job: ghost, optional: true}]}, deploy: {stage: deploy, script: [x], environment: {name: prod, on_stop: stop}}, stop: {stage: deploy, script: [x], when: manual, environment: {name: prod, action: stop}}}`, ""},
		{"first error", `{a: {script: [x], environment: {name: e, on_stop: zz}}, b: {stage: nope, script: [x]}}`,
			"a job: on_stop job zz is not defined|b job: chosen stage nope does not exist; available stages are .pre, build, test, deploy, .post"},
		{"undefined stage", `{stages: [build, test], rspec: {stage: acceptance, script: [x]}}`,
			"rspec job: chosen stage acceptance does not exist; available stages are .pre, build, test, .post"},
		{"implicit stage", `{stages: [build], a: {script: [x]}}`,
			"a job: chosen stage test does not exist; available stages are .pre, build, .post"},
		{"reserved stage", `{stages: [.pipeline-policy-pre, build], a: {stage: .pipeline-policy-pre, script: [x]}}`,
			"a job: chosen stage `.pipeline-policy-pre` is reserved for Pipeline Execution Policies"},
		{"undefined need", `{test: {script: [x], needs: [unknown_job]}}`, "test job: undefined need: unknown_job"},
		{"hidden need", `{.h: {script: [x]}, a: {script: [x], needs: [.h]}}`, "a job: undefined need: .h"},
		{"later stage", `{build: {stage: build, script: [x], needs: [test]}, test: {stage: test, script: [x]}}`,
			"build job: need test is not defined in current or prior stages"},
		{"needed stage missing", `{a: {stage: build, script: [x], needs: [b]}, b: {stage: nope, script: [x]}}`,
			"a job: need b is not defined in current or prior stages|b job: chosen stage nope does not exist; available stages are .pre, build, test, deploy, .post"},
		{"rule need", `{a: {script: [x], rules: [{when: always, needs: [b]}]}, b: {stage: deploy, script: [x]}}`,
			"a job: need b is not defined in current or prior stages"},
		{"duplicated need", `{a: {script: [x], needs: [{job: b, optional: true}, b]}, b: {script: [x]}}`, "a has the following needs duplicated: b."},
		{"order before duplicates", `{a: {script: [x], needs: [b, b]}, b: {stage: deploy, script: [x]}}`,
			"a job: need b is not defined in current or prior stages"},
		{"on_stop no environment", `{review: {script: [x], environment: {name: review, on_stop: close_review}}, close_review: {script: [x]}}`,
			"review job: on_stop job close_review does not have environment defined"},
		{"on_stop other name", `{a: {script: [x], environment: {name: e, on_stop: s}}, s: {script: [x], environment: {name: f}}}`,
			"a job: on_stop job s have different environment name"},
		{"string environment", `{a: {script: [x], environment: e}, b: {script: [x], environment: {name: e, on_stop: a}}}`,
			"b job: on_stop job a needs to have action stop defined"},
		{"dependencies", `{build: {stage: build, script: [x]}, test: {script: [x], dependencies: [build, test]}, deploy: {stage: deploy, script: [x], dependencies: []}}`, ""},
		{"undefined dependency", `{a: {script: [x], dependencies: [ghost, ghost2]}}`, "a job: undefined dependency: ghost"},
		{"hidden dependency", `{.h: {script: [x]}, a: {script: [x], dependencies: [.h]}}`, "a job: undefined dependency: .h"},
		{"later-stage dependency", `{a: {stage: build, script: [x], dependencies: [b]}, b: {stage: test, script: [x]}}`,
			"a job: dependency b is not defined in current or prior stages"},
		{"dependency stage missing", `{a: {stage: build, script: [x], dependencies: [b]}, b: {stage: nope, script: [x]}}`,
			"a job: dependency b is not defined in current or prior stages|b job: chosen stage nope does not exist; available stages are .pre, build, test, deploy, .post"},
		{"stage before dependencies", `{a: {stage: nope, script: [x], dependencies: [ghost]}}`,
			"a job: chosen stage nope does not exist; available stages are .pre, build, test, deploy, .post|a job: undefined dependency: ghost"},
		{"dependencies before needs", `{a: {script: [x], needs: [b], dependencies: [b]}, b: {stage: deploy, script: [x]}}`,
			"a job: dependency b is not defined in current or prior stages|a job: need b is not defined in current or prior stages"},
		{"three-job cycle", `{job_a: {script: [x], needs: [job_c]}, job_b: {script: [x], needs: [job_a]}, job_c: {script: [x], needs: [job_b]}}`,
			`The pipeline has circular dependencies: topological sort failed: ["job_a", "job_c", "job_b"]`},
		{"cycle through another job", `{a: {script: [x], needs: [b]}, b: {script: [x], needs: [c]}, c: {script: [x], needs: [b]}}`,
			`The pipeline has circular dependencies: topological sort failed: ["b", "c"]`},
		{"self need", `{a: {script: [x], needs: [b]}, b: {script: [x], needs: [b]}}`,
			"The pipeline has circular dependencies: self-dependency: b"},
	} {
		t.Run(c.name, func(t *testing.T) {
			res, ds := run(t, c.yaml, gitlabversion.DefaultProfile())
			if len(res.Errors) > 0 {
				t.Fatalf("entry errors %q", res.Messages())
			}
			if got := strings.Join(messages(ds), "|"); got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
			for _, d := range ds {
				if !d.Certain {
					t.Errorf("%s is not certain", d)
				}
			}
		})
	}
}

// TestEntryErrorFirst: stage 8 does not run after an entry error.
func TestEntryErrorFirst(t *testing.T) {
	res, ds := run(t, `{a: {script: [x], when: bogus, stage: nope}}`, gitlabversion.DefaultProfile())
	if len(res.Errors) == 0 || ds != nil {
		t.Errorf("entry %q, logic %v", res.Messages(), ds)
	}
}

// TestLaterSlice: a logical error after a TOOL is not certain; the
// normaliser's limits are TOOL.
func TestLaterSlice(t *testing.T) {
	res, ds := run(t, `{test: {script: [x], rules: [{if: '/a/ == "a"', needs: [unknown_job]}]}}`, gitlabversion.DefaultProfile())
	if res.Complete() || len(ds) != 1 || ds[0].GitLab != "test job: undefined need: unknown_job" || ds[0].Certain {
		t.Errorf("rules:if: complete %v, %v", res.Complete(), ds)
	}
	_, ds = run(t, `{a: {script: [x]}}`, gitlabversion.DefaultProfile().WithFeatureFlag("ci_check_limits_during_job_normalization", true))
	if len(ds) != 1 || ds[0].Code != diag.TOOLUnsupported {
		t.Errorf("normaliser limits: %v", ds)
	}
}

// TestNormalized: stage 8 reads the normalised jobs, so the needs and
// dependencies of parallel jobs are certain (logical-validation spec).
func TestNormalized(t *testing.T) {
	for _, c := range []struct{ name, yaml, want string }{
		{"need on an expanded job of a later stage", `{lint: {stage: test, script: [x], needs: [test]}, test: {stage: deploy, script: [x], parallel: 2}}`,
			"lint job: need test 1/2 is not defined in current or prior stages"},
		{"dependency on an expanded job", `{a: {script: [x], parallel: 2}, b: {script: [x], dependencies: [a, ghost]}}`,
			"b job: undefined dependency: ghost"},
		{"cycle through generated names", `{a: {script: [x], parallel: 2, needs: [b]}, b: {script: [x], needs: [a]}}`,
			`The pipeline has circular dependencies: topological sort failed: ["a 1/2", "b", "a 2/2"]`},
		{"shared undefined need", `{t: {script: [x], parallel: 3, needs: [ghost]}}`, "t 1/3 job: undefined need: ghost"},
		{"shared list, another stage", `{t: {script: [x], parallel: 2, needs: [ghost]}, u: {stage: build, script: [x], needs: [ghost]}}`,
			"t 1/2 job: undefined need: ghost|u job: undefined need: ghost"},
		{"long generated name", `{` + strings.Repeat("n", 255) + `: {script: [x], parallel: 1}, test1: {script: [x], needs: [` + strings.Repeat("n", 255) + `]}}`,
			"test1 job: need `" + strings.Repeat("n", 255) + " 1/1` name is too long (maximum is 255 characters)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, ds := run(t, c.yaml, gitlabversion.DefaultProfile())
			if got := strings.Join(messages(ds), "|"); got != c.want {
				t.Errorf("got  %q\nwant %q", got, c.want)
			}
			for _, d := range ds {
				if !d.Certain {
					t.Errorf("%s is not certain", d)
				}
			}
		})
	}
}

// TestIdentity: `identity: google_cloud` is refused after the job's other
// checks (testdata/compat/keywords/identity-and-stage-error.txtar).
func TestIdentity(t *testing.T) {
	_, ds := run(t, `{a: {script: [x], identity: google_cloud, stage: nope}}`, gitlabversion.DefaultProfile())
	if len(ds) != 2 || !ds[0].Certain || !ds[1].Certain || ds[1].GitLab != "a job: The google_cloud_support feature is not available" {
		t.Errorf("identity: %v", ds)
	}
}

// TestFirstIsGitLabs: in a diag.List after the entry result, only the first
// logical error stays in the GitLab view.
func TestFirstIsGitLabs(t *testing.T) {
	res, ds := run(t, `{a: {stage: x, script: [x]}, b: {stage: y, script: [x]}}`, gitlabversion.DefaultProfile())
	var l diag.List
	l.AddAll(res.Diagnostics()...)
	l.AddAll(ds...)
	if v := l.GitLabView(); len(v) != 1 || !strings.HasPrefix(v[0].GitLab, "a job:") || len(l.Extended()) != 1 {
		t.Errorf("GitLab view %v, extended %v", v, l.Extended())
	}
}
