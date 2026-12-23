# Spike gct-djd: both routes, side by side

Written on 2026-12-22 by the spike's `compare.rb` (in the Git history; [README](README.md)).
Three ways to ask route B: `lint` is the CI Lint API, `service` GitLab's pipeline creation service
with `dry_run`, `real` the pipeline GitLab created for the event. `same`: same outcome and jobs, each with the same stage, `when`,
`allow_failure`, failure reason and tags. `workflow:rules` shows as the outcome
`filtered_by_workflow_rules`; `none, agrees`: GitLab kept no pipeline, as route A says.

| Case / context | Route A | B lint | B service | B real pipeline |
|---|---|---|---|---|
| 01-if-variables/push | defined: on_success, equal: on_success, regexp: on_success, regexp-in-variable: on_success, is-null: on_success, yaml-variable: on_success | same | same | same |
| 02-if-source/push | source-push: on_success, on-default-branch: on_success, on-branch: on_success, on-protected: on_success | same | same | same |
| 02-if-source/push-branch | source-push: on_success, on-branch: on_success | same | same | same |
| 02-if-source/push-tag | source-push: on_success, on-tag: on_success | same | same | same |
| 02-if-source/schedule | source-schedule: on_success, on-default-branch: on_success, on-branch: on_success, on-protected: on_success, given-variable: on_success | cannot ask | same | same |
| 02-if-source/trigger | source-trigger: on_success, on-default-branch: on_success, on-branch: on_success, on-protected: on_success, given-variable: on_success | cannot ask | same | same |
| 02-if-source/api | source-api: on_success, on-default-branch: on_success, on-branch: on_success, on-protected: on_success, given-variable: on_success | cannot ask | same | same |
| 02-if-source/web | source-web: on_success, on-default-branch: on_success, on-branch: on_success, on-protected: on_success, given-variable: on_success | cannot ask | same | same |
| 02-if-source/merge-request | source-mr: on_success, on-label: on_success | cannot ask | same | same |
| 03-changes/push | go: on_success, docs: on_success | same | same | same |
| 03-changes/push-update | go: on_success | differs | same | same |
| 03-changes/push-branch | go: on_success, docs: on_success, docs-since-main: on_success | same | same | same |
| 03-changes/schedule | go: on_success, docs: on_success | cannot ask | same | same |
| 03-changes/merge-request | docs: on_success, docs-since-main: on_success | cannot ask | same | same |
| 04-exists/push | docker: on_success, terraform: on_success, in-directory: on_success, not-if-missing: on_success | same | same | same |
| 05-only-except/push | no-keyword: on_success, only-main: on_success, except-schedules: on_success, only-variables: on_success, only-changes: on_success | same | same | same |
| 05-only-except/push-update | no-keyword: on_success, only-main: on_success, except-schedules: on_success, only-variables: on_success, except-changes: on_success | differs | same | same |
| 05-only-except/push-tag | no-keyword: on_success, only-tags: on_success, except-schedules: on_success, only-variables: on_success, only-changes: on_success | same | same | same |
| 05-only-except/schedule | no-keyword: on_success, only-main: on_success, only-schedules: on_success, only-variables: on_success, only-changes: on_success | cannot ask | same | same |
| 05-only-except/merge-request | only-mr: on_success | cannot ask | same | same |
| 06-workflow-stops/push | filtered_by_workflow_rules: The pipeline did not run. Review the workflow:rules configuration for the pipeline. | same | same | none, agrees |
| 06-workflow-stops/push-tag | filtered_by_workflow_rules: The pipeline did not run. Review the workflow:rules configuration for the pipeline. | same | same | none, agrees |
| 06-workflow-stops/push-release | test: on_success | same | same | same |
| 06-workflow-stops/merge-request | test: on_success | cannot ask | same | same |
| 07-when/push | manual: manual, manual-in-rule: manual, manual-in-rule-may-fail: manual, job-when-kept: manual, delayed: delayed, delayed-in-rule: delayed, always: always, on-failure: on_failure | same | same | same |
| 08-needs-missing/push | config_error: 'test' job needs 'build' job, but 'build' does not exist in the pipeline. This might be because of the only, except, or rules keywords. To need a job that sometimes does not exist in the pipeline, use needs:optional. | same | same | same |
| 08-needs-missing/push-tag | build: on_success, other: on_success, test: on_success, lint: on_success | same | same | same |
| 09-variable-precedence/push | show: on_success, workflow-variable-wins: on_success, project-variable-wins: on_success, yaml-over-predefined: on_success | same | same | same |
| 09-variable-precedence/api | show: on_success, workflow-variable-wins: on_success, project-variable-wins: on_success, given-variable-wins: on_success, yaml-over-predefined: on_success | cannot ask | same | same |
| 10-all-filtered/push | filtered_by_rules: The resulting pipeline would have been empty. Review the rules configuration. | differs | same | none, agrees |
| 10-all-filtered/push-tag | only-pre: on_success, test: on_success | same | same | same |
| 11-predefined-variables/push | probe-1: on_success, probe-2: on_success, probe-3: on_success | same, but 3 runtime facts | same, but 3 runtime facts | same, but 4 runtime facts |
| 11-predefined-variables/push-tag | probe-1: on_success, probe-2: on_success, probe-3: on_success | same, but 3 runtime facts | same, but 3 runtime facts | same, but 4 runtime facts |
| 11-predefined-variables/schedule | probe-1: on_success, probe-2: on_success, probe-3: on_success | cannot ask | same, but 3 runtime facts | same, but 4 runtime facts |
| 11-predefined-variables/trigger | probe-1: on_success, probe-2: on_success, probe-3: on_success | cannot ask | same, but 3 runtime facts | same, but 4 runtime facts |
| 11-predefined-variables/merge-request | probe-1: on_success, probe-2: on_success, probe-3: on_success | cannot ask | same, but 3 runtime facts | same, but 4 runtime facts |
| 12-other-sources/pipeline | only-pipelines: on_success, only-branches: on_success, source-pipeline: on_success, changes: on_success | cannot ask | same | cannot ask |
| 12-other-sources/webide | only-branches: on_success, source-webide: on_success, changes: on_success | cannot ask | same | cannot ask |
| 13-failed-rules/push | build: on_success, unresolved: on_success, needs-of-rule: on_success | same | same | same |
| 13-failed-rules/push-tag | build: on_success, unresolved: on_success, needs-of-rule: on_success | differs | same | same |
| 14-failed-rule-with-others/push | config_error: Failed to parse rule for unresolved: rules:changes:compare_to is not a valid ref | same | same | same |

## Disagreements

- **03-changes/push-update, lint.** B says created. only B: docs (test): on_success. *Route B asks another question: the lint API passes no `before` commit (lib/gitlab/ci/lint.rb:131-134), so GitLab knows no changed paths and every `changes` holds. Route A is right for this push.*
- **05-only-except/push-update, lint.** B says created. only A: except-changes (test): on_success. only B: only-changes (test): on_success. *Route B asks another question: the lint API passes no `before` commit (lib/gitlab/ci/lint.rb:131-134), so GitLab knows no changed paths and every `changes` holds. Route A is right for this push.*
- **10-all-filtered/push, lint.** B says filtered_by_rules. only B: only-pre (.pre): on_success. *Same outcome; the lint API also lists the seeded .pre job of the pipeline it refused. Route A lists the jobs of a created pipeline only.*
- **13-failed-rules/push-tag, lint.** B says created. only A: unresolved (test): on_success, may fail, failed: rules_parse_failure. only B: unresolved (test): on_success, may fail. *Same job. The lint API has no field for the failure reason of a job, so it shows a job that failed at creation as any other.*

## Runtime facts that differ in case 11

- `CI_PAGES_DOMAIN` (lint, service, real). GitLab Pages: an instance setting and a project feature. Route A models a project without Pages.
- `CI_PAGES_HOSTNAME` (lint, service, real). As CI_PAGES_DOMAIN.
- `CI_PROJECT_REPOSITORY_LANGUAGES` (lint, service, real). A background job detects the languages after a push. Route A models a project with none detected.
- `CI_PIPELINE_IID` (real). Empty in every dry run, set in a created pipeline (lib/gitlab/ci/pipeline/chain/seed.rb:26). Route A equals the dry run.
