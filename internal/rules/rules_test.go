package rules_test

import (
	"errors"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

func ruleList(t *testing.T, src string) []*tree.Node {
	t.Helper()
	doc, diags := yamlx.LoadDocument([]byte("r: "+src), yamlx.Options{})
	if doc == nil {
		t.Fatalf("yaml %q: %v", src, diags)
	}
	v, _ := doc.Get("r")
	var out []*tree.Node
	for _, n := range v.Items() {
		out = append(out, n)
	}
	return out
}

func TestMatch(t *testing.T) {
	ctx := rules.Context{
		Variables:    vars.Collection{{Key: "A", Value: "1"}, {Key: "DIR", Value: "ci"}},
		Files:        func() ([]string, error) { return []string{"ci/a.yml", "README.md"}, nil },
		ChangedPaths: []string{"ci/a.yml"},
	}
	tests := []struct {
		rules string
		index int
		when  string
	}{
		{`[{if: '$A == "1"'}]`, 0, ""},
		{`[{if: $NOPE}, {if: $A, when: never}]`, 1, "never"},
		{`[{if: $NOPE}]`, -1, ""},
		{`[{exists: {paths: [$DIR/*.yml]}}]`, 0, ""},
		{`[{exists: {paths: [docs/*.md]}}]`, -1, ""},
		{`[{if: $A, exists: {paths: [nope]}}, {changes: {paths: [ci/**/*]}}]`, 1, ""},
		{`[{changes: {paths: [docs/*]}}]`, -1, ""},
	}
	for _, tt := range tests {
		i, when, err := rules.Match(ruleList(t, tt.rules), ctx)
		if err != nil || i != tt.index || when != tt.when {
			t.Errorf("%s: %d %q %v, want %d %q", tt.rules, i, when, err, tt.index, tt.when)
		}
	}
	// Unknown changed paths make changes true; no project makes exists false.
	unknown := rules.Context{}
	if i, _, err := rules.Match(ruleList(t, `[{changes: {paths: [x]}}]`), unknown); i != 0 || err != nil {
		t.Errorf("changes with unknown paths: %d %v", i, err)
	}
	if i, _, err := rules.Match(ruleList(t, `[{exists: {paths: [x]}}]`), unknown); i != -1 || err != nil {
		t.Errorf("exists without a project: %d %v", i, err)
	}
	var u *rules.UnsupportedError
	if _, _, err := rules.Match(ruleList(t, `[{changes: {paths: [x], compare_to: main}}]`), ctx); !errors.As(err, &u) {
		t.Errorf("compare_to: %v", err)
	}
}

// TestNULMessage: the message of a glob or path fnmatch refuses shows a
// masked variable's value, expanded or written, in its MaskSecret form.
func TestNULMessage(t *testing.T) {
	const secret = "S3cr3tV4lue"
	for _, tt := range []struct{ rules, path, want string }{
		{`[{changes: {paths: ["$DIR/*\0"]}}]`, "a.yml", `File.fnmatch?("ci/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{changes: {paths: ["$TOKEN/*\0"]}}]`, "a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{exists: {paths: ["$TOKEN/*\0"]}}]`, "a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "a.yml"): fnmatch: string contains null byte`},
		{`[{changes: {paths: ["S3cr3tV4lue/*\0"]}}]`, "S3cr3tV4lue/a.yml", `File.fnmatch?("[MASKED]xxx/*\x00", "[MASKED]xxx/a.yml"): fnmatch: string contains null byte`},
	} {
		_, _, err := rules.Match(ruleList(t, tt.rules), rules.Context{
			Variables:    vars.Collection{{Key: "TOKEN", Value: secret, Masked: true}, {Key: "DIR", Value: "ci"}},
			Files:        func() ([]string, error) { return []string{tt.path}, nil },
			ChangedPaths: []string{tt.path},
		})
		var u *rules.UnsupportedError
		if !errors.As(err, &u) || u.What != tt.want {
			t.Errorf("%s: %v\nwant %s", tt.rules, err, tt.want)
		}
	}
}
