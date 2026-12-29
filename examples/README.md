---
title: Examples
description: Six small projects that together use every command of gitlab-ci-tool except completion, in the order you would use them.
audience: users
---

# Examples

Six small projects that together use every command except `completion`, which sets up your shell
([Install](../docs/how-to/install.md#shell-completion)). Each has a `README.md` with its commands in order.
The [tour](../docs/tutorials/command-tour.md) goes through all of them and shows every output. To get
the binary, see [Install gitlab-ci-tool](../docs/how-to/install.md).

| Example | Shows | Commands |
|---|---|---|
| [`01-check`](01-check/README.md) | A valid file, a broken one and one that cannot be fully checked | `version`, `check` |
| [`02-includes-and-extends`](02-includes-and-extends/README.md) | Where each value comes from, across three files | `includes`, `dump`, `explain`, `trace`, `where-used` |
| [`03-external-includes`](03-external-includes/README.md) | Template, project and remote includes, read offline | `lock`, `check` |
| [`04-simulate`](04-simulate/README.md) | Which jobs a merge request, a tag, a schedule or a push gives | `simulate`, `explain --why-not` |
| [`05-diff`](05-diff/README.md) | What a change does to each job | `diff` |
| [`06-in-ci`](06-in-ci/README.md) | The tool in a GitLab job | `check --format codequality` |

The test suite runs every command of these pages in these directories (`internal/cli/tutorial_test.go`).
