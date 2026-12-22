# Proposal: the Ruby version is a profile setting

## Why

GitLab 19.7.0 supports two Rubies (`.tool-versions`: `ruby 3.4.13 3.3.14`), and the
answers differ between them: `Hash#inspect` spacing in messages, Psych 5.1.2 against 5.2.2
when loading (`0x_`) and dumping (`Y`/`N`), and `Kernel#Float`. The official 19.7.0-ee
image runs 3.3.14, while tier 1 recorded 3.4.13 only, so tier 2 needed a `ruby-version`
rule to explain five cases.
[ADR-0011](../../../../docs/explanation/decisions/0011-ruby-version-is-a-profile-setting.md)
makes the Ruby a profile setting, defaulting to 3.3.14.

## What Changes

- `gitlab-pin.yaml` `ruby` lists both Rubies, the default first; the oracle refuses any
  other and records under each.
- Fixtures: the default recording is the 3.3.14 answer; a case whose answer differs under
  3.4.13 carries a second recording, `expected/gitlab-src@<tag>+ruby-3.4.13.json`.
- The GitLab profile gains `ruby`, selectable with `--setting ruby=VERSION`; every
  Ruby-dependent port reads it. The Go replay runs every case under both values.
- Tier 2 loses its `ruby-version` rule.

## Impact

- Capabilities: `cli` (the setting). The fixture and recorder changes extend
  `add-compat-harness`'s specs and are described in `docs/reference/fixture-format.md`.
- Bead: gct-auo.12.
