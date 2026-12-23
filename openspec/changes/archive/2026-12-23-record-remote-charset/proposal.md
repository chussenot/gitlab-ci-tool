## Why

GitLab reads a remote file by the `charset` of its HTTP response. The lockfile did not hold it, and the tool read every file as UTF-8: a wrong answer given as certain for a file that is not all ASCII (bead `gct-vsc.18`). The owner accepted the format change on 2026-12-23 (amendment to ADR-0014).

## What Changes

- `lock` records the charset in a new optional field of a remote entry.
- The analysis reads the file as GitLab does under it, or reports the include as not checked.
- A file whose bytes its charset makes invalid is reported as the crash of GitLab it is (`INC031`).

## Capabilities

### Modified Capabilities

- `lockfile`: the field `charset`.
- `external-includes`: how a remote file is read.
- `yaml-loading`: a remote file no longer gives `YAML010`.
- `entry-framework`: the list of crash codes.

## Impact

`internal/source/lock`, `internal/source/online`, `internal/include`, `internal/yamlx`; the recorder; the lockfile, compatibility and `lock` pages.
