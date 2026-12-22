# Proposal: the specs say what the binary does

## Why

Slices 3 and 4 implemented what Slice 2 reported as `TOOL` diagnostics, but added
requirements instead of changing the old ones. `openspec/specs/` now holds requirements
the binary contradicts, for example that any `rules:if` leaves the analysis incomplete.

## What Changes

- Requirements a later slice made untrue are modified to what the binary does.
- Requirements a later one covers, or whose title is untrue, are removed; what is still
  true in them moves, with its scenarios, into the requirement their migration names.
- No behaviour change.

## Impact

- Capabilities: the 18 under `specs/`.
- Bead: gct-crr.

Two Purpose paragraphs (`entry-job`, `logical-validation`) said later keywords and checks are
not run; a delta cannot change a Purpose, so they are edited directly in `openspec/specs/`.
