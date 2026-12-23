## MODIFIED Requirements

### Requirement: An unknown text that could close a circle is undecided
When a variable of a created job refers to a text the context does not give, and GitLab follows the references in that text, the outcome SHALL be `undecided` and the diagnostic SHALL name the text. A lazy variable (a predefined variable whose text GitLab takes as written, such as `CI_COMMIT_MESSAGE`; `variables` spec), or a predefined one whose value cannot hold a reference (a number, a slug, a host, the name of the project), SHALL NOT make the outcome undecided for that reason.

#### Scenario: Description
- **WHEN** a created job has `variables: {A: $CI_PROJECT_DESCRIPTION}` and the context does not give the description
- **THEN** the outcome is `undecided` and the diagnostic names `CI_PROJECT_DESCRIPTION`

#### Scenario: Commit message
- **WHEN** a created job has `variables: {A: $CI_COMMIT_MESSAGE}` and the context does not give the message
- **THEN** the outcome is `created`

#### Scenario: Number
- **WHEN** a created job has `variables: {A: $CI_PIPELINE_IID-$CI_PROJECT_ID}` and the context gives neither
- **THEN** the outcome is `created` (no recorded case: what is unknown is the tool's own state; `TestRun` in `internal/simulate`)

#### Scenario: Name of the project
- **WHEN** a created job has `variables: {A: $CI_PROJECT_TITLE}` and the context does not give the title, in which GitLab accepts neither `$` nor `%`
- **THEN** the outcome is `created` (`TestSizeOfAnUnknownText` in `internal/simulate`)
