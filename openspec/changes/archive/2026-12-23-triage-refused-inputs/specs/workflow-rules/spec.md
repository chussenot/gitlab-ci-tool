## ADDED Requirements

### Requirement: A null workflow rule is not checked
A null item in `workflow:rules` SHALL leave the decision undecided, with a `TOOL001` diagnostic (`workflow.rules`), even when a rule before it matches: GitLab raises an error there that nothing rescues, and creates no pipeline and no message.

#### Scenario: Null rule after a match
- **WHEN** `workflow:rules` is `[{when: always}, null]`
- **THEN** `simulate` does not say whether a pipeline is created
