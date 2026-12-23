## MODIFIED Requirements

### Requirement: The context says which facts it does not have
`not_known` (array, optional) SHALL name facts the file does not have: `inputs`, `environment_scoped_variables`, `variables_named_like_job_variables`, `pipeline_source` and `pipeline_ref`. Another name, or the name of a fact the file has (`inputs`, the pipeline's source, its ref), SHALL be a usage error. Without the field, or without a name in it, the file SHALL mean what it meant before. The recorder of compatibility cases SHALL refuse the field.

#### Scenario: Another name
- **WHEN** the context has `"not_known": ["diffs"]`
- **THEN** the tool names `not_known[0]` and exits 3

#### Scenario: There are none
- **WHEN** the user removes every name from a recorded file
- **THEN** each input takes its default, a variable no entry gives is not set, and answers are certain

## ADDED Requirements

### Requirement: A source or a ref that is not known leaves its reads undecided
With `pipeline_source` in `not_known`, `pipeline` SHALL need no `source`; with `pipeline_ref`, no `branch`, `tag` or `merge_request`. What reads the missing fact, in `only`, `except`, a variable derived from it or an include, SHALL be undecided. A source that matches a value of `only:refs` SHALL decide it without the ref, and a merge request pipeline SHALL match no branch and no tag.

#### Scenario: A branch name
- **WHEN** the source is `push`, the ref is not known, and jobs have `only: [main]` and `only: [pushes]`
- **THEN** the first is undecided, the message names `pipeline_ref`, and the second is created

#### Scenario: The source is given too
- **WHEN** the file has `pipeline.source` and `pipeline_source` in `not_known`
- **THEN** the tool names `not_known[0]` and exits 3
