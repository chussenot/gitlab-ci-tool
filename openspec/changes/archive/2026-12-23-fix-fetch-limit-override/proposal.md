# Proposal: read the flag that gives fetching 90 seconds

## Why

`--feature-flag ci_config_fetch_timeout_override=true` was accepted and ignored: the tool reported the
timeout at the tenth refused remote URL, where GitLab gives the first include's error up to the
twenty-ninth (`lib/gitlab/ci/config.rb:303-311`; bead `gct-q3fx`).

## What Changes

- With the flag on, the limit on fetching is 90 seconds.

No setting is added. The limit an instance sets with `GITLAB_CI_CONFIG_FETCH_TIMEOUT_SECONDS` (0 to 60
seconds, `config.rb:13`) stays unknown to the tool, which answers for the default of 30: a setting for it
is a decision of the owner.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `external-includes`: the limit on fetching.

## Impact

`internal/include`. No recorded case changes.
