---
title: Show diagnostics in merge requests
description: Publish the diagnostics of gitlab-ci-tool check as a GitLab Code Quality report, so merge requests show them.
audience: users
---

# Show diagnostics in merge requests

`check --format codequality` writes the report a job publishes as
[`artifacts:reports:codequality`](../reference/cli.md#check---format-codequality).

## Add the job

Set `GITLAB_CI_TOOL_VERSION` to the release tag or commit you want; do not use `latest`.

```yaml
ci-config-quality:
  image: golang:1.27
  variables:
    GITLAB_CI_TOOL_VERSION: vX.Y.Z
  script:
    - go install "github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@$GITLAB_CI_TOOL_VERSION"
    - gitlab-ci-tool check --format codequality > gl-code-quality-report.json
  artifacts:
    when: always
    reports:
      codequality: gl-code-quality-report.json
  allow_failure:
    exit_codes: [2]
```

- `when: always` uploads the report when `check` finds an error and the job fails.
- The exit codes are those of `check`: 1 fails the job. With `exit_codes: [2]` an
  incomplete analysis only marks it with a warning
  ([When check exits 2](validate-in-ci.md#when-check-exits-2)).
- GitLab compares the report of a merge request with the target branch's by fingerprint, so
  run the job on the default branch too.

If the configuration has external includes, commit the lockfile
([Lock external includes](lock-external-includes.md)): `check` does not use the network.
