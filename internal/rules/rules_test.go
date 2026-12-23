package rules_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

func node(t *testing.T, src string) *tree.Node {
	t.Helper()
	doc, diags := yamlx.LoadDocument([]byte("r: "+src), yamlx.Options{})
	if doc == nil {
		t.Fatalf("yaml %q: %v", src, diags)
	}
	v, _ := doc.Get("r")
	return v
}

// include evaluates the rules of an include: the index of the rule that
// matched, -1 for none, and whether it is included.
func include(t *testing.T, src string, ctx rules.Context) (int, bool, error) {
	t.Helper()
	r := rules.Include(prov.KeyPath("include"), node(t, src), ctx)
	i, _ := r.Decision.MatchedRule()
	return i, r.Decision.Outcome == prov.OutcomeIncluded, r.Err
}

func TestMatch(t *testing.T) {
	ctx := rules.Context{
		Variables: vars.Collection{
			{Key: "A", Value: "1"}, {Key: "DIR", Value: "ci"}, {Key: "NESTED", Value: "$DIR/${SUB}a"},
			{Key: "RAW", Value: "$DIR", Raw: true},
		},
		Files: func() ([]string, error) { return []string{"README.md", "ci/a.yml", "ci/b/c.rb"}, nil },
		Facts: evalctx.Context{ChangedPaths: evalctx.Value([]string{"ci/a.yml"})},
	}
	tests := []struct {
		rules    string
		index    int
		included bool
	}{
		{`[{if: '$A == "1"'}]`, 0, true},
		{`[{if: $NOPE}, {if: $A, when: never}]`, 1, false},
		{`[{if: $NOPE}]`, -1, false},
		{`[{}]`, 0, true},
		{`[{exists: {paths: [$DIR/*.yml]}}]`, 0, true},
		{`[{exists: {paths: [docs/*.md]}}]`, -1, false},
		{`[{exists: {paths: [ci/]}}]`, 0, true},
		{`[{exists: {paths: ["**/*.rb"]}}]`, 0, true},
		{`[{exists: {paths: ["*.rb"]}}]`, -1, false}, // the root's files only
		{`[{exists: {paths: ["*.rb", "x/y"]}}]`, -1, false},
		{`[{exists: {paths: [], project: a/b}}]`, -1, false},
		{`[{if: $A, exists: {paths: [nope]}}, {changes: {paths: [ci/**/*]}}]`, 1, true},
		{`[{changes: {paths: [docs/*]}}]`, -1, false},
		{`[{changes: {paths: []}}]`, -1, false},
		// expand_existing over the sorted and expanded variables: a reference
		// to nothing is dropped inside a value and kept in the pattern; a raw
		// value is not expanded.
		{`[{changes: {paths: ["${NESTED}.yml"]}}]`, 0, true},
		{`[{changes: {paths: ["$NOPE/a.yml"]}}]`, -1, false},
		{`[{changes: {paths: ["$RAW/a.yml"]}}]`, -1, false},
		// Ruby regular expressions.
		{`[{changes: {regexp: '^$DIR/\w+\.(yml|yaml)$'}}]`, 0, true},
		{`[{changes: {regexp: '^docs/'}}]`, -1, false},
		{`[{exists: {regexp: '^ci/b/'}}]`, 0, true},
		{`[{exists: {regexp: '^b/'}}]`, -1, false},
	}
	for _, tt := range tests {
		i, included, err := include(t, tt.rules, ctx)
		if err != nil || i != tt.index || included != tt.included {
			t.Errorf("%s: %d %v %v, want %d %v", tt.rules, i, included, err, tt.index, tt.included)
		}
	}
	// A circular reference anywhere leaves every value as it is.
	ctx.Variables = append(ctx.Variables, vars.Variable{Key: "X", Value: "$Y"}, vars.Variable{Key: "Y", Value: "$X"})
	if i, _, err := include(t, `[{changes: {paths: ["${NESTED}.yml"]}}, {changes: {paths: ["$DIR/*"]}}]`, ctx); i != 1 || err != nil {
		t.Errorf("with a circular reference: %d %v, want 1", i, err)
	}
	// No diff makes changes true, its pattern unread; no project makes exists
	// false; and so does an empty diff.
	for _, tt := range []struct {
		rules string
		facts evalctx.Context
		index int
	}{
		{`[{changes: {paths: [x]}}]`, evalctx.New(), 0},
		{`[{changes: {regexp: '(?!x)'}}]`, evalctx.New(), 0},
		{`[{exists: {paths: [x]}}]`, evalctx.New(), -1},
		{`[{exists: {regexp: x}}]`, evalctx.New(), -1},
		{`[{changes: {paths: [x]}}]`, evalctx.Context{ChangedPaths: evalctx.Value([]string{})}, -1},
		{`[{changes: {regexp: '(?!x)'}}]`, evalctx.Context{ChangedPaths: evalctx.Value([]string{})}, -1},
	} {
		if i, _, err := include(t, tt.rules, rules.Context{Facts: tt.facts}); i != tt.index || err != nil {
			t.Errorf("%s: %d %v, want %d", tt.rules, i, err, tt.index)
		}
	}
	// 50 000 comparisons are made, one more is not.
	many := make([]string, 25_001)
	for i := range many {
		many[i] = fmt.Sprintf("f%05d", i)
	}
	for _, tt := range []struct {
		rules string
		files []string
		index int
	}{
		{`[{changes: {paths: [a, b]}}]`, many[:25_000], -1},
		{`[{changes: {paths: [a, b]}}]`, many, 0},
		{`[{exists: {paths: ["a*", "b*"]}}]`, many[:25_000], -1},
		{`[{exists: {paths: ["a*", "b*"]}}]`, many, 0},
		{`[{exists: {paths: [a, b]}}]`, many, -1}, // exact ones are not counted
	} {
		ctx := rules.Context{Facts: evalctx.Context{ChangedPaths: evalctx.Value(tt.files)}, Files: func() ([]string, error) { return tt.files, nil }}
		if i, _, err := include(t, tt.rules, ctx); i != tt.index || err != nil {
			t.Errorf("%s on %d files: %d %v, want %d", tt.rules, len(tt.files), i, err, tt.index)
		}
	}
}

// TestUndecided: a clause reading a fact the context does not give ends the
// decision; a clause not reached does not.
func TestUndecided(t *testing.T) {
	ctx := rules.Context{
		Variables: vars.Collection{
			{Key: "A", Value: "1"}, {Key: "INM", Value: "x/$M"}, {Key: "P", Need: "pipeline.ref_protected"},
			{Key: "LONG", Value: strings.Repeat("a", 250)}, {Key: "MANY", Value: "[{1001}]"},
		},
		Undetermined: func(name string) bool { return name == "M" },
		Facts: evalctx.Context{Diffs: map[string]evalctx.Fact[[]string]{
			"1": evalctx.Value([]string{"x"}), "gone": evalctx.None[[]string](),
			"accents": evalctx.Value([]string{"src/a.rb", "été/à.md"}),
		}},
		Files: func() ([]string, error) { return []string{"x"}, nil },
	}
	for src, want := range map[string]string{
		`[{if: $M}]`:                                  "M is not given",
		`[{if: '$M == "x" || $A'}]`:                   "M is not given",
		`[{if: $P}]`:                                  "P is not known: the context does not give pipeline.ref_protected",
		`[{exists: {paths: [$M]}}]`:                   "M is not given",
		`[{exists: {paths: [$INM]}}]`:                 "M is not given",
		`[{exists: {regexp: $INM}}]`:                  "M is not given",
		`[{changes: {paths: [x]}}]`:                   "changed_paths is not given",
		`[{changes: {paths: [x], compare_to: main}}]`: `diffs["main"] is not given`,
		`[{changes: {paths: [x], compare_to: $M}}]`:   "M is not given",
	} {
		r := rules.Include(prov.Path{}, node(t, src), ctx)
		var u *rules.UndecidedError
		if !errors.As(r.Err, &u) || u.Error() != want || r.Decision.Outcome != prov.OutcomeUndecided {
			t.Errorf("%s: %s, %v; want undecided, %s", src, r.Decision.Outcome, r.Err, want)
		}
	}
	for src, index := range map[string]int{
		`[{if: $A}, {if: $M}]`:                      0,
		`[{if: '$NOPE && $M'}]`:                     -1,
		`[{changes: {paths: [x], compare_to: $A}}]`: 0,
		`[{changes: {paths: [y], compare_to: $A}}]`: -1,
	} {
		if i, _, err := include(t, src, ctx); err != nil || i != index {
			t.Errorf("%s: %d %v, want %d", src, i, err, index)
		}
	}
	for src, want := range map[string]string{
		`[{changes: {paths: [x], compare_to: gone}}]`:            "rules:changes:compare_to is not a valid ref",
		`[{changes: {regexp: "${LONG}bcdefg", compare_to: $A}}]`: "rules:changes:regexp is too long (maximum is 255 characters after variable expansion)",
		`[{exists: {regexp: "${LONG}bcdefg"}}]`:                  "rules:exists:regexp is too long (maximum is 255 characters after variable expansion)",
		`[{exists: {regexp: 'a$MANY'}}]`:                         "rules:exists:regexp is invalid: repeats 1001 times, over the 1000 limit: /a[{1001}]/",
		`[{changes: {regexp: '$MANY', compare_to: accents}}]`:    "rules:changes:regexp is invalid: repeats 1001 times, over the 1000 limit: /[{1001}]/",
	} {
		r := rules.Include(prov.Path{}, node(t, src), ctx)
		var p *rules.ParseError
		if !errors.As(r.Err, &p) || p.Message != want || r.Decision.Outcome != prov.OutcomeFailed {
			t.Errorf("%s: %s, %v; want failed, %s", src, r.Decision.Outcome, r.Err, want)
		}
	}
	// GitLab matches the paths since compare_to as bytes, but globs as text.
	if i, _, err := include(t, `[{changes: {paths: ["?t?/*"], compare_to: accents}}]`, ctx); err != nil || i != 0 {
		t.Errorf("a glob with compare_to on a path that is not ASCII: %d %v", i, err)
	}
	for src, want := range map[string]string{
		`[{changes: {regexp: '^.t./', compare_to: accents}}]`: "rules.regexp: rules:changes:regexp with compare_to on a path that is not ASCII (GitLab matches its bytes)",
		`[{changes: {paths: [x], compare_to: null}}]`:         "include.rules: a null rules:changes:compare_to (GitLab compares with the default branch)",
		`[{changes: {regexp: null, compare_to: $A}}]`:         "rules.regexp: a null rules:changes:regexp (GitLab raises NoMethodError)",
		`[{changes: {regexp: '(?!a)', compare_to: $A}}]`:      "rules.regexp: rules:changes:regexp with a look-ahead `(?!` (offset 0)",
		`[{exists: {regexp: '\s'}}]`:                          "rules.regexp: rules:exists:regexp with the escape `\\s` (offset 0)",
		`[{exists: {paths: [x], project: a/b}}]`:              "include.rules: rules:exists:project (another project's tree)",
		`[{exists: {regexp: x, project: a/b}}]`:               "include.rules: rules:exists:project (another project's tree)",
	} {
		r := rules.Include(prov.Path{}, node(t, src), ctx)
		var u *rules.UnsupportedError
		if !errors.As(r.Err, &u) || u.Feature+": "+u.What != want || r.Decision.Outcome != prov.OutcomeUndecided {
			t.Errorf("%s: %s, %v; want undecided, %s", src, r.Decision.Outcome, r.Err, want)
		}
	}
}

// TestNULMessage: the message of a glob or path fnmatch refuses shows a
// masked variable's value, expanded or written, in its MaskSecret form.
func TestNULMessage(t *testing.T) {
	const secret = "S3cr3tV4lue"
	for _, tt := range []struct{ rules, path, want string }{
		{`[{changes: {regexp: '$TOKEN(?!x)'}}]`, "a.yml", "rules:changes:regexp with a construct outside the subset, in a pattern holding a masked value,"},
		{`[{changes: {regexp: '$TOKEN{1001}'}}]`, "a.yml", "rules:changes:regexp with a construct outside the subset, in a pattern holding a masked value,"},
		{`[{changes: {paths: ["$DIR/*\0"]}}]`, "a.yml", `File.fnmatch?("ci/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{changes: {paths: ["$TOKEN/*\0"]}}]`, "a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{changes: {paths: ["$IN/*\0"]}}]`, "a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{exists: {paths: ["$TOKEN/*\0"]}}]`, "a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{changes: {paths: ["S3cr3tV4lue/*\0"]}}]`, "S3cr3tV4lue/a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "[MASKED]xxx/a.yml"): fnmatch: string contains null byte`},
	} {
		_, _, err := include(t, tt.rules, rules.Context{
			Variables: vars.Collection{{Key: "TOKEN", Value: secret, Masked: true}, {Key: "DIR", Value: "ci"}, {Key: "IN", Value: "$TOKEN"}},
			Files:     func() ([]string, error) { return []string{tt.path}, nil },
			Facts:     evalctx.Context{ChangedPaths: evalctx.Value([]string{tt.path})},
		})
		var u *rules.UnsupportedError
		if !errors.As(err, &u) || u.What != tt.want {
			t.Errorf("%s: %v\nwant %s", tt.rules, err, tt.want)
		}
	}
}
