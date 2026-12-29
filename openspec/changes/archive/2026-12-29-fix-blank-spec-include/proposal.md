# Proposal: a blank string is a present spec:include

## Why

GitLab tests `present?` on the value of the `spec:include` entry, which is a list whatever was written
(`lib/gitlab/config/entry/composable_array.rb:42`, `lib/gitlab/ci/config/interpolation/interpolator.rb:88`).
So `spec: {include: ''}` is an include of `''`, which no file class takes. The tool tested the string
as written, found it blank and ignored the keyword: it reported a later error, or none and accepted
the configuration (bead `gct-vsc.24`, found by the nightly fuzz run).

## What Changes

- `spec:include` is present when its flattened list holds an item. A blank string is one item.
- `tools/oracle/setup` fetches every file the oracle reads, so that a run needs no network.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `include-inputs`: when `spec:include` is present.

## Impact

`internal/interp`, `tools/oracle/setup`, `tools/difffuzz/known.txt`. No recorded case changes.
