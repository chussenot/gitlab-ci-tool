package rules_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// show writes a decision as the tests compare it: its outcome, the rule that
// matched, then each clause.
func show(d prov.Decision) string {
	var b strings.Builder
	b.WriteString(d.Outcome)
	if d.Default {
		b.WriteString(" by default")
	}
	if i, ok := d.MatchedRule(); ok {
		fmt.Fprintf(&b, " by rules[%d]", i)
	}
	for _, c := range d.Clauses {
		fmt.Fprintf(&b, "; %d %s `%s` %s", c.Rule, c.Kind, c.Expr, c.Result)
		for _, v := range c.Vars {
			if v.State == prov.VarDefined {
				fmt.Fprintf(&b, " %s=%q", v.Name, v.Value)
			} else {
				fmt.Fprintf(&b, " %s=%s", v.Name, v.State)
			}
		}
		if len(c.Files) > 0 {
			fmt.Fprintf(&b, " files %s", strings.Join(c.Files, ","))
		}
		if c.Reason != "" {
			fmt.Fprintf(&b, " (%s)", c.Reason)
		}
	}
	return b.String()
}

// TestJobRules: the scenarios of the job-rules spec, and the clauses it does
// not name.
func TestJobRules(t *testing.T) {
	a := vars.Variable{Key: "A", Value: "1", Source: "job variables"}
	files := func() ([]string, error) { return []string{"Dockerfile", "src/a.rb"}, nil }
	diff := func(paths ...string) evalctx.Context {
		return evalctx.Context{ChangedPaths: evalctx.Value(paths), Diffs: map[string]evalctx.Fact[[]string]{
			"main": evalctx.Value([]string{"a", "b"}), "nope": evalctx.None[[]string](),
		}}
	}
	onDefault := func(branch string) evalctx.Context {
		c := diff("c")
		c.DefaultBranch = evalctx.Value(branch)
		return c
	}
	for _, tt := range []struct {
		job   string
		vars  vars.Collection
		facts evalctx.Context
		want  string
	}{
		// The first matching rule decides.
		{`{when: on_success, rules: [{if: $A, when: manual}, {when: always}]}`, vars.Collection{a}, evalctx.Context{},
			"when:manual by rules[0]; 0 if `$A` true A=\"1\""},
		{`{when: on_success, rules: [{if: $A}]}`, nil, evalctx.Context{},
			"excluded; 0 if `$A` false A=undefined"},
		{`{when: on_success, rules: [{if: $A, exists: {paths: [Makefile]}}]}`, vars.Collection{a}, evalctx.Context{},
			"excluded; 0 if `$A` true A=\"1\"; 0 exists `Makefile` false (no file of the repository matches (1 compared))"},
		{`{when: on_success, rules: [{if: $A, when: never}, {when: always}]}`, vars.Collection{a}, evalctx.Context{},
			"excluded by rules[0]; 0 if `$A` true A=\"1\""},
		{`{when: delayed, rules: [{}]}`, nil, evalctx.Context{}, "when:delayed by rules[0]"},
		// The keys' order is the evaluation's.
		{`{when: on_success, rules: [{exists: {paths: [Makefile]}, if: $A}]}`, nil, evalctx.Context{},
			"excluded; 0 exists `Makefile` false (no file of the repository matches (1 compared))"},
		{`{when: on_success, rules: [{variables: {X: "1"}, if: '$X == "1"'}]}`, nil, evalctx.Context{},
			"excluded; 0 if `$X == \"1\"` false X=undefined"},
		{`{when: on_success, rules: [{if: '$A == "x"'}]}`, vars.Collection{{Key: "A", Value: "$B"}, {Key: "B", Value: "x"}}, evalctx.Context{},
			"excluded; 0 if `$A == \"x\"` false A=\"$B\""},
		// GitLab logs an expression it cannot parse, and the clause is false.
		{`{when: on_success, rules: [{if: '$A =='}]}`, vars.Collection{a}, evalctx.Context{},
			"excluded; 0 if `$A ==` false (Invalid left operand)"},
		{`{when: on_success, rules: null}`, nil, evalctx.Context{}, "when:on_success by default"},
		{`{when: on_success, rules: []}`, nil, evalctx.Context{}, "excluded"},

		// changes
		{`{when: on_success, rules: [{changes: {paths: ['src/**/*', '*.md']}}]}`, nil, diff("src/a/b.rb", "x.md", "y"),
			"when:on_success by rules[0]; 0 changes `src/**/*, *.md` true files src/a/b.rb,x.md"},
		{`{when: on_success, rules: [{changes: {paths: [a]}}]}`, nil, diff(),
			"excluded; 0 changes `a` false (the diff is empty)"},
		{`{when: on_success, rules: [{changes: {paths: [a]}}]}`, nil, evalctx.New(),
			"when:on_success by rules[0]; 0 changes `a` true (GitLab has no diff for this pipeline: the clause holds)"},
		{`{when: on_success, rules: [{changes: {paths: ['$DIR/*']}}]}`, vars.Collection{{Key: "DIR", Value: "$A", Source: "job variables"}, {Key: "A", Value: "src"}}, diff("src/a"),
			"when:on_success by rules[0]; 0 changes `$DIR/*` true DIR=\"src\" files src/a"},
		{`{when: on_success, rules: [{changes: {paths: [a], compare_to: $M}}]}`, vars.Collection{{Key: "M", Value: "main"}}, diff(),
			"when:on_success by rules[0]; 0 changes `a` true M=\"main\" files a"},
		{`{when: on_success, rules: [{changes: {paths: [c], compare_to: main}}]}`, nil, evalctx.Context{Diffs: diff().Diffs},
			"excluded; 0 changes `c` false (no path of the diff against \"main\" matches (2 changed))"},
		{`{when: on_success, rules: [{changes: {paths: [a], compare_to: develop}}, {when: always}]}`, nil, diff("a"),
			"undecided; 0 changes `a` undecided (diffs[\"develop\"] is not given)"},
		{`{when: on_success, rules: [{changes: {paths: [a], compare_to: nope}}, {when: always}]}`, nil, diff("a"),
			"failed; 0 changes `a` undecided (rules:changes:compare_to is not a valid ref)"},
		// A null compare_to is the default branch.
		{`{when: on_success, rules: [{changes: {paths: [a], compare_to: null}}]}`, nil, onDefault("main"),
			"when:on_success by rules[0]; 0 changes `a` true project.default_branch=\"main\" files a"},
		{`{when: on_success, rules: [{changes: {paths: [c], compare_to: null}}]}`, nil, onDefault("main"),
			"excluded; 0 changes `c` false project.default_branch=\"main\" (no path of the diff against \"main\" matches (2 changed))"},
		{`{when: on_success, rules: [{changes: {paths: [c], compare_to: null}}]}`, nil, onDefault("trunk"),
			"undecided; 0 changes `c` undecided project.default_branch=\"trunk\" (diffs[\"trunk\"] is not given)"},
		{`{when: on_success, rules: [{changes: {regexp: '\.(rb|js)$'}}]}`, nil, diff("src/a.rb"),
			"when:on_success by rules[0]; 0 changes `regexp: \\.(rb|js)$` true files src/a.rb"},
		{`{when: on_success, rules: [{changes: {regexp: '^(?!docs/)'}}]}`, nil, diff("src/a.rb"),
			"undecided; 0 changes `regexp: ^(?!docs/)` undecided (rules:changes:regexp with a look-ahead `(?!` (offset 1) is not evaluated)"},

		// exists
		{`{when: on_success, rules: [{exists: {paths: [Dockerfile]}}]}`, nil, evalctx.Context{},
			"when:on_success by rules[0]; 0 exists `Dockerfile` true files Dockerfile"},
		{`{when: on_success, rules: [{exists: {paths: [Dockerfile, '**/*.rb', 'src/*']}}]}`, nil, evalctx.Context{},
			"when:on_success by rules[0]; 0 exists `Dockerfile, **/*.rb, src/*` true files Dockerfile,src/a.rb"},
		{`{when: on_success, rules: [{exists: {paths: []}}]}`, nil, evalctx.Context{},
			"excluded; 0 exists `` false (the clause has no pattern)"},
		{`{when: on_success, rules: [{exists: {regexp: '^src/'}}]}`, nil, evalctx.Context{},
			"when:on_success by rules[0]; 0 exists `regexp: ^src/` true files src/a.rb"},
		{`{when: on_success, rules: [{exists: {paths: [a.yml], project: group/lib}}]}`, nil, evalctx.Context{},
			"undecided; 0 exists `a.yml` undecided (rules:exists:project (another project's tree) is not evaluated)"},

		// The first undecided clause ends the decision.
		{`{when: on_success, rules: [{if: $A}, {if: '$MSG =~ /x/'}]}`, vars.Collection{a}, evalctx.Context{},
			"when:on_success by rules[0]; 0 if `$A` true A=\"1\""},
		{`{when: on_success, rules: [{if: '$MSG =~ /x/'}, {if: $A}]}`, vars.Collection{a}, evalctx.Context{},
			"undecided; 0 if `$MSG =~ /x/` undecided MSG=unknown (MSG is not given)"},
	} {
		r := rules.Job(node(t, tt.job), rules.Context{Facts: tt.facts, Label: "ctx", Variables: tt.vars, Files: files, Undetermined: func(n string) bool { return n == "MSG" }})
		if got := show(r.Decision); got != tt.want {
			t.Errorf("%s\n got %s\nwant %s", tt.job, got, tt.want)
		}
	}
}

// TestJobRegexp: a regexp the tool does not read as GitLab does is not decided,
// and one GitLab refuses once expanded fails the job.
func TestJobRegexp(t *testing.T) {
	ctx := rules.Context{
		Variables: vars.Collection{{Key: "MANY", Value: "[{1001}]"}},
		Facts:     evalctx.Context{Diffs: map[string]evalctx.Fact[[]string]{"main": evalctx.Value([]string{"src/a.rb", "\u00e9t\u00e9/a"})}},
		Files:     func() ([]string, error) { return []string{"yml"}, nil },
	}
	for _, tt := range []struct{ rule, outcome, err string }{
		{`{exists: {regexp: '^y{001}ml$'}}`, "undecided", "rules:exists:regexp with the repeat `{001}` (offset 2) is not evaluated"},
		{`{changes: {regexp: '^.t./', compare_to: main}}`, "undecided",
			"rules:changes:regexp with compare_to on a path that is not ASCII (GitLab matches its bytes) is not evaluated"},
		{`{exists: {regexp: '^$MANY'}}`, "failed", "rules:exists:regexp is invalid: repeats 1001 times, over the 1000 limit: /^[{1001}]/"},
	} {
		r := rules.Job(node(t, `{when: on_success, rules: [`+tt.rule+`]}`), ctx)
		if r.Decision.Outcome != tt.outcome || r.Err == nil || r.Err.Error() != tt.err {
			t.Errorf("%s: %s, %v; want %s, %s", tt.rule, r.Decision.Outcome, r.Err, tt.outcome, tt.err)
		}
	}
}

// TestComparisons: the trace of an if lists what it compared, so that a
// compound expression says which half was false (ADR-0015). What || skips is
// not there, and a pattern read from a variable is the string that was read.
func TestComparisons(t *testing.T) {
	v := vars.Collection{{Key: "A", Value: "x", Source: "job variables"}, {Key: "B", Value: "z", Source: "job variables"}, {Key: "P", Value: "/^y/", Source: "job variables"}}
	for src, want := range map[string]string{
		`$A == "x" && $B =~ $P`:    `3 "x"[A] == "x"[] true; 16 "z"[B] =~ "/^y/"[P] false`,
		`$A == "x" || $B == "y"`:   `3 "x"[A] == "x"[] true`,
		`$A != null && $B =~ "az"`: `3 "x"[A] != nil[] true; 17 "z"[B] =~ "az"[] as text true`,
		`$A`:                       ``,
	} {
		r := rules.Job(node(t, "{when: on_success, rules: [{if: '"+src+"'}]}"), rules.Context{Variables: v})
		var got []string
		for _, c := range r.Decision.Clauses[0].Comparisons {
			s := fmt.Sprintf("%d %s[%s] %s %s[%s]", c.Offset, c.Left, c.Left.Variable, c.Op, c.Right, c.Right.Variable)
			if c.AsText {
				s += " as text"
			}
			got = append(got, fmt.Sprintf("%s %t", s, c.Result))
		}
		if strings.Join(got, "; ") != want {
			t.Errorf("%s\n got %s\nwant %s", src, strings.Join(got, "; "), want)
		}
	}
}

// TestJobAttributes: what the rule that matched changes, and what it leaves.
func TestJobAttributes(t *testing.T) {
	build := `{name: a, when: %s, allow_failure: false, scheduling_type: stage, interruptible: true, options: {script: [x], allow_failure_criteria: {exit_codes: [1]}}, rules: [%s]}`
	for _, tt := range []struct{ when, rule, want string }{
		{"on_success", `{when: manual}`, "when=manual allow_failure=false scheduling_type=stage interruptible=true criteria=true start_in= needs="},
		{"manual", `{allow_failure: true}`, "when=manual allow_failure=true scheduling_type=stage interruptible=true criteria=false start_in= needs="},
		{"manual", `{allow_failure: false}`, "when=manual allow_failure=false scheduling_type=stage interruptible=true criteria=false start_in= needs="},
		{"on_success", `{when: delayed, start_in: 1 day, interruptible: false}`, "when=delayed allow_failure=false scheduling_type=stage interruptible=false criteria=true start_in=1 day needs="},
		{"on_success", `{needs: {job: [{name: b}]}}`, "when=on_success allow_failure=false scheduling_type=dag interruptible=true criteria=true start_in= needs=1"},
		{"on_success", `{needs: {job: []}}`, "when=on_success allow_failure=false scheduling_type=stage interruptible=true criteria=true start_in= needs=0"},
	} {
		r := rules.Job(node(t, fmt.Sprintf(build, tt.when, tt.rule)), rules.Context{})
		get := func(n *tree.Node, key string) string {
			v, ok := n.Get(key)
			switch {
			case !ok:
				return ""
			case v.Kind() == tree.KindSeq:
				return fmt.Sprint(v.Len())
			}
			if err := v.Derivation().Check(); err != nil {
				t.Errorf("%s: %s: %v", tt.rule, key, err)
			}
			return tree.TextOf(v, false).String()
		}
		at := r.Attributes
		options, _ := at.Get("options")
		_, criteria := options.Get("allow_failure_criteria")
		got := fmt.Sprintf("when=%s allow_failure=%s scheduling_type=%s interruptible=%s criteria=%v start_in=%s needs=%s",
			get(at, "when"), get(at, "allow_failure"), get(at, "scheduling_type"), get(at, "interruptible"), criteria, get(options, "start_in"), get(at, "needs_attributes"))
		if got != tt.want {
			t.Errorf("%s\n got %s\nwant %s", tt.rule, got, tt.want)
		}
	}
	// The variables are given apart, with where they were set.
	r := rules.Job(node(t, `{when: on_success, rules: [{variables: {X: "1"}}]}`), rules.Context{})
	if len(r.Variables) != 1 || r.Variables[0].Key != "X" || r.Variables[0].Source != "rules:variables" || r.Rule == nil {
		t.Errorf("variables %+v", r.Variables)
	}
	// Out of the pipeline, or not known to be in it: nothing.
	for _, rule := range []string{`{when: never}`, `{if: $X}`, `{exists: {paths: [x], project: a/b}}`} {
		if r := rules.Job(node(t, `{when: on_success, rules: [`+rule+`]}`), rules.Context{}); r.Attributes != nil {
			t.Errorf("%s: %s has attributes", rule, r.Decision.Outcome)
		}
	}
}

// TestPolicies: the scenarios of the only-except spec, and every name a
// pipeline source and a kind of ref have.
func TestPolicies(t *testing.T) {
	branch := func(source, name string) evalctx.Context {
		return evalctx.Context{Project: "group/app", Pipeline: &evalctx.Pipeline{Source: source, Branch: name}}
	}
	tag := evalctx.Context{Pipeline: &evalctx.Pipeline{Source: "push", Tag: "v1"}}
	mr := evalctx.Context{Pipeline: &evalctx.Pipeline{Source: "merge_request_event", MergeRequest: &evalctx.MergeRequest{}}}
	diff := func(paths ...string) evalctx.Context {
		c := branch("push", "main")
		c.ChangedPaths = evalctx.Value(paths)
		return c
	}
	noDiff := branch("push", "main")
	noDiff.ChangedPaths = evalctx.None[[]string]()
	kube := func(on bool) evalctx.Context {
		c := branch("push", "main")
		c.KubernetesActive = evalctx.Value(on)
		return c
	}
	v := vars.Collection{{Key: "B", Value: "1", Source: "job variables"}, {Key: "DIR", Value: "src"}}
	const reads = ` pipeline.tag=undefined pipeline.branch="main" pipeline.source="push"`
	for _, tt := range []struct {
		job   string
		facts evalctx.Context
		want  string
	}{
		{`{only: {refs: [main], variables: [$RELEASE]}}`, branch("push", "main"),
			"excluded; 0 only `refs: main` true" + reads + " (`main` matches); 1 only `variables: $RELEASE` false RELEASE=undefined"},
		{`{only: {refs: [branches]}}`, branch("push", "main"),
			"when:on_success; 0 only `refs: branches` true pipeline.tag=undefined pipeline.branch=\"main\" (`branches` matches)"},
		{`{only: {refs: [branches, tags]}}`, mr,
			"excluded; 0 only `refs: branches, tags` false pipeline.tag=undefined pipeline.branch=undefined pipeline.source=\"merge_request_event\""},
		{`{only: {refs: [tags]}, except: {refs: [/^v/]}}`, tag,
			"excluded; 0 only `refs: tags` true pipeline.tag=\"v1\" (`tags` matches); 0 except `refs: /^v/` true pipeline.tag=\"v1\" pipeline.branch=undefined pipeline.source=\"push\" (`/^v/` matches)"},
		{`{only: {refs: [/^release-.*$/]}}`, branch("push", "main"), "excluded; 0 only `refs: /^release-.*$/` false" + reads},
		{`{only: {refs: [feature]}}`, mr,
			"excluded; 0 only `refs: feature` false pipeline.tag=undefined pipeline.branch=undefined pipeline.source=\"merge_request_event\""},
		{`{only: {refs: [main@group/app]}}`, branch("push", "main"),
			"when:on_success; 0 only `refs: main@group/app` true project.full_path=\"group/app\"" + reads + " (`main@group/app` matches)"},
		{`{only: {refs: [main@group/fork, main@]}}`, branch("push", "main"),
			"excluded; 0 only `refs: main@group/fork, main@` false project.full_path=\"group/app\""},
		{`{only: {refs: [main@group/app]}}`, evalctx.Context{Pipeline: &evalctx.Pipeline{Source: "push", Branch: "main"}},
			"undecided; 0 only `refs: main@group/app` undecided project.full_path=unknown (project.full_path is not given)"},
		{`{only: {variables: [$A, $B]}}`, branch("push", "main"),
			"when:on_success; 0 only `variables: $A, $B` true A=undefined B=\"1\""},
		{`{only: {variables: [$MSG, $B]}}`, branch("push", "main"),
			"undecided; 0 only `variables: $MSG, $B` undecided MSG=unknown (MSG is not given)"},
		{`{except: {changes: [docs/*]}}`, noDiff,
			"excluded; 0 except `changes: docs/*` true (GitLab has no diff for this pipeline: the policy holds)"},
		{`{except: {changes: [docs/*]}}`, branch("push", "main"),
			"undecided; 0 except `changes: docs/*` undecided (changed_paths is not given)"},
		{`{only: {changes: ['$DIR/*']}}`, diff("src/a"), "excluded; 0 only `changes: $DIR/*` false (no path of the diff matches)"},
		{`{only: {changes: ['src/*']}}`, diff("b", "src/a"), "when:on_success; 0 only `changes: src/*` true files src/a"},
		{`{only: {changes: ['*']}}`, diff(), "excluded; 0 only `changes: *` false (the diff is empty)"},
		{`{only: {kubernetes: active}}`, kube(true), "when:on_success; 0 only `kubernetes: active` true project.kubernetes_active=\"true\""},
		{`{only: {kubernetes: active}}`, kube(false), "excluded; 0 only `kubernetes: active` false project.kubernetes_active=\"false\""},
		{`{only: {kubernetes: active}}`, branch("push", "main"),
			"undecided; 0 only `kubernetes: active` undecided project.kubernetes_active=unknown (project.kubernetes_active is not given)"},
		{`{only: {refs: [tags], kubernetes: null}}`, tag,
			"undecided; 0 only `kubernetes: null` undecided (a null `only:kubernetes` (GitLab raises NoMethodError) is not evaluated)"},
		{`{only: {refs: [main]}}`, evalctx.Context{}, "undecided; 0 only `refs: main` undecided (pipeline is not given)"},
		{`{only: {refs: null}}`, branch("push", "main"), "excluded; 0 only `refs: ` false"},
	} {
		job := strings.Replace(tt.job, "{", "{when: on_success, ", 1)
		r := rules.Job(node(t, job), rules.Context{Facts: tt.facts, Label: "ctx", Variables: v, Undetermined: func(n string) bool { return n == "MSG" }})
		if got := show(r.Decision); got != tt.want {
			t.Errorf("%s\n got %s\nwant %s", tt.job, got, tt.want)
		}
	}

	// Policy::Refs compares the source, without `_event`, and its plural.
	names := map[string][]string{
		"push": {"push", "pushes"}, "web": {"web", "webs"}, "trigger": {"trigger", "triggers"}, "schedule": {"schedule", "schedules"},
		"api": {"api", "apis"}, "pipeline": {"pipeline", "pipelines"}, "webide": {"webide", "webides"},
		"merge_request_event": {"merge_request", "merge_requests"},
	}
	for source := range names {
		facts := branch(source, "x")
		if source == "merge_request_event" {
			facts = mr
		}
		for of, forms := range names {
			for _, name := range append(slices.Clone(forms), "merge_request_event") {
				r := rules.Job(node(t, "{when: on_success, only: {refs: ["+name+"]}}"), rules.Context{Facts: facts})
				if want := of == source && name != "merge_request_event"; r.Err != nil || (r.Decision.Outcome == "when:on_success") != want {
					t.Errorf("only: [%s] in a %s pipeline: %s %v", name, source, r.Decision.Outcome, r.Err)
				}
			}
		}
	}
}

// TestDefaultOnly: a decision by the `only` GitLab injects has no clause, and
// its context says what decided.
func TestDefaultOnly(t *testing.T) {
	build := node(t, `{name: a, when: on_success}`)
	inject := tree.Meta{Deriv: prov.Inject(prov.StageComposed, prov.InjectDetail{Reason: "default only"})}
	b := build.Map().Builder()
	refs := tree.NewMapBuilder(1)
	refs.Set(tree.NewSym("refs", inject), tree.NewSeq([]*tree.Node{tree.NewStr("branches", inject), tree.NewStr("tags", inject)}, inject))
	b.Set(tree.NewSym("only", inject), tree.NewMap(refs.Freeze(), inject))
	build = build.WithMap(b.Freeze())
	for want, p := range map[string]*evalctx.Pipeline{
		"when:on_success by default": {Source: "push", Tag: "v1"},
		"excluded by default":        {Source: "merge_request_event", MergeRequest: &evalctx.MergeRequest{}},
	} {
		r := rules.Job(build, rules.Context{Facts: evalctx.Context{Pipeline: p}, Label: "ctx"})
		if got := show(r.Decision); got != want || len(r.Decision.Context.Read) == 0 || r.Decision.Context.Label != "ctx" || len(r.Decision.Clauses) != 0 {
			t.Errorf("%s: %s, read %+v", want, got, r.Decision.Context.Read)
		}
	}
}

// TestWorkflow: the scenarios of the workflow-rules spec that rules decide.
func TestWorkflow(t *testing.T) {
	facts := evalctx.Context{Diffs: map[string]evalctx.Fact[[]string]{"nope": evalctx.None[[]string]()}}
	for src, want := range map[string]string{
		`{}`:                           "included by default",
		`{rules: null}`:                "included by default",
		`{rules: [{if: $B}]}`:          "included by rules[0]; 0 if `$B` true B=\"1\"",
		`{rules: [{if: $NO}]}`:         "excluded; 0 if `$NO` false NO=undefined",
		`{rules: [{when: never}, {}]}`: "excluded by rules[0]",
		`{rules: [{when: always}]}`:    "included by rules[0]",
		`{rules: [{when: always}, ~]}`: "undecided",
		`{rules: [{if: $MSG}, {}]}`:    "undecided; 0 if `$MSG` undecided MSG=unknown (MSG is not given)",
		`{rules: [{changes: {paths: [a], compare_to: nope}}, {}]}`: "excluded; 0 changes `a` undecided (rules:changes:compare_to is not a valid ref)",
		// GitLab filters the pipeline, although the rule after it would match.
		`{rules: [{if: $NO}, {exists: {regexp: '^$MANY'}, variables: {A: b}}, {when: always}]}`: "excluded; 0 if `$NO` false NO=undefined; 1 exists `regexp: ^$MANY` undecided MANY=\"[{1001}]\" (rules:exists:regexp is invalid: repeats 1001 times, over the 1000 limit: /^[{1001}]/)",
	} {
		r := rules.Workflow(node(t, src), rules.Context{Facts: facts, Variables: vars.Collection{{Key: "B", Value: "1", Source: "global variables"}, {Key: "MANY", Value: "[{1001}]"}}, Undetermined: func(n string) bool { return n == "MSG" }, Files: func() ([]string, error) { return []string{"a"}, nil }})
		if got := show(r.Decision); got != want {
			t.Errorf("%s\n got %s\nwant %s", src, got, want)
		}
		var parse *rules.ParseError
		if errors.As(r.Err, &parse) != strings.Contains(want, "(rules:") || parse != nil && r.Variables != nil {
			t.Errorf("%s: %v, variables %v", src, r.Err, r.Variables)
		}
	}
	r := rules.Workflow(node(t, `{rules: [{variables: {KIND: release}}]}`), rules.Context{})
	if len(r.Variables) != 1 || r.Variables[0].Source != "workflow:rules:variables" {
		t.Errorf("variables %+v", r.Variables)
	}
	if r := rules.Workflow(nil, rules.Context{}); show(r.Decision) != "included by default" {
		t.Errorf("no workflow: %s", show(r.Decision))
	}
}
