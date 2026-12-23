# Proposal: recorded server-side injections

## Why

A GitLab EE server can add content to a project's configuration that the repository does not
hold: a required pipeline template, pipeline execution policies. The tool is offline and
cannot know them, and today it does not say so. The architecture plans stage 5b for them, with
`policy-inject` derivations
([architecture.md §3](../../../docs/explanation/architecture.md#3-processing-stages),
[provenance.md §6](../../../docs/explanation/provenance.md)).

## What Changes

- **`--injections FILE`** on the configuration commands: a versioned JSON file
  (`gitlab-ci-tool/injections/v1`) of content the user recorded, applied at stage 5b. Every
  value it adds or changes carries a `policy-inject` derivation naming its source.
- **`dump --stage injected`** prints the result.
- **Without the file** `check`, `simulate`, `explain --why-not` and `dump --stage injected`
  say that server-side injections were not applied (`TOOL003`, info; the exit code does not
  change).

## Out of scope

Reproducing how GitLab combines these. That logic is EE code, which the project does not read,
and no recording of it exists. The tool applies what the file says, by its own rule, and says
so.
