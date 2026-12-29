---
title: Tutorials
description: Learning-oriented walkthroughs for first-time users - a tour of every command, then one on where a value comes from and one on simulating a push - and which command to use when.
audience: users
---

# Tutorials

A tutorial here takes someone who has never used `gitlab-ci-tool` through one
complete, successful run, step by step, with a result to check at every step and
no theory along the way.

- **[Tour: the commands in the order you use them](command-tour.md)**: start here. Every
  command once, on the projects of [`examples/`](../../examples/README.md).
- **[See where every value of a job comes from](first-provenance.md)**: build a
  three-file project, then follow one value back to the line that wrote it, through
  two includes and an `extends` chain, and see what `check` says today and why.
- **[See which jobs a pipeline would have](first-simulation.md)**: describe a push in a
  context file, run `simulate`, and ask why a job is missing.

Each starts from an installed binary: [Install gitlab-ci-tool](../how-to/install.md).

## Which command, when

In the order you use them:

| Command | The question it answers | Tour | Example |
|---|---|---|---|
| `version` | Which GitLab release are the answers for? | [Step 1](command-tour.md#1-get-the-examples-and-check-your-version) | [`01-check`](../../examples/01-check/README.md) |
| `check` | Is this configuration valid, and was all of it checked? | [Step 2](command-tour.md#2-is-this-configuration-valid-check) | [`01-check`](../../examples/01-check/README.md) |
| `includes` | Which files is it made of? | [Step 3](command-tour.md#3-which-files-is-it-made-of-includes) | [`02-includes-and-extends`](../../examples/02-includes-and-extends/README.md) |
| `dump` | What is the merged configuration? | [Step 4](command-tour.md#4-what-does-gitlab-make-of-them-dump) | [`02-includes-and-extends`](../../examples/02-includes-and-extends/README.md) |
| `explain` | Why does this value win, and what did it replace? | [Step 5](command-tour.md#5-why-does-this-value-win-explain) | [`02-includes-and-extends`](../../examples/02-includes-and-extends/README.md) |
| `trace` | Where does every key of this job come from? | [Step 6](command-tour.md#6-where-does-a-whole-job-come-from-trace) | [`02-includes-and-extends`](../../examples/02-includes-and-extends/README.md) |
| `where-used` | What does this file or line reach? | [Step 7](command-tour.md#7-what-does-this-line-reach-where-used) | [`02-includes-and-extends`](../../examples/02-includes-and-extends/README.md) |
| `lock` | How are the includes from elsewhere read offline? | [Step 8](command-tour.md#8-how-do-i-read-includes-from-elsewhere-lock) | [`03-external-includes`](../../examples/03-external-includes/README.md) |
| `simulate` | Which jobs would this push, merge request or tag have? | [Step 9](command-tour.md#9-which-jobs-would-run-simulate) | [`04-simulate`](../../examples/04-simulate/README.md) |
| `explain --why-not` | Why is this job absent? | [Step 9](command-tour.md#9-which-jobs-would-run-simulate) | [`04-simulate`](../../examples/04-simulate/README.md) |
| `diff` | What does my change do to each job? | [Step 10](command-tour.md#10-what-does-my-change-do-diff) | [`05-diff`](../../examples/05-diff/README.md) |
| `check` in a job | Is every push still valid? | [Step 11](command-tour.md#11-run-it-in-ci) | [`06-in-ci`](../../examples/06-in-ci/README.md) |
| `completion` | How do I get tab completion in my shell? | - | [Install](../how-to/install.md#shell-completion) |

One more command, `record-context`, runs only in a GitLab job and writes the context file that
`simulate` reads: [Record a context file from a pipeline](../how-to/record-a-context-file.md).

Contributors start with [Set up a development environment](../how-to/development.md).
