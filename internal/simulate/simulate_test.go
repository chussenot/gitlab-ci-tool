package simulate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// run simulates ci with the fields of a context file; pipeline defaults to a
// push to main.
func run(t *testing.T, ci, fields string) (*Plan, *engine.Result) {
	t.Helper()
	if !strings.Contains(fields, `"pipeline"`) {
		fields = `"pipeline": {"source": "push", "branch": "main"}` + map[bool]string{true: ", "}[fields != ""] + fields
	}
	ectx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", ` + fields + `}`))
	if err != nil {
		t.Fatal(err)
	}
	res := engine.Run(context.Background(), engine.Options{
		Mode: include.ModePipeline, Resolver: source.MemFS{".gitlab-ci.yml": []byte(ci), "a.yml": []byte("a: {script: x}")}, Context: &ectx,
	})
	return Run(res, Options{Context: ectx, Label: "--context", Files: func() ([]string, error) { return []string{".gitlab-ci.yml", "a.yml"}, nil }}), res
}

// summary is the outcome, then each job with "+", "-" or "?".
func summary(p *Plan) string {
	s := p.Outcome
	for _, j := range p.Jobs {
		mark := "?"
		if j.Created != nil {
			mark = map[bool]string{true: "+", false: "-"}[*j.Created]
		}
		s += " " + mark + j.Name
		if j.FailureReason != "" {
			s += "!"
		}
	}
	return s
}

const (
	drop = "{script: x, rules: [{if: $NOPE}]}"
	open = "{script: x, rules: [{if: $CI_COMMIT_MESSAGE}]}"
	// nullName defines $E, a name for an environment that holds a null byte.
	nullName = "variables: {E: \"a\\0b\"}\n"
	invalid  = "{script: x, rules: [{changes: {paths: [x], compare_to: nope}}]}"
	commits  = `j: {script: x, cache: [{paths: [x]}, {key: {files_commits: [y, "a\0b"]}, paths: [x]}]`
	noDiff   = `"diffs": {"nope": null}`
	// texts are the ones GitLab follows references in and a push does not give,
	// but for the project's description.
	texts = `{"key": "CI_PROJECT_TITLE", "value": "p"}, {"key": "CI_PROJECT_TOPICS", "value": ""}, {"key": "CI_PROJECT_CLASSIFICATION_LABEL", "value": null},
		{"key": "CI_DEFAULT_BRANCH", "value": "main"}, {"key": "CI_CONFIG_PATH", "value": ".gitlab-ci.yml"}, {"key": "KUBECONFIG", "value": null}`
	noDescription = `, {"key": "CI_PROJECT_DESCRIPTION", "value": null}`
	// userTexts come after the variables of the configuration.
	userTexts = `, {"key": "GITLAB_USER_EMAIL", "value": "a@example.com"}, {"key": "GITLAB_USER_NAME", "value": "A"}`
)

// missing is GitLab's error for a need of a job that is not created.
func missing(b, a string) string {
	return fmt.Sprintf("'%s' job needs '%s' job, but '%s' does not exist in the pipeline. This might be because of the only, except, or rules keywords. To need a job that sometimes does not exist in the pipeline, use needs:optional.", b, a, a)
}

func TestRun(t *testing.T) {
	var many strings.Builder
	for i := range 51 {
		fmt.Fprintf(&many, "j%d: {stage: build, script: x}\n", i)
	}
	many.WriteString("b:\n  script: x\n  needs: [")
	for i := range 51 {
		fmt.Fprintf(&many, "j%d, ", i)
	}
	many.WriteString("]\n")
	for name, c := range map[string]struct {
		ci, context string
		want        string
		exit        int
		message     string
		codes       []diag.Code // besides the engine's
	}{
		"created":                  {"b: {script: x}\na: {stage: build, script: x}", "", "created +a +b", 0, "", nil},
		"only .pre left":           {"a: {stage: .pre, script: x}\nb: " + drop, "", "filtered_by_rules +a -b", 0, rulesMessage, []diag.Code{diag.LINTUnsetVariables}},
		"workflow filtered":        {"workflow: {rules: [{when: never}]}\na: {script: x}", "", "filtered_by_workflow_rules -a", 0, workflowMessage, nil},
		"workflow raises":          {"workflow: {rules: [{changes: {paths: [x], compare_to: nope}}]}\na: {script: x}", noDiff, "filtered_by_workflow_rules -a", 0, workflowMessage, []diag.Code{diag.RULWorkflowParse}},
		"workflow undecided":       {"workflow: {rules: [{if: $CI_OPEN_MERGE_REQUESTS}]}\na: {script: x}", "", "undecided ?a", 2, "", []diag.Code{diag.RULMissingFact}},
		"job undecided":            {"a: {script: x}\nb: " + open, "", "undecided +a ?b", 2, "", []diag.Code{diag.RULMissingFact}},
		"certain beside undecided": {"a: " + drop + "\nb: {script: x, needs: [a]}\nc: " + open, "", "config_error -a +b ?c", 1, "", []diag.Code{diag.RULNeedMissing, diag.LINTUnsetVariables, diag.RULMissingFact}},
		"optional need of no job":  {"a: {script: x, needs: [{job: nope, optional: true}]}", "", "created +a", 0, "", nil},
		"need of an undecided job": {"a: " + open + "\nb: {script: x, needs: [a]}", "", "undecided ?a +b", 2, "", []diag.Code{diag.RULMissingFact}},
		"needs, joined":            {"a: " + drop + "\nb: {script: x, needs: [a]}\nc: {script: x, needs: [a]}", "", "config_error -a +b +c", 1, missing("b", "a") + "\n" + missing("c", "a"), []diag.Code{diag.RULNeedMissing, diag.RULNeedMissing, diag.LINTUnsetVariables}},
		"optional need":            {"a: " + drop + "\nb: {script: x, needs: [{job: a, optional: true}]}", "", "created -a +b", 0, "", []diag.Code{diag.LINTUnsetVariables}},
		"dropped with its need":    {"a: " + drop + "\nb: {script: x, needs: [a], rules: [{when: never}]}\nc: {script: x}", "", "created -a -b +c", 0, "", []diag.Code{diag.LINTUnsetVariables}},
		"too many needs":           {many.String(), "", "", 1, "b: one job can only need 50 others, but you have listed 51. See needs keyword documentation for more details", []diag.Code{diag.RULTooManyNeeds}},
		"raises with others":       {"a: " + invalid + "\nb: {script: x}", noDiff, "config_error -a +b", 1, "Failed to parse rule for a: rules:changes:compare_to is not a valid ref", []diag.Code{diag.RULParse}},
		"raises alone":             {"a: " + invalid + "\nb: {stage: deploy, script: x}", noDiff, "created +a! +b", 0, "", nil},
		"only a failed job":        {"a: " + invalid, noDiff, "filtered_by_rules +a!", 0, rulesMessage, nil},
		"need of a failed job":     {"a: " + invalid + "\nb: {stage: deploy, script: x, needs: [a]}", noDiff, "config_error +a! +b", 1, "'b' job needs 'a' job, but the rules for 'a' could not be evaluated: rules:changes:compare_to is not a valid ref", []diag.Code{diag.RULNeedUnparsed}},
		// b decides whether a is an error or a job created failed.
		"raises beside undecided": {"a: " + invalid + "\nb: " + open + "\nc: {stage: deploy, script: x, needs: [a]}", noDiff, "undecided ?a ?b +c", 2, "", []diag.Code{diag.RULMissingFact}},
		"circular variables":      {"a: {script: x, variables: {A: $B, B: $A}}", `"variables": [` + texts + noDescription + `]`, "config_error +a", 1, `a: circular variable reference detected: ["A", "B"]`, []diag.Code{diag.RULVariableExpansion}},
		"circular, dropped":       {"a: {script: x, variables: {A: $B, B: $A}, rules: [{when: never}]}\nb: {script: x}", "", "created -a +b", 0, "", nil},
		// A description holding $A would close the circle; a lazy variable closes none.
		"circle through an unknown text": {"a: {script: x, variables: {A: $CI_PROJECT_DESCRIPTION}}", "", "undecided +a", 2, "", []diag.Code{diag.RULMissingFact}},
		"unknown lazy text":              {"a: {script: x, variables: {A: $CI_COMMIT_MESSAGE$CI_COMMIT_TIMESTAMP}}", "", "created +a", 0, "", nil},
		"no pipeline name":               {"a: {script: x, variables: {A: $CI_PIPELINE_NAME}, rules: [{if: $CI_PIPELINE_NAME == null}]}", "", "created +a", 0, "", nil},
		// P comes first and leads to B, if it exists.
		"circle, order if protected": {"a: {script: x}", `"variables": [{"key": "P", "value": "$B", "origin": "instance", "protected": true},
			{"key": "A", "value": "$B"}, {"key": "B", "value": "$A"}, ` + texts + noDescription + userTexts + `]`, "config_error +a", 1, "", []diag.Code{diag.RULVariableExpansion, diag.RULMissingFact}},
		"unknown number": {"a: {script: x, variables: {A: $CI_PIPELINE_IID-$CI_PROJECT_ID}}", "", "created +a", 0, "", nil},
		"circle if protected": {"a: {script: x, variables: {A: $P}}", `"variables": [{"key": "P", "value": "$A", "protected": true}]`, "undecided +a", 2, "",
			[]diag.Code{diag.RULMissingFact}},
		"null byte": {`a: {script: x, variables: {A: "x\0"}}`, "", "config_error +a", 1, `a: contains a null byte. For escape codes, use "\e" or "\\033" instead of "\033".`, []diag.Code{diag.RULNullByte}},
		// GitLab asks Gitaly for the file's last commit, which answers HTTP 500.
		"null byte in files_commits":   {"a: " + drop + "\nb: {script: x, needs: [a]}\n" + commits + "}", "", "undecided -a +b ?j", 2, "", []diag.Code{diag.LINTUnsetVariables, diag.TOOLUnsupported}},
		"files_commits, dropped":       {"b: {script: x}\n" + commits + ", rules: [{when: never}]}", "", "created +b -j", 0, "", nil},
		"files_commits, failed":        {"b: {stage: deploy, script: x}\n" + commits + ", rules: [{changes: {paths: [x], compare_to: nope}}]}", noDiff, "undecided ?j +b", 2, "", []diag.Code{diag.TOOLUnsupported}},
		"null byte replaced by a rule": {`a: {script: x, variables: {A: "x\0"}, rules: [{when: always, variables: {A: y}}]}`, "", "created +a", 0, "", nil},
		"null byte of a rule":          {`a: {script: x, rules: [{when: always, variables: {A: "\0"}}]}`, "", "config_error +a", 1, `a: contains a null byte. For escape codes, use "\e" or "\\033" instead of "\033".`, []diag.Code{diag.RULNullByte}},
		// Beside what is undecided or an error, and when the job's own decision is open.
		"null byte in an environment": {nullName + "a: {script: x, environment: $E}\nb: " + drop + "\nc: {script: x, needs: [b]}\nd: " + open, "", "crash +a -b +c ?d", 1, "",
			[]diag.Code{diag.RULEnvironmentNullByte, diag.LINTUnsetVariables, diag.RULMissingFact}},
		"null byte in an environment, undecided if": {nullName + "a: {script: x, environment: $E, rules: [{if: $CI_COMMIT_MESSAGE}]}", "", "crash ?a", 1, "",
			[]diag.Code{diag.RULEnvironmentNullByte, diag.RULMissingFact}},
		"null byte in an environment, undecided changes": {nullName + "a: {script: x, environment: $E, rules: [{changes: [x]}]}\nb: " + drop + "\nc: {script: x, needs: [b]}", "", "undecided ?a -b +c", 2, "",
			[]diag.Code{diag.LINTUnsetVariables, diag.RULMissingFact}},
		"null byte in an environment, may be replaced": {nullName + "a: {script: x, environment: $E}", `"variables": [{"key": "E", "value": "x", "origin": "project", "protected": true}]`, "undecided +a", 2, "",
			[]diag.Code{diag.TOOLUnsupported}},
		"null byte in an environment, replaced": {nullName + "a: {script: x, environment: $E, inherit: {variables: false}}", `"variables": [{"key": "E", "value": "x", "origin": "project"}]`, "created +a", 0, "", nil},
		"escaped name": {"a&a: " + invalid + "\nb: {script: x}", noDiff, "config_error -a&a +b", 1, "Failed to parse rule for a&amp;a: rules:changes:compare_to is not a valid ref",
			[]diag.Code{diag.RULParse}},
		"markup in the message": {"<s x>: " + invalid + "\nb: {script: x}", noDiff, "config_error -<s x> +b", 1, "", []diag.Code{diag.RULParse, diag.TOOLUnsupported}},
		"refused variables": {"a: {script: x, stage: nope}", `"variables": [{"key": "MY-VAR", "value": "1", "origin": "pipeline"}]`, "config_error", 1,
			"Failed to build pipeline variables: Validation failed: Key can contain only letters, digits and '_'.", []diag.Code{diag.RULVariablesRefused}},
		"trigger payload":   {"a: {script: x, rules: [{if: $TRIGGER_PAYLOAD}]}\nb: {script: x}", `"pipeline": {"source": "trigger", "branch": "main"}`, "undecided ?a +b", 2, "", []diag.Code{diag.RULMissingFact}},
		"invalid":           {"a: {script: x, stage: nope}", "", "config_error", 1, "a job: chosen stage nope does not exist; available stages are .pre, build, test, deploy, .post", nil},
		"not checked":       {"include: {remote: 'https://example.com/a.yml'}\na: {script: x}", "", "undecided", 2, "", nil},
		"includes filtered": {"include: [{local: a.yml, rules: [{when: never}]}]", "", "filtered_by_rules", 0, rulesMessage, nil},
		"exists:project":    {"a: {script: x, rules: [{exists: {paths: [a], project: g/p}}]}\nb: {script: x}", "", "undecided ?a +b", 2, "", []diag.Code{diag.TOOLUnsupported}},
	} {
		t.Run(name, func(t *testing.T) {
			p, res := run(t, c.ci, c.context)
			if got := summary(p); c.want != "" && got != c.want || p.Message != c.message || res.ExitCode != c.exit {
				t.Errorf("got %s, exit %d, message %q\nwant %s, exit %d, message %q\n%v", got, res.ExitCode, p.Message, c.want, c.exit, c.message, res.Diags.All())
			}
			var codes []diag.Code
			for _, d := range res.Diags.All() {
				if strings.HasPrefix(d.Stage.String(), "simulate") {
					codes = append(codes, d.Code)
				}
			}
			if !slices.Equal(codes, c.codes) {
				t.Errorf("diagnostics %v, want %v", codes, c.codes)
			}
			if again, _ := run(t, c.ci, c.context); fmt.Sprintf("%+v", summary(again)) != summary(p) {
				t.Error("a second run differs")
			}
		})
	}
}

// GitLab's text is in the GitLab view when the plan has it, and nowhere when it
// has not: a job is undecided, or a job name looks like HTML, which GitLab takes
// out of the text, with every error after it when it opens a comment. The errors
// themselves are certain.
func TestUncertainMessage(t *testing.T) {
	const given = `"variables": [{"key": "CI_COMMIT_MESSAGE", "value": "deploy now"}]`
	for name, c := range map[string]struct {
		job, context, message string
		errors                []string
	}{
		"undecided": {"b&b", "", "", []string{missing("b&b", "a")}},
		"decided": {"b&b", given, strings.Replace(missing("b&b", "a"), "&", "&amp;", 1) + "\n" + missing("c", "a"),
			[]string{missing("b&b", "a"), missing("c", "a")}},
		"tag":            {"a<s x>c", given, "", []string{missing("a<s x>c", "a"), missing("c", "a")}},
		"comment":        {"a<!--", given, "", []string{missing("a<!--", "a"), missing("c", "a")}},
		"tag, undecided": {"a<s x>c", "", "", []string{missing("a<s x>c", "a")}},
	} {
		p, res := run(t, "a: "+drop+"\n"+c.job+": {script: x, needs: [a]}\nc: {script: x, needs: [a], rules: [{if: $CI_COMMIT_MESSAGE =~ /deploy/}]}", c.context)
		view := res.Diags.GitLabView()
		if p.Outcome != ConfigError || res.ExitCode != diag.ExitInvalid || p.Message != c.message || !slices.Equal(p.Errors, c.errors) ||
			len(view) != 1 || view[0].GitLab != c.message || view[0].Message != c.errors[0] || !view[0].Certain {
			t.Errorf("%s: %s, exit %d, message %q, errors %q, view %v", name, p.Outcome, res.ExitCode, p.Message, p.Errors, view)
		}
		for _, d := range res.Diags.All() {
			if c.message == "" && d.GitLab != "" {
				t.Errorf("%s: a GitLab text the plan does not have: %v", name, d)
			}
		}
	}
}

// The first error of an invalid configuration is GitLab's when nothing before
// it was left unchecked.
func TestInvalidMessage(t *testing.T) {
	const (
		unchecked = "a: {script: x, secrets: {DB: {gitlab_secrets_manager: {name: x}}}}\n"
		filtered  = "include: [{local: a.yml, rules: [{if: $NOPE}]}]\n.h: {script: x}\n"
	)
	for name, c := range map[string]struct {
		ci, outcome, message string
		exit                 int
	}{
		"entry":                {"b: {script: x, retry: nope}", ConfigError, "retry config has to be either an integer or a hash", 1},
		"beside not checked":   {unchecked + "b: {script: x, retry: nope}", ConfigError, "", 1},
		"filtered":             {filtered, FilteredByRules, rulesMessage, 0},
		"filtered, or invalid": {filtered + `workflow: {rules: [{if: '"a" =~ true'}]}`, Undecided, "", 2},
	} {
		if p, res := run(t, c.ci, ""); p.Outcome != c.outcome || p.Message != c.message || res.ExitCode != c.exit || res.Diags.ExitCode(res.Complete) != c.exit || res.Last != prov.StageSimulate {
			t.Errorf("%s: %s, message %q, exit %d, last stage %s, %v", name, p.Outcome, p.Message, res.ExitCode, res.Last, res.Diags.All())
		}
	}
}

// What should not happen is not simulated: no crash, and no certain answer.
func TestBrokenInvariants(t *testing.T) {
	ectx := evalctx.New()
	res := &engine.Result{Diags: &diag.List{}, ExitCode: diag.ExitInvalid, Complete: true}
	if p := Run(res, Options{Context: ectx}); p.Outcome != Undecided || res.ExitCode != diag.ExitIncomplete {
		t.Errorf("invalid without an error: %s, exit %d", p.Outcome, res.ExitCode)
	}

	s := &simulation{res: res, opts: Options{Context: ectx}, plan: &Plan{}}
	s.open(errors.New("other"), "x", prov.Path{})
	s.open(nil, "x", prov.Path{})
	if len(s.tools) != 2 || len(s.facts) != 0 {
		t.Errorf("open: %v, %v", s.tools, s.facts)
	}

	_, full := run(t, "a: {script: x}\nb: {script: x, needs: [a]}", "")
	s = &simulation{res: full, opts: Options{Context: ectx}, plan: &Plan{}}
	s.needs(&job{build: full.Builds.ItemSlice()[1], Job: Job{Name: "b"}}, map[string]*job{})
	if s.outcome(nil, vars.Builder{Context: ectx}, nil); len(s.tools) != 1 || s.plan.Outcome == Created {
		t.Errorf("need of no job: %v, %s", s.tools, s.plan.Outcome)
	}
}

// What a created job has: the rule's values, where it wrote them, and the
// needs the pipeline would hold.
func TestJobAttributes(t *testing.T) {
	p, _ := run(t, `a: `+drop+`
c: {script: x}
b:
  script: x
  when: on_success
  needs: [c, {job: a, optional: true}]
  rules:
    - if: $CI_COMMIT_BRANCH
      when: delayed
      start_in: 1 hour
d:
  script: x
  rules:
    - if: $CI_COMMIT_BRANCH == "main"
      needs: [a]
`, "")
	if p.Outcome != Created {
		t.Fatal(p.Outcome, p.Errors)
	}
	b, d := p.Jobs[2], p.Jobs[3]
	if b.When.Text != "delayed" || b.When.Pos.Start.Line != 9 || b.AllowFailure.Text != "false" || b.StartIn.Text != "1 hour" || b.StartIn.Pos.Start.Line != 10 {
		t.Errorf("b: when %+v, allow_failure %+v, start_in %+v", b.When, b.AllowFailure, b.StartIn)
	}
	if len(b.Needs) != 1 || b.Needs[0].Job != "c" || !b.Needs[0].Artifacts || len(b.Dropped) != 1 || b.Dropped[0].Job != "a" {
		t.Errorf("b: needs %+v, dropped %+v", b.Needs, b.Dropped)
	}
	// The needs of the rule are not checked, as GitLab does not.
	if len(d.Needs) != 1 || d.Needs[0].Job != "a" || *d.Needs[0].Created || By(d.Decision) != "rules[0]" {
		t.Errorf("d: needs %+v, by %s", d.Needs, By(d.Decision))
	}
	main := prov.Operand{Kind: prov.OperandString, Value: "main"}
	read := main
	read.Variable = "CI_COMMIT_BRANCH"
	if c := d.Decision.Clauses[0].Comparisons[0]; c != (prov.Comparison{Left: read, Op: "==", Right: main, Offset: 18, Result: true}) {
		t.Errorf("comparison %+v", c)
	}
}

// A job without needs is ordered by its stage, one with an empty list by its
// needs: it waits for nothing. An empty list in a rule changes neither.
func TestEmptyNeeds(t *testing.T) {
	p, _ := run(t, `a: {script: x}
absent: {script: x}
empty: {script: x, needs: []}
rule: {script: x, rules: [{needs: []}]}
over: {script: x, needs: [a], rules: [{needs: []}]}
other: {script: x, needs: [{pipeline: "1", job: a}]}
mirror: {needs: {pipeline: g/p}}
`, "")
	got := map[string]int{}
	for _, j := range p.Jobs {
		if got[j.Name] = len(j.Needs); j.Needs == nil {
			got[j.Name] = -1
		}
	}
	want := map[string]int{"a": -1, "absent": -1, "empty": 0, "rule": -1, "over": 1, "other": 0, "mirror": -1}
	if p.Outcome != Created || !maps.Equal(got, want) {
		t.Errorf("%s %v: needs %v, want %v", p.Outcome, p.Errors, got, want)
	}
}

// One diagnostic names a fact once, with every place that reads it.
func TestMissingFactOnce(t *testing.T) {
	p, res := run(t, "a: "+open+"\nb: "+open+"\nc: {script: x, parallel: 2, rules: [{if: $CI_COMMIT_MESSAGE}]}", "")
	all := res.Diags.All()
	if len(all) != 1 || all[0].Code != diag.RULMissingFact || len(all[0].Related) != 2 || strings.Count(all[0].Message, "CI_COMMIT_MESSAGE") != 2 {
		t.Errorf("%v", all)
	}
	if !slices.Equal(p.Missing, []string{"CI_COMMIT_MESSAGE"}) {
		t.Error(p.Missing)
	}
}

// No masked value is in the plan nor in a diagnostic, whatever read it: this
// does not count on the writer of the command.
func TestMaskedValues(t *testing.T) {
	const secret = "/hunter2hunter2/i"
	inner := strings.Trim(secret, "/i")
	p, res := run(t, `
workflow: {rules: [{if: '$TOKEN == "x"', when: never}, {when: always}]}
a: {script: x, rules: [{if: '$TOKEN == "/hunter2hunter2/i"'}]}
b: {script: x, rules: [{if: '"q" =~ $TOKEN'}, {if: '$COPY =~ $TOKEN'}]}
c: {script: x, variables: {V: "p/$TOKEN"}, rules: [{changes: ["$V"]}, {exists: ["$TOKEN"]}]}
d: {script: x, rules: [{changes: {paths: [x], compare_to: "$TOKEN"}}]}
e: {script: x, rules: [{changes: {regexp: "$LOOK$TOKEN"}}]}
`, `"changed_paths": ["p`+secret+`"], "variables": [{"key": "TOKEN", "value": "`+secret+`", "masked": true}, {"key": "LOOK", "value": "(?!"}, {"key": "COPY", "value": "$TOKEN and `+secret+`"}]`)
	out, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out) + fmt.Sprintf("%+v", res.Diags.All())
	if strings.Contains(text, inner) || !strings.Contains(text, vars.MaskedString) {
		t.Errorf("a masked value is shown, or none is masked:\n%s", text)
	}
	if v := p.Jobs[0].Decision.Clauses[0].Vars[0]; v.Name != "TOKEN" || v.Value != vars.MaskedString {
		t.Errorf("%+v", v)
	}
	if c := p.Jobs[1].Decision.Clauses[0].Comparisons[0]; c.Right.Variable != "TOKEN" || c.Right.Value != vars.MaskedString {
		t.Errorf("%+v", c)
	}
	if p.Outcome != Undecided || len(p.Missing) != 1 || !strings.HasPrefix(p.Missing[0], `diffs["[MASKED]`) {
		t.Errorf("%s %q", p.Outcome, p.Missing)
	}
}

// The names of a circle are withheld when a variable that may not exist could
// change their order, and given once the context says whether it does.
func TestCircleOrderOfAProtectedVariable(t *testing.T) {
	const variables = `"variables": [{"key": "P", "value": "$B", "origin": "instance", "protected": true}, {"key": "A", "value": "$B"}, {"key": "B", "value": "$A"}, ` + texts + noDescription + userTexts + `]`
	for protected, want := range map[string]string{
		"":                         "a: circular variable reference detected",
		`, "ref_protected": true`:  `a: circular variable reference detected: ["B", "A"]`,
		`, "ref_protected": false`: `a: circular variable reference detected: ["A", "B"]`,
	} {
		p, _ := run(t, "a: {script: x}", `"pipeline": {"source": "push", "branch": "main"`+protected+`}, `+variables)
		if p.Outcome != ConfigError || !slices.Equal(p.Errors, []string{want}) || (p.Message == "") != (protected == "") {
			t.Errorf("%s: %s, errors %q, message %q; want %q", protected, p.Outcome, p.Errors, p.Message, want)
		}
	}
}

// GitLab starts a circle at the first variable that leads to it. A text the
// context does not give may be that variable: the names are then withheld, and
// each such text is named. They are given when something known comes before the
// texts, when the texts are given, and when they come after.
func TestCircleOrderOfAnUnknownText(t *testing.T) {
	const (
		circle  = "{script: x, variables: {A: $B, B: $A}}"
		without = "circular variable reference detected"
	)
	big := "{script: x, variables: {A: " + strings.Repeat("x", 100) + ", B: " + strings.Repeat("$A", 100) + ", C: " + strings.Repeat("$B", 100) + ", D: " + strings.Repeat("$C", 11) + "}}"
	project := []string{"CI_PROJECT_DESCRIPTION", "CI_PROJECT_TOPICS", "CI_PROJECT_CLASSIFICATION_LABEL", "CI_DEFAULT_BRANCH", "CI_CONFIG_PATH", "KUBECONFIG"}
	push := func(branch, entries string) string {
		return `"pipeline": {"source": "push", "branch": "` + branch + `"}, "variables": [` + entries + `]`
	}
	description := func(text string) string { return `, {"key": "CI_PROJECT_DESCRIPTION", "value": "` + text + `"}` }
	for name, c := range map[string]struct {
		ci, context, want string
		missing           []string
	}{
		"not given":            {"a: " + circle, push("main", ""), "a: " + without, project},
		"one not given":        {"a: " + circle, push("main", texts), "a: " + without, []string{"CI_PROJECT_DESCRIPTION"}},
		"given":                {"a: " + circle, push("main", texts+noDescription), `a: ` + without + `: ["A", "B"]`, nil},
		"given, a reference":   {"a: " + circle, push("main", texts+description("see $B")), `a: ` + without + `: ["B", "A"]`, nil},
		"job name before":      {"a$B: " + circle, push("main", ""), `a$B: ` + without + `: ["B", "A"]`, nil},
		"job name, one of two": {"a$B: {script: x, variables: {A: $B, B: $A, C: $D, D: $C}}", push("main", texts), "a$B: " + without, []string{"CI_PROJECT_DESCRIPTION"}},
		// The branch comes after the project's texts and before the configuration's variables.
		"branch":               {"a: " + circle, push("b$B", texts+noDescription), `a: ` + without + `: ["B", "A"]`, nil},
		"branch, not given":    {"a: " + circle, push("b$B", texts), "a: " + without, []string{"CI_PROJECT_DESCRIPTION"}},
		"path of the file":     {"a: " + circle, push("main", strings.Replace(texts, ".gitlab-ci.yml", "$B.yml", 1)+noDescription), `a: ` + without + `: ["B", "A"]`, nil},
		"through another text": {"a: " + circle, push("main", texts+description("$T")+`, {"key": "T", "value": "$B", "origin": "project"}`), `a: ` + without + `: ["B", "A"]`, nil},
		"user's name": {"a: {script: x}", push("main", texts+noDescription+`, {"key": "GITLAB_USER_EMAIL", "value": "e"}, {"key": "A", "value": "$B"}, {"key": "B", "value": "$A"}`),
			"a: " + without, []string{"GITLAB_USER_NAME"}},
		"size limit, not given": {"a: " + big, push("main", texts), "a: expanded variables exceed the limit of 10 MiB", []string{"CI_PROJECT_DESCRIPTION"}},
		"size limit":            {"a: " + big, push("main", texts+noDescription), "a: expanded variables exceed the limit of 10 MiB at variable `D`", nil},
	} {
		p, res := run(t, c.ci, c.context)
		if p.Outcome != ConfigError || res.ExitCode != diag.ExitInvalid || !slices.Equal(p.Errors, []string{c.want}) || (p.Message == "") != (c.missing != nil) || !slices.Equal(p.Missing, c.missing) {
			t.Errorf("%s: %s, exit %d, errors %q, message %q, missing %q; want %q, missing %q", name, p.Outcome, res.ExitCode, p.Errors, p.Message, p.Missing, c.want, c.missing)
		}
	}
}

// A text the context does not give counts for the longest one GitLab accepts:
// when that could take the expansion past 10 MiB, the pipeline is undecided.
func TestSizeOfAnUnknownText(t *testing.T) {
	job := func(variables string) string { return "a: {script: x, variables: {" + variables + "}}" }
	refs := func(name string, n int) string { return strings.Repeat("$"+name, n) }
	const push = `"pipeline": {"source": "push", "branch": "main"}, `
	kib := strings.Repeat("x", 1024)
	for name, c := range map[string]struct {
		ci, context string
		want        string // outcome
		missing     []string
		says        string
	}{
		"below the limit":    {job("A: " + refs("CI_COMMIT_MESSAGE", 10)), "", Created, nil, ""},
		"past the limit":     {job("A: " + refs("CI_COMMIT_MESSAGE", 11)), "", Undecided, []string{"CI_COMMIT_MESSAGE"}, "up to 1000000 bytes"},
		"given":              {job("A: " + refs("CI_COMMIT_MESSAGE", 11)), `"variables": [{"key": "CI_COMMIT_MESSAGE", "value": "m"}]`, Created, nil, ""},
		"with a known part":  {job("K: " + kib + ", B: " + refs("K", 500) + ", A: " + refs("CI_COMMIT_MESSAGE", 10)), "", Undecided, []string{"CI_COMMIT_MESSAGE"}, "up to 1000000 bytes"},
		"through a variable": {job("A: " + refs("CI_COMMIT_TITLE", 3) + ", B: " + refs("A", 3)), "", Undecided, []string{"CI_COMMIT_TITLE"}, "the variable B of the job a"},
		// A project's name takes neither `$` nor `%`: it closes no circle, and is at most 255 characters.
		"project name": {job("A: $CI_PROJECT_TITLE"), "", Created, nil, ""},
		"no bound":     {job("A: $CI_COMMIT_AUTHOR"), "", Undecided, []string{"CI_COMMIT_AUTHOR"}, "no bound on the length of this text is known"},
		// Only what is needed to decide is named.
		"beside a short text": {job("A: $CI_PROJECT_ID" + refs("CI_COMMIT_MESSAGE", 11)), "", Undecided, []string{"CI_COMMIT_MESSAGE"}, ""},
		"short texts":         {job("A: " + refs("CI_PROJECT_ID", 2000) + ", B: " + refs("CI_REGISTRY_IMAGE", 200)), "", Created, nil, ""},
		"job left out":        {"a: {script: x, variables: {A: $CI_COMMIT_AUTHOR}, rules: [{when: never}]}\nb: {script: x}", "", Created, nil, ""},
		// Nothing refers to P, but GitLab expands it if it exists.
		"may not exist": {job("K: " + kib), push + `"variables": [{"key": "P", "value": "` + refs("K", 10241) + `", "origin": "project", "protected": true}]`, Undecided, []string{"P"}, "give `pipeline.ref_protected`"},
	} {
		p, res := run(t, c.ci, c.context)
		text := fmt.Sprintf("%+v", res.Diags.All())
		if p.Outcome != c.want || !slices.Equal(p.Missing, c.missing) || !strings.Contains(text, c.says) || (res.ExitCode == diag.ExitIncomplete) != (c.want == Undecided) {
			t.Errorf("%s: %s, exit %d, missing %q, want %s %q %q\n%.600s", name, p.Outcome, res.ExitCode, p.Missing, c.want, c.missing, c.says, text)
		}
	}

	// The limit is crossed whatever the message is, but not always at D.
	big := "K: " + kib + ", M: " + refs("CI_COMMIT_MESSAGE", 11) + ", D: " + refs("K", 10241)
	p, _ := run(t, job(big), push+`"variables": [`+texts+noDescription+`]`)
	if p.Outcome != ConfigError || p.Message != "" || !slices.Equal(p.Errors, []string{"a: expanded variables exceed the limit of 10 MiB"}) || !slices.Equal(p.Missing, []string{"CI_COMMIT_MESSAGE"}) {
		t.Errorf("name of the variable: %s, message %q, errors %q, missing %q", p.Outcome, p.Message, p.Errors, p.Missing)
	}
}

// GitLab expands a text that no variable refers to, too, and it can hold
// references of its own: 2000 characters are 1000 references to $K.
func TestSizeOfTheReferencesInAnUnknownText(t *testing.T) {
	const push = `"pipeline": {"source": "push", "branch": "main"}, "variables": [`
	noTopics := strings.Replace(texts, `{"key": "CI_PROJECT_TOPICS", "value": ""}, `, "", 1)
	noPath := strings.Replace(texts, `{"key": "CI_CONFIG_PATH", "value": ".gitlab-ci.yml"}, `, "", 1)
	for name, c := range map[string]struct {
		variable string
		bytes    int
		context  string
		missing  []string
	}{
		"just under the limit": {"K", 10485, texts + userTexts, nil},
		"just over the limit":  {"K", 10486, texts + userTexts, []string{"CI_PROJECT_DESCRIPTION"}},
		"a longer name":        {"KEY", 10486, texts + userTexts, nil},
		// Only what is needed to decide is named.
		"beside a short text": {"K", 9000, noPath + userTexts, []string{"CI_PROJECT_DESCRIPTION"}},
		"two texts":           {"K", 45000, noPath + userTexts, []string{"CI_PROJECT_DESCRIPTION", "CI_CONFIG_PATH"}},
		// CI_COMMIT_MESSAGE is not given either: GitLab expands nothing in a lazy text.
		"lazy texts": {"K", 1 << 20, texts + noDescription + userTexts, nil},
		// GitLab writes the topics in lower case.
		"topics":             {"k", 5000, noTopics + noDescription + userTexts, []string{"CI_PROJECT_TOPICS"}},
		"topics, upper case": {"K", 5000, noTopics + noDescription + userTexts, nil},
	} {
		p, res := run(t, "a: {script: x, variables: {"+c.variable+": "+strings.Repeat("x", c.bytes)+"}}", push+c.context+"]")
		want, says := Created, ""
		if c.missing != nil {
			want, says = Undecided, "this text can hold"
		}
		text := fmt.Sprintf("%+v", res.Diags.All())
		if p.Outcome != want || !slices.Equal(p.Missing, c.missing) || !strings.Contains(text, says) || (res.ExitCode == diag.ExitIncomplete) != (want == Undecided) {
			t.Errorf("%s: %s, exit %d, missing %q, want %s %q\n%.600s", name, p.Outcome, res.ExitCode, p.Missing, want, c.missing, text)
		}
	}
}

// Each predefined variable in which GitLab follows no reference has a bound, but
// for those GitLab does not limit: a new name must not fall among them unseen.
func TestBounds(t *testing.T) {
	ectx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "push", "tag": "v1"}}`))
	if err != nil {
		t.Fatal(err)
	}
	lazy := map[string]bool{}
	for _, v := range (vars.Builder{Context: ectx}).Job(vars.Job{Name: "a"}, nil) {
		lazy[v.Key] = v.Raw
	}
	var none []string
	for _, r := range evalctx.Table {
		v := vars.Variable{Key: r.Name, Source: "predefined", Need: "variables"}
		if (lazy[r.Name] || plain.MatchString(r.Name)) && longest(v) == noBound {
			none = append(none, r.Name)
		}
	}
	// A pipeline always gives its tag, so CI_COMMIT_TAG is never unknown.
	if want := []string{"GITLAB_FEATURES", "CI_PROJECT_REPOSITORY_LANGUAGES", "CI_COMMIT_AUTHOR", "CI_COMMIT_TAG", "CI_MERGE_REQUEST_ASSIGNEES"}; !slices.Equal(none, want) {
		t.Errorf("no bound: %q, want %q", none, want)
	}
}

// With `not_known`, what reads one of its facts is undecided, and nothing else.
func TestNotKnown(t *testing.T) {
	const (
		scoped = `"not_known": ["environment_scoped_variables"]`
		inputs = `"not_known": ["inputs"]`
		hidden = `"not_known": ["variables_named_like_job_variables"]`
		main   = `rules: [{if: '$CI_COMMIT_BRANCH == "main"'}]}`
		deploy = `"variables": [{"key": "DEPLOY", "value": "1", "origin": "`
		env    = "a: {script: x, environment: prod, "
		spec   = "spec: {inputs: {b: {default: x}}}\n---\n"

		noRef     = `"pipeline": {"source": "push"}, "not_known": ["pipeline_ref"]`
		noRequest = `"pipeline": {"source": "merge_request_event"}, "not_known": ["pipeline_ref"]`
		noSource  = `"pipeline": {"branch": "main"}, "not_known": ["pipeline_source"]`
	)
	for name, c := range map[string]struct{ ci, context, want string }{
		"no rules":                {"a: {script: x, environment: prod}", scoped, "created +a"},
		"a predefined name":       {env + main + "\nb: {script: x, " + main, scoped, "undecided ?a +b"},
		"without the field":       {env + main, "", "created +a"},
		"an empty environment":    {`a: {script: x, environment: "$NOPE", ` + main, scoped, "created +a"},
		"an unknown environment":  {`a: {script: x, environment: "$CI_COMMIT_MESSAGE", ` + main, scoped, "undecided ?a"},
		"a name nothing sets":     {env + "rules: [{if: $NOPE}]}", scoped, "undecided ?a"},
		"a project variable":      {env + "rules: [{if: $DEPLOY}]}", deploy + `project"}], ` + scoped, "undecided ?a"},
		"a pipeline variable":     {env + "rules: [{if: $DEPLOY}]}", deploy + `pipeline"}], ` + scoped, "created +a"},
		"a variable of the YAML":  {env + "variables: {B: x}, rules: [{if: $B}]}", scoped, "undecided ?a"},
		"only:variables":          {env + "only: {variables: [$B]}}", scoped, "undecided ?a"},
		"a path":                  {env + "rules: [{exists: [$B.yml]}]}", scoped, "undecided ?a"},
		"a path, certain":         {env + "rules: [{exists: [$F]}]}", `"variables": [{"key": "F", "value": "a.yml", "origin": "pipeline"}], ` + scoped, "created +a"},
		"a reference, a circle?":  {env + "variables: {B: $C}}", scoped, "undecided +a"},
		"such a job is left out":  {env + "variables: {B: $C}, rules: [{when: never}]}\nb: {script: x}", scoped, "created -a +b"},
		"workflow:rules":          {"workflow: {" + main + "\na: {script: x}", scoped, "created +a"},
		"an include":              {"include: [{local: a.yml, " + main + "]", scoped, "created +a"},
		"a job's name":            {"a: {script: x, rules: [{if: '$CI_JOB_NAME == \"a\"'}]}\nb: {script: x, " + main, hidden, "undecided ?a +b"},
		"a job's name, certain":   {"a: {script: x, rules: [{if: '$CI_JOB_NAME == \"a\"'}]}", "", "created +a"},
		"a job's name, given":     {"a: {script: x, rules: [{if: '$CI_JOB_NAME == \"p\"'}]}", `"variables": [{"key": "CI_JOB_NAME", "value": "p", "origin": "project"}], ` + hidden, "created +a"},
		"a runner's name":         {"a: {script: x, rules: [{if: $CI_RUNNER_ID}, {when: always}]}", hidden, "undecided ?a"},
		"in a path":               {"a: {script: x, rules: [{exists: [$CI_PROJECT_DIR/a.yml]}]}\nb: {script: x}", hidden, "undecided ?a +b"},
		"in a variable":           {"variables: {D: $CI_PROJECT_DIR/$CI_JOB_NAME}\na: {script: x, " + main, hidden, "created +a"},
		"CI_JOB in the workflow":  {"workflow: {rules: [{if: $CI_JOB_NAME, when: never}, {when: always}]}\na: {script: x}", hidden, "created +a"},
		"a name in the workflow":  {"workflow: {rules: [{if: $CI_PIPELINE_ID, when: never}, {when: always}]}\na: {script: x}", hidden, "undecided ?a"},
		"a name in an include":    {"include: [{local: a.yml, rules: [{if: $CI_PIPELINE_ID}]}]\nb: {script: x}", hidden, "undecided"},
		"the ref":                 {"a: {script: x, only: [main]}\nb: {script: x, only: [pushes]}\nc: {script: x, only: [tags]}", noRef, "undecided ?a +b ?c"},
		"the ref, in a rule":      {"a: {script: x, " + main + "\nb: {script: x, rules: [{if: $CI_MERGE_REQUEST_ID}]}", noRef, "undecided ?a -b"},
		"the ref, of a request":   {"a: {script: x, only: [main]}\nb: {script: x, only: [merge_requests]}", noRequest, "created -a +b"},
		"a request's branch":      {"a: {script: x, rules: [{if: $CI_MERGE_REQUEST_TARGET_BRANCH_NAME}]}", noRequest, "undecided ?a"},
		"the source":              {"a: {script: x, only: [pushes]}\nb: {script: x, " + main, noSource, "undecided ?a +b"},
		"the source, in a rule":   {"a: {script: x, rules: [{if: $CI_PIPELINE_SOURCE}]}\nb: {script: x, rules: [{if: $CI_PIPELINE_TRIGGERED}]}\nc: {script: x, rules: [{if: $TRIGGER_PAYLOAD}]}", noSource, "undecided ?a ?b ?c"},
		"inputs, declared":        {spec + "a: {script: x}", inputs, "undecided"},
		"inputs, not declared":    {"a: {script: x}", inputs, "created +a"},
		"inputs, an empty header": {"spec: {}\n---\na: {script: x}", inputs, "created +a"},
		"inputs, given":           {spec + "a: {script: x}", `"inputs": {}`, "created +a"},
	} {
		p, res := run(t, c.ci, c.context)
		undecided := p.Outcome == Undecided
		if summary(p) != c.want || (res.ExitCode == diag.ExitIncomplete) != undecided {
			t.Errorf("%s: %s, exit %d, want %s: %v", name, summary(p), res.ExitCode, c.want, res.Diags.All())
		}
		if undecided && !slices.ContainsFunc(res.Diags.All(), func(d diag.Diagnostic) bool {
			return d.Code == diag.RULMissingFact && strings.Contains(d.Message, "`not_known`")
		}) && name != "an unknown environment" {
			t.Errorf("%s: no message says what to do: %v", name, res.Diags.All())
		}
	}
}

// GitLab hides a masked value in the location an error quotes: with a variable
// that may be masked, the outcome is certain and the text is not.
func TestErrorThatMayHoldAMaskedValue(t *testing.T) {
	const long, short = "include: ci/production.yml", "include: b.yml"
	for name, c := range map[string]struct{ ci, entry, message string }{
		"not known":            {long, `{"key": "NAME"}`, ""},
		"given":                {long, `{"key": "NAME", "value": "x"}`, "Local file `ci/production.yml` does not exist!"},
		"too short to be one":  {short, `{"key": "NAME"}`, "Local file `b.yml` does not exist!"},
		"no location":          {"a: {script: x, retry: nope}", `{"key": "NAME"}`, "retry config has to be either an integer or a hash"},
		"a binary location":    {"include: [{local: !!binary w6kueW1s}]", `{"key": "NAME"}`, ""},
		"what the entry holds": {"a: [", `{"key": "NAME"}`, ""},
	} {
		p, res := run(t, c.ci, `"variables": [`+c.entry+`]`)
		view := res.Diags.GitLabView()
		if p.Outcome != ConfigError || p.Message != c.message || res.ExitCode != diag.ExitInvalid || len(p.Errors) != map[bool]int{true: 0, false: 1}[c.message == ""] ||
			c.message == "" && (len(view) != 1 || view[0].GitLab != "") {
			t.Errorf("%s: %s, message %q, errors %q, exit %d, view %v", name, p.Outcome, p.Message, p.Errors, res.ExitCode, view)
		}
	}
}
