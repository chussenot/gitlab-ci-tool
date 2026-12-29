---
title: "Example: check a configuration"
description: One valid configuration, one with an error and one that cannot be fully checked, with the exit code of check for each.
audience: users
---

# Example: check a configuration

What `check` answers, and with which exit code. The walk through it is in
[step 2 of the tour](../../docs/tutorials/command-tour.md#2-is-this-configuration-valid-check).

| File | Contains |
|---|---|
| `.gitlab-ci.yml` | A valid build, test and staging deploy |
| `broken.yml` | The same, with a `needs` on a job that does not exist |
| `not-checked.yml` | A remote include that is not locked |

In order, from this directory:

```console
$ gitlab-ci-tool version                             # the tool, and the GitLab release it reproduces
$ gitlab-ci-tool check                               # valid
$ echo $?
0
$ gitlab-ci-tool check broken.yml                    # invalid: GitLab refuses it
$ echo $?
1
$ gitlab-ci-tool check not-checked.yml               # no certain error, but something was not read
$ echo $?
2
$ gitlab-ci-tool check missing.yml                   # usage error: there is no such file
$ echo $?
3
```

The same answer for a program, with the same exit codes:

```console
$ gitlab-ci-tool check --format json broken.yml         # every diagnostic, with its position
$ echo $?
1
$ gitlab-ci-tool check --format gitlab broken.yml       # the shape of GitLab's CI Lint API
$ echo $?
1
$ gitlab-ci-tool check --format codequality broken.yml  # a Code Quality report
$ echo $?
1
```

The shapes are in [Output formats](../../docs/reference/output-formats.md#8-check) and
[Command line](../../docs/reference/cli.md#check---format-gitlab). Example
[`03-external-includes`](../03-external-includes/README.md) shows how to go from 2 to 0.
