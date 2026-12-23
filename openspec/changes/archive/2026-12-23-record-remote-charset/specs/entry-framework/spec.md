## MODIFIED Requirements

### Requirement: Unimplemented keywords and checks produce TOOL diagnostics
A keyword or a check the tool does not implement (such as an Onigmo `regexp`, a CI expression construct it cannot decide, a value on which GitLab raises an exception, save the crash codes `YAML011`, `INC022`, `INC027`, `INC029`, `INC030`, `INC031`, `INP017`, `KEY018`, `KEY019` and `LOG017`) SHALL produce one `TOOL` diagnostic naming it at its position and make the result incomplete; the tool SHALL NOT guess its errors or its value.

#### Scenario: Keyword not implemented in a job
- **WHEN** job `a` has `secrets: {T: {gitlab_secrets_manager: {name: n}}}` and `stage: 1`
- **THEN** a `TOOL` diagnostic names `gitlab_secrets_manager`, `jobs:a:stage config should be a string` is reported as certain, and the result is incomplete

#### Scenario: Rule condition
- **WHEN** a rule has `if: '$X =~ /\C/'`
- **THEN** a `TOOL` diagnostic says the expression construct is not checked, and the result is incomplete
