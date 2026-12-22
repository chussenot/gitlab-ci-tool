---
title: "Spike gct-djd: two routes to the O4 oracle"
description: "What stays of the spike that compared two ways to learn which jobs a pipeline would have: its results, and the prototype that asks a real GitLab."
audience: contributors
---

# Spike gct-djd: two routes to the O4 oracle

The spike compared two ways to learn which jobs GitLab creates, on the same 41 contexts. The
choice is the amendment at the end of
[ADR-0008](../../../docs/explanation/decisions/0008-oracle-strategy.md). Route A, GitLab's
pipeline creation chain outside Rails, is now the recorder's `mode: dry_run`
([`lib/dry_run.rb`](../lib/dry_run.rb)), so its prototype is gone. Nothing here is used by
`mise run check` or by the recorder.

| File | Why it stays |
|---|---|
| `results.md` | Both answers of the run of 2026-12-22, which ADR-0008 cites |
| `route_b.rb` | Route B: the contexts as real state in a GitLab 19.7.0-ee container. The calibration of the recordings (bead gct-b43.1) starts from it |
| `cases.yaml` | The 14 configurations in 41 contexts `route_b.rb` reads; its header explains the keys |
| `compare.rb` | The differences between the routes that have an explanation, each with its reason. It compares two result files; route A's is no longer produced here |

## Route B

Needs the tier-2 container (`tools/oracle/tier2 up`) and an administrator's token with the
`api` scope in a file. It creates a private group `gctdjd-o4` with one project per case, and
notes what it created in `STATE_DIR`; a second run with the same `STATE_DIR` reuses it.

```sh
export GITLAB_TOKEN_FILE=... STATE_DIR=$(mktemp -d)
ruby tools/oracle/spike-o4/route_b.rb > b.json          # all; minutes
```

It asks three ways: `lint` (the public API), `service` (GitLab's pipeline creation service
with `dry_run`, in one `gitlab-rails runner` whose database session is read-only) and
`real` (the pipeline GitLab created for the event, read in the same runner because no API
shows a job's `when`).
