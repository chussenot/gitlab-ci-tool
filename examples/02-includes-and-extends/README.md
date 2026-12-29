---
title: "Example: includes, extends, !reference and default"
description: A configuration in three files, and the commands that say where each value comes from.
audience: users
---

# Example: includes, extends, !reference and default

A configuration in three files, and the commands that say where each value comes from. The walk
through it starts at
[step 3 of the tour](../../docs/tutorials/command-tour.md#3-which-files-is-it-made-of-includes).

| File | Contains |
|---|---|
| `.gitlab-ci.yml` | `unit-test`, with a `!reference`, and `deploy-staging`, with `extends` |
| `ci/defaults.yml` | `default:` for every job, and the hidden job `.setup` |
| `ci/deploy.yml` | The template `.deploy` |

In order, from this directory:

```console
$ gitlab-ci-tool check                               # is it valid?
$ gitlab-ci-tool includes                            # which files is it made of?
$ gitlab-ci-tool dump                                # GitLab's merged configuration
$ gitlab-ci-tool dump --provenance                   # the same, with the file and line of each value
$ gitlab-ci-tool explain deploy-staging.image        # why this value, and what did it replace?
$ gitlab-ci-tool trace --job deploy-staging          # every key of the job: own, extends, default
$ gitlab-ci-tool trace --job unit-test               # the same, through !reference
$ gitlab-ci-tool where-used ci/deploy.yml:3          # what does this line reach?
$ gitlab-ci-tool where-used ci/defaults.yml:7        # the same, through !reference
```

`dump` and `explain` show the merged configuration, where `default:` is not yet applied to the jobs,
as in GitLab. So `explain` does not know the inherited image of `unit-test`; `trace` shows it:

```console
$ gitlab-ci-tool explain unit-test.image
gitlab-ci-tool: path "unit-test.image" does not exist; nearest existing path: unit-test (has stage, script)
$ echo $?
3
```
