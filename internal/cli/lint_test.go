package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// TestLintEqualsGitLabAPI compares check --format gitlab (which implies
// --mode lint) with the
// answers of a GitLab 19.7.0-ee instance's CI Lint API (POST
// /projects/:id/ci/lint with the fixture's .gitlab-ci.yml as content),
// recorded in testdata/gitlab-lint. On exit 0 and 1 the bytes are the API's;
// on exit 2 GitLab says valid where the tool cannot, so only valid and
// not_checked differ. The answers were recorded without include_jobs, so the
// tool's jobs key is cut before comparing: its shape is NOT verified against
// a live instance, only against lib/gitlab/ci/lint.rb applied to the
// recorded Result#builds (TestLintEqualsRecordings, TestLintJobs).
func TestLintEqualsGitLabAPI(t *testing.T) {
	files, err := filepath.Glob(filepath.Join(testdata, "gitlab-lint", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no recorded answers: %v", err)
	}
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			api, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			got := runIn(t, fixture(name), "check", "--format", "gitlab")
			// jobs is the last API key, and no JSON string holds an unescaped quote.
			if i := strings.LastIndex(got.stdout, `,"jobs":`); i >= 0 {
				got.stdout = got.stdout[:i] + "}\n"
			} else if got.code != 2 {
				t.Errorf("exit %d without jobs\n%s", got.code, got.stdout)
			}
			switch got.code {
			case 0, 1:
				if got.stdout != string(api) {
					t.Errorf("exit %d, want GitLab's answer\n%s\ngot\n%s", got.code, api, got.stdout)
				}
			case 2:
				var want, have map[string]any
				if json.Unmarshal(api, &want) != nil || json.Unmarshal([]byte(got.stdout), &have) != nil {
					t.Fatalf("not JSON:\n%s\n%s", api, got.stdout)
				}
				if nc, _ := have["not_checked"].([]any); len(nc) == 0 || have["valid"] != false {
					t.Errorf("exit 2 without valid false and a not_checked entry:\n%s", got.stdout)
				}
				delete(have, "not_checked")
				have["valid"] = want["valid"]
				w, _ := json.Marshal(want)
				h, _ := json.Marshal(have)
				if string(w) != string(h) {
					t.Errorf("exit 2, want GitLab's answer but for valid\n%s\ngot\n%s", api, got.stdout)
				}
			default:
				t.Fatalf("exit %d\n%s", got.code, transcript(got))
			}
		})
	}
}

// TestLintJobs pins the bytes of jobs on one job using every key. They follow
// yaml_processor_result_to_jobs in lib/gitlab/ci/lint.rb; no answer of a live
// instance with include_jobs is recorded, so this is unverified against one.
func TestLintJobs(t *testing.T) {
	dir := t.TempDir()
	ci := "stages: [b, a]\n" +
		"first:\n  stage: a\n  script: echo\n  needs: [second]\n" +
		"second:\n  stage: b\n  before_script: [x]\n  script: [y]\n  after_script: [z]\n  tags: [t]\n" +
		"  only: [main]\n  except: [tags]\n  environment: prod\n  when: manual\n"
	if err := os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte(ci), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runIn(t, dir, "check", "--format", "gitlab")
	var r struct{ Jobs json.RawMessage }
	if err := json.Unmarshal([]byte(got.stdout), &r); err != nil {
		t.Fatalf("exit %d: %v\n%s", got.code, err, transcript(got))
	}
	want := `[{"name":"second","stage":"b","before_script":["x"],"script":["y"],"after_script":["z"],"tag_list":["t"],` +
		`"only":{"refs":["main"]},"except":{"refs":["tags"]},"environment":"prod","when":"manual","allow_failure":true,"needs":null},` +
		`{"name":"first","stage":"a","before_script":[],"script":["echo"],"after_script":[],"tag_list":[],` +
		`"only":{"refs":["branches","tags"]},"except":null,"environment":null,"when":"on_success","allow_failure":false,"needs":[{"name":"second","artifacts":true,"optional":false}]}]`
	if string(r.Jobs) != want {
		t.Errorf("exit %d, jobs\n%s\nwant\n%s", got.code, r.Jobs, want)
	}
}

// TestLintValidOnlyOnExit0: valid is true exactly on exit 0, and not_checked
// is always present on exit 2, never on exit 0 and never empty.
func TestLintValidOnlyOnExit0(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join(testdata, "fixtures"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		for _, mode := range []string{"pipeline", "lint"} {
			got := runIn(t, fixture(e.Name()), "check", "--format", "gitlab", "--mode", mode)
			var r map[string]json.RawMessage
			if err := json.Unmarshal([]byte(got.stdout), &r); err != nil {
				t.Errorf("%s: exit %d, not JSON: %v\n%s", e.Name(), got.code, err, transcript(got))
				continue
			}
			_, nc := r["not_checked"]
			if valid := string(r["valid"]) == "true"; valid != (got.code == 0) || (nc && got.code == 0) || (!nc && got.code == 2) {
				t.Errorf("%s %s: exit %d, valid %v, not_checked present %v", e.Name(), mode, got.code, valid, nc)
			}
			if nc && string(r["not_checked"]) == "[]" {
				t.Errorf("%s %s: exit %d with an empty not_checked", e.Name(), mode, got.code)
			}
			// jobs: the list on exit 0, [] on exit 1, absent on exit 2.
			jobs, has := r["jobs"]
			if has != (got.code != 2) || (got.code == 1 && string(jobs) != "[]") || got.stderr != "" {
				t.Errorf("%s %s: exit %d, wrong jobs key or stderr: %s", e.Name(), mode, got.code, transcript(got))
			}
		}
	}
}

// TestLintEqualsRecordings materialises every recorded compatibility case,
// runs check --format gitlab on it and, for every case check answers with a
// complete analysis and exit 0 or 1, requires valid, errors, warnings,
// merged_yaml, includes and jobs to be the recording's (jobs is the
// recording's Result#builds as lib/gitlab/ci/lint.rb reshapes them). Of includes, type, location
// and extra are compared; blob, raw, context_project and context_sha name the
// oracle's project, which the tool does not know, and must be null (the
// compat runner compares the tool's own computation of them at tier 1).
func TestLintEqualsRecordings(t *testing.T) {
	opts, err := compat.DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pinData, err := os.ReadFile(opts.PinFile)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(pinData))
	if err != nil {
		t.Fatal(err)
	}
	kdData, err := os.ReadFile(opts.KnownDifferencesFile)
	if err != nil {
		t.Fatal(err)
	}
	kds, err := compat.ParseKnownDifferences(string(kdData))
	if err != nil {
		t.Fatal(err)
	}
	known := map[string]bool{}
	for _, kd := range kds {
		known[kd.Case] = true
	}
	files, err := filepath.Glob(filepath.Join(opts.Root, "*", "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	compared := map[int]int{}
	skipped := map[string]int{}
	withIncludes, withJobs, movedUncertain := 0, 0, 0
	for _, file := range files {
		c, err := compat.LoadCase(opts.Root, file, pin)
		if err != nil {
			t.Fatalf("%s: %v", file, err)
		}
		switch {
		case c.Expected == nil:
			skipped["not recorded"]++
			continue
		case len(c.Variables) > 0:
			skipped["variables"]++
			continue
		case known[c.Path]:
			skipped["known difference"]++
			continue
		}
		archive, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		rec, _ := recording(t, string(archive), pin)
		dir := t.TempDir()
		for _, f := range c.Files {
			p := filepath.Join(dir, filepath.FromSlash(f.Name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(f.Data), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{"check", "-C", dir, "--mode", c.Mode, "-f", c.Entry}
		for _, k := range sortedKeys(c.Settings) {
			args = append(args, "--setting", k+"="+c.Settings[k])
		}
		for _, k := range sortedKeys(c.FeatureFlags) {
			args = append(args, "--feature-flag", k+"="+c.FeatureFlags[k])
		}
		var data struct{ Complete bool }
		js := runIn(t, testdata, append(args, "--format", "json")...)
		if err := json.Unmarshal([]byte(js.stdout), &struct{ Data any }{&data}); err != nil {
			t.Fatalf("%s: %v\n%s", c.Path, err, transcript(js))
		}
		got := runIn(t, testdata, append(args, "--format", "gitlab")...)
		if got.code != js.code {
			t.Errorf("%s: exit %d with --format gitlab, %d with json", c.Path, got.code, js.code)
		}
		if !data.Complete && !strings.Contains(got.stdout, `"not_checked":["`) {
			t.Errorf("%s: incomplete analysis (exit %d) without a not_checked entry\n%s", c.Path, got.code, got.stdout)
		}
		if strings.Contains(got.stdout, `"not_checked":[]`) {
			t.Errorf("%s: an empty not_checked (it is never empty)\n%s", c.Path, got.stdout)
		}
		have, err := compat.ParseValue([]byte(got.stdout))
		if err != nil {
			t.Fatalf("%s: %v\n%s", c.Path, err, got.stdout)
		}
		if !data.Complete || got.code == 2 {
			// Design D8: an incomplete analysis puts in errors only what GitLab reports too.
			recErrs, _ := rec.Get("errors")
			gitlab := map[string]bool{}
			for _, e := range recErrs.Items {
				gitlab[e.Str] = true
			}
			errs, _ := have.Get("errors")
			for _, e := range errs.Items {
				if !gitlab[e.Str] {
					t.Errorf("%s: incomplete analysis, errors holds %q, which GitLab does not report\n%s", c.Path, e.Str, got.stdout)
				}
			}
			if unc, ok := have.Get("uncertain_errors"); ok {
				for _, e := range unc.Items {
					if !gitlab[e.Str] {
						movedUncertain++
					}
				}
			}
		} else if strings.Contains(got.stdout, `"uncertain_errors"`) {
			t.Errorf("%s: complete analysis and exit %d with uncertain_errors\n%s", c.Path, got.code, got.stdout)
		}
		if _, has := have.Get("jobs"); has != (got.code == 0 || got.code == 1) {
			t.Errorf("%s: exit %d, jobs present %v\n%s", c.Path, got.code, has, got.stdout)
		}
		if !data.Complete || (got.code != 0 && got.code != 1) {
			skipped["incomplete or exit 2/3"]++
			continue
		}
		if d := compat.Diff(lintFromRecording(t, rec), normalizeAddresses(have)); d != "" {
			t.Errorf("%s: %s\n%s", c.Path, d, got.stdout)
		}
		compared[got.code]++
		if jobs, _ := have.Get("jobs"); len(jobs.Items) > 0 {
			withJobs++
		}
		if incs, _ := have.Get("includes"); len(incs.Items) > 0 {
			withIncludes++
		}
	}
	if compared[0] < 400 || compared[1] < 400 || withIncludes < 10 || withJobs < 300 || movedUncertain < 15 {
		t.Errorf("compared %v (exit code: cases), skipped %v: the corpus or the engine changed", compared, skipped)
	}
	t.Logf("compared %d exit-0 and %d exit-1 cases (%d with includes; %d errors GitLab does not report kept out of errors), skipped %v", compared[0], compared[1], withIncludes, movedUncertain, skipped)
}

// objectAddress is the address in a Ruby object's default inspect, as the
// compat runner normalises it.
var objectAddress = regexp.MustCompile(`(?i)(#<[a-z][a-z0-9_]*(?:::[a-z][a-z0-9_]*)*:0x)[0-9a-fx]+`)

// normalizeAddresses replaces a Ruby object's address, which changes on every
// run, in every string of v (fixture-format.md).
func normalizeAddresses(v compat.Value) compat.Value {
	switch v.Kind {
	case compat.String:
		v.Str = objectAddress.ReplaceAllString(v.Str, "${1}XXXXXXXX")
	case compat.Array:
		items := make([]compat.Value, len(v.Items))
		for i, it := range v.Items {
			items[i] = normalizeAddresses(it)
		}
		v.Items = items
	case compat.Object:
		members := make([]compat.Member, len(v.Members))
		for i, m := range v.Members {
			members[i] = compat.Member{Key: m.Key, Value: normalizeAddresses(m.Value)}
		}
		v.Members = members
	}
	return v
}

// lintFromRecording is the CI Lint answer an oracle recording stands for:
// the API's keys and include shape, warnings capped at Warnings::MAX_LIMIT,
// and null for what names the oracle's project.
func lintFromRecording(t *testing.T, rec compat.Value) compat.Value {
	t.Helper()
	field := func(k string) compat.Value {
		v, ok := rec.Get(k)
		if !ok {
			t.Fatalf("recording has no %s", k)
		}
		return v
	}
	warnings := field("warnings")
	if len(warnings.Items) > 25 {
		warnings.Items = warnings.Items[:25]
	}
	includes := field("includes")
	if includes.Kind == compat.Array {
		items := make([]compat.Value, len(includes.Items))
		for i, in := range includes.Items {
			typ, _ := in.Get("type")
			if typ.Str == "project" {
				typ.Str = "file"
			}
			loc, _ := in.Get("location")
			extra, _ := in.Get("extra")
			items[i] = compat.NewObject(
				compat.Member{Key: "type", Value: compat.NewString(typ.Str)},
				compat.Member{Key: "location", Value: loc},
				compat.Member{Key: "blob"}, compat.Member{Key: "raw"},
				compat.Member{Key: "extra", Value: extra},
				compat.Member{Key: "context_project"}, compat.Member{Key: "context_sha"},
			)
		}
		includes = compat.NewArray(items...)
	}
	return compat.NewObject(
		compat.Member{Key: "valid", Value: field("valid")},
		compat.Member{Key: "errors", Value: field("errors")},
		compat.Member{Key: "warnings", Value: warnings},
		compat.Member{Key: "merged_yaml", Value: field("merged_yaml")},
		compat.Member{Key: "includes", Value: includes},
		compat.Member{Key: "jobs", Value: lintJobsFromRecording(rec)},
	)
}

// lintJobsFromRecording is yaml_processor_result_to_jobs on the recorded
// Result#stages and Result#builds: [] unless valid, symbols as JSON prints
// them.
func lintJobsFromRecording(rec compat.Value) compat.Value {
	jobs := []compat.Value{}
	if valid, _ := rec.Get("valid"); !valid.Bool {
		return compat.NewArray()
	}
	stages, _ := rec.Get("stages")
	builds, _ := rec.Get("jobs")
	dig := func(v compat.Value, toA bool, path ...string) compat.Value {
		for _, k := range path {
			v, _ = v.Get(k)
		}
		if toA && v.Kind != compat.Array {
			return compat.NewArray()
		}
		return symsAsStrings(v)
	}
	for _, stage := range stages.Items {
		for _, b := range builds.Items {
			if st, _ := b.Get("stage"); !st.Equal(stage) {
				continue
			}
			jobs = append(jobs, compat.NewObject(
				compat.Member{Key: "name", Value: dig(b, false, "name")},
				compat.Member{Key: "stage", Value: stage},
				compat.Member{Key: "before_script", Value: dig(b, true, "options", "before_script")},
				compat.Member{Key: "script", Value: dig(b, true, "options", "script")},
				compat.Member{Key: "after_script", Value: dig(b, true, "options", "after_script")},
				compat.Member{Key: "tag_list", Value: dig(b, true, "tag_list")},
				compat.Member{Key: "only", Value: dig(b, false, "only")},
				compat.Member{Key: "except", Value: dig(b, false, "except")},
				compat.Member{Key: "environment", Value: dig(b, false, "environment")},
				compat.Member{Key: "when", Value: dig(b, false, "when")},
				compat.Member{Key: "allow_failure", Value: dig(b, false, "allow_failure")},
				compat.Member{Key: "needs", Value: dig(b, false, "needs_attributes")},
			))
		}
	}
	return compat.NewArray(jobs...)
}

// symsAsStrings is v as to_json prints it: a Symbol is a String.
func symsAsStrings(v compat.Value) compat.Value {
	switch v.Kind {
	case compat.Sym:
		return compat.NewString(v.Str)
	case compat.Array:
		items := make([]compat.Value, len(v.Items))
		for i, it := range v.Items {
			items[i] = symsAsStrings(it)
		}
		v.Items = items
	case compat.Object:
		members := make([]compat.Member, len(v.Members))
		for i, m := range v.Members {
			members[i] = compat.Member{Key: m.Key, Value: symsAsStrings(m.Value)}
		}
		v.Members = members
	}
	return v
}
