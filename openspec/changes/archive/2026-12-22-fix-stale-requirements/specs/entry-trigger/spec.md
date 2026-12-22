# Spec Delta

## MODIFIED Requirements

### Requirement: Include rules are checked for structure
An include's `rules` SHALL be validated as `Include::Rules` is (keys `if exists when changes`, `when` `never` or `always`); the syntax of a rule's `if` SHALL be checked.

#### Scenario: Unknown rule when
- **WHEN** job `bridge` has `trigger: {include: [{local: c.yml, rules: [{when: manual}]}]}`
- **THEN** the GitLab view holds the recorded `when` error for that rule, and no `TOOL` diagnostic is reported

#### Scenario: Invalid expression
- **WHEN** job `bridge` has `trigger: {include: [{local: c.yml, rules: [{if: '$X =='}]}]}`
- **THEN** the GitLab view holds `jobs:bridge:trigger:include:include:rules:rule if invalid expression syntax`
