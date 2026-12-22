# Spec Delta

## MODIFIED Requirements

### Requirement: Logical validation runs after a valid entry stage, in GitLab's order
Stage 8 SHALL run only when stages 1 to 6 report no GitLab-view error, on the jobs stage 7 returns (hidden jobs excluded, in configuration order) and `Config#stages`. It SHALL check each job in turn, then the DAG, in the order "The checks run in GitLab's order per job" gives.

#### Scenario: Entry error first
- **WHEN** job `a` has `when: bogus` and `stage: nope`
- **THEN** the GitLab view holds only the entry error, and no `LOG` diagnostic is reported

#### Scenario: Normalisation is the identity
- **WHEN** no job has `parallel` and the profile has `ci_check_limits_during_job_normalization` off, its upstream default
- **THEN** stage 8 reads the composed jobs as they are, as `Config::Normalizer` returns them unchanged

#### Scenario: Valid configuration
- **WHEN** the configuration is `{stages: [build, test, deploy], build: {stage: build, script: [x]}, test: {script: [x], needs: [build, {job: ghost, optional: true}]}, deploy: {stage: deploy, script: [x], environment: {name: prod, on_stop: stop}}, stop: {stage: deploy, script: [x], when: manual, environment: {name: prod, action: stop}}}`
- **THEN** stage 8 reports nothing and GitLab's `valid` is true

### Requirement: A logical error is certain only when nothing was skipped
A `LOG` diagnostic SHALL be certain only when stages 1 to 6 reported no `TOOL` diagnostic: a skipped check could have made GitLab stop at an entry error, or at another check that comes first. Otherwise it SHALL be reported as not certain.

#### Scenario: Rule expression skipped
- **WHEN** job `test` has `rules: [{if: '$X =~ /\C/', needs: [unknown_job]}]`
- **THEN** `test job: undefined need: unknown_job` is reported as not certain, and `check` exits 2

## REMOVED Requirements

### Requirement: Stage-8 checks of later slices are not run
**Reason**: every check it lists is implemented.
**Migration**: replaced by "Logical validation reads the normalised jobs", "A need's name is at most 255 characters once expanded", "Child-pipeline artifact jobs exist in the same or an earlier stage", "publish is given once" and "The identity check is taken from EE recordings"; the normaliser's errors and the `ci_check_limits_during_job_normalization` flag are in the `normalization` capability.
