---
title: "Run the Ruby oracle spike"
description: "Run GitLab's own configuration code outside Rails against a GitLab checkout, as a differential-testing oracle."
audience: contributors
---

# Run the Ruby oracle spike

> **Spike quality. Phase 0 evidence, not production tooling.** It shows that GitLab's own
> configuration engine can run outside Rails, so it can serve as a local, deterministic
> differential-testing oracle. See
> [Oracles and prior art](../explanation/research/oracles-and-prior-art.md) §2b
> and [ADR-0008](../explanation/decisions/0008-oracle-strategy.md).
>
> **Superseded.** The production oracle is [`tools/oracle`](../../tools/oracle/README.md):
> Ruby 3.4.13, GitLab v19.7.0-ee with EE, GitLab's own boot path and gem versions, and a
> fake repository for `include:local`. It closes known gaps 1 to 4 below, gap 5 for
> `include:local` only, and gap 6 except for the infrastructure stand-ins it lists (gap 3
> turned out moot: v19.7.0 has no Psych parser patch). See [Record compatibility fixtures](record-compatibility-fixtures.md).

It loads GitLab's `lib/` from a GitLab source checkout using Zeitwerk, adds about 70 stub
definitions for Rails-application singletons (`stubs.rb`), and runs GitLab's real code.
No database, Redis, Gitaly, Rails boot or Docker is involved.

## Files

The spike lives in [`tools/oracle-spike/`](../../tools/oracle-spike/).

| File | What it does |
|---|---|
| `boot.rb` | Requires ActiveSupport, `gitlab-utils` and the stubs, then sets up Zeitwerk over the checkout's `lib/` and `gems/gitlab-ci-config/lib`. |
| `stubs.rb` | Stand-ins for `Gitlab::CurrentSettings` (default limits), `Feature` (reads `default_enabled` from `config/feature_flags/**`), model constants and enums, loggers, gettext. |
| `harness.rb` | Drives the stages by hand: `Yaml::Loader` → `Extendable` → `Tags::Resolver` → `Entry::Root` → `Normalizer`. Logical validation is **not** run. |
| `harness2.rb` | Drives the real `Gitlab::Ci::YamlProcessor#execute` (what CI Lint's static check uses) and prints `valid`, `errors`, `warnings`, `merged_yaml`, `stages`, `builds`. |
| `masstest.rb` | Runs many files through `YamlProcessor` and prints a summary. |
| `cases/` | Small inputs used during the spike. |

## Run

```sh
cd tools/oracle-spike

# One-time: gems (versions as used in the spike; GitLab's Gemfile.lock pins activesupport 8.0.5.2)
gem install --user-install activesupport:8.0.5.2 activemodel:8.0.5.2 zeitwerk re2 \
  json_schemer gitlab_chronic_duration actionview oj nokogiri toml-rb yajl-ruby batch-loader
# Do NOT install the rubygems package `gitlab-safe_request_store`: it is a placeholder that raises.

# A GitLab checkout (CE+EE); a sparse checkout of lib/, gems/, app/validators/,
# app/models/, config/feature_flags/ is enough.
GITLAB=/path/to/gitlab

ruby harness2.rb "$GITLAB" cases/basic.yml
ruby harness2.rb "$GITLAB" cases/yaml11-coercion.yml
ruby masstest.rb "$GITLAB" "$GITLAB"/lib/gitlab/ci/templates/**/*.yml
```

Measured in Phase 0 (4 vCPU container, Ruby 3.3.6): one configuration takes about 0.7 s
including boot; all 134 GitLab templates take 2.8 s in one process.

## Example: YAML 1.1 coercion, as reported by GitLab itself

`cases/yaml11-coercion.yml` contains:

```yaml
yes_job:
  <<: *v
  variables:
    ON: on
    V: 1.10
```

GitLab's real validator answers:

```
jobs:yes_job:variables:true key must be an alphanumeric string
```

The unquoted key `ON` is a YAML 1.1 boolean. With the key quoted (`"ON": on`), GitLab
accepts the job and stores the variables as `ON=true` and `V=1.1`. Both coercions are silent
in GitLab. `gitlab-ci-tool` must reproduce them, and its provenance model
(`coerce` derivations) is designed to explain them.

## Known gaps (must be closed before this becomes the tier-1 oracle)

1. **Ruby and gem versions**: the spike ran on Ruby 3.3.6 / Psych 5.1.2 / libyaml 0.2.5.
   GitLab pins Ruby 3.4.13 and its own `Gemfile.lock`. The production oracle must use
   exactly those.
2. **CE only**: `prepend_mod_with` is stubbed to a no-op, so EE behaviour (keys such as
   `secrets`, `identity`, `dast_configuration`; EE `YamlProcessor` checks) is missing. Use
   the EE injection from `spec/rails_autoload.rb`.
3. **Psych patch not loaded**: `config/initializers/psych_parser.rb` /
   `lib/gitlab/patch/psych_parser.rb` must be loaded for fidelity.
4. **Hand-copied enums** (`Ci::Build.failure_reasons`, abridged) must be generated from
   `app/models/concerns/enums/**`.
5. **No repository**: `include:local`, `include:project` and `rules:exists` need a
   fixture-backed fake repository; `include:remote` needs a fake HTTP layer;
   `include:component` needs the catalog (Docker calibration oracle instead).
6. **Bootstrap**: replace the hand-written stubs with GitLab's own no-Rails bootstrap
   (`spec/fast_spec_helper.rb`, `spec/rails_autoload.rb`, `IN_MEMORY_APPLICATION_SETTINGS`).
