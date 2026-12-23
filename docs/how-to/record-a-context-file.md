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
    author, the merge request's title and description, the names of all your variables, and the user's
    login and name. See [what to check](#check-the-file-before-sharing-it).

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
record-context: a job sees neither the pipeline's inputs nor the variables scoped to an environment: if there are any, add them by hand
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

## Add what no job can see

| Missing | What to do |
|---|---|
| The diff of `changes:compare_to` | Add `diffs`, with the output of `git diff --name-only REF...HEAD` |
| `changed_paths`, when the log says that it is left out | The log gives git's reason; fetch the history, or add the paths by hand |
| Pipeline inputs | Add `inputs`: without them `simulate` takes the defaults, and does not warn you |
| Variables with an environment scope | Add them with their `environment_scope`: without them `simulate` takes them as not set, and does not warn you |
| A project variable named `CI_PIPELINE_NAME` or `CI_PIPELINE_CREATED_AT` | Add it: the job cannot tell it from GitLab's own, which rules do not see, so it is left out without a message |
| A file variable | Add an entry with the content of the file and `"file": true` |

The fields are in the [reference](../reference/cli.md#context-file).

## Check the file before sharing it

- **Texts people wrote**: the commit message, the project's description, the merge request's title and
  description. The command leaves out one that holds the value of a token or of one of your
  variables, but it cannot recognise a secret typed by hand, or a value under 8 characters.
- **A variable of yours with the name of a predefined one**, such as `CI_REGISTRY_IMAGE`: the job
  cannot tell it from GitLab's, so its value is recorded.
- **Every value you asked for** with `--value` or `--masked-value`.
- **Internal names**: the server, the project's path, branch names, the names of your variables.
