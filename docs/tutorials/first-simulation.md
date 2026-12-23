---
title: "Tutorial: see which jobs a pipeline would have"
description: A first run of simulate on a three-job project, from an undecided answer to the pipelines of two branches and the reason a job is missing.
audience: users
---

# Tutorial: see which jobs a pipeline would have

In this tutorial you describe a push to `gitlab-ci-tool` in a small context file and ask which
jobs GitLab would create for it. It takes about ten minutes. Each step ends with what you should
see. Nothing is run and nothing is sent anywhere.

You need a checkout of this repository with the toolchain installed
([Set up a development environment](../how-to/development.md)). Nothing else, and no network.

## 1. Build the tool and create the project

From the root of your checkout:

```console
$ mise run build
$ export PATH="$PWD/dist:$PATH"
$ mkdir -p /tmp/pipeline && cd /tmp/pipeline
```

Create `.gitlab-ci.yml` with exactly this content:

```yaml
workflow:
  rules:
    - if: $CI_PIPELINE_SOURCE == "push"

stages: [build, test, deploy]

compile:
  stage: build
  script: [make]

lint:
  stage: test
  script: [make lint]
  rules:
    - changes: [src/**/*]

deploy:
  stage: deploy
  needs: [compile]
  script: [make deploy]
  rules:
    - if: $CI_COMMIT_BRANCH == "main"
      when: manual
```

## 2. Describe a push

Create `push.json`. It says: a push to the branch `feature`.

```json
{
  "schema": "gitlab-ci-tool/context/v1",
  "pipeline": {"source": "push", "branch": "feature"}
}
```

## 3. Ask for the pipeline

Run the command. You should see:

```console
$ gitlab-ci-tool simulate --context push.json
.gitlab-ci.yml:15:16: warning RUL007: the context does not give changed_paths, read by rules[0] of the job lint: undecided; give `changed_paths`
-: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given
pipeline: undecided
context:  push.json: push, branch feature
workflow: included, by workflow:rules[0] at .gitlab-ci.yml:3:7: if: $CI_PIPELINE_SOURCE == "push" is true (CI_PIPELINE_SOURCE="push" from --context push.json: pipeline.source)

created
  build
    compile: when on_success, no rules, only or except

not created
  deploy: no rule of its rules matched: rules[0] if: $CI_COMMIT_BRANCH == "main" at .gitlab-ci.yml:22:11 is false (CI_COMMIT_BRANCH="feature" from --context push.json: pipeline.branch)

undecided
  lint: rules[0] at .gitlab-ci.yml:15:16: changes: src/**/* is undecided (changed_paths is not given)
```

The answer is `undecided`: `compile` is created and `deploy` is not, but `lint` depends on the
files the push changes, and `push.json` does not list them. The first line names the field to add,
`changed_paths`. Check the exit status:

```console
$ echo $?
2
```

## 4. Give the changed files

Create `feature.json`: the same push, which changes one documentation page.

```json
{
  "schema": "gitlab-ci-tool/context/v1",
  "pipeline": {"source": "push", "branch": "feature"},
  "changed_paths": ["docs/index.md"]
}
```

Run the command again with it:

```console
$ gitlab-ci-tool simulate --context feature.json
-: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given
pipeline: created
context:  feature.json: push, branch feature
workflow: included, by workflow:rules[0] at .gitlab-ci.yml:3:7: if: $CI_PIPELINE_SOURCE == "push" is true (CI_PIPELINE_SOURCE="push" from --context feature.json: pipeline.source)

created
  build
    compile: when on_success, no rules, only or except

not created
  lint: no rule of its rules matched: rules[0] changes: src/**/* at .gitlab-ci.yml:15:16 is false (no path of the diff matches (1 changed))
  deploy: no rule of its rules matched: rules[0] if: $CI_COMMIT_BRANCH == "main" at .gitlab-ci.yml:22:11 is false (CI_COMMIT_BRANCH="feature" from --context feature.json: pipeline.branch)
```

You should see `pipeline: created`: `compile` is created, and `lint` and `deploy` are not, each
with the rule and the line that decided. The exit status is now 0:

```console
$ echo $?
0
```

## 5. Simulate a push to main

Create `main.json`: a push to `main` that changes a source file.

```json
{
  "schema": "gitlab-ci-tool/context/v1",
  "pipeline": {"source": "push", "branch": "main"},
  "changed_paths": ["src/main.c"]
}
```

```console
$ gitlab-ci-tool simulate --context main.json
-: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given
pipeline: created
context:  main.json: push, branch main
workflow: included, by workflow:rules[0] at .gitlab-ci.yml:3:7: if: $CI_PIPELINE_SOURCE == "push" is true (CI_PIPELINE_SOURCE="push" from --context main.json: pipeline.source)

created
  build
    compile: when on_success, no rules, only or except
  test
    lint: when on_success, by rules[0] at .gitlab-ci.yml:15:7: changes: src/**/* is true (matches src/main.c)
  deploy
    deploy: when manual, needs compile, by rules[0] at .gitlab-ci.yml:22:7: if: $CI_COMMIT_BRANCH == "main" is true (CI_COMMIT_BRANCH="main" from --context main.json: pipeline.branch)
```

You should see all three jobs. `lint` is there because a changed file matches its `changes`,
and `deploy` is manual and needs `compile`.

## 6. Ask why a job is missing

Go back to the push to `feature` and ask about `deploy`:

```console
$ gitlab-ci-tool explain --why-not deploy --context feature.json
deploy is not created: no rule of its rules matched
  rules[0] if: $CI_COMMIT_BRANCH == "main" at .gitlab-ci.yml:22:11 is false
    "feature" == "main" is false
    CI_COMMIT_BRANCH="feature" from --context feature.json: pipeline.branch
```

You should see the rule of `deploy`, the comparison it made, `"feature" == "main"`, and where the
value of `CI_COMMIT_BRANCH` came from.

## What you did

You described a push to `feature` and a push to `main` in context files, saw which jobs GitLab
would create for each, and found the line that keeps a job out.

Next:

- [Context file](../reference/cli.md#context-file): every fact you can give.
- [`simulate`](../reference/cli.md#simulate): its outcomes, exit codes and limits.
- [See where every value of a job comes from](first-provenance.md).
