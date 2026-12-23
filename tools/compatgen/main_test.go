package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func yes() *bool { b := true; return &b }
func no() *bool  { b := false; return &b }

func TestStatus(t *testing.T) {
	pass := func(v *bool) caseResult { return caseResult{Status: "pass", Valid: v} }
	cases := []struct {
		name string
		in   []caseResult
		want string
	}{
		{"none", nil, "Not implemented"},
		{"only not implemented", []caseResult{{Status: "not-implemented", Valid: yes()}}, "Not implemented"},
		{"unrecorded and failing", []caseResult{{Status: "unrecorded"}, {Status: "fail"}}, "Not implemented"},
		{"all pass, both polarities", []caseResult{pass(yes()), pass(no())}, "Implemented"},
		{"all pass, no invalid case", []caseResult{pass(yes())}, "Partial (1 of 1 cases pass; needs a valid and an invalid case)"},
		{"some pass", []caseResult{pass(yes()), pass(no()), {Status: "not-implemented"}}, "Partial (2 of 3 cases pass)"},
		{"a known difference blocks Implemented", []caseResult{pass(yes()), pass(no()), {Status: "known-difference", KnownDifference: "kd-2"}, {Status: "known-difference", KnownDifference: "kd-1"}},
			"Partial (2 of 4 cases pass; known differences: kd-1, kd-2)"},
		{"known difference only", []caseResult{{Status: "known-difference", KnownDifference: "kd-1"}}, "Partial (0 of 1 cases pass; known differences: kd-1)"},
		// Compared fields match, but recorded fields are not compared yet:
		// still Not implemented, with the evidence.
		{"matches so far", []caseResult{{Status: "not-implemented", NotCompared: []string{"stages", "jobs"}}, {Status: "not-implemented", NotCompared: []string{"jobs"}}, {Status: "not-implemented"}},
			"Not implemented (2 of 3 cases match so far, jobs, stages not compared)"},
		{"all match so far", []caseResult{{Status: "not-implemented", NotCompared: []string{"stages", "jobs"}}, {Status: "not-implemented", NotCompared: []string{"jobs"}}},
			"Composition matches, validation pending (2 of 2 cases match so far, jobs, stages not compared)"},
		{"some pass, some match so far", []caseResult{pass(no()), {Status: "not-implemented", NotCompared: []string{"jobs"}}},
			"Partial (1 of 2 cases pass; 1 of 2 cases match so far, jobs not compared)"},
		{"a failure blocks Implemented", []caseResult{pass(yes()), pass(no()), {Status: "fail"}}, "Partial (2 of 3 cases pass)"},
	}
	for _, c := range cases {
		if got := status(c.in); got != c.want {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
}

func TestCatalogue(t *testing.T) {
	groups, err := parseCatalogue(catalogueText)
	if err != nil || len(groups) < 5 {
		t.Fatal(groups, err)
	}
	bad := map[string]string{
		"a | b | c\n":                  "before the first",
		"## g\na | b\n":                "want",
		"## g\na | b | c\na | d | e\n": "duplicate",
		"## g\na |  | c\n":             "want",
		"## g\na | b | c | d\n":        "want",
	}
	for in, want := range bad {
		if _, err := parseCatalogue(in); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v", in, err)
		}
	}
}

func TestCapStatus(t *testing.T) {
	for in, want := range map[string]string{
		"Implemented":                 "Partial (every case passes; why)",
		"Partial (1 of 2 cases pass)": "Partial (1 of 2 cases pass; why)",
		"Not implemented":             "Partial (why)",
	} {
		if got := capStatus(in, "why"); got != want || capStatus(in, "") != in {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}

// With the stub engine (or no results) every feature is Not implemented.
func TestRenderEmpty(t *testing.T) {
	groups, _ := parseCatalogue(catalogueText)
	body, err := render(groups, nil)
	if err != nil {
		t.Fatal(err)
	}
	total := 0
	for _, g := range groups {
		total += len(g.features)
	}
	capped := 0
	for _, g := range groups {
		for _, f := range g.features {
			if f.capped != "" {
				capped++
			}
		}
	}
	if got := strings.Count(body, "| Not implemented |"); got != total-capped || total < 50 || strings.Count(body, "| Partial (") != capped {
		t.Fatalf("%d of %d features are Not implemented", got, total)
	}
	if strings.Contains(body, "| Implemented |") {
		t.Error("a feature without a case is Implemented")
	}
}

func TestRenderUnknownFeature(t *testing.T) {
	groups, _ := parseCatalogue(catalogueText)
	_, err := render(groups, []caseResult{{Case: "x/y.txtar", Features: []string{"extends", "no.such.feature"}}})
	if err == nil || !strings.Contains(err.Error(), `x/y.txtar names feature "no.such.feature"`) {
		t.Fatal(err)
	}
}

func TestRenderStatuses(t *testing.T) {
	groups, _ := parseCatalogue(catalogueText)
	body, err := render(groups, []caseResult{
		{Case: "a", Features: []string{"extends"}, Status: "pass", Valid: yes()},
		{Case: "b", Features: []string{"extends"}, Status: "pass", Valid: no()},
		{Case: "c", Features: []string{"include.local"}, Status: "pass", Valid: yes()},
		{Case: "d", Features: []string{"include.local"}, Status: "not-implemented", Valid: no()},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(body, "| `extends` |") || !strings.Contains(body, "| Implemented | slice 1 |") ||
		!strings.Contains(body, "Partial (1 of 2 cases pass) | slice 1 |") {
		t.Fatalf("%s", body)
	}
}

func TestSplice(t *testing.T) {
	doc := "before\n" + beginMarker + "\nold\n" + endMarker + "\nafter\n"
	got, err := splice(doc, beginMarker, endMarker, "\nnew\n")
	if want := "before\n" + beginMarker + "\n\nnew\n" + endMarker + "\nafter\n"; err != nil || got != want {
		t.Fatalf("%q %v", got, err)
	}
	for _, bad := range []string{"none", beginMarker + "\n", endMarker + "\n" + beginMarker + "\n"} {
		if _, err := splice(bad, beginMarker, endMarker, "x"); err == nil {
			t.Errorf("no error for %q", bad)
		}
	}
}

func TestRunCheckAndRewrite(t *testing.T) {
	dir := t.TempDir()
	res := filepath.Join(dir, "r.json")
	doc := filepath.Join(dir, "d.md")
	if err := os.WriteFile(res, []byte(`{"cases":[]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte("x\n"+beginMarker+"\nstale\n"+endMarker+"\n"+pipelinesBegin+"\n"+pipelinesEnd+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(res, doc, true); err == nil || !strings.Contains(err.Error(), "out of date") {
		t.Fatalf("stale page must fail the check: %v", err)
	}
	if err := run(res, doc, false); err != nil {
		t.Fatal(err)
	}
	if err := run(res, doc, true); err != nil {
		t.Fatalf("regenerated page must pass the check: %v", err)
	}
	if err := run(filepath.Join(dir, "missing.json"), doc, false); err == nil {
		t.Fatal("missing results must fail")
	}
	if err := os.WriteFile(res, []byte(`{"cases":[{"bogus":1}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := run(res, doc, false); err == nil {
		t.Fatal("unknown result field must fail")
	}
}

// Every committed case may only name features of the catalogue.
func TestCommittedCasesNameKnownFeatures(t *testing.T) {
	groups, _ := parseCatalogue(catalogueText)
	known := map[string]bool{}
	for _, g := range groups {
		for _, f := range g.features {
			known[f.id] = true
		}
	}
	re := regexp.MustCompile(`(?m)^features:\s*\[([^\]]*)\]`)
	n := 0
	for _, root := range []string{"../../testdata/compat", "../../internal/compat/testdata"} {
		err := filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(p, ".txtar") {
				return nil
			}
			data, _ := os.ReadFile(p)
			m := re.FindSubmatch(data)
			if m == nil {
				t.Errorf("%s: no features header", p)
				return nil
			}
			for _, id := range strings.Split(string(m[1]), ",") {
				id = strings.Trim(strings.TrimSpace(id), `"'`)
				if !known[id] {
					t.Errorf("%s: feature %q is not in tools/compatgen/features.txt", p, id)
				}
			}
			n++
			return nil
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
	}
	if n == 0 {
		t.Fatal("found no cases to check")
	}
}

// The file internal/compat writes, field for field (one case with every key).
func TestReadsCompatResults(t *testing.T) {
	res := filepath.Join(t.TempDir(), "r.json")
	const sample = `{"pin":{"version":"19.7.0","tag":"","commit":"","edition":"ee","ruby":""},"engine":"compat.StubEngine",
	 "cases":[{"case":"a.txtar","area":"include","features":["extends"],"valid":true,"status":"known-difference","known_difference":"kd-1","detail":"x","dry_run":true}],
	 "problems":["p"]}`
	if err := os.WriteFile(res, []byte(sample), 0o644); err != nil {
		t.Fatal(err)
	}
	cases, err := readResults(res)
	if err != nil || len(cases) != 1 || cases[0].KnownDifference != "kd-1" {
		t.Fatal(cases, err)
	}
}

// The reasons of a pipeline are grouped, and its kind follows from them.
func TestRenderPipelines(t *testing.T) {
	blocked := func(name string, why ...string) caseResult {
		return caseResult{Case: name, Status: "not-implemented", DryRun: true, BlockedBy: why}
	}
	got := renderPipelines([]caseResult{
		blocked("c", "case.context.CI_C", "case.context.CI_A", "case.context.CI_B"),
		blocked("a", "case.context.CI_A", "rules.regexp"),
		blocked("b", "RUL007"),
		blocked("d", "case.context.CI_A", "case.context.CI_B"),
		blocked("e", "include.local"),
		{Case: "equal", Status: "pass", DryRun: true},
		{Case: "no-pipeline", Status: "not-implemented"},
	})
	want := "\n5 of 6 recorded pipelines are not compared.\n\n| Case | Kind | Reason |\n|---|---|---|\n" +
		"| `a` | the tool does not reproduce this yet | a regular expression, or a path it is matched against, that the tool does not evaluate (`rules.regexp`); the context does not give `CI_A` |\n" +
		"| `b` | the context leaves the fact out | an include or a rule reads a fact the context does not give (`RUL007`) |\n" +
		"| `c` | the context leaves the fact out | the context does not give 3 facts (`CI_A`, `CI_B` and 1 more) |\n" +
		"| `d` | the context leaves the fact out | the context does not give `CI_A` and `CI_B` |\n" +
		"| `e` | the tool does not reproduce this yet | the tool does not check `include.local` |\n\n"
	if got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
