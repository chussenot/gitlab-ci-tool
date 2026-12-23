---
title: Record a context file from a pipeline
description: Add a job that writes the context file of its own pipeline, so that simulate answers for a real push, tag or merge request without writing the variables by hand.
audience: users
---

# Record a context file from a pipeline

[`simulate`](../reference/cli.md#simulate) needs a
[context file](../reference/cli.md#context-file) that describes one pipeline. Instead of writing
about a hundred variables, let a job of a real pipeline record them with
[`record-context`](../reference/cli.md#record-context).

!!! warning "Read the file before you share it"

    The artifact can be downloaded by whoever may see the job's artifacts. It holds no token and
    no value of your own variables unless you ask for one, but it does hold the commit message and
    author, the names of all your variables, and the user's login. See [what to check](#check-the-file-before-sharing-it).

## Add the job

Add this to `.gitlab-ci.yml` on the branch you want to record, with the version of the tool you
use in place of `vX.Y.Z`:

```yaml
record-context:
  stage: .pre
  image: golang:1.27
  inherit:
    default: false
    variables: false
  variables:
    GIT_DEPTH: "0"
  rules:
    - when: always
  script:
    - go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@vX.Y.Z
    - gitlab-ci-tool record-context > context.json
  artifacts:
    paths: [context.json]
    access: developer
    expire_in: 1 day
```

- `.pre` runs it first: a merge request opened or retitled after the pipeline was created would
  otherwise be recorded as if it had been there.
- `inherit` keeps the configuration's own `variables` out: the tool reads those from the YAML.
- `GIT_DEPTH: "0"` fetches the whole history, which the changed paths need.
- Give the job no `environment`: the command refuses to run in such a job.
- Never add `env` or `printenv` to it, nor keep their output: that holds every secret of the job.

`rules: [{when: always}]` puts the job in every pipeline, so while it is there GitLab may create
pipelines it would not create otherwise. Remove the job when you have your files.

## Get the file

Open the job in GitLab and download `context.json` from its artifacts. The job's log says what the
file does not hold, by name:

```text
record-context: GITLAB_USER_EMAIL is left out: it is a person's address; --value GITLAB_USER_EMAIL records it
record-context: CI_PIPELINE_CREATED_AT is recorded without its value: a job cannot tell a variable of the project from GitLab's own, which rules do not see; if the project has none, remove the entry
record-context: a job does not see the pipeline's inputs: add them as "inputs" if there are any, then remove "inputs" from "not_known"; until then a configuration that declares inputs is undecided
record-context: a job does not see the variables scoped to an environment: add them if there are any, then remove "environment_scoped_variables" from "not_known"; until then the rules of a job with an environment that read a variable are undecided
record-context: a job does not see a variable of the project that has the name of one GitLab or the runner sets for every job, such as CI_JOB_NAME or CI_REGISTRY_USER: add it if there is one, then remove "variables_named_like_job_variables" from "not_known"; until then a rule that reads such a name is undecided
record-context: recorded without their values, in which a $NAME that rules read as it is may have been replaced (--value NAME records one that you know holds none): CI_PROJECT_TOPICS, GITLAB_USER_NAME
record-context: recorded without their values (--value NAME records one): DEPLOY_ENV, GOPATH, HOME, PATH, REGISTRY_TOKEN
```

Then, in a checkout of the same commit:

```console
$ gitlab-ci-tool simulate --context context.json
```

## Give the values your rules read

Your project's variables are recorded by name only. A rule that reads one is undecided (exit 2) and
the output names the variable. If the value is not a secret, record it:

```yaml
    - gitlab-ci-tool record-context --value DEPLOY_ENV > context.json
```

A job cannot see which variables GitLab masks. For a value that no output of the tool may print, use
`--masked-value NAME`; the value is still written, readable, in `context.json`. Prefer to leave a
secret by its name: a rule seldom needs more than to know that it is set, and you can edit the entry on your
machine.

### Titles, labels and descriptions

Rules read the title `Fix $HOME` as it is written, but the job gets it with `$HOME` replaced, and nothing in
what it gets shows that. So these are recorded by name only: the merge request's title, description, milestone and
labels, the project's description and topics, the schedule's description and the user's name. If you know that
the text holds no `$NAME` and no `%NAME%`, record it, in a merge request pipeline for example:

```yaml
    - gitlab-ci-tool record-context --value CI_MERGE_REQUEST_TITLE --value CI_MERGE_REQUEST_LABELS > context.json
```

A variable that the job does not have is an error, so name only those this pipeline sets. If the text does hold a
`$NAME`, write its `value` in the file by hand, as GitLab shows it.

The commit's message and author and the tag's message need no flag: the command reads them in the clone, and
records them when they hold no `$` and no `%`.

## Add what no job can see

The file holds this line, and while it does, what reads these facts is undecided (exit 2), never guessed:

```json
"not_known": ["inputs", "environment_scoped_variables", "variables_named_like_job_variables"]
```

- **The pipeline's inputs** matter when your `.gitlab-ci.yml` has `spec:inputs`. Add those the pipeline was
  started with, for example `"inputs": {"env": "prod"}`, and remove `"inputs"` from the list. If it was started
  with none, only remove it: each input then takes its default.
- **Variables with an environment scope** matter for jobs with an `environment` whose rules read a
  variable, whatever its name. Look in the CI/CD settings of the project and of its groups. Add each one as an entry,
  for example `{"key": "URL", "value": "https://example.com", "environment_scope": "prod/*"}`, and remove
  `"environment_scoped_variables"` from the list. If there are none, only remove it.
- **Variables of yours named like those of a job** matter for rules that read such a name, for example
  `$CI_JOB_NAME`, `$CI_PIPELINE_ID` or `$CI_REGISTRY_USER` ([all of them](../reference/cli.md#names-of-a-job)). Rules
  read yours, and the job cannot tell it from GitLab's own. Look in the CI/CD settings of the project, of its
  groups and of the instance. Add each one with its `"origin"`, for example
  `{"key": "CI_REGISTRY_USER", "value": "robot", "origin": "project"}`, and remove
  `"variables_named_like_job_variables"` from the list. Most projects have none: then only remove it.

Once all three are removed, delete the whole line. Then look at the rest:

| Missing | What to do |
|---|---|
| The diff of `changes:compare_to` | Add `diffs`, with the output of `git diff --name-only REF...HEAD` |
| `changed_paths`, when the log says that it is left out | The log gives git's reason; fetch the history, or add the paths by hand |
| `CI_PIPELINE_NAME`, `CI_PIPELINE_CREATED_AT`, recorded without a value | Rules see them only when the project has a variable of that name. If it has none, remove the entry; if it has one, give its `value` and `"origin": "project"` |
| `CI_JOB_MANUAL`, `CI_NODE_INDEX`, `KUBE_NAMESPACE` and others that only some jobs have, recorded without a value | The same: remove the entry, or give the `value` and the `"origin"` of yours |
| A file variable | Add an entry with the content of the file and `"file": true` |

The fields are in the [reference](../reference/cli.md#context-file).

## When a recorded context can be wrong

The recorder's guarantee is bounded. What it knows that a job cannot see is undecided (exit 2), and `simulate` does
not guess it. In the two rare cases below it takes a wrong value for certain, so `simulate` can give a wrong
pipeline with exit 0. Look for them once per project, and complete the context by hand.

### A branch, a tag or a config path that holds `$NAME`

Git allows `$` in the name of a branch or a tag, and the project's CI/CD configuration file can have one in its
path. Rules read the name as it is written, but the job gets it with `$NAME` replaced: `feat$ure` becomes `feat` when
there is no variable `ure`. Write the real name in the file:

| What holds `$NAME` | What to correct in `context.json` |
|---|---|
| The branch or the tag of the pipeline | `pipeline.branch` or `pipeline.tag` |
| The branches of the merge request | `pipeline.merge_request.source_branch` and `target_branch` |
| The default branch | `project.default_branch` |
| The path of the configuration file | The `value` of the entry `CI_CONFIG_PATH` |

Then:

- Correct the `value` of the entry `CI_CONFIG_REF_URI` too: it holds the path, and the branch or the tag.
- Remove the entries `CI_COMMIT_REF_SLUG` and `CI_DEFAULT_BRANCH_SLUG` if they have only a `key`: the tool derives
  both from the names you corrected.

The log often shows the case for a branch or a tag: it says that `CI_COMMIT_REF_SLUG` or `CI_DEFAULT_BRANCH_SLUG` "is
recorded without its value, which is not the one GitLab gives it". It shows nothing for a merge request's target
branch or for the path.

### A project variable named `CI_PIPELINE_IID`

`workflow:rules` and includes read your variable, but the file holds its value as if it were GitLab's own number, which
is empty there. Look in the CI/CD settings of the project, of its groups and of the instance. If there is such a
variable, add its `"origin"` to the entry:

```json
{"key": "CI_PIPELINE_IID", "value": "42", "origin": "project"}
```

### What this does not cover

- **Your own changes.** A value you ask for with `--value` or `--masked-value` is recorded as the job has it, with any
  `$NAME` in it replaced, while `rules:if` reads it as written. If the variable refers to another one, write its `value` by
  hand, as the settings show it.
- **What the tests do not show.** They compare `simulate` on a recorded context with the pipeline GitLab gave for every
  recorded pipeline of the test suite, and find the same pipeline or an undecided one, never another. That is
  evidence, not a proof for every project: a wrong pipeline given as certain in any other case is a bug to report.

## Check the file before sharing it

- **Texts people wrote**: the commit message, and the titles and descriptions you asked for. The command leaves out one that holds the value of a token or of one of your
  variables, but it cannot recognise a secret typed by hand, or a value under 8 characters.
- **A variable of yours with the name of a predefined one**, such as `CI_REGISTRY_IMAGE`: the job
  cannot tell it from GitLab's, so its value is recorded.
- **Every value you asked for** with `--value` or `--masked-value`.
- **Internal names**: the server, the project's path, branch names, the names of your variables.
