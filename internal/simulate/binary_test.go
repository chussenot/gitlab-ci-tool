package simulate

import (
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
)

// bad is not valid UTF-8 ("\xFF\xFEA"), accent is ("é").
const (
	bad    = `!!binary "//5B"`
	accent = `!!binary "w6k="`
)

// A CI Lint dry run of GitLab 19.7.0-ee answered HTTP 500 to each of these
// configurations with bad, and valid with accent or with the job left out.
func TestCrashOnInvalidUTF8(t *testing.T) {
	for attribute, field := range map[string]string{
		"script": "script: BAD", "before_script": "before_script: [BAD]", "after_script": "after_script: [BAD]",
		"variables": "variables: {A: BAD}", "variables ": "variables: {? BAD : x}",
		"image": "image: {name: x, entrypoint: [BAD]}", "services": "services: [BAD]", "tags": "tags: [x, BAD]",
		"cache": "cache: {key: BAD, paths: [x]}", "cache ": "cache: [{paths: [x]}, {paths: [BAD]}]", "cache  ": "cache: {key: {files: [BAD]}, paths: [x]}",
		"cache   ": "cache: {key: {files: [x], prefix: BAD}, paths: [x]}", "artifacts": "artifacts: {paths: [BAD]}",
		"environment": "environment: {name: x, url: BAD}", "resource_group": "resource_group: BAD", "id_tokens": "id_tokens: {T: {aud: BAD}}",
		"hooks": "hooks: {pre_get_sources_script: [BAD]}", "inputs": "inputs: {i: {default: BAD}}", "release": "release: {tag_name: BAD, description: x}",
		"needs": "needs: [{project: BAD, job: x, ref: main, artifacts: true}]", "secrets": "secrets: {T: {vault: BAD}}",
		"trigger": "trigger: {project: root/x, branch: BAD}",
	} {
		attribute = strings.TrimSpace(attribute)
		if !strings.HasPrefix(field, "script") && attribute != "trigger" {
			field = "script: x\n  " + field
		}
		ci := "k: {stage: build, script: x}\nj:\n  " + field + "\n"
		p, res := run(t, strings.ReplaceAll(ci, "BAD", bad), "")
		if got := summary(p); got != "undecided +k ?j" || res.ExitCode != diag.ExitIncomplete || p.Message != "" {
			t.Errorf("%s: %s, exit %d", field, got, res.ExitCode)
		}
		all := res.Diags.All()
		if len(all) != 1 || all[0].Code != diag.TOOLUnsupported || all[0].Span == nil ||
			!strings.HasPrefix(all[0].Message, "the `"+attribute+"` of the job j holds a string that is not valid UTF-8, on which GitLab can crash (HTTP 500)") {
			t.Errorf("%s: %v", field, all)
		}
		if p, res = run(t, strings.ReplaceAll(ci, "BAD", bad)+"  rules: [{when: never}]\n", ""); summary(p) != "created +k -j" || res.ExitCode != diag.ExitValid {
			t.Errorf("%s, left out: %s, exit %d, %v", field, summary(p), res.ExitCode, res.Diags.All())
		}
		if p, res = run(t, strings.ReplaceAll(ci, "BAD", accent), ""); summary(p) != "created +k +j" || res.ExitCode != diag.ExitValid {
			t.Errorf("%s, valid UTF-8: %s, exit %d, %v", field, summary(p), res.ExitCode, res.Diags.All())
		}
	}
}

// GitLab's dry run accepts these names, but its database refuses to save them.
func TestNameNotUTF8(t *testing.T) {
	for ci, want := range map[string]string{
		"? NAME\n: {script: x}\nk: {script: x}":                                "the name of the job \xff\xfeA is not valid UTF-8: ",
		"stages: [test, NAME]\nj: {script: x, stage: NAME}\nk: {script: x}":    "the stage name of the job j is not valid UTF-8: ",
		"j: {script: x, needs: [{job: NAME, optional: true}]}\nk: {script: x}": "the name of a job that the job j needs is not valid UTF-8: ",
		"workflow: {name: NAME}\nk: {script: x}":                               "the workflow:name is not valid UTF-8: ",
	} {
		p, res := run(t, strings.ReplaceAll(ci, "NAME", bad), "")
		if all := res.Diags.All(); p.Outcome != Undecided || res.ExitCode != diag.ExitIncomplete || len(all) != 1 || all[0].Code != diag.TOOLUnsupported ||
			all[0].Span == nil || !strings.HasPrefix(all[0].Message, want) {
			t.Errorf("%s: %s, exit %d, %v", ci, summary(p), res.ExitCode, all)
		}
		valids := []string{strings.ReplaceAll(ci, "NAME", accent)}
		if !strings.HasPrefix(ci, "workflow") { // the job left out
			valids = append(valids, strings.ReplaceAll(strings.Replace(ci, "script: x", "script: x, rules: [{when: never}]", 1), "NAME", bad))
		}
		for _, valid := range valids {
			if p, res := run(t, valid, ""); p.Outcome != Created || res.ExitCode != diag.ExitValid {
				t.Errorf("%s: %s, exit %d, %v", valid, summary(p), res.ExitCode, res.Diags.All())
			}
		}
	}
}

// Where the string may be without a crash, and what GitLab answers first. A dry
// run of GitLab 19.7.0-ee gave the same answer to each case, or to one of the
// same shape, "undecided" being its HTTP 500, but where a comment says that it
// was not asked.
func TestInvalidUTF8(t *testing.T) {
	const needs = "a: " + drop + "\nb: {script: x, needs: [a]}\n"
	for name, c := range map[string]struct {
		ci, context, want string
	}{
		"job name":                  {"? BAD\n: {script: x}", "", "undecided ?\xff\xfeA"},                                                                         // the dry run creates it
		"stage":                     {"stages: [BAD]\nj: {script: x, stage: BAD}", "", "undecided ?j"},                                                            // the dry run creates it
		"needs":                     {"? BAD\n: {script: x, stage: build}\nj: {script: x, needs: [BAD]}", "", "undecided ?\xff\xfeA ?j"},                          // the dry run creates it
		"needs of a rule":           {"? BAD\n: {script: x, stage: build}\nj: {script: x, rules: [{when: always, needs: [BAD]}]}", "", "undecided ?\xff\xfeA ?j"}, // the dry run creates it
		"workflow:name":             {"workflow: {name: BAD}\nj: {script: x}", "", "undecided +j"},                                                                // the dry run creates it
		"workflow:name, expanded":   {`workflow: {name: "x $A"}` + "\nvariables: {A: BAD}\nj: {script: x, inherit: {variables: false}}", "", "undecided +j"},
		"dropped need of a rule":    {"j: {script: x, rules: [{when: always, needs: [{job: BAD, optional: true}]}]}", "", "undecided ?j"},                              // the dry run creates it
		"replaced by a rule's need": {"k: {script: x}\nj: {script: x, needs: [{job: BAD, optional: true}], rules: [{when: always, needs: [k]}]}", "", "created +k +j"}, // not asked

		// GitLab reads these and never saves them: Cache#attributes keeps the
		// prefix and a digest, Pipeline#add_warning_message is in memory only.
		"warning of a job left out": {"k: {script: x}\n? BAD\n: {script: x, rules: [{when: never}, {when: always}]}", "", "created +k -\xff\xfeA"}, // not asked
		"files, with a prefix":      {"j: {script: x, cache: {key: {files: [BAD], prefix: p}, paths: [x]}}", "", "created +j"},
		"extension of a file":       {`j: {script: x, cache: {key: {files: [!!binary "YS7/"]}, paths: [x]}}`, "", "created +j"},
		"files_commits":             {"j: {script: x, cache: {key: {files_commits: [BAD]}, paths: [x]}}", "", "created +j"},

		"global":                      {"variables: {A: BAD}\nj: {script: x}", "", "undecided ?j"},
		"global, not inherited":       {"variables: {A: BAD}\nj: {script: x, inherit: {variables: false}}", "", "created +j"},
		"global, another inherited":   {"variables: {A: BAD, B: x}\nj: {script: x, inherit: {variables: [B]}}", "", "created +j"},
		"global, replaced":            {"variables: {A: BAD}\nj: {script: x, variables: {A: x}}", "", "created +j"},
		"of workflow:rules":           {"workflow: {rules: [{when: always, variables: {A: BAD}}]}\nj: {script: x}", "", "undecided ?j"},
		"of a rule":                   {"j: {script: x, rules: [{when: always, variables: {A: BAD}}]}", "", "undecided ?j"},
		"of a rule that does not run": {"j: {script: x, rules: [{if: $NOPE, variables: {A: BAD}}, {when: always}]}", "", "created +j"},
		"replaced by a rule":          {"j: {script: x, variables: {A: BAD}, rules: [{when: always, variables: {A: x}}]}", "", "created +j"},
		"a tag keeps what it read":    {"j: {script: x, tags: [$A], variables: {A: BAD}, rules: [{when: always, variables: {A: x}}]}", "", "undecided ?j"},
		"a tag reads the name":        {"? BAD\n: {script: x, tags: [$CI_JOB_NAME]}", "", "undecided ?\xff\xfeA"},
		"beside a workflow:name":      {"workflow: {name: x}\nvariables: {A: BAD}\nj: {script: x, inherit: {variables: false}}", "", "undecided +j"},
		"name, only .pre":             {"workflow: {name: x}\nvariables: {A: BAD}\nj: {stage: .pre, script: x, inherit: {variables: false}}", "", "filtered_by_rules +j"},

		// The errors of the jobs come first, the empty pipeline after.
		"need":                 {needs + "j: {script: BAD}", "", "config_error -a +b +j"},
		"null byte":            {"j: {script: [BAD, \"x\\0\"]}", "", "config_error +j"},
		"null byte in it":      {`j: {script: x, variables: {A: !!binary "/wA="}}`, "", "config_error +j"},
		"rule":                 {"j: {script: BAD}\nq: " + invalid, noDiff, "config_error +j -q"},
		"only .pre":            {"j: {stage: .pre, script: BAD}", "", "undecided ?j"},
		"all left out":         {"j: {script: BAD, rules: [{when: never}]}", "", "filtered_by_rules -j"},
		"workflow filtered":    {"workflow: {rules: [{when: never}]}\nj: {script: BAD}", "", "filtered_by_workflow_rules -j"},
		"of a job it fails":    {"j: {script: BAD, rules: [{changes: {paths: [x], compare_to: nope}}]}\nq: {stage: deploy, script: x}", noDiff, "undecided ?j +q"},
		"beside an open job":   {"j: {script: BAD}\nq: " + open, "", "undecided ?j ?q"}, // not asked
		"needed by a good job": {"j: {stage: build, script: BAD}\nq: {script: x, needs: [j]}", "", "undecided ?j +q"},

		// Ruby cannot join a non-ASCII binary text and a UTF-8 one: GitLab
		// crashes before it has the errors.
		"tag":                        {needs + "j: {script: x, variables: {A: OKB}, tags: ['é$A']}", "", "undecided -a +b ?j"},
		"tag, not joined":            {"j: {script: x, variables: {A: OKB}, tags: ['x$A']}", "", "created +j"},
		"tag, the name":              {"? OKB\n: {script: x, tags: ['é$CI_JOB_NAME']}", "", "undecided ?é"},
		"tag, unknown":               {"j: {script: x, variables: {A: OKB}, tags: ['$CI_COMMIT_MESSAGE$A']}", "", "undecided ?j"}, // not asked
		"files":                      {needs + "j: {script: x, cache: {key: {files: [OKB, é]}, paths: [x]}}", "", "undecided -a +b +j"},
		"files of a job left out":    {"k: {script: x}\nj: {script: x, cache: {key: {files: [OKB, é]}, paths: [x]}, rules: [{when: never}]}", "", "undecided +k -j"},
		"variable":                   {needs + "j: {script: x, variables: {A: OKB, B: 'é$A'}}", "", "undecided -a +b +j"},
		"variable, the name":         {"? OKB\n: {script: x, variables: {B: 'é$CI_JOB_NAME'}}", "", "undecided +é"},
		"variable that refers to it": {`j: {script: x, variables: {A: !!binary "w6kkQg==", B: 'é'}}`, "", "undecided +j"},
	} {
		p, _ := run(t, strings.NewReplacer("BAD", bad, "OKB", accent).Replace(c.ci), c.context)
		if got := summary(p); got != c.want {
			t.Errorf("%s: %q, want %q, errors %q", name, got, c.want, p.Errors)
		}
		for _, j := range p.Jobs {
			for _, n := range j.Needs {
				if n.Job == "j" && n.Created != nil {
					t.Errorf("%s: the needed job is said created", name)
				}
			}
		}
	}
}
