---
title: "ADR-0001: Record architecture decisions"
description: "Architectural decisions are recorded as short, numbered ADRs."
audience: contributors
---

# ADR-0001: Record architecture decisions

- Status: accepted
- Date: 2026-12-17

## Context

`gitlab-ci-tool` reproduces the behaviour of a large, moving upstream codebase (GitLab's
CI/CD configuration engine). Many design choices are trade-offs between fidelity to GitLab,
offline reproducibility and explainability. Those trade-offs must stay visible, because the
same questions will come back every time GitLab changes.

## Decision

Architectural decisions are recorded as short ADRs in `docs/explanation/decisions/`, numbered
sequentially (`NNNN-kebab-title.md`), using this structure:

- **Status**: proposed, accepted, superseded by ADR-NNNN, or deprecated.
- **Context**: the forces at play, with evidence (GitLab source references `path:line` at a
  pinned upstream commit, experiment results, measurements).
- **Decision**: what we do.
- **Alternatives considered**: ranked, with why each lost.
- **Consequences**: what becomes easier, harder, or must now be maintained.

An ADR is required for any change to: the core data model, the provenance model, the
processing stage order, the compatibility target (GitLab version), the oracle strategy, or a
new runtime dependency.

## Consequences

Decisions are reviewable in pull requests and discoverable later. Superseding an ADR is
cheap; silently diverging from one is not allowed.
