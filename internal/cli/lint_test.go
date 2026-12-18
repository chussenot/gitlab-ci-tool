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
// not_checked differ.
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
			if _, jobs := r["jobs"]; jobs || got.stderr != "" {
				t.Errorf("%s %s: jobs key or stderr: %s", e.Name(), mode, transcript(got))
			}
		}
	}
}

// TestLintEqualsRecordings materialises every recorded compatibility case,
// runs check --format gitlab on it and, for every case check answers with a
// complete analysis and exit 0 or 1, requires valid, errors, warnings,
// merged_yaml and includes to be the recording's. Of includes, type, location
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
	withIncludes, movedUncertain := 0, 0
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
		if !data.Complete || (got.code != 0 && got.code != 1) {
			skipped["incomplete or exit 2/3"]++
			continue
		}
		if d := compat.Diff(lintFromRecording(t, rec), normalizeAddresses(have)); d != "" {
			t.Errorf("%s: %s\n%s", c.Path, d, got.stdout)
		}
		compared[got.code]++
		if incs, _ := have.Get("includes"); len(incs.Items) > 0 {
			withIncludes++
		}
	}
	if compared[0] < 400 || compared[1] < 400 || withIncludes < 10 || movedUncertain < 20 {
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
	)
}
