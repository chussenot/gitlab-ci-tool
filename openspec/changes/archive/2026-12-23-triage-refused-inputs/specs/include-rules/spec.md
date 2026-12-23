## ADDED Requirements

### Requirement: A null rule is a crash of GitLab
A null item in the `rules` of an include, which GitLab's validation accepts, SHALL be reported as a crash of GitLab (`INC030`) in `pipeline` mode, and as not checked (`TOOL001`, `include.rules`) in `lint` mode, even when a rule before it matches. An error in the rules of the same or an earlier include SHALL be reported instead.

#### Scenario: Null rule after a match
- **WHEN** an include has `rules: [{when: never}, null]`
- **THEN** in `pipeline` mode the GitLab view holds `Undefined error (00000000000000000000000000)` alone (fixture `include-forms/rules-null-rule-after-match-raises`)
