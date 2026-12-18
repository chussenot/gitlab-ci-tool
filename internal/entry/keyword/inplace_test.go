package keyword_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// The expected merged values below are GitLab 19.7.0-ee's merged_yaml for the
// same configuration (CI Lint of the tier-2 container), as JSON.
func TestInPlace(t *testing.T) {
	defer keyword.WireJobsForTest()()
	for name, c := range map[string]struct{ yaml, want string }{
		"rewrites": {
			"a: {script: x, retry: {max: 1, when: script_failure, exit_codes: 1}}\n" +
				"b: {script: x, retry: {max: 1, when: always, exit_codes: null}, allow_failure: {exit_codes: []}}\n" +
				"pages: {script: x, artifacts: {reports: {junit: null, dotenv: e}, expire_in: null}}\n" +
				"d: {script: x, allow_failure: {exit_codes: 2}, retry: 1}\n" +
				".h: {retry: {max: 1, when: always}}\n",
			`{"a": {"script": "x", "retry": {"max": 1, "when": ["script_failure"], "exit_codes": [1]}},
			  "b": {"script": "x", "retry": {"max": 1, "when": ["always"]}, "allow_failure": {"exit_codes": []}},
			  "pages": {"script": "x", "artifacts": {"reports": {"dotenv": ["e"]}, "expire_in": null}},
			  "d": {"script": "x", "allow_failure": {"exit_codes": [2]}, "retry": 1},
			  ".h": {"retry": {"max": 1, "when": "always"}}}`,
		},
		// Spec entry-stage, "Invalid configuration": GitLab reads no job value.
		"invalid": {
			"a: {script: x, retry: {max: 1, when: always}, stage: 1}\n",
			`{"a": {"script": "x", "retry": {"max": 1, "when": "always"}, "stage": 1}}`,
		},
		// Spec entry-stage, "Valid entries, logical error".
		"logical error": {
			"a: {script: x, retry: {max: 1, when: always}, stage: nope}\n",
			`{"a": {"script": "x", "retry": {"max": 1, "when": ["always"]}, "stage": "nope"}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			merged := loadYAML(t, c.yaml)
			got := keyword.InPlace(merged, entry.Run(keyword.Root, merged, entry.Options{}))
			want, err := compat.ParseValue([]byte(c.want))
			if err != nil {
				t.Fatal(err)
			}
			if d := compat.Diff(want, toValue(got)); d != "" {
				t.Errorf("merged %s", d)
			}
			checkComposed(t, got)
			if name == "invalid" && got != merged {
				t.Error("an invalid configuration was rebuilt")
			}
		})
	}
}

// inPlaceCounter runs the real compatibility engine and counts, per rewritten
// path, the recorded cases whose GitLab merged holds it and that compare it
// unmasked.
type inPlaceCounter struct {
	compat.LocalEngine
	unmasked, masked map[string]int
}

var inPlacePaths = []string{"artifacts:reports", "allow_failure:exit_codes", "retry:when", "retry:exit_codes"}

func (e *inPlaceCounter) Run(c *compat.Case) compat.Observed {
	obs := e.LocalEngine.Run(c)
	if c.Expected == nil || obs.Unsupported || !obs.Implemented.Has(compat.FieldMerged) {
		return obs
	}
	for _, p := range inPlacePaths {
		if !holds(c.Expected.Merged, strings.Split(p, ":")) {
			continue
		}
		if slices.ContainsFunc(obs.MaskedPaths, func(m prov.Path) bool { return strings.HasSuffix(m.GitLab(), ":"+p) }) {
			e.masked[p]++
			continue
		}
		if out := compat.Compare(c.Expected, obs); len(out.Mismatches) == 0 {
			e.unmasked[p]++
		}
	}
	return obs
}

// TestInPlaceAgainstGitLab replays every recorded case with the job classes
// wired: they all pass, and each rewritten path is compared unmasked on
// some.
func TestInPlaceAgainstGitLab(t *testing.T) {
	defer keyword.WireJobsForTest()()
	e := &inPlaceCounter{unmasked: map[string]int{}, masked: map[string]int{}}
	compat.RunAll(t, e)
	for _, p := range inPlacePaths {
		t.Logf("%s: %d cases compared unmasked, %d still masked", p, e.unmasked[p], e.masked[p])
		if e.unmasked[p] == 0 {
			t.Errorf("%s: no case compared unmasked", p)
		}
	}
}

// holds reports whether a top-level object of merged has path.
func holds(merged compat.Value, path []string) bool {
	if merged.Kind != compat.Object {
		return false
	}
	for _, m := range merged.Members {
		v, ok := m.Value, true
		for _, k := range path {
			if v, ok = v.Get(k); !ok {
				break
			}
		}
		if ok {
			return true
		}
	}
	return false
}
