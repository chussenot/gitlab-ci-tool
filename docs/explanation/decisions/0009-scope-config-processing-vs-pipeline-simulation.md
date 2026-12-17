---
title: "ADR-0009: Separate deterministic configuration processing from context-dependent pipeline simulation"
description: "Deterministic configuration processing is separate from context-dependent pipeline simulation."
audience: contributors
---

# ADR-0009: Separate deterministic configuration processing from context-dependent pipeline simulation

- Status: proposed
- Date: 2026-12-17

## Context

GitLab splits work between two layers
([research/rules-expressions-variables.md](../research/rules-expressions-variables.md)):

1. **Configuration processing** (`Gitlab::Ci::Config` + `YamlProcessor`): YAML, includes,
   `extends`, `!reference`, `default:`, validation, `parallel` expansion. Its inputs are
   the content plus a small set of facts (variables for include expansion, the repository
   for includes, include rules).
2. **Pipeline creation** (`Ci::CreatePipelineService` chain): `workflow:rules`, job
   `rules`/`only`/`except`, `needs` pruning, variable precedence, seeding. It depends heavily
   on runtime context: pipeline source, refs, merge request, changed files, CI/CD variables.

The brief excludes a pipeline *execution* engine but asks the tool to explain "why is this job
included or excluded", which belongs to pipeline *creation*.

## Decision

- Layer 1 (`engine`) is deterministic given its explicit inputs, and is the default for
  `check`, `dump`, `trace`, `includes`, `diff`.
- Layer 2 (`simulate`) evaluates `workflow:rules`, job rules, `only/except` and variable
  precedence **against an explicit evaluation context** (pipeline source, ref, tags, MR
  attributes, changed files, CI/CD variables, repository file list), and produces
  decisions with traces ([provenance.md §5](../provenance.md#5-decision-records)).
  It is invoked explicitly (`explain --context push-main.yaml`, `simulate`), never
  implicitly.
- Neither layer executes jobs, schedules runners, or persists anything.
- The include-time subset of layer 2 (`include:rules`, variable expansion in include
  locations) is needed by layer 1 and lives in shared packages (`expr`, `vars`,
  `rules`).

## Consequences

- "Will GitLab accept this file?" never depends on guessed runtime context.
- "What would a merge-request pipeline on branch X contain?" is answered precisely from a
  context the user controls, or that the tool records from a real pipeline.
- The evaluation context schema is a public, versioned contract.
