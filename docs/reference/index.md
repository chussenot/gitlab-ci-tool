---
title: Reference
description: Facts to look up - the command line, the development harness, the GitLab compatibility matrix and the diagnostic codes.
audience: everyone
---

# Reference

A reference page states facts in a repeatable shape, one entry per thing, with no
argument. The reasons behind them are in [Explanation](../explanation/index.md).

- **[Command line](cli.md)**: commands, flags, exit codes, how the binary reports its
  version, and the context file of `--context`.
- **[Output formats](output-formats.md)**: the JSON envelope `gitlab-ci-tool/v1`, the
  provenance table of `dump --provenance`, and the data of each command.
- **[Lockfile format](lockfile.md)**: the fields of `.gitlab-ci-tool.lock`, its entry
  types, the content store and when it is stale.
- **[Development harness](harness.md)**: mise tasks, pinned tools, CI workflows,
  commit types and release tags, repository layout.
- **[Compatibility fixture format](fixture-format.md)**: the txtar layout of a case, the
  oracle's JSON result and how results are compared.
- **[GitLab compatibility](gitlab-compatibility.md)**: what is reproduced against
  the pinned GitLab version, and the known differences.
- **[Diagnostic codes](diagnostics.md)**: every diagnostic code, its severity and stage,
  and the GitLab message it corresponds to (generated from the code registry).
