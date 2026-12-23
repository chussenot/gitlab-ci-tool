package compat

import (
	"encoding/json"
	"os"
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

// unseen are the cases, by the start of their name, whose recorded context gives
// another pipeline, and why: the last column says whether it does so with the
// values too.
var unseen = []struct {
	name, why  string
	withValues bool
}{
	{"variables/environment-scope.", "a job without an environment does not see the variables of one", true},
	{"variables/pipeline-name-project-variable.", "a project variable named CI_PIPELINE_NAME looks like the pipeline's name", true},
	{"simulate/pipeline-inputs.", "no variable gives the pipeline's inputs", false},
	{"yaml/binary-include-masked-", "GitLab's message for the failed include depends on a variable being masked", false},
}

// The proof of the context-recorder spec: simulate with the context recorded
// from a job of a pipeline gives that pipeline. With the values and the diffs
// left out, it gives it or is undecided, never another.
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
		var given map[string]json.RawMessage
		if err := json.Unmarshal([]byte(c.ContextFile), &given); err != nil {
			t.Fatal(err)
		}
		var values, masked []string // the case's own variables, which the job has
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
		for _, all := range []bool{true, false} {
			rec := evalctx.Recording{ChangedPaths: facts.ChangedPaths} // as git gives them
			if all {
				rec.Values, rec.Masked = values, masked
			}
			data, _, err := evalctx.Record(env, rec)
			if err != nil {
				t.Errorf("%s: %v", name, err)
				continue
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
			if all { // what no job sees
				var f map[string]json.RawMessage
				_ = json.Unmarshal(data, &f)
				for _, field := range []string{"diffs", "inputs"} {
					if v, ok := given[field]; ok {
						f[field] = v
					}
				}
				data, _ = json.Marshal(f)
			}
			recorded := *c
			recorded.ContextFile = string(data)
			obs := LocalEngine{}.Run(&recorded)
			mode := map[bool]string{true: "with values", false: "by name"}[all]
			why := ""
			for _, u := range unseen {
				if strings.HasPrefix(name, "testdata/compat/"+u.name) && (!all || u.withValues) {
					why = u.why
				}
			}
			switch {
			case why != "":
				count[mode+", unseen"]++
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
	if count["with values, equal"] < 190 || count["by name, equal"] < 130 {
		t.Errorf("fewer cases than when this was written: %v", count)
	}
}
