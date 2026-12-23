package invariants_test

import (
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// TestContextInputs: inputs a --context file gives, one of each JSON type,
// break no invariant, and each value keeps a parse of the context file at the
// place it is written.
func TestContextInputs(t *testing.T) {
	ctx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "variables": [{"key": "INPUTS", "value": "é"}],
 "inputs": {"image": "overridden by the later key"},
 "inputs": {
  "image": "é \"x\" \/ y", "stage":"tést",
	"tries" : 2, "big": 123456789012345678901234567890, "ratio": 1.5e0,
  "lax": true,
  "tags": ["a", null, "b"],
  "rules": [{"if": "$X", "variables": {"DEEP": "é", "DEEP": "z"}}, {}, []]
 }}`))
	if err != nil {
		t.Fatal(err)
	}
	in := input{opts: engine.Options{Context: &ctx}, files: map[string]string{"a.yml": "other:\n  script: echo\n", ".gitlab-ci.yml": `spec:
  inputs:
    image:
    stage:
    tries: {type: number}
    big: {type: number}
    ratio: {type: number}
    lax: {type: boolean}
    tags: {type: array}
    rules: {type: array}
---
include: a.yml
job:
  script: echo
  image: $[[ inputs.image ]]
  variables: {STAGE: "$[[ inputs.stage ]]", BIG: "$[[ inputs.big ]]", RATIO: "$[[ inputs.ratio ]]"}
  retry: $[[ inputs.tries ]]
  allow_failure: $[[ inputs.lax ]]
  tags: $[[ inputs.tags ]]
  rules: $[[ inputs.rules ]]
`}}
	res := in.run()
	root, ok := res.Snapshot(prov.StageMerged)
	if !ok {
		t.Fatalf("no merged snapshot: %v", res.Diags.All())
	}
	report(t, invariants.Check(res))
	var docs []string
	for _, d := range res.Registry.Docs() {
		docs = append(docs, d.Location)
	}
	if got := strings.Join(docs, " "); got != ".gitlab-ci.yml --context a.yml" {
		t.Errorf("documents %q: want the root first, then the context file", got)
	}

	for path, want := range map[string]string{
		"job.image":                   "4:12",
		"job.variables.STAGE":         "4:36",
		"job.variables.BIG":           "5:22",
		"job.variables.RATIO":         "5:63",
		"job.retry":                   "5:12",
		"job.allow_failure":           "6:10",
		"job.tags":                    "7:11",
		"job.tags[2]":                 "7:23",
		"job.rules[0]":                "8:13",
		"job.rules[0].variables.DEEP": "8:61",
	} {
		found := false
		for _, o := range get(t, root, path).Derivation().Origins() {
			sp, _ := o.Pos()
			doc, _ := res.Registry.Get(sp.Doc())
			if o.Op() == prov.OpParse && doc.Location == "--context" {
				found = true
				if got := sp.Start.String(); got != doc.ID.String()+":"+want {
					t.Errorf("%s is written at %s, want %s", path, got, want)
				}
			}
		}
		if !found {
			t.Errorf("%s has no origin in the context file", path)
		}
	}
}
