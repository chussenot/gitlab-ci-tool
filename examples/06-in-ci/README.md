---
title: "Example: run the tool in a GitLab job"
description: A job that installs gitlab-ci-tool, checks the configuration and publishes the result as a Code Quality report.
audience: users
---

# Example: run the tool in a GitLab job

A job that checks the configuration it is part of, and shows the result on the merge request. The walk
through it is in [step 11 of the tour](../../docs/tutorials/command-tour.md#11-run-it-in-ci).

| File | Contains |
|---|---|
| `.gitlab-ci.yml` | The job `ci-config-quality` to copy, and a build |
| `broken.yml` | A job in a stage that does not exist, to see a report |

What the job runs, in order, from this directory:

```console
$ gitlab-ci-tool check                                  # what you read in a terminal
$ gitlab-ci-tool check --format codequality broken.yml  # the report of a file with an error
$ echo $?
1
```

With nothing to report, the report is an empty list:

```console
$ gitlab-ci-tool check --format codequality
[]
$ echo $?
0
```

An exit code of 1 fails the job. 2, something not checked, is a warning, because of `allow_failure`.
The details are in [Show diagnostics in merge requests](../../docs/how-to/report-code-quality.md) and
[Validate a configuration in CI](../../docs/how-to/validate-in-ci.md).
