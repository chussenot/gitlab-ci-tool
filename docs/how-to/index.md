---
title: How-to guides
description: Task-oriented guides for contributors and maintainers. Each assumes you already know what you want to do and gives the steps.
audience: users, contributors
---

# How-to guides

A how-to guide answers **"how do I do this?"** for someone who has already
decided to do it. It gives the steps and the result to expect. Where a concept is
needed to use a step correctly, it links to [Explanation](../explanation/index.md)
instead of explaining inline.

Using the tool:

- **[Install gitlab-ci-tool](install.md)**: from a release archive, with `go install` or
  from a checkout.
- **[Find where a value comes from](find-where-a-value-comes-from.md)**: `explain`,
  `trace` and `where-used`.
- **[See what a stage did](see-what-a-stage-did.md)**: `dump --stage`, and comparing two
  stages.
- **[Validate a configuration in CI](validate-in-ci.md)**: gate on `check`, read its exit
  codes, and decide what to do when something was not checked.
- **[Show diagnostics in merge requests](report-code-quality.md)**: publish `check`'s
  diagnostics as a Code Quality report.
- **[Lock external includes](lock-external-includes.md)**: pin `remote`, `project` and
  `component` includes in a committed lockfile, check offline in CI, update it.
- **[Record a context file from a pipeline](record-a-context-file.md)**: a job that writes
  the context `simulate` needs, and what to check in it.

Working on the project:

- **[Set up a development environment](development.md)**: tools, gates, cloud
  sessions, bumping a pinned tool.
- **[Plan and track work](track-work.md)**: OpenSpec for what to build, beads for
  the work items, pact when several agents share the repository, recount to audit.
- **[Write documentation](write-documentation.md)**: pick the section, front
  matter, navigation, the docs gates.
- **[Cut a release](release.md)**: version and changelog with Cocogitto, then the
  release workflow.
- **[Move the GitLab pin](move-the-gitlab-pin.md)**: read what a newer GitLab would
  change, then re-pin.
- **[Record compatibility fixtures](record-compatibility-fixtures.md)**: set up the
  tier-1 oracle (GitLab's own Ruby code) and record the expected results of
  `testdata/compat/` cases.

Reproducing the Phase 0 evidence:

- **[Run the Ruby oracle spike](run-the-oracle-spike.md)**: GitLab's own
  configuration code, outside Rails.
- **[Run the YAML divergence experiment](run-the-yaml-divergence-experiment.md)**:
  Psych as GitLab calls it, against the Go YAML libraries.
