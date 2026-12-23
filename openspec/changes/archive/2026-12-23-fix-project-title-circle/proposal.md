# Proposal: the name of a project closes no circle of variables

## Why

A variable that refers to `$CI_PROJECT_TITLE` was `undecided` when the context did not give the title, as
the title could refer back to it (bead `gct-88c9`, item 4). GitLab refuses `$` and `%` in the name of a
project (`lib/gitlab/regex.rb:14`), so it holds no reference.

## What Changes

- An unknown `CI_PROJECT_TITLE` closes no circle, changes no order of the names in one, and counts for
  10,000 bytes in the 10 MiB limit, as a path does (GitLab accepts 255 characters).

The texts without a known limit, items 1 to 3 of the bead, wait for a decision of the owner.

## Capabilities

### New Capabilities

None.

### Modified Capabilities

- `simulation`: the unknown texts that could close a circle.

## Impact

`internal/simulate`. No recorded case changes.
