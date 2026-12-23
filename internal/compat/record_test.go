package compat

import (
	"encoding/json"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
)

// jobEnvironments is testdata/job-env.json by case: what `tools/oracle/oracle
// job-env testdata/compat` prints, the environment GitLab's own code gives a job
// of each recorded pipeline. Only a saved job has the variables added here.
func jobEnvironments(t *testing.T) map[string]map[string]string {
	t.Helper()
	data, err := os.ReadFile("testdata/job-env.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Common       map[string]string
		Environments []struct {
			Cases []string
			Env   map[string]string
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	const token = "glcbt-64_abcdefghijklmnopqr"
	saved := map[string]string{
		"CI_JOB_ID": "11", "CI_JOB_TOKEN": token, "CI_REGISTRY_PASSWORD": token, "CI_REGISTRY_USER": "gitlab-ci-token",
		"CI_REPOSITORY_URL": "http://gitlab-ci-token:" + token + "@localhost/g/p.git", "CI_RUNNER_ID": "5", "CI_PIPELINE_ID": "9",
	}
	out := map[string]map[string]string{}
	for _, e := range file.Environments {
		for _, name := range e.Cases {
			env := map[string]string{}
			for _, from := range []map[string]string{file.Common, e.Env, saved} {
				for k, v := range from {
					env[k] = v
				}
			}
			out[name] = env
		}
	}
	return out
}

// job-env.json is generated: it must list exactly the dry_run cases. Its values
// are checked by `oracle record --check testdata/compat` only, which needs Ruby.
func TestJobEnvironmentsCoverTheDryRunCases(t *testing.T) {
	envs := jobEnvironments(t)
	opts, err := DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pin, err := ParsePin(mustRead(t, opts.PinFile))
	if err != nil {
		t.Fatal(err)
	}
	const regenerate = "regenerate: tools/oracle/oracle job-env testdata/compat > internal/compat/testdata/job-env.json"
	err = filepath.WalkDir(opts.Root, func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(file) != ".txtar" {
			return err
		}
		c, err := LoadCase(opts.Root, file, pin)
		if err != nil || c.Mode != ModeDryRun {
			return err
		}
		rel, err := filepath.Rel(opts.Root, file)
		name := path.Join("testdata/compat", filepath.ToSlash(rel))
		if _, ok := envs[name]; !ok {
			t.Errorf("%s: a dry_run case without an entry in job-env.json; %s", name, regenerate)
		}
		delete(envs, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	for name := range envs {
		t.Errorf("%s: in job-env.json, but no dry_run case; %s", name, regenerate)
	}
}

// complete is the recorded file data as a user completes it: with the case's
// inputs and diffs, which no job sees, and when all is set with its scoped
// variables and those a job cannot tell from GitLab's own, so that nothing is
// left in `not_known`.
func complete(t *testing.T, data []byte, contextFile string, all bool) []byte {
	t.Helper()
	var f, given map[string]json.RawMessage
	var entries, own []map[string]any
	for _, err := range []error{json.Unmarshal(data, &f), json.Unmarshal([]byte(contextFile), &given), json.Unmarshal(f["variables"], &entries)} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, field := range []string{"diffs", "inputs"} {
		if v, ok := given[field]; ok {
			f[field] = v
		}
	}
	f["not_known"] = json.RawMessage(`["` + evalctx.NotKnownScoped + `", "` + evalctx.NotKnownHidden + `"]`)
	if all {
		delete(f, "not_known")
		_ = json.Unmarshal(given["variables"], &own) // none: nil
		late := []any{"CI_PIPELINE_NAME", "CI_PIPELINE_CREATED_AT"}
		entries = slices.DeleteFunc(entries, func(e map[string]any) bool { return slices.Contains(late, e["key"]) })
		for _, e := range own {
			if scope, _ := e["environment_scope"].(string); scope != "" && scope != "*" || slices.Contains(late, e["key"]) {
				entries = append(entries, e)
			}
		}
	}
	f["variables"], _ = json.Marshal(entries)
	out, _ := json.Marshal(f)
	return out
}

// The proof of the context-recorder spec: simulate with the context recorded
// from a job of a pipeline gives that pipeline or is undecided, never another:
// as printed, with the values asked for, and once completed by hand.
func TestRecordedContextGivesThePipeline(t *testing.T) {
	envs := jobEnvironments(t)
	opts, err := DefaultOptions()
	if err != nil {
		t.Fatal(err)
	}
	pinData, err := os.ReadFile(opts.PinFile)
	if err != nil {
		t.Fatal(err)
	}
	pin, err := ParsePin(string(pinData))
	if err != nil {
		t.Fatal(err)
	}
	count := map[string]int{}
	for name, env := range envs {
		c, err := LoadCase(opts.Root, filepath.Join("../..", name), pin)
		if err != nil {
			t.Fatal(err)
		}
		facts, err := c.Context()
		if err != nil {
			t.Fatal(err)
		}
		if facts.VariablesError != "" {
			continue // GitLab creates no pipeline with these variables, whatever the configuration
		}
		var values, masked []string // the case's own variables, which the job has
		sent, texts := maps.Clone(env), []string{}
		for _, name := range []string{"CI_PROJECT_DESCRIPTION", "CI_PROJECT_TOPICS", "CI_PIPELINE_SCHEDULE_DESCRIPTION", "CI_MERGE_REQUEST_TITLE",
			"CI_MERGE_REQUEST_DESCRIPTION", "CI_MERGE_REQUEST_MILESTONE", "CI_MERGE_REQUEST_LABELS", "GITLAB_USER_NAME"} {
			if v, set := env[name]; set {
				sent[name] = os.Expand(v, func(name string) string { return env[name] }) // as the runner gives it
				texts = append(texts, name)
			}
		}
		for _, v := range facts.Variables {
			value, set := env[v.Name]
			switch {
			case v.Origin == "predefined" || !set || strings.HasSuffix(value, ".tmp/"+v.Name) || slices.Contains(values, v.Name) || evalctx.IsPredefined(v.Name):
			case v.Masked:
				masked = append(masked, v.Name)
			default:
				values = append(values, v.Name)
			}
		}
		for _, mode := range []string{"by name", "with values", "completed"} {
			all := mode != "by name"
			rec := evalctx.Recording{ChangedPaths: facts.ChangedPaths} // as git gives them
			rec.Commit = "author " + env["CI_COMMIT_AUTHOR"] + " 0 +0000\n\n" + env["CI_COMMIT_MESSAGE"]
			rec.Tag = "tag\n\n" + env["CI_COMMIT_TAG_MESSAGE"]
			from := env // the texts as GitLab has them: the user writes them so
			if all {
				rec.Values, rec.Masked = slices.Concat(values, texts), masked
			} else {
				from = sent
			}
			data, notes, err := evalctx.Record(from, rec)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
			}
			if strings.Contains(strings.Join(notes, "\n"), "do not agree") {
				t.Errorf("%s: GitLab's own variables disagree: %v", name, notes)
			}
			if strings.Contains(string(data), "glcbt-") {
				t.Errorf("%s: the job token is recorded", name)
			}
			if !all {
				for _, own := range slices.Concat(values, masked) {
					if !strings.Contains(string(data), "{\n      \"key\": \""+own+"\"\n    }") {
						t.Errorf("%s: %s is not recorded by its key alone:\n%s", name, own, data)
					}
				}
			}
			if all {
				data = complete(t, data, c.ContextFile, mode == "completed")
			}
			recorded := *c
			recorded.ContextFile = string(data)
			obs := LocalEngine{}.Run(&recorded)
			switch {
			case !obs.Implemented.Has(FieldPipeline):
				count[mode+", undecided"]++
				if len(obs.Blocked) == 0 {
					t.Errorf("%s, %s: undecided, and no reason", name, mode)
				}
				if all {
					t.Logf("%s, %s: undecided: %v", name, mode, obs.Blocked)
				}
			case diffPipeline(c.Expected.Pipeline, obs.Pipeline) != nil:
				t.Errorf("%s, %s: %v", name, mode, diffPipeline(c.Expected.Pipeline, obs.Pipeline))
			default:
				count[mode+", equal"]++
			}
		}
	}
	t.Log(len(envs), count)
	if count["with values, equal"] < 190 || count["by name, equal"] < 130 || count["completed, equal"] < 210 {
		t.Errorf("fewer cases than when this was written: %v", count)
	}
}
