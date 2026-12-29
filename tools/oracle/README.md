---
title: Tier-1 compatibility oracle
description: GitLab's own CI configuration code, run outside Rails, that records the expected results of compatibility cases.
audience: contributors
---

# Tier-1 compatibility oracle

GitLab v19.7.0-ee's own Ruby code (`Gitlab::Ci::YamlProcessor`, includes, `extends`,
`!reference`, validation, normalization) run outside Rails, against compatibility cases
in `testdata/compat/`, under each Ruby of the pin: 3.3.14 (the default) and 3.4.13
([ADR-0011](../../docs/explanation/decisions/0011-ruby-version-is-a-profile-setting.md)).
It writes the `expected/gitlab-src@<tag>.json` member of each case, and
`expected/gitlab-src@<tag>+ruby-3.4.13.json` where 3.4.13 answers differently, in the
[fixture format](../../docs/reference/fixture-format.md).

Setup, recording, the stubs and their limits:
[docs/how-to/record-compatibility-fixtures.md](../../docs/how-to/record-compatibility-fixtures.md).

| File | What it does |
|---|---|
| `oracle` | The command: `run <case.txtar>`, `record <path>...` |
| `mine` | Mines cases out of GitLab's own specs into `testdata/compat/keywords/` and records them (`lib/minispec.rb`, `lib/mining.rb`, `lib/mining_seeds.rb`) |
| `setup` | Checks the Ruby, runs `fetch`, installs the gems |
| `fetch` | Fetches the pinned GitLab checkout if it is missing |
| `retry` | Runs a git command again when gitlab.com refuses it |
| `Gemfile`, `Gemfile.lock` | Every gem pinned to the version in GitLab's own `Gemfile.lock` |
| `lib/boot.rb` | Loads GitLab the way `spec/fast_spec_helper.rb` does |
| `lib/stubs.rb`, `lib/shims/` | Infrastructure stand-ins (settings, flags, logging, metrics, routes, model constants, gRPC errors, HTTP, project lookup, abilities) |
| `lib/fake_project.rb` | The case's files served as `project.repository`; the fake `Ci::Pipeline`; what `external.yaml` declares outside the repository (remote responses, other projects, the push's changed paths) |
| `lib/runner.rb` | One case: `case.yaml`, its mode, the result JSON |
| `lib/dry_run.rb` | Mode `dry_run`: GitLab's pipeline creation chain on stand-ins for the models, up to the created jobs (O4) |
| `lib/context.rb` | A `dry_run` case's `context.json`: what the recorder honours and what it refuses |
| `test/context_test.rb` | Unit tests of it: `ruby tools/oracle/test/context_test.rb` |
| `lib/txtar.rb`, `lib/encode.rb` | The archive format; Ruby values to tagged JSON |
| `test/txtar_test.rb` | Unit tests of the two, no GitLab needed: `ruby tools/oracle/test/txtar_test.rb` |
| `tier2`, `lib/tier2.rb` | Tier 2: the corpus through a real GitLab EE container's CI Lint API, compared with the recordings (how-to, "Calibrate against a real GitLab") |
| `lib/tier2_dry_run.rb`, `lib/tier2_dry_run_service.rb` | `tier2 calibrate`: the `dry_run` cases as real state in that container, asked of GitLab's pipeline creation service. The first file runs here, the second inside the container |
| `test/tier2_test.rb` | Unit tests of both comparisons: `ruby tools/oracle/test/tier2_test.rb` |
| `test/minispec_test.rb` | Unit tests of the miner: `ruby tools/oracle/test/minispec_test.rb`. `mise run oracle-tier2-test` runs these four |
| `test/bundle_test.rb` | Every library the recorder loads that GitLab's `Gemfile.lock` pins is at GitLab's version. Needs `GITLAB_DIR` and the installed gems, so `mise run oracle-check` runs it: `ruby tools/oracle/test/bundle_test.rb` |
| `test/runner_test.rb` | Which Ruby errors the recorder takes for a crash of GitLab, and which for a gap of its own; and why a real instance can tag a key `production` of `merged_yaml`. Needs the same, and `mise run oracle-check` runs it too: `ruby tools/oracle/test/runner_test.rb` |
| `drift`, `lib/drift.rb` | What a candidate GitLab release would change against the pin ([how-to](../../docs/how-to/move-the-gitlab-pin.md)); tests: `ruby tools/oracle/test/drift_test.rb` |
| `Dockerfile` | The same, pinned, as a container |
| `spike-o4/` | What stays of the spike behind `lib/dry_run.rb`: its results ([README](spike-o4/README.md)) |
