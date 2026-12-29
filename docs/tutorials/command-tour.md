---
title: "Tour: the commands in the order you use them"
description: One guided pass through every command of gitlab-ci-tool that reads a configuration, on the six projects of examples/, from version to a job that runs check in CI.
audience: users
---

# Tour: the commands in the order you use them

In this tutorial you run every command of `gitlab-ci-tool` that reads a configuration once, in the order you would reach
for them on a project of your own, on the small projects of the
[`examples/`](../../examples/) directory. It takes about twenty minutes. Every output below is
what you should see.

You need the `gitlab-ci-tool` binary on your `PATH` ([Install gitlab-ci-tool](../how-to/install.md)),
and `git`. After the clone of the first step, nothing uses the network.

## 1. Get the examples and check your version

Get the examples and go to the first one:

```console
$ git clone https://github.com/chussenot/gitlab-ci-tool && cd gitlab-ci-tool/examples/01-check
```

Start with `version`, because the answers of the tool are those of one GitLab release:

```console
$ gitlab-ci-tool version
gitlab-ci-tool v1.0.0
gitlab 19.7.0-ee (e550935b1397)
```

The first line is the version you installed; yours can be newer. The second line is the GitLab
release it reproduces.

## 2. Is this configuration valid? `check`

`check` comes first: nothing else is worth asking about a configuration GitLab refuses. The
example has three jobs, in `.gitlab-ci.yml`:

```yaml
stages: [build, test, deploy]

build:
  stage: build
  image: golang:1.27
  script: [make build]
  artifacts:
    paths: [dist/]

unit-test:
  stage: test
  image: golang:1.27
  script: [make test]

deploy-staging:
  stage: deploy
  needs: [build, unit-test]
  script: [./deploy.sh staging]
  environment: staging
```

```console
$ gitlab-ci-tool check
GitLab view
-----------
  nothing reported

Extended view
-------------
  -: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given

The configuration is valid: every stage ran and nothing out of scope was met.
$ echo $?
0
```

Read the last line first: it says "valid", and the exit code is 0. The `TOOL003` line is only a
remark: a GitLab server can add content that a repository does not show.

Now check `broken.yml`, the same file with a typing mistake in `needs`:

```console
$ gitlab-ci-tool check broken.yml
GitLab view
-----------
  error: deploy-staging job: undefined need: unit-tests

Extended view
-------------
  broken.yml:17:18: error LOG003: deploy-staging job: undefined need: unit-tests
  -: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given

The configuration is invalid.
$ echo $?
1
```

The GitLab view is the message GitLab gives. The extended view adds the place, line 17, column
18, and a code. The exit code is 1.

## 3. Which files is it made of? `includes`

On a configuration in several files, ask for the list of files before you read any of them. Go to
the second example:

```console
$ cd ../02-includes-and-extends
```

It has an entry file, `.gitlab-ci.yml`:

```yaml
include:
  - local: ci/defaults.yml
  - local: ci/deploy.yml

stages: [test, deploy]

unit-test:
  stage: test
  script:
    - !reference [.setup, script]
    - make test

deploy-staging:
  extends: .deploy
  image: alpine:edge
  environment: staging
```

The defaults of every job, in `ci/defaults.yml`:

```yaml
default:
  image: golang:1.27
  tags: [docker]

.setup:
  script:
    - make deps
```

And a deploy template, in `ci/deploy.yml`:

```yaml
.deploy:
  stage: deploy
  image: alpine:3.22
  script:
    - ./deploy.sh $CI_ENVIRONMENT_NAME
```

```console
$ gitlab-ci-tool includes
.gitlab-ci.yml
  → ci/defaults.yml (include[0], line 2)
  → ci/deploy.yml (include[1], line 3)
```

You should see the two included files, in the order GitLab reads them, each with the line that
includes it.

## 4. What does GitLab make of them? `dump`

`dump` prints the one configuration GitLab builds from these files. With `--provenance`, each value
has the file and line it was written in:

```console
$ gitlab-ci-tool dump --provenance
---
default:
  image: golang:1.27 # ci/defaults.yml:2
  tags:
  - docker # ci/defaults.yml:3
".setup":
  script:
  - make deps # ci/defaults.yml:7
".deploy":
  stage: deploy # ci/deploy.yml:2
  image: alpine:3.22 # ci/deploy.yml:3
  script:
  - "./deploy.sh $CI_ENVIRONMENT_NAME" # ci/deploy.yml:5
stages:
- ".pre" # (synthesised)
- test # .gitlab-ci.yml:5
- deploy # .gitlab-ci.yml:5
- ".post" # (synthesised)
unit-test:
  stage: test # .gitlab-ci.yml:8
  script:
  - - make deps # ci/defaults.yml:7
  - make test # .gitlab-ci.yml:11
deploy-staging:
  stage: deploy # ci/deploy.yml:2
  image: alpine:edge # .gitlab-ci.yml:15
  script:
  - "./deploy.sh $CI_ENVIRONMENT_NAME" # ci/deploy.yml:5
  extends: ".deploy" # .gitlab-ci.yml:14
  environment: staging # .gitlab-ci.yml:16
```

Look at `deploy-staging`: its `script` comes from `ci/deploy.yml`, line 5, and its `image` from
`.gitlab-ci.yml`, line 15. In `unit-test`, the `!reference` is replaced by `make deps`, from
`ci/defaults.yml`.

## 5. Why does this value win? `explain`

When one value is not what you expect, ask about that value:

```console
$ gitlab-ci-tool explain deploy-staging.image
deploy-staging.image = "alpine:edge"
  written at  .gitlab-ci.yml:15:10
  overrides   "alpine:3.22" (by extends)
    written at  ci/deploy.yml:3:10
    include     ci/deploy.yml ← .gitlab-ci.yml (include[1])
    via         extends deploy-staging → .deploy (.gitlab-ci.yml:14:12)
derivation
  extended override .gitlab-ci.yml:15:10-15:21 {by extends, doc0 over [doc2]}
    loaded parse .gitlab-ci.yml:15:10-15:21 {lexeme "alpine:edge" style plain tag !!str}
    overrides:
      extended extends .gitlab-ci.yml:14:12-14:19 {deploy-staging → .deploy}
        loaded parse ci/deploy.yml:3:10-3:21 {lexeme "alpine:3.22" style plain tag !!str}
```

The first line is the value and the second is where it was written. `overrides` is what you were
looking for: `alpine:3.22`, from the template, lost to it. `derivation` is the same story, step by
step.

## 6. Where does a whole job come from? `trace`

When it is the job you do not know, ask for all its keys at once:

```console
$ gitlab-ci-tool trace --job deploy-staging
job deploy-staging at .gitlab-ci.yml:13:1
own file .gitlab-ci.yml
  image = {name: "alpine:edge"}
    written at  .gitlab-ci.yml:15:10
    via         normalize at .gitlab-ci.yml:15:10 {Entry::Image}
    overrides   "alpine:3.22" (by extends)
      written at  ci/deploy.yml:3:10
      include     ci/deploy.yml ← .gitlab-ci.yml (include[1])
      via         extends deploy-staging → .deploy (.gitlab-ci.yml:14:12)
  extends = ".deploy"
    written at  .gitlab-ci.yml:14:12
  environment = {name: "staging", action: "start"}
    written at  .gitlab-ci.yml:16:16
    via         normalize at .gitlab-ci.yml:16:16 {Entry::Environment}
extends deploy-staging → .deploy (.gitlab-ci.yml:14:12)
  stage = "deploy"
    written at  ci/deploy.yml:2:10
    include     ci/deploy.yml ← .gitlab-ci.yml (include[1])
    via         extends deploy-staging → .deploy (.gitlab-ci.yml:14:12)
  script[0] = "./deploy.sh $CI_ENVIRONMENT_NAME"
    written at  ci/deploy.yml:5:7
    include     ci/deploy.yml ← .gitlab-ci.yml (include[1])
    via         extends deploy-staging → .deploy (.gitlab-ci.yml:14:12)
inherited from default:
  tags = ["docker"]
    written at  ci/defaults.yml:3:9
    include     ci/defaults.yml ← .gitlab-ci.yml (include[0])
    via         default {key tags}
GitLab implicit defaults
  ignore = false
    inject    ignored? (lib/gitlab/ci/config/entry/job.rb:231-237)
  job_variables = {}
    inject    default variables {} (lib/gitlab/ci/config/entry/variables.rb:13-15)
    via         normalize {Entry::Variables}
  only = {refs: ["branches", "tags"]}
    inject    default only: of a job (lib/gitlab/ci/config/entry/policy.rb:14)
    via         normalize {Entry::ComplexPolicy}
  root_variables_inheritance = true
    inject    declared default true (lib/gitlab/ci/config/entry/inherit.rb:19-25)
  scheduling_type = :stage
    inject    scheduling_type (lib/gitlab/ci/config/entry/job.rb:210)
```

The keys are in groups: written in the job, received through `extends`, inherited from
`default:`, and added by GitLab. `tags` is there although neither the job nor its template has it:
it comes from `ci/defaults.yml`.

## 7. What does this line reach? `where-used`

Before you edit a shared file, ask the question the other way round. Line 3 of `ci/deploy.yml` is
the `image` of the template:

```console
$ gitlab-ci-tool where-used ci/deploy.yml:3
origin ".deploy".image = "alpine:3.22" (parse at ci/deploy.yml:3:10)
shadowed deploy-staging.image = "alpine:edge" (parse at ci/deploy.yml:3:10)
```

`origin` says that `.deploy` has its image from this line. `shadowed` says that
`deploy-staging` replaces it: a change to line 3 does not reach that job.

## 8. How do I read includes from elsewhere? `lock`

The third example includes a GitLab template, a file of another project and a remote file:

```console
$ cd ../03-external-includes
```

```yaml
include:
  - template: Workflows/MergeRequest-Pipelines.gitlab-ci.yml
  - project: acme/ci-templates
    ref: v2.3.0
    file: deploy.yml
  - remote: https://ci.example.com/notify.yml

build:
  stage: build
  script: [make build]

deploy-production:
  extends: .deploy
  environment: production
```

The tool reads such files from a lockfile, `.gitlab-ci-tool.lock`, and never from the network.
`new-include.yml` adds an include that nobody has locked:

```console
$ gitlab-ci-tool check new-include.yml
GitLab view
-----------
  nothing reported

Extended view
-------------
  new-include.yml:3:5: error SRC007: remote https://ci.example.com/lint.yml: not in .gitlab-ci-tool.lock; run gitlab-ci-tool lock --allow-network (include chain: new-include.yml → https://ci.example.com/lint.yml)
  -: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given

Not checked (the result may differ from GitLab's, so this configuration is not reported as valid):
  - remote https://ci.example.com/lint.yml: not in .gitlab-ci-tool.lock; run gitlab-ci-tool lock --allow-network (include chain: new-include.yml → https://ci.example.com/lint.yml)
$ echo $?
2
```

The GitLab view is empty, and the tool still does not say "valid": it could not read `lint.yml`, so
it lists it under `Not checked` and exits with 2.

The includes of `.gitlab-ci.yml` are locked, and the lockfile is committed with the example. Ask
`lock` whether it is up to date:

```console
$ gitlab-ci-tool lock
.gitlab-ci-tool.lock: 3 entries, unchanged
```

You should see three entries, one per include. Now `check` has everything it needs:

```console
$ gitlab-ci-tool check
GitLab view
-----------
  nothing reported

Extended view
-------------
  -: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given

The configuration is valid: every stage ran and nothing out of scope was met.
$ echo $?
0
```

In your own project you create the lockfile with `lock --allow-network`, the one command that uses
the network: [Lock external includes](../how-to/lock-external-includes.md). The project and the
server of this example do not exist, so there is nothing to fetch for it.

## 9. Which jobs would run? `simulate`

A valid configuration can still give a pipeline without the job you want. The fourth example has
rules:

```console
$ cd ../04-simulate
```

```yaml
workflow:
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"
    - if: $CI_COMMIT_TAG
    - if: $CI_COMMIT_BRANCH == "main"

stages: [build, test, review, deploy]

build:
  stage: build
  script: [make build]

unit-test:
  stage: test
  script: [make test]
  rules:
    - if: $CI_COMMIT_TAG
    - changes: [src/**/*]

nightly-e2e:
  stage: test
  script: [make e2e]
  rules:
    - if: $CI_PIPELINE_SOURCE == "schedule"

review-app:
  stage: review
  script: [./deploy.sh review]
  environment: review
  rules:
    - if: $CI_PIPELINE_SOURCE == "merge_request_event"

deploy-production:
  stage: deploy
  needs: [build, unit-test]
  script: [./deploy.sh production]
  environment: production
  rules:
    - if: $CI_COMMIT_TAG
      when: manual
```

`simulate` needs to know what happened. You say it in a context file. This one,
`merge-request-incomplete.json`, is a merge request:

```json
{
  "schema": "gitlab-ci-tool/context/v1",
  "pipeline": {
    "source": "merge_request_event",
    "merge_request": {"iid": 7, "source_branch": "feature", "target_branch": "main"}
  }
}
```

```console
$ gitlab-ci-tool simulate --context merge-request-incomplete.json
.gitlab-ci.yml:18:16: warning RUL007: the context does not give changed_paths, read by rules[1] of the job unit-test: undecided; give `changed_paths`
-: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given
pipeline: undecided
context:  merge-request-incomplete.json: merge_request_event, merge request !7 from feature into main
workflow: included, by workflow:rules[0] at .gitlab-ci.yml:3:7: if: $CI_PIPELINE_SOURCE == "merge_request_event" is true (CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request-incomplete.json: pipeline.source)

created
  build
    build: when on_success, no rules, only or except
  review
    review-app: when on_success, by rules[0] at .gitlab-ci.yml:31:7: if: $CI_PIPELINE_SOURCE == "merge_request_event" is true (CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request-incomplete.json: pipeline.source)

not created
  nightly-e2e: no rule of its rules matched: rules[0] if: $CI_PIPELINE_SOURCE == "schedule" at .gitlab-ci.yml:24:11 is false (CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request-incomplete.json: pipeline.source)
  deploy-production: no rule of its rules matched: rules[0] if: $CI_COMMIT_TAG at .gitlab-ci.yml:39:11 is false (CI_COMMIT_TAG is not set)

undecided
  unit-test: rules[1] at .gitlab-ci.yml:18:16: changes: src/**/* is undecided (changed_paths is not given)
$ echo $?
2
```

The answer is `undecided`, with the exit code 2: `unit-test` depends on the changed files, and the
context does not give them. The first line names the missing field, `changed_paths`.
`merge-request.json` has it:

```json
{
  "schema": "gitlab-ci-tool/context/v1",
  "pipeline": {
    "source": "merge_request_event",
    "merge_request": {"iid": 7, "source_branch": "feature", "target_branch": "main"}
  },
  "changed_paths": ["docs/index.md"]
}
```

```console
$ gitlab-ci-tool simulate --context merge-request.json
-: info TOOL003: server-side injections (pipeline execution policies, required templates) were not applied: no --injections file was given
pipeline: created
context:  merge-request.json: merge_request_event, merge request !7 from feature into main
workflow: included, by workflow:rules[0] at .gitlab-ci.yml:3:7: if: $CI_PIPELINE_SOURCE == "merge_request_event" is true (CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request.json: pipeline.source)

created
  build
    build: when on_success, no rules, only or except
  review
    review-app: when on_success, by rules[0] at .gitlab-ci.yml:31:7: if: $CI_PIPELINE_SOURCE == "merge_request_event" is true (CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request.json: pipeline.source)

not created
  unit-test: no rule of its rules matched: rules[0] if: $CI_COMMIT_TAG at .gitlab-ci.yml:17:11 is false (CI_COMMIT_TAG is not set); rules[1] changes: src/**/* at .gitlab-ci.yml:18:16 is false (no path of the diff matches (1 changed))
  nightly-e2e: no rule of its rules matched: rules[0] if: $CI_PIPELINE_SOURCE == "schedule" at .gitlab-ci.yml:24:11 is false (CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request.json: pipeline.source)
  deploy-production: no rule of its rules matched: rules[0] if: $CI_COMMIT_TAG at .gitlab-ci.yml:39:11 is false (CI_COMMIT_TAG is not set)
$ echo $?
0
```

Now every job is decided. `build` and `review-app` are created, and each other job has the rule that
kept it out.

To ask about one job only, use `explain --why-not`:

```console
$ gitlab-ci-tool explain --why-not deploy-production --context merge-request.json
deploy-production is not created: no rule of its rules matched
  rules[0] if: $CI_COMMIT_TAG at .gitlab-ci.yml:39:11 is false
    CI_COMMIT_TAG is not set
```

`deploy-production` runs for a tag, and a merge request has none. The directory also has the
contexts of a tag, a schedule and a branch push to try.

## 10. What does my change do? `diff`

Before you merge a change, compare the two configurations:

```console
$ cd ../05-diff
```

`before.yml` is the configuration today:

```yaml
include: ci/base-v1.yml

build:
  extends: .go
  script: [make build]

unit-test:
  extends: .go
  script: [make test]
```

`after.yml` is the change:

```yaml
include: ci/base-v2.yml

build:
  extends: .go
  script: [make build]

unit-test:
  extends: .go
  script: [make test, make coverage]

lint:
  extends: .go
  script: [make lint]
```

```console
$ gitlab-ci-tool diff before.yml after.yml
a: before.yml (valid)
b: after.yml (valid)

job .go changed (ci/base-v1.yml:1:1, ci/base-v2.yml:1:1)
  include     ci/base-v2.yml ← after.yml (include[0])
  ~ image
    a: "golang:1.26"
      written at  ci/base-v1.yml:2:10
      include     ci/base-v1.yml ← before.yml (include[0])
    b: "golang:1.27"
      written at  ci/base-v2.yml:2:10
      include     ci/base-v2.yml ← after.yml (include[0])
job build changed (before.yml:3:1, after.yml:3:1)
  ~ image.name
    a: "golang:1.26"
      within      image: normalize at ci/base-v1.yml:2:10 {Entry::Image}
      written at  ci/base-v1.yml:2:10
      include     ci/base-v1.yml ← before.yml (include[0])
      via         extends build → .go (before.yml:4:12)
    b: "golang:1.27"
      within      image: normalize at ci/base-v2.yml:2:10 {Entry::Image}
      written at  ci/base-v2.yml:2:10
      include     ci/base-v2.yml ← after.yml (include[0])
      via         extends build → .go (after.yml:4:12)
job unit-test changed (before.yml:7:1, after.yml:7:1)
  ~ script
    a: ["make test"]
      written at  before.yml:9:11
    b: ["make test", "make coverage"]
      written at  after.yml:9:11
  ~ image.name
    a: "golang:1.26"
      within      image: normalize at ci/base-v1.yml:2:10 {Entry::Image}
      written at  ci/base-v1.yml:2:10
      include     ci/base-v1.yml ← before.yml (include[0])
      via         extends unit-test → .go (before.yml:8:12)
    b: "golang:1.27"
      within      image: normalize at ci/base-v2.yml:2:10 {Entry::Image}
      written at  ci/base-v2.yml:2:10
      include     ci/base-v2.yml ← after.yml (include[0])
      via         extends unit-test → .go (after.yml:8:12)
job lint added (after.yml:11:1)
```

The text of `build` is the same in both files, and `build` is in the list: its image changes from
`golang:1.26` to `golang:1.27`, because the included file is another one. `unit-test` also has a new
script, and `lint` is a new job. In a git repository, `diff --rev main..HEAD` compares two revisions.

## 11. Run it in CI

Last, let every push run `check`. The sixth example has the job:

```console
$ cd ../06-in-ci
```

```yaml
stages: [verify, build]

ci-config-quality:
  stage: verify
  image: golang:1.27
  variables:
    GITLAB_CI_TOOL_VERSION: v1.0.0
  script:
    - go install "github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@$GITLAB_CI_TOOL_VERSION"
    - gitlab-ci-tool check --format codequality > gl-code-quality-report.json
  artifacts:
    when: always
    reports:
      codequality: gl-code-quality-report.json
  allow_failure:
    exit_codes: [2]

build:
  stage: build
  script: [make build]
```

The job installs the tool and writes a Code Quality report, which GitLab shows on the merge request. See what such a
report holds for `broken.yml`, a file with an error:

```console
$ gitlab-ci-tool check --format codequality broken.yml
[
  {
    "description": "nightly job: chosen stage nightly does not exist; available stages are .pre, build, .post",
    "check_name": "LOG001",
    "fingerprint": "d4ea1712f0c124f63780c762d3323c3ec27f7caeb24e0f30a3dc79f5f95ccc9c",
    "severity": "critical",
    "location": {
      "path": "broken.yml",
      "lines": {
        "begin": 8
      }
    }
  }
]
$ echo $?
1
```

There is one entry, with the message, the file and the line. The exit code is 1, so the job fails. The
last lines of the job, `allow_failure`, make an exit code of 2, something not checked, a warning.

## What you did

You used every command but `completion`, which sets up your shell
([Install](../how-to/install.md#shell-completion)), in this order: `version`, `check`, `includes`, `dump`, `explain`, `trace`,
`where-used`, `lock`, `simulate`, `diff`, then `check` again in a job.

Next, on your own project:

- [Find where a value comes from](../how-to/find-where-a-value-comes-from.md).
- [Lock external includes](../how-to/lock-external-includes.md).
- [Validate a configuration in CI](../how-to/validate-in-ci.md) and
  [Show diagnostics in merge requests](../how-to/report-code-quality.md).
- [Record a context file from a pipeline](../how-to/record-a-context-file.md), to not write contexts
  by hand.
- [Command line](../reference/cli.md): every flag and exit code.
