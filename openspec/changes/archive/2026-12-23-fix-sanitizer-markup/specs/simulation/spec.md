## MODIFIED Requirements

### Requirement: message is the text GitLab stores and errors are its parts
`pipeline.errors` SHALL hold each error as GitLab words it. For a `config_error`, `pipeline.message` SHALL be the text GitLab stores for the pipeline: the errors joined by a line break and passed through its HTML sanitizer, which writes `&`, `<` and `>` as `&amp;`, `&lt;` and `&gt;`, removes U+FFFE and U+FFFF, reads character references, and drops tags, keeping what they hold.

#### Scenario: Characters of HTML
- **WHEN** the job `a & b <> c` needs a job that is not created
- **THEN** `message` names the job as `a &amp; b &lt;&gt; c`, and `errors` as `a & b <> c` (fixture `simulate/error-escaped`)

#### Scenario: Characters the sanitizer removes
- **WHEN** the name of that job holds U+FFFE and U+FFFF
- **THEN** `message` holds the name without them (fixture `simulate/error-noncharacter`)

#### Scenario: Tags the sanitizer drops
- **WHEN** the context repeats the pipeline variable key `a<b>&`
- **THEN** `message` is `Duplicate variable name: a&amp;` (fixture `simulate/variables-repeated-key-html`)

#### Scenario: Character references
- **WHEN** the names of such jobs hold `a&amp;b`, `x&#60;y` and `a&b;c`
- **THEN** `message` holds `a&amp;b`, `x&lt;y` and `a&amp;b;c` (fixture `simulate/error-markup-references`)

#### Scenario: Any tag without attributes
- **WHEN** the names of such jobs hold `x<B>y`, `deploy <env>` and `<<b>b>`
- **THEN** `message` holds `xy`, `deploy ` and `&lt;b&gt;` (fixture `simulate/error-markup-tags`)

### Requirement: message is null when GitLab's text is not known
`pipeline.message` SHALL be null when an error is certain but the whole text is not known: a job is undecided or something was not checked, so that GitLab could report more errors, the names in an error are withheld, or an error holds markup the tool does not reproduce (a tag with an attribute, a comment, an entity such as `&copy;`). The outcome, the listed `errors` and the exit code SHALL stay those of the certain errors.

#### Scenario: Certain error beside an undecided job
- **WHEN** a created job needs a job that is not created, and another job is undecided
- **THEN** the outcome is `config_error`, `errors` holds the missing need, `message` is null, and `simulate` exits 1 (golden `simulate-errors-beside-undecided-json`)

#### Scenario: Job name that looks like a tag
- **WHEN** the job `a<s x>c` needs a job that is not created
- **THEN** `errors` holds the raw text, `message` is null, and `simulate` exits 1 (golden `simulate-error-with-markup-json`)

#### Scenario: Tag with an attribute
- **WHEN** the name of a job that needs a missing job holds `a<b c>d`
- **THEN** the outcome is `config_error` and `message` is null (recorded in `simulate/error-markup-attribute`)
