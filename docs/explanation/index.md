---
title: Explanation
description: Why gitlab-ci-tool is designed the way it is - architecture, provenance, testing strategy, decisions and the Phase 0 research behind them.
audience: contributors
---

# Explanation

An explanation page answers **"why is it like this?"**: the trade-off, the
alternative that was rejected, and the evidence. It is meant to be read, not
looked up.

The design:

- **[Architecture](architecture.md)**: processing stages, packages, data model,
  diagnostics and CLI.
- **[Provenance model](provenance.md)**: how every value carries its derivation.
- **[Testing strategy](testing.md)**: differential testing against GitLab's own
  code.
- **[Implementation plan](implementation-plan.md)**: the vertical slices, the first
  one in detail.
- **[Architecture decision records](decisions/index.md)**: one decision per page,
  with the alternatives considered.

The evidence:

- **[Phase 0 study](research/index.md)**: the verdict, and the detailed notes on
  GitLab's engine with upstream `path:line` references.

The way the project is worked on:

- **[Agent workflow and harness](agent-workflow.md)**: what OpenSpec, beads, pact,
  recount, Ponytail, Cocogitto and mise are each for, and where their
  responsibilities stop.
