---
title: Move the GitLab pin
description: Read what a newer GitLab release would change, then move the pinned version, re-record and calibrate.
audience: contributors
---

# Move the GitLab pin

The tool reproduces one GitLab version, the one of `gitlab-pin.yaml`
([ADR-0007](../explanation/decisions/0007-pin-upstream-gitlab-version.md)). Move it in one pull
request, after reading what the new release changes.

## 1. Read the drift

Either start the `oracle-drift` workflow with the tag as `ref` (it also runs every Monday against
the highest tag) and read the job summary and the `drift` artifact, or run it here:

```sh
export GITLAB_DIR=/path/to/the/checkout/at/the/pin
mise exec ruby@3.3.14 -- ruby tools/oracle/drift all --ref vX.Y.Z-ee   # a Ruby of the pin
```

`all` copies the oracle side to `dist/drift/root` with its pin moved, fetches the candidate into
`dist/drift/gitlab` with `tools/oracle/setup` (network; a request gitlab.com refuses is tried again for about ten
minutes), records and compares. Each step is also a
command of its own (`mise run drift -- upstream --candidate DIR`). The repository is not changed.

Each step writes `<step>.json` and `<step>.md` in `dist/drift/`; `summary.md` joins them. A step
marked `NOT RUN` says nothing about the candidate.

| Step | Output | Meaning |
|---|---|---|
| `record` | errors | Cases the oracle could not record. Usually the oracle needs a new stub, shim or gem |
| `cases` | changed, not recorded, per area | GitLab answers differently (under one of the pinned Rubies), or there is no answer |
| `upstream` | changed, removed, new files | Ported Ruby, copied templates and schemas, or new configuration code and templates |
| `flags` | consulted flags, `default_enabled` | What GitLab does by default may have moved |
| `messages` | added, removed, reworded literals | A review list; it holds more than error messages |
| `calibration` | none | Tier 1 versus tier 2, [step 4](#4-calibrate) |

## 2. Decide what each difference is

- **An expected upstream change** shows in the candidate's source: the answer of a case changed
  *and* step 3, 4 or 5 lists the code, flag or message that explains it. Port it.
- **A bug of the tool or of the oracle** is a difference with no such cause, or one the tier-2
  comparison does not confirm: a stub or shim of the oracle answers for code that moved, or gems
  stayed at the old versions. Fix the oracle and run the step again.
- **A mapped file changed and no recording did**: read the diff anyway. Either the change does
  not concern the tool, or no case covers it; add the case.
- A file under `absent` was in neither checkout and was not compared. A checkout cloned before
  `app/services/ci` joined the sparse set needs `git sparse-checkout add app/services/ci`.

## 3. Move the pin and re-record

On a branch:

1. Set `version`, `tag` and `commit` in `gitlab-pin.yaml` and in its embedded copy
   `internal/gitlabversion/gitlab-pin.yaml`, and `GITLAB_COMMIT` in `tools/oracle/Dockerfile`.
2. Compare GitLab's `.tool-versions` with the `ruby` of the pin. A new Ruby also needs a stage
   in the Dockerfile, the matrix of `oracle-recheck.yml` and `internal/gitlabversion`
   ([ADR-0011](../explanation/decisions/0011-ruby-version-is-a-profile-setting.md)).
3. Set the gems of `tools/oracle/Gemfile` to GitLab's `Gemfile.lock` and update
   `tools/oracle/Gemfile.lock`; `tools/oracle/test/bundle_test.rb` checks them.
4. Record on both Rubies. The oracle id is the tag, so the recordings are new members,
   `expected/gitlab-src@<tag>.json`, and `+ruby-3.4.13` where 3.4.13 differs
   ([Record compatibility fixtures](record-compatibility-fixtures.md)). Delete the members of
   the old tag, and mine the keyword cases again (`tools/oracle/mine`).

Then update what ports the old version:

- the Go code, with the recordings as the test, and `docs/upstream-map.yaml` (paths and line
  ranges; `GITLAB_DIR=… mise run upstream-check`);
- `internal/gitlabversion`: limits and `defaultFlags`;
- the embedded copies: the templates in `internal/source/templates` with
  `TemplateBundleCommit`, and the schemas in `internal/jsonschema/schemas`
  (`upstream-check` compares both byte for byte);
- the [compatibility page](../reference/gitlab-compatibility.md): its target line and limits by
  hand, the matrix with `mise run compat-matrix`;
- the lockfile of `examples/03-external-includes`:
  `go test ./internal/cli -run TestExampleLockfile -update`;
- `testdata/compat/known-differences.yaml`, and the version named in documentation and
  comments (`git grep` for the old version and commit).

## 4. Calibrate

Set `DEFAULT_IMAGE` and its comment in `tools/oracle/tier2` to the digest of
`gitlab/gitlab-ee:X.Y.Z-ee.0`. The pull request then runs `oracle-tier2.yml`. A difference
between tier 1 and tier 2 blocks the re-pin. To run it on a container of your own, see
[Calibrate against a real GitLab](record-compatibility-fixtures.md#calibrate-against-a-real-gitlab-tier-2).

With the first move of the pin, the tier-3 probe set is also due
([ADR-0008](../explanation/decisions/0008-oracle-strategy.md), amendment of 2026-12-23).

## Verify

`mise run check` and `mise run oracle-check` pass, the tier-2 job is green, and
the `all` command of [step 1](#1-read-the-drift) with the new tag reports no difference.
