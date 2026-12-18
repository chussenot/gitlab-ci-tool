## ADDED Requirements

### Requirement: The Ruby GitLab runs on is a profile setting
`--setting ruby=VERSION` SHALL select the Ruby whose behaviour the tool reproduces, among the Rubies `gitlab-pin.yaml` lists. The default SHALL be the first one listed, 3.3.14. Any other version SHALL be a usage error. Every port whose answer depends on the Ruby (`Hash#inspect` in messages, Psych's integer and float resolution and its dumping of `Y` and `N`, `Kernel#Float`) SHALL follow the setting; the rest SHALL not depend on it.

#### Scenario: Default Ruby
- **WHEN** `check` runs on `job: {script: !reference {b: c}}` with no `ruby` setting
- **THEN** the GitLab view reports `!reference {"b"=>"c"} is not valid`

#### Scenario: Ruby 3.4.13
- **WHEN** the same configuration is checked with `--setting ruby=3.4.13`
- **THEN** the GitLab view reports `!reference {"b" => "c"} is not valid`

#### Scenario: A Ruby outside the pin
- **WHEN** `--setting ruby=3.3.6` is given
- **THEN** the tool names the setting and the pinned Rubies on standard error and exits 3
