# Design: drift pipeline

## Context

Inventory of testing.md §6 before this change:

| Step | Existed | Missing |
|---|---|---|
| 1 re-record at a new id | `oracle record` names recordings after the tag of `gitlab-pin.yaml`; `setup` fetches the pinned commit; the Dockerfile takes `GITLAB_COMMIT` | a way to point all of this at another tag without editing the repository |
| 2 diff per feature area | `record --check` (same id only) | comparing the recordings of two ids, grouped by area |
| 3 upstream source watch | `upstream diff` (two commits of one git checkout) | comparing two trees; new files; a result to read |
| 4 feature-flag watch | flag values in each recording's stamp, `defaultFlags` | the comparison of `config/feature_flags` |
| 5 message catalogue | nothing | all of it |
| 6 tier 1 vs tier 2 | `oracle-tier2.yml`, weekly, at the pin | nothing at the pin; a candidate has no image digest until the re-pin changes it |

## Goals / Non-Goals

**Goals:** one local command per step; the tree steps work without recording.
**Non-Goals:** moving the pin; opening pull requests; calibrating a candidate on tier 2.

## Decisions

- **The candidate is a disposable copy of the oracle side.** `gitlab-pin.yaml`,
  `tools/oracle` and the cases without their recordings are copied under `--out`, and the pin
  in the copy is moved. The existing `setup`, `record` and Dockerfile then work unchanged,
  and the repository is never written. *Rejected: an option of the oracle for another pin*,
  which every gate that checks the pin would have to honour.
- **The new oracle id is the candidate tag**, as the recorder already names recordings.
- **Step 1 strips the recordings from the copy**, so a case the candidate cannot be recorded
  on has none and is reported, not silently equal to the old one.
- **Step 3 extends `tools/upstream`**, which already parses the map.
- **Step 4 reads `config/feature_flags` only.** EE flags show in step 2, through the flag
  values each recording's stamp lists (EE behaviour comes from recordings only).
- **Step 5 extracts Ruby string literals that hold a space**, with `Ripper`, from the mapped
  Ruby files and the new files of the CI config directories. It is a review aid: it lists
  more than error messages.
- **Step 6 is not duplicated.** `oracle-tier2.yml` calibrates the pin weekly and runs on the
  pull request that changes the image digest, which is the re-pin.
- **No pull request from the workflow** in this version: it needs write permissions and a
  choice of what to commit that the owner has not made. Job summary and artifact only.
- **A difference does not fail the run.** A newer GitLab is expected to differ; a step that
  could not run does.

## Risks / Trade-offs

- The oracle's gems are locked at the pin's versions; a candidate that moved them records with
  the old ones. `test/bundle_test.rb` in the candidate image reports it.
- `app/services/ci/pipeline_trigger_service.rb` is in checkouts `setup` clones from now on;
  an older checkout needs `git sparse-checkout add app/services/ci` once.

## Open Questions

None.
