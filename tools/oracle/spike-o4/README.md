---
title: "Spike gct-djd: two routes to the O4 oracle"
description: "Two prototypes that say which jobs a pipeline would create, one outside Rails and one on a real GitLab, and how to run and compare them."
audience: contributors
---

# Spike gct-djd: two routes to the O4 oracle

Prototypes only. Nothing here is used by `mise run check` or by the recorder. What the
comparison says, and the choice it proposes, is the amendment at the end of
[ADR-0008](../../../docs/explanation/decisions/0008-oracle-strategy.md).

| File | What it is |
|---|---|
| `cases.yaml` | 14 configurations in 41 contexts, read by both routes; its header explains the keys |
| `route_a.rb` | Route A: GitLab's pipeline creation chain outside Rails, on the tier-1 oracle's boot and stubs |
| `route_b.rb` | Route B: the same contexts as real state in a GitLab 19.7.0-ee container |
| `compare.rb` | Puts both answers side by side; exits 1 on a difference it has no explanation for |
| `results.md` | Its output for the run of 2026-12-22 |

## Route A

Needs what the recorder needs ([setup](../../../docs/how-to/record-compatibility-fixtures.md#1-set-up)):
a Ruby of the pin on `PATH`, the gems, and the checkout.

```sh
export GITLAB_DIR=$HOME/src/gitlab
ruby tools/oracle/spike-o4/route_a.rb > a.json          # all; about 3 seconds
ruby tools/oracle/spike-o4/route_a.rb --trace 08-needs  # one case, long backtraces
```

It reads two files outside the sparse checkout with `git show`, each once:
`db/structure.sql` (which the recorder already reads) and `app/helpers/git_helper.rb`.

## Route B

Needs the tier-2 container (`tools/oracle/tier2 up`) and an administrator's token with the
`api` scope in a file. It creates a private group `gctdjd-o4` with one project per case, and
notes what it created in `STATE_DIR`; a second run with the same `STATE_DIR` reuses it.

```sh
export GITLAB_TOKEN_FILE=... STATE_DIR=$(mktemp -d)
ruby tools/oracle/spike-o4/route_b.rb > b.json          # all; minutes
ruby tools/oracle/spike-o4/compare.rb a.json b.json > tools/oracle/spike-o4/results.md
```

It asks three ways: `lint` (the public API), `service` (GitLab's pipeline creation service
with `dry_run`, in one `gitlab-rails runner` whose database session is read-only) and
`real` (the pipeline GitLab created for the event, read in the same runner because no API
shows a job's `when`).
