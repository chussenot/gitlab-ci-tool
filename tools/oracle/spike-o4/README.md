---
title: "Spike gct-djd: two routes to the O4 oracle"
description: "What stays of the spike that compared two ways to learn which jobs a pipeline would have: its results, and the configurations they are about."
audience: contributors
---

# Spike gct-djd: two routes to the O4 oracle

The spike compared two ways to learn which jobs GitLab creates, on the same 41 contexts. The
choice is the amendment at the end of
[ADR-0008](../../../docs/explanation/decisions/0008-oracle-strategy.md). Both prototypes were
replaced and are only in the Git history:

- Route A, GitLab's pipeline creation chain outside Rails, is the recorder's `mode: dry_run`
  ([`lib/dry_run.rb`](../lib/dry_run.rb)).
- Route B, the same contexts as real state in a GitLab container, is `tools/oracle/tier2 calibrate`
  ([how to run it](../../../docs/how-to/record-compatibility-fixtures.md#calibrate-the-pipeline-creation-cases)).
  It kept one of the prototype's three ways of asking, the pipeline creation service with
  `dry_run`. The CI Lint API and the pipelines GitLab created for real events were compared once,
  here.

Nothing here is run any more.

| File | Why it stays |
|---|---|
| `results.md` | Both answers of the run of 2026-12-22, which ADR-0008 cites |
| `cases.yaml` | The 14 configurations in 41 contexts it is about; its header explains the keys |
