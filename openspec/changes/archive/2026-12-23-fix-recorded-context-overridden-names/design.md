# Design: a field of a recorded context is stated only when its sources agree

## Context

Upstream lines are of the pin. `Builder#scoped_variables` appends the predefined variables, the YAML's, the
user's, then those of the instance, group, project, pipeline and schedule
(`lib/gitlab/ci/variables/builder.rb:20-59`), and the last of a key wins (`variables/collection.rb:89-91`). The
model checks only the format of a key (`app/models/concerns/ci/has_variable.rb:20-24`). So every predefined
name can be replaced, but those appended later: `CI_RELEASE_*` (`builder.rb:57`), `CI_ENVIRONMENT_ID`,
`_SLUG` and `_URL` (`app/models/ci/build.rb:792-802, 860`), `CI_PAGES_URL` (`:765`). No field is recorded from
one of these.

## Decisions

### D1. Compare, do not choose

A field has a source and witnesses, as the reference lists them. One that disagrees makes the field not
known, whichever is right: two that agree against one may both be the project's. A witness the job does not
have says nothing, but for those GitLab always sets for a source.

### D2. How a field says "not known"

`server_fqdn` and the fields of `project` are optional, and left out already means "not known". A `pipeline`
needs its source and one ref, so `not_known` gets a name for each. *Rejected:* refusing to record, as the rest
of the file is right and the user has one fact to give; one name for both, as a doubtful branch would leave every rule on
`$CI_PIPELINE_SOURCE` undecided.

### D3. Witnesses

- The ref: `CI_COMMIT_REF_NAME`, and its slug, which GitLab makes before the runner replaces a `$NAME`. So
  the slug also shows most branches and tags that hold one.
- The commit: the runner checks out the commit of the job, not of a variable, so `HEAD` is independent. A job
  that commits before it records gets a field that is not known.
- The source: variables that GitLab sets for one source only. `push`, `web`, `api` and `pipeline` do not differ
  in anything else a job has, but for a previous commit.

### D4. The classification label

`Project#external_authorization_classification_label` is a column, or the default of the application's settings
(`app/models/project.rb:3196-3199`): a free text, that is not marked raw. It joins the texts people write.

## Risks / Trade-offs

- [Variables that replace every witness consistently] → not detectable; the how-to says so.
- [An instance where the witnesses differ without any such variable, as with a `server_fqdn` configured apart from the
  URL] → a field that is not known, and a note; never a wrong one.
