---
title: "Example: compare two configurations"
description: Two revisions of one configuration, and what changes in each job, shared template included.
audience: users
---

# Example: compare two configurations

What a change does to each job. The walk through it is in
[step 10 of the tour](../../docs/tutorials/command-tour.md#10-what-does-my-change-do-diff).

| File | Contains |
|---|---|
| `before.yml`, `ci/base-v1.yml` | Two jobs that extend `.go`, on `golang:1.26` |
| `after.yml`, `ci/base-v2.yml` | The same on `golang:1.27`, with one more command and one more job |

In order, from this directory:

```console
$ gitlab-ci-tool check after.yml                          # is the new one valid?
$ gitlab-ci-tool diff before.yml after.yml                # what changes, job by job
$ gitlab-ci-tool diff --format json before.yml after.yml  # the same, for a program
```

The exit code tells whether the two are valid, not whether they differ. Two equal configurations say
so:

```console
$ gitlab-ci-tool diff before.yml before.yml
a: before.yml (valid)
b: before.yml (valid)

No difference: both configurations compose to the same values.
```

In a git repository, `gitlab-ci-tool diff --rev main..HEAD` compares two revisions of `.gitlab-ci.yml`:
[Command line](../../docs/reference/cli.md#diff).
