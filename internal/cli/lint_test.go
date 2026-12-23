package cli

import (
	"encoding/base64"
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
// not_checked differ and jobs is absent. The answers were recorded with
// include_jobs=true, so jobs is
// compared too.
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
				delete(want, "jobs") // not printed when the analysis is incomplete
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

// TestLintExtra: the other keys of an include print as the API's to_json
// writes them; a !!binary string that is not UTF-8, on which it raises, is
// reported not checked.
func TestLintExtra(t *testing.T) {
	run := func(extra string) (int, string) {
		dir := t.TempDir()
		writeFiles(t, dir, map[string]string{
			"a.yml":          "x: {script: echo}\n",
			".gitlab-ci.yml": "include:\n  local: a.yml\n" + extra + "job: {script: echo}\n",
		})
		got := runIn(t, dir, "check", "--format", "gitlab")
		var r struct {
			Includes []struct{ Extra json.RawMessage }
		}
		if err := json.Unmarshal([]byte(got.stdout), &r); err != nil || len(r.Includes) != 1 {
			t.Fatalf("exit %d: %v\n%s", got.code, err, transcript(got))
		}
		return got.code, string(r.Includes[0].Extra)
	}
	code, got := run("  a: :sym\n  b: !!binary \"w6k=\"\n  c:\n    - !!binary \"w6k=\": :v\n  d: !reference [x, y]\n")
	want := `{"a":"sym","b":"é","c":[{"é":"v"}],"d":{"data":{"tag":"!reference","style":1,"seq":["x","y"],"scalar":null,"map":{}}}}`
	if code != 0 || got != want {
		t.Errorf("exit %d, extra\n%s\nwant\n%s", code, got, want)
	}
	for _, bad := range []string{"  a: !!binary \"/w==\"\n", "  a: !reference [!!binary \"/w==\"]\n"} {
		if code, got := run(bad); code != 2 || got != "null" {
			t.Errorf("%q: exit %d, extra %s, want 2 and null", bad, code, got)
		}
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
		case known[c.Path]:
			skipped["known difference"]++
			continue
		case c.Mode == compat.ModeDryRun: // simulate's, not check's
			skipped["mode dry_run"]++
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
		if ectx, err := c.Context(); err != nil {
			t.Fatalf("%s: %v", file, err)
		} else if len(ectx.Variables) > 0 || hasDiff(ectx) {
			args = append(args, "--context", writeContext(t, ectx))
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
	if compared[0] < 400 || compared[1] < 400 || withIncludes < 10 || withJobs < 300 {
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
				compat.Member{Key: "extra", Value: symsAsStrings(extra)},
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
				compat.Member{Key: "stage", Value: symsAsStrings(stage)},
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

// symsAsStrings is v as to_json prints it: a Symbol and a binary String are
// Strings.
func symsAsStrings(v compat.Value) compat.Value {
	switch v.Kind {
	case compat.Sym:
		return compat.NewString(keyText(v.Str))
	case compat.Bytes:
		raw, _ := base64.StdEncoding.DecodeString(v.Str)
		return compat.NewString(string(raw))
	case compat.Array:
		items := make([]compat.Value, len(v.Items))
		for i, it := range v.Items {
			items[i] = symsAsStrings(it)
		}
		v.Items = items
	case compat.Object:
		members := make([]compat.Member, len(v.Members))
		for i, m := range v.Members {
			members[i] = compat.Member{Key: keyText(m.Key), Value: symsAsStrings(m.Value)}
		}
		v.Members = members
	}
	return v
}

// TestUnrenderable: GitLab prints a Ruby object's address for a collection key
// that holds a !reference. The tool cannot, and says so instead of failing
// with an internal error (exit 3).
func TestUnrenderable(t *testing.T) {
	const refKey = "? [!reference [a, b]]\n    : 1\n"
	for _, c := range []struct {
		name, ci   string
		code, dump int
	}{
		{"merged", "job:\n  script: echo\n.x:\n    " + refKey, 2, 2},
		{"merged of an invalid configuration", "job:\n  script: 1\n.x:\n    " + refKey, 1, 1},
		{"include extra", "include:\n  local: inc.yml\n  note:\n    " + refKey, 2, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := writeCI(t, c.ci)
			writeFiles(t, dir, map[string]string{"inc.yml": "job:\n  script: echo\n"})
			got := runIn(t, dir, "check", "--format", "gitlab")
			var r struct {
				Valid      bool     `json:"valid"`
				NotChecked []string `json:"not_checked"`
			}
			if err := json.Unmarshal([]byte(got.stdout), &r); err != nil || got.code != c.code || r.Valid || len(r.NotChecked) != 1 {
				t.Errorf("want exit %d, valid false and one not_checked entry (%v)\n%s", c.code, err, transcript(got))
			}
			for _, format := range []string{"text", "json"} {
				d := runIn(t, dir, "dump", "--format", format)
				if d.code != c.dump || strings.Contains(d.stdout+d.stderr, "TOOL001") != (c.dump != 0) {
					t.Errorf("dump --format %s: want exit %d\n%s", format, c.dump, transcript(d))
				}
			}
		})
	}
}

// keyText is a recorded key as to_json prints it.
func keyText(key string) string {
	if raw, ok := compat.BinaryKey(key); ok {
		return string(raw)
	}
	return key
}

// GitLab's CI Lint cannot write these jobs as JSON and answers HTTP 500
// (gct-uvt). In pipeline mode the tool cannot write them either.
func TestLintJobsNotUTF8(t *testing.T) {
	for name, src := range map[string]string{
		"script":                  "j:\n  script: !!binary \"//5B\"\n",
		"name":                    "? !!binary \"//5B\"\n: {script: x}\n",
		"script, after a warning": "j: {script: !!binary \"//5B\", rules: [{when: always}]}\n",
	} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, ".gitlab-ci.yml"), []byte(src), 0o600); err != nil {
			t.Fatal(err)
		}
		for _, mode := range []string{"lint", "pipeline"} {
			t.Run(name+", "+mode, func(t *testing.T) {
				got := runIn(t, dir, "check", "--format", "gitlab", "--mode", mode)
				var r lintResult
				if got.code != 2 || json.Unmarshal([]byte(got.stdout), &r) != nil || r.Valid || r.Jobs != nil || r.NotChecked == nil {
					t.Fatalf("want exit 2, not checked, no jobs\n%s", transcript(got))
				}
				nc := strings.Join(*r.NotChecked, "\n")
				if !strings.Contains(nc, "not valid UTF-8") || !strings.Contains(nc, "as JSON") || strings.Contains(nc, "HTTP 500") != (mode == "lint") {
					t.Errorf("not_checked: %q", nc)
				}
				// The HTTP 500 answer has no message; pipeline mode keeps them.
				if want := mode == "pipeline" && strings.HasSuffix(name, "warning"); (len(r.Warnings) > 0) != want {
					t.Errorf("warnings: %q", r.Warnings)
				}
				if all := runIn(t, dir, "check", "--format", "json", "--mode", mode); all.code != 0 {
					t.Errorf("--format json must not change: %s", transcript(all))
				}
			})
		}
	}
}
