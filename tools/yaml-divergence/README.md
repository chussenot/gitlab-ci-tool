---
title: YAML divergence experiment
description: Psych, as GitLab calls it, compared with the Go YAML libraries.
audience: contributors
---

# YAML divergence experiment

Psych, as GitLab calls it, compared with the Go YAML libraries. Phase 0 research tooling, not product code.

How to run it, what each file does and the recorded results:
[docs/how-to/run-the-yaml-divergence-experiment.md](../../docs/how-to/run-the-yaml-divergence-experiment.md).

The corpus inputs are also recorded as compatibility cases under
[`testdata/compat/yaml/`](../../testdata/compat/yaml/) (`div-*.txtar`, one per input, with
GitLab's own answer from the oracle). Their `source:` line names the input.
