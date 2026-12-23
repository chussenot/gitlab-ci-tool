package cli

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/source/gitrepo"
)

// runRecordContext is `record-context`: the context file of the pipeline of the
// CI job it runs in, from the job's environment and its clone. Standard error
// says, by name, what the file does not hold.
func runRecordContext(inv *invocation) (int, error) {
	fs := newFlagSet("record-context")
	var dir string
	var opts evalctx.Recording
	fs.StringVar(&dir, "C", ".", "the job's clone")
	fs.Var((*multiFlag)(&opts.Values), "value", "NAME")
	fs.Var((*multiFlag)(&opts.Masked), "masked-value", "NAME")
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	if len(pos) > 0 {
		return 0, briefUsagef("record-context", "record-context takes no argument")
	}
	environ := inv.env.Environ
	if environ == nil {
		environ = os.Environ()
	}
	env := map[string]string{}
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok && name != "" {
			env[name] = value
		}
	}
	paths, why := changedPaths(inv.ctx, dir, env)
	opts.ChangedPaths = paths
	// Without the object, the texts from it are recorded without their values.
	if sha := env["CI_COMMIT_SHA"]; sha != "" {
		opts.Commit, _ = gitrepo.Object(inv.ctx, dir, sha)
	}
	opts.Head, _ = gitrepo.Object(inv.ctx, dir, "HEAD")
	if tag := env["CI_COMMIT_TAG"]; tag != "" {
		opts.Tag, _ = gitrepo.Object(inv.ctx, dir, "refs/tags/"+tag)
	}
	data, notes, err := evalctx.Record(env, opts)
	if err != nil {
		return 0, failf("record-context: %v", err)
	}
	if why != "" {
		notes = append([]string{"changed_paths is left out: " + why}, notes...)
	}
	for _, n := range notes {
		fmt.Fprintln(inv.stderr, "record-context: "+n)
	}
	_, err = inv.stdout.Write(data)
	return 0, err
}

// changedPaths is the diff Ci::Pipeline#changed_paths reads for the pipeline of
// a job, from its clone; why says why it is not known. It is not, with no
// reason, for a pipeline that has none.
func changedPaths(ctx context.Context, dir string, env map[string]string) (paths evalctx.Fact[[]string], why string) {
	from, to := "CI_COMMIT_BEFORE_SHA", "CI_COMMIT_SHA"
	switch source := env["CI_PIPELINE_SOURCE"]; {
	case source == "merge_request_event":
		from = "CI_MERGE_REQUEST_DIFF_BASE_SHA"
		if env["CI_MERGE_REQUEST_SOURCE_BRANCH_SHA"] != "" { // the pipeline's commit is then the merge
			to = "CI_MERGE_REQUEST_SOURCE_BRANCH_SHA"
		}
	case source != "push" || env["CI_COMMIT_BRANCH"] == "":
		return paths, ""
	case env[from] != "" && strings.Trim(env[from], "0") == "": // the push created the branch
		return evalctx.None[[]string](), ""
	}
	// GitLab gives both the diff's base when the pipeline is not of a merged result.
	const base = "CI_MERGE_REQUEST_PIPELINE_BASE_SHA"
	if from == "CI_MERGE_REQUEST_DIFF_BASE_SHA" && env["CI_MERGE_REQUEST_TARGET_BRANCH_SHA"] == "" && env[base] != "" && env[base] != env[from] {
		return paths, from + " and " + base + " do not agree: a variable of the project may have the name of one"
	}
	if env[from] == "" || env[to] == "" {
		return paths, "the job has no " + from + " or no " + to
	}
	list, err := gitrepo.ChangedPaths(ctx, dir, env[from], env[to])
	if err != nil {
		return paths, fmt.Sprintf("git cannot compare %s with %s; a shallow clone lacks the first: set GIT_DEPTH to 0 (%v)", from, to, err)
	}
	return evalctx.Value(list), ""
}
