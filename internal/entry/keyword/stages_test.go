package keyword_test

import (
	"reflect"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// rootKeywords are the root keys that are not jobs, for walking the jobs of a
// fixture.
var rootKeywords = map[string]bool{
	"stages": true, "variables": true, "default": true, "include": true, "workflow": true, "image": true,
	"services": true, "cache": true, "before_script": true, "after_script": true,
}

// TestStagesAgainstGitLab runs Entry::Stages on the `stages:` of every
// stage-* and stages-* case: its errors must be GitLab's errors at
// "stages", and its value GitLab's Config#stages when GitLab records one.
func TestStagesAgainstGitLab(t *testing.T) {
	for _, name := range append(fixtureNames(t, "stage-*"), fixtureNames(t, "stages-*")...) {
		t.Run(name, func(t *testing.T) {
			f := loadFixture(t, name)
			res := f.run(keyword.Stages, prov.KeyPath("stages"), nil, "stages")
			if got, want := res.Messages(), f.errorsAt("stages"); !equalStrings(got, want) {
				t.Errorf("errors %q, GitLab %q", got, want)
			}
			if !res.Complete() || len(res.Warnings) > 0 {
				t.Errorf("tools %v, warnings %v", res.Tools, res.Warnings)
			}
			if f.exp.Stages.Kind != compat.Null {
				if got := tree.Erase(res.Value()); !reflect.DeepEqual(got, toAny(f.exp.Stages)) {
					t.Errorf("value %v, GitLab %v", got, f.exp.Stages)
				}
			}
			checkComposed(t, res.Value())
		})
	}
}

// TestStageAgainstGitLab runs Entry::Stage on the `stage:` of every job of
// every stage-* case, at its location jobs:<job>:stage.
func TestStageAgainstGitLab(t *testing.T) {
	for _, name := range fixtureNames(t, "stage-*") {
		t.Run(name, func(t *testing.T) {
			f := loadFixture(t, name)
			for k, job := range f.merged.Map().All() {
				job := job
				jobName := tree.KeyString(k)
				if rootKeywords[jobName] || job.Kind() != tree.KindMap {
					continue
				}
				res := f.run(keyword.Stage, prov.KeyPath(jobName, "stage"), []string{"jobs", jobName}, "stage")
				if got, want := res.Messages(), f.errorsAt("jobs:"+jobName+":stage"); !equalStrings(got, want) {
					t.Errorf("%s: errors %q, GitLab %q", jobName, got, want)
				}
				if len(res.Messages()) > 0 {
					continue
				}
				want := "test"
				if s, ok := job.Get("stage"); ok {
					want, _ = s.Str()
				}
				if got, _ := res.Value().Str(); got != want {
					t.Errorf("%s: value %q, want %q", jobName, got, want)
				}
				checkComposed(t, res.Value())
			}
		})
	}
}

// TestStagesValue checks Stages#value (@config.flatten) and its provenance,
// which no recording shows: GitLab records no stages for these configurations
// because logical validation rejects them.
func TestStagesValue(t *testing.T) {
	f := loadFixture(t, "stages-1c6d63da")
	res := f.run(keyword.Stages, prov.KeyPath("stages"), nil, "stages")
	v := res.Value()
	want := []any{".pre", "stage1", "stage2", "stage3", "stage4", "stage5", ".post"}
	if got := tree.Erase(v); !reflect.DeepEqual(got, want) {
		t.Fatalf("value %v, want %v", got, want)
	}
	if d := v.Derivation(); d.Op() != prov.OpFlatten || d.Inputs()[0] != f.merged.Map().At(0).Value.Derivation() {
		t.Errorf("derivation %v, want a flatten of the merged stages", d)
	}
	stage3, _ := tree.Lookup(f.merged, prov.KeyPath("stages").Index(2).Index(1))
	if v.Item(3) != stage3 {
		t.Error("flattened items must be the merged nodes")
	}
	checkComposed(t, v)

	// A null stage is unspecified: its value is the default, and the job does
	// not define it.
	null := loadFixture(t, "stage-1e164095")
	res = null.run(keyword.Stage, prov.KeyPath("job", "nostage"), []string{"jobs", "job"}, "stage")
	if res.Root.Specified() || tree.Erase(res.Value()) != "test" || res.Value().Derivation().Op() != prov.OpInject {
		t.Errorf("unspecified stage: specified %v, value %v", res.Root.Specified(), res.Value())
	}
}

func toAny(stages compat.Value) []any {
	out := make([]any, len(stages.Items))
	for i, s := range stages.Items {
		out[i] = s.Str
	}
	return out
}
