---
title: "Example: simulate a pipeline"
description: One configuration with rules and five contexts - a branch push, a merge request with and without its changed files, a tag and a schedule.
audience: users
---

# Example: simulate a pipeline

Which jobs GitLab would create for a merge request, a tag, a schedule or a push. The walk through it
is in [step 9 of the tour](../../docs/tutorials/command-tour.md#9-which-jobs-would-run-simulate).

`.gitlab-ci.yml` has `workflow:rules`, a job with `changes`, a review app, a nightly job and a manual
deploy that `needs` two jobs. Each context file describes one event:

| Context | Pipeline | Jobs |
|---|---|---|
| `merge-request-incomplete.json` | undecided | `build`, `review-app`; `unit-test` undecided |
| `merge-request.json` | created | `build`, `review-app` |
| `tag.json` | created | `build`, `unit-test`, `deploy-production` (manual) |
| `schedule.json` | created | `build`, `unit-test`, `nightly-e2e` |
| `branch.json` | none: `workflow:rules` leaves it out | |

In order, from this directory:

```console
$ gitlab-ci-tool check                                                    # valid, whatever the event
$ gitlab-ci-tool simulate --context merge-request-incomplete.json         # the changed files are missing
$ echo $?
2
$ gitlab-ci-tool simulate --context merge-request.json                    # the same, with changed_paths
$ gitlab-ci-tool simulate --context tag.json
$ gitlab-ci-tool simulate --context schedule.json
$ gitlab-ci-tool simulate --context branch.json                           # no pipeline is an answer: exit 0
```

To ask why a job is absent:

```console
$ gitlab-ci-tool explain --why-not nightly-e2e --context merge-request.json
nightly-e2e is not created: no rule of its rules matched
  rules[0] if: $CI_PIPELINE_SOURCE == "schedule" at .gitlab-ci.yml:24:11 is false
    "merge_request_event" == "schedule" is false
    CI_PIPELINE_SOURCE="merge_request_event" from --context merge-request.json: pipeline.source
```

The fields of a context file are in
[Command line](../../docs/reference/cli.md#context-file). A CI job can write one for you:
[Record a context file from a pipeline](../../docs/how-to/record-a-context-file.md).
