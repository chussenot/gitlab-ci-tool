---
title: Tutorials
description: Learning-oriented walkthroughs for first-time users, tracing a value of a three-file project, then simulating the pipeline of a push.
audience: users
---

# Tutorials

A tutorial here takes someone who has never used `gitlab-ci-tool` through one
complete, successful run, step by step, with a result to check at every step and
no theory along the way.

- **[See where every value of a job comes from](first-provenance.md)**: build a
  three-file project, then follow one value back to the line that wrote it, through
  two includes and an `extends` chain, and see what `check` says today and why.
- **[See which jobs a pipeline would have](first-simulation.md)**: describe a push in a
  context file, run `simulate`, and ask why a job is missing.

Contributors start with [Set up a development environment](../how-to/development.md).
