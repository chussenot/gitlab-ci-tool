# Design: a recorded context says which names and texts a job cannot vouch for

Upstream lines are of the pin (v19.7.0-ee).

## Decisions

### D1. Which names, and who wins

GitLab reserves no name: the project may have a variable of any. Rules read
`scoped_variables_for_pipeline_seed` (`lib/gitlab/ci/variables/builder.rb:62-90`): predefined variables first,
then the YAML's, the user's, then instance, group, project, pipeline and schedule ones
(`builder.rb:326-346`), then the release's. The last of a key wins (`variables/collection.rb:89-91`). So
the project's wins over GitLab's own in rules, for every name:

| Names | In rules without a project variable |
|---|---|
| `CI_JOB_NAME`, `_NAME_SLUG`, `_GROUP_NAME`, `CI_JOB_STAGE`, `CI_NODE_TOTAL` | GitLab's value for the job whose rules are read (`builder.rb:232-248`) |
| `CI_JOB_MANUAL`, `CI_PIPELINE_TRIGGERED`, `CI_NODE_INDEX`, `CI_ENVIRONMENT_*`, `KUBE*`, `CI_RELEASE_*` | The same, in some jobs only |
| `CI_JOB_TAGS`, `CI_TRACEPARENT`, `CI_TRACESTATE` | Null: only a created job has them (`builder.rb:207-208`, `:274-279`; the comments at `:80-81`) |
| `CI_PIPELINE_ID`, `CI_JOB_ID`, `CI_JOB_TOKEN`, `CI_REGISTRY_USER`, `CI_DEPLOY_USER`, `CI_RUNNER_ID`, … | Null: `Ci::Build` adds them (`app/models/ci/build.rb:769-862`, `app/models/ci/runner.rb:519-526`, `app/models/ci/pipeline.rb:1364-1371`) |
| The runner's (`CI_PROJECT_DIR`, `CI_SERVER`, …) | Null: they are in no GitLab code of this list |

`workflow:rules` read none whose name starts with `CI_JOB` or `CI_BUILD`, whoever sets it
(`lib/gitlab/ci/build/context/global.rb`); the tool already does that.

### D2. What the job shows

In the job the project's variables also come after GitLab's (`build.rb:854-861`), so the job has the
project's value when there is one, unless the runner sets the name again. Its source is not in the
checkout, so nothing is concluded from the order. Two facts follow:

- A name the job does **not** have is the name of no variable of the project that applies, as every
  variable of the project reaches the job (the scoped ones have their own name in `not_known`).
- A name the job has is GitLab's or the project's: not known. That the value looks like GitLab's
  proves nothing.

So the names split in two:

- **Those some jobs have** are recorded by key when this job has one, and are certainly not the
  project's when it does not. `CI_PIPELINE_TRIGGERED` with the value `true` in a pipeline of source `trigger` needs
  no entry: both give every rule the same value.
- **Those every job has**, and the runner's and the credentials, are one name of `not_known`. An entry
  each would be 40 lines to remove by hand, and the names of credentials are not to be in the file.

### D3. What `variables_named_like_job_variables` makes undecided

Each name of the list is not known, at the place of the project's variables. So a pipeline or a schedule
variable wins over it, and an entry of origin `project` for every environment settles that name. One of
the group does not: the project's would win. Nothing else changes: `$CI_COMMIT_BRANCH` is certain.

A variable that refers to a name that is not known could close a circle, or pass 10 MiB, which GitLab
refuses. For other names the tool then leaves the job undecided. Here it would do so for each
`PIP_CACHE_DIR: $CI_PROJECT_DIR/.cache/pip`, that is for most configurations, for no reason: GitLab had expanded the
variables of the jobs of the recorded pipeline, the hidden ones included, and refused none, or no job
would have recorded it. So these names count as closing no circle. This holds for the configuration of the
recorded commit, as for inputs. For a configuration changed since it is a shortcut, marked in the code.

Such a variable may be masked: as with an entry with only a key, the text of an include error that
could quote it is withheld.

*Rejected:* marking GitLab's value as "certain unless": the file would need a second value for each
name, for `CI_NODE_TOTAL` alone in the proof.

### D4. Texts

Rules read the raw value: `$NAME` stays in it. Between GitLab and the job:

- GitLab marks none of these variables raw: `variables.append(key:, value:)` without `raw:`
  (`builder/pipeline.rb:47-97` and `:217-219`, `app/models/project.rb:2873-2875`, `app/models/merge_request.rb:2483-2491`,
  `variables/builder.rb:147-150`), and `Item` takes `raw: false` (`collection/item.rb:13`). In
  comparison `CI_RELEASE_DESCRIPTION` is `raw: true` (`builder/release.rb:27`).
- The job request exposes the attribute only when it is true (`collection/item.rb:64-71`,
  `lib/api/entities/ci/job_request/response.rb:32`), so the runner gets them as variables to expand.
- GitLab's code says what the runner does with such a variable: "the runner also tries to expand
  variables", with an example (`variables/collection.rb:187-198`).

So the concern holds. And the value in the job cannot settle it. `Fix ` may be the text, or `Fix $NAME`
with a `NAME` that is empty or not set: an expanded text no longer has its `$`. "Record it when it
has no `$`" is therefore unsound, and so is any test on the value alone. What does settle it is the
text before the expansion: if that has no `$` and no `%` there is nothing to replace, and the job's
value is the text.

| Name | Conclusion |
|---|---|
| `CI_PROJECT_TITLE` | Cannot differ: its format takes neither `$` nor `%` (`lib/gitlab/regex.rb:14`, `app/models/project.rb:692`) |
| `CI_COMMIT_MESSAGE`, `_TITLE`, `_DESCRIPTION`, `_AUTHOR` | May differ. Cannot when the commit object, which the clone has, holds no `$` and no `%`: all four are parts of it (`app/models/commit.rb:244-268`), or the constant for an empty message |
| `CI_COMMIT_TAG_MESSAGE` | The same with the object of the tag (`app/models/repository.rb:254-266`) |
| `CI_PROJECT_DESCRIPTION`, `CI_PROJECT_TOPICS`, `CI_PIPELINE_SCHEDULE_DESCRIPTION`, `CI_MERGE_REQUEST_TITLE`, `_DESCRIPTION`, `_MILESTONE`, `_LABELS`, `GITLAB_USER_NAME` | May differ, and nothing in the job shows the original. A topic takes any ASCII (`app/models/projects/topic.rb:96-107`), a label all but a comma (`app/models/concerns/base_label.rb:21`) |

The objects must be valid UTF-8, which GitLab does not convert. A name that may differ is recorded by
key. `--value NAME` records its value: the user then says that it holds no reference.

### D5. The proof

`TestRecordedContextGivesThePipeline` now gives the recorder the eight texts of the last row as the runner would,
and the "with values" and "completed" files hold them as the user would write them.

| Of 234 | Same | Undecided | Exception |
|---|---|---|---|
| Names only, before | 134 | 100 | 0 |
| Names only | 130 | 104 | 0 |
| With values, before | 198 | 36 | 0 |
| With values | 197 | 37 | 0 |
| Completed by hand, before and after | 212 | 22 | 0 |

One answer moves for the names of a job (`workflow-rules/node-total`, which reads `CI_NODE_TOTAL`), and
three for the texts, with names only (`rules/if-mr-one-label`, `variables/predefined-merge-request`,
`variables/cycle-order-project-description`).

## Risks / Trade-offs

- [A rule on a merge request's title or labels is undecided with each new recording] → the note names
  `--value`, and the how-to says when to use it.
- [A rule on `$CI_JOB_NAME` is undecided until the user removes one word] → the message names it.
- [The name of a branch or of a tag may hold `$NAME`] → not fixed here: `CI_COMMIT_REF_NAME`,
  `CI_COMMIT_BRANCH`, `CI_COMMIT_TAG`, `CI_DEFAULT_BRANCH` and the merge request's branches reach the job
  the same way, and so does `CI_CONFIG_PATH`. The slug, which GitLab computes first, shows most cases.
- [A project variable `CI_PIPELINE_IID`] → not fixed here: `workflow:rules` and includes would read it,
  where the tool says that the number is empty.
