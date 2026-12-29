---
title: Command line
description: The commands gitlab-ci-tool accepts, their flags, output formats and exit codes, and how the binary reports its version.
audience: users
---

# Command line

`gitlab-ci-tool` composes a GitLab CI configuration, its local, template and locked
external includes, explains where every value comes from and says which jobs GitLab would
create. It never runs a pipeline,
and no command but [`lock --allow-network`](#lock) uses the network.
`check` runs GitLab's stages 1 to 8, validates the keywords it supports and exits 0 only
when it checked everything ([What `check` does not check](#what-check-does-not-check)).
The design is in [Architecture §7](../explanation/architecture.md#7-command-line).

## Commands

| Command | Effect |
|---|---|
| `check [FILE]` | Run stages 1 to 8 and print the GitLab view, then the extended view, of the diagnostics, then the verdict: `The configuration is valid...` (exit 0), `The configuration is invalid.` (exit 1) or a `Not checked` list (exit 2). `--format gitlab` prints the CI Lint answer ([below](#check---format-gitlab)), `--format codequality` a Code Quality report ([below](#check---format-codequality)) |
| `dump [FILE]` | Print the configuration after `--stage loaded\|included\|extended\|referenced\|merged\|injected\|composed\|normalized` (default `merged`, GitLab's `merged_yaml`); `--provenance` annotates every value. `--stage composed` prints the tree after the entry stage (stage 6), and `merged` runs through that stage too, so it includes GitLab's in-place rewrites (`retry`, `allow_failure`, `artifacts:reports`). `--stage normalized` prints `stages` and the jobs after normalisation (stage 7): each `parallel` job replaced, in place, by its generated jobs (`test 1/2`, `build: [aws]`), and `needs` and `dependencies` rewritten to name them; on a normaliser error it prints the diagnostics only and exits 1. `--stage injected` prints the merged configuration with the [recorded injections](#recorded-injections) |
| `includes [FILE]` | Print the include graph in GitLab's processing order: `--format tree` (default), `dot` or `json`. Includes that were not followed show their reason |
| `explain PATH [FILE]` | Explain one value of the merged configuration as `dump` prints it, with the in-place rewrites of GitLab's entries (`retry:when: always` is `["always"]`, through a `normalize` step): `build.image`, `build.script[1]` (also GitLab's `jobs:build:image` and the JSON Pointer `/build/image`). A path the merged configuration does not hold is read as `JOB.ATTRIBUTE` of the builds GitLab creates (`build.when`, `"build 1/2".stage_idx`), when the configuration is valid. A path neither holds exits 3 and names the nearest one in the merged configuration |
| `trace --job NAME [FILE]` | Show every key of a job with its value, position and derivation, in groups: the job's own file, its `extends` chain (a scalar the job's entry turns into a map, such as `image: alpine`, shows as `{name: "alpine"}` with its `normalize` step), `inherited from default:`, `received global variables` and `GitLab implicit defaults`. A name the merged configuration does not hold is looked up in the jobs `parallel` generates (`--job 'build: [gcp, x]'`, `--job 'test 2/5'`): the trace then shows the normalised job and starts with an `expanded` line naming the original job, the instance and, for a matrix, the row's position and the combination |
| `where-used LOCATION [FILE]` | Show what a source file (`templates/base.yml`), or one line of it (`templates/base.yml:2`), contributes to: the values it is the `origin` of, those that came `via` it and those it left `shadowed` |
| `version`, `--version`, `-v` | Print `gitlab-ci-tool <version>` and, on a second line, the pinned GitLab version, edition and commit |
| `help`, `--help`, `-h` | Print the usage to standard output, exit 0 |
| `lock [FILE]` | Write `.gitlab-ci-tool.lock` and its content store: pin every external request of the configuration ([below](#lock)) |
| `diff A B`, `diff --rev A..B [FILE]` | Compare two composed configurations job by job, naming where each changed value comes from on both sides ([below](#diff)) |
| `simulate [FILE] --context FILE` | Print the pipeline GitLab would create in the context: its outcome, the jobs it has, those it has not, and the rule that decided each ([below](#simulate)) |
| `explain --why-not JOB --context FILE` | Print the whole decision that leaves a job out of that pipeline, or keeps it in ([below](#simulate)) |
| `record-context` | In a job of a GitLab pipeline, print the context file of that pipeline ([below](#record-context)) |
| `completion bash\|zsh\|fish` | Print the completion script of that shell ([below](#completion)) |

## Flags

The configuration commands (`check`, `dump`, `includes`, `explain`, `trace`,
`where-used`, `lock`, `diff`, `simulate`) share these flags, which may come before or after the arguments.

| Flag | Meaning |
|---|---|
| `FILE`, `-f FILE`, `--file FILE` | Entry file, relative to the repository root (default `.gitlab-ci.yml`) |
| `-C DIR` | Repository root: local includes resolve from it (default the current directory) |
| `--mode pipeline\|lint` | The GitLab entry point to reproduce (default `pipeline`, or `lint` with `--format gitlab`); in `lint` mode error messages have no `` `.gitlab-ci.yml`: `` prefix |
| `--format` | `text` (default) or `json`. `includes` takes `tree` (the default, also spelled `text`), `dot` and `json`; `dump` takes `yaml` for `text`. `check` also takes `gitlab`, the CI Lint JSON, and `codequality`, a GitLab Code Quality report (below) |
| `--setting NAME=VALUE` | Override an application setting: `max_yaml_size_bytes`, `max_yaml_depth`, `ci_max_includes`, `ci_max_total_yaml_size_bytes`, `ci_max_caches_per_job`. `ruby=VERSION` picks the Ruby GitLab runs on, one of `gitlab-pin.yaml` `ruby`: `3.3.14` (the default, as the omnibus image) or `3.4.13`. It changes how hashes are printed in messages (`{"a"=>1}` or `{"a" => 1}`), YAML parsing (Psych 5.1.2 raises on `0x_`; `Float()` refuses `1.`) and `merged_yaml` quoting (Psych 5.2.2 quotes `Y` and `N`); see [ADR-0011](../explanation/decisions/0011-ruby-version-is-a-profile-setting.md). Any other version is a usage error |
| `--feature-flag NAME=BOOL` | Override a GitLab feature flag of the pinned profile |
| `--context FILE` | The [context file](#context-file): the variables and changed paths GitLab would know. Without it no variable is set and the changed paths are unknown. `simulate` and `explain --why-not` need it, with a `pipeline` |
| `--injections FILE` | [Recorded server-side injections](#recorded-injections), applied after stage 5 |
| `--locked` | A stale lockfile or template entry is an error that makes the result incomplete (exit 2), not a warning, and an unused entry a warning, not an info. `lock --locked` then writes nothing instead of resolving it again, not even to drop an entry that holds a masked value ([below](#lock)) |
| `--offline` | Use no network. It is the default of every command; `lock --offline --allow-network` is a usage error |
| `--debug-stages` | Print to standard error one line per stage that ran, `stage NAME  TIME ms  COUNT nodes`: its wall time and the number of values (collections and scalars, not keys) in the tree it left, `-` when it left none. `loaded` has the time of loading every document but counts the entry document, as `dump --stage loaded` prints it; `included` has the rest of the include stage; `logic` counts the build attributes of the jobs. `diff` starts each line with its side, `a:` or `b:`. The times differ from run to run; standard output and the exit code do not change |

Standard output carries only the result. In text mode the diagnostics of every command
but `check` go to standard error. JSON output is one object with `"schema":
"gitlab-ci-tool/v1"`, the `command`, its `data` and the `diagnostics` of both views, in a
fixed key order. The same files and arguments always give the same bytes.

The shape of every JSON output, and the fields of each command's `data`, are in
[Output formats](output-formats.md). A worked run of each command is in the
[first tutorial](../tutorials/first-provenance.md), and of `simulate` in the
[second](../tutorials/first-simulation.md).

## Recorded injections

A GitLab server can add content to a project's configuration that the repository does not
hold: a required pipeline template, pipeline execution policies. The tool is offline and
cannot know them. `--injections FILE` gives it what you recorded:

```json
{"schema": "gitlab-ci-tool/injections/v1",
 "injections": [
   {"kind": "required_template", "source": "Acme baseline", "merge": "under",
    "content": "image: busybox\n"},
   {"kind": "execution_policy", "source": "Acme security", "merge": "over",
    "content": "scan:\n  script: [make scan]\n"}
 ]}
```

**The tool applies what the file says; it does not check that GitLab would inject the same.**
The combination logic is GitLab EE code, and no recording of it exists: the merge below is the
tool's own rule.

| Field | Value |
|---|---|
| `kind` | `required_template` or `execution_policy`; a label, both combine the same way |
| `source` | Your name for where the content came from; `explain` shows it |
| `merge` | `over`: the injected value wins a conflict; `under`: the project's value wins |
| `content` | One YAML mapping. `include`, a `spec:` header, `extends` in a job and `!reference` are refused |

All four fields are required, and unknown or repeated field names are refused. A wrong file
is a usage error (exit 3) naming the field.

Injections apply in file order after stage 5. Mappings merge key by key, the project's keys
keeping their order and new keys coming after them; anything else, sequences included, is
replaced by the winner. A changed `stages` list is wrapped in `.pre` and `.post` again. Each
injected value has a `policy-inject` derivation without a position, and a replaced value an
`override`. A mapping that only receives keys keeps its derivation. The variable precedence and
job renaming of policy pipelines are not modelled.

A job whose `stage` an injection sets to `.pipeline-policy-pre` or `.pipeline-policy-post` is
**not checked** (`TOOL001`, exit 2), whether or not `stages` lists that name: where GitLab
places these reserved stages, and which jobs it accepts there, is EE behaviour no recording
shows. The order of a `needs` or `dependencies` between such a job and another is not checked
either. A job that the repository itself puts in one of them is refused (`LOG002`), as recorded.

The diagnostic `TOOL003` (info, no effect on the exit code) says what happened. Without a
file, `check`, `simulate` and `dump --stage injected` say the injections were not applied;
with one, every command that applied it says so.

## check --format gitlab

`check --format gitlab` prints one line of JSON in the shape of the answer of GitLab's
CI Lint API (`POST /projects/:id/ci/lint`), with no envelope and nothing on standard
error, so that a script written against the API can read it. The exit code is the one
`check` gives in any other format, except that a `merged_yaml` or an include's `extra` the
tool cannot print as GitLab does (a sequence or mapping that holds a `!reference`, used as a
hash key: GitLab prints the address of a Ruby object) is `null` and listed in `not_checked`,
and exit 0 becomes 2. `dump` then prints a `TOOL001` diagnostic and no configuration.

A job whose name, script or other printed key is a `!!binary` string that is not valid UTF-8
cannot be written as JSON, and GitLab's CI Lint answers HTTP 500. `check --format gitlab`
then exits 2 with a `TOOL001` entry in `not_checked`, and `jobs` is absent. In `lint` mode
`errors` and `warnings` are empty too, as the HTTP 500 answer has no message; with
`--mode pipeline` the messages are kept. The other formats of `check` do not print the jobs
and are not affected.

| Key | Value |
|---|---|
| `valid` | `true` only when `check` exits 0 |
| `errors` | The certain errors of the GitLab view, in order |
| `warnings` | The warnings of the GitLab view, in order, at most 25 (GitLab's `Warnings::MAX_LIMIT`) |
| `merged_yaml` | GitLab's `merged_yaml`, byte for byte as `dump` prints it; `null` when GitLab's `Config` fails (a YAML or include error) or when the tool cannot print it (above) |
| `includes` | One object per include, keys `type`, `location`, `blob`, `raw`, `extra`, `context_project`, `context_sha`; `null` when `merged_yaml` is. `blob`, `raw`, `context_project` and `context_sha` name the GitLab instance, project and commit, which the tool does not know: they are always `null` |
| `jobs` | The API's `jobs` under `include_jobs=true`, for a static check. On exit 0, one object per job, stage by stage in the order of `stages`, keys `name`, `stage`, `before_script`, `script`, `after_script`, `tag_list`, `only`, `except`, `environment`, `when`, `allow_failure`, `needs`; the scripts and `tag_list` are `[]` when the job has none, the other keys `null`. On exit 1, `[]`, as GitLab prints for an invalid configuration. On exit 2 the key is absent: the tool cannot know which jobs GitLab would list |
| `not_checked` | Only when the analysis is incomplete, which is always the case on exit 2 and can be on exit 1 (`errors` may then lack errors GitLab reports): one string per diagnostic that made the analysis incomplete (an unsupported feature, an unreadable source), in order, never empty. On exit 2 `valid` is `false` even when `errors` is empty |
| `uncertain_errors` | Only when not empty, which happens only on an incomplete analysis: the errors of the GitLab view that come after something not checked, in order. GitLab may or may not report them (for example `jobs config should contain at least one visible job` when every job comes from a skipped template), so they are kept out of `errors` |

`jobs` is always printed as the API does with `include_jobs=true`; there is no flag to
leave it out. The API reads the content as
CI Lint does, so `--format gitlab` implies `--mode lint`. An explicit `--mode pipeline`
is honoured: an error of the include or YAML stages then carries the
`` `.gitlab-ci.yml`: `` prefix that the API's never does.

```console
$ gitlab-ci-tool check --format gitlab
{"valid":false,"errors":["jobs:a when should be one of: on_success, on_failure, always, manual, delayed"],"warnings":[],"merged_yaml":"---\na:\n  script:\n  - echo\n  when: bogus\n","includes":[],"jobs":[]}
```

On a configuration GitLab crashes on, `--mode pipeline` prints
`Undefined error (00000000000000000000000000)` in `errors`, and `check`, `diff` and
`includes` print the same text. The zeros are the tool's: GitLab writes there the correlation
id of the request, different each time, so compare the text up to the parenthesis. The
diagnostic's own message, which `--format gitlab` does not print, says that GitLab crashes.

In `lint` mode the CI Lint answers HTTP 500 and nothing else. When the tool knows that GitLab
reaches the crash, the GitLab view holds no message, neither error nor warning; the extended
view keeps them all, and `check` exits 2.

## check --format codequality

`check --format codequality` prints a GitLab Code Quality report: a JSON array with one
entry for each diagnostic of the extended view (which holds the GitLab view's), `[]` when
there is none. It has no envelope, writes nothing on standard error, runs in `pipeline`
mode by default and exits as `check --format json` does. A usage error (exit 3) prints no
report. To publish it from a job, see
[Show diagnostics in merge requests](../how-to/report-code-quality.md).

| Key | Value |
|---|---|
| `description` | The diagnostic's message |
| `check_name` | The [diagnostic code](diagnostics.md) |
| `fingerprint` | SHA-256 of the code, the file, the value's path and the message. It holds no line or column, so it survives lines added elsewhere. A repeat of all four also hashes its ordinal, because GitLab keeps one entry per fingerprint |
| `severity` | `critical` for an error, `major` for an error the tool is not certain GitLab reports, `minor` for a warning (which includes what was not checked), `info` for a remark |
| `location.path` | The file, relative to the repository root |
| `location.lines.begin` | The line |

GitLab requires a path, so no diagnostic of the configuration is left out; the one remark
about the run, `TOOL003` when no `--injections` file was given, is not in the report. One with no position (some warnings of
GitLab's, the lockfile's) takes the entry file and line 1. One whose position is in no file
of the repository (an external include, the context file) takes the same, and its
description starts with `<document>:<line>: `. Masked values are replaced as in every other
output, before the fingerprint is computed.

## simulate

`simulate --context FILE` composes the configuration as `check` does in `pipeline` mode, then
follows GitLab's creation of the pipeline the [context](#pipeline) describes: `workflow:rules`,
the `rules` or `only`/`except` of each job, `needs` and variables. It creates nothing.

```console
$ gitlab-ci-tool simulate --context dev.json only-main.yml
pipeline: created
context:  dev.json: push, branch dev
workflow: included, no workflow:rules

created
  test
    other: when on_success, no rules, only or except

not created
  deploy: no rule of its rules matched: rules[0] if: $CI_COMMIT_BRANCH == "main" at only-main.yml:4:11 is false (CI_COMMIT_BRANCH="dev" from --context dev.json: pipeline.branch)
```

| Outcome | Meaning | Exit code |
|---|---|---|
| `created` | GitLab creates the pipeline | 0 |
| `filtered_by_workflow_rules` | `workflow:rules` leaves the pipeline out | 0 |
| `filtered_by_rules` | No job is left outside `.pre` and `.post` | 0 |
| `config_error` | The configuration is invalid, or GitLab reports an error while it creates the jobs: a job needs one that is not created, more than 50 needs, circular variables, a null byte, a rule that cannot be parsed ([`RUL` codes](diagnostics.md)). Or GitLab refuses the pipeline variables of the context, before it reads the configuration | 1 |
| `crash` | GitLab raises an error that nothing rescues while it creates the jobs: there is no pipeline, not even a failed one, and no message. The output gives the Ruby error. The one crash that is certain here is a null byte in the expanded name of an environment ([`RUL010`](diagnostics.md)) | 1 |
| `undecided` | A decision reads a fact the context does not give (`RUL007` names it and says how to give it), or something the tool does not check (`TOOL001`). The jobs that are decided are still listed | 2 |

A crash replaces the errors of every job. An error of the decided jobs makes the outcome `config_error` even when another job is
undecided. GitLab joins its errors in one message, which may then hold more: the output lists
the certain errors and gives no `GitLab:` message.

A job that GitLab creates already failed, because its rule cannot be parsed and no other job
of its stage is created, is listed as created with `rules_parse_failure`. An optional need of
a job that is not created is said to be dropped: GitLab gives no error for it, and still
keeps the need's record. In the text, a need that is not optional and names a job that is not
created is written `needs a (not created)`.

When `include:rules` leaves out every include that holds a job, `check` reports that there is
no visible job, and `simulate` gives `filtered_by_rules`, as GitLab does. That error is then an
`info` diagnostic (`KEY014`), in `--format json` too, and the text says that it is what `check`
reports. When the configuration also has something that is not checked, the outcome is
`undecided` and the error stays an error, but not a certain one.

When GitLab refuses the pipeline variables of the context, `RUL009` gives its error. It is the
only error of the GitLab view, as GitLab does not read the configuration then. `check` says with
`TOOL001` that GitLab creates no pipeline, and exits 2. Both quote the error as GitLab shows it,
through its HTML sanitizer: the repeated key `a<b>&` reads `a&amp;`. When the tool does not
reproduce the sanitized text (a tag with an attribute, a comment, an entity such as `&copy;`), `check` quotes the error as it is before that and says so, and
`simulate` gives no `GitLab:` message.

A text the context does not give can still matter: when a variable of a created job refers to
one, such as `$CI_PROJECT_DESCRIPTION`, that text could refer back to it and make a circle,
which is an error. The pipeline is then `undecided`. A [lazy variable](#variables), such as
`$CI_COMMIT_MESSAGE`, closes no circle, so it leaves the pipeline decided, unless its length matters.

GitLab refuses a job whose expanded variables pass 10 MiB. A text the context does not give
counts for the longest one GitLab accepts, each time a variable refers to it. When that could
pass the limit, the pipeline is `undecided` and a `RUL007` names the text:

| Text not given | Counted as |
|---|---|
| `CI_COMMIT_MESSAGE`, `CI_COMMIT_TITLE`, `CI_COMMIT_DESCRIPTION` | 1,000,000 bytes: 11 references are too many |
| `CI_COMMIT_TAG_MESSAGE` | 30 MiB: one reference is too many |
| `CI_COMMIT_AUTHOR`, `GITLAB_FEATURES`, `CI_PROJECT_REPOSITORY_LANGUAGES`, `CI_MERGE_REQUEST_ASSIGNEES` | no known bound: one reference is too many |
| Paths, the name of the project, user logins, the release description, and the addresses of the instance | 10,000 bytes; for the addresses this is an assumption, as GitLab sets no limit |
| Numbers, SHAs, slugs and flags | 64 bytes |

GitLab also expands the references in a text that no variable refers to. A lazy text and a `raw`
variable are the exception. So a text that is not given can pass the limit by its own references.
Each of these counts as full of references to the variable of the job that takes the most bytes:

| Text not given | Longest one GitLab accepts |
|---|---|
| `CI_PROJECT_DESCRIPTION` | 2,000 characters |
| `CI_PROJECT_TOPICS` | 5,119 characters: 20 topics of 255. GitLab writes them in lower case, so only a variable with a lower-case name counts |
| `CI_CONFIG_PATH` | 255 characters, twice, as `CI_CONFIG_REF_URI` holds it too |
| `CI_MERGE_REQUEST_DESCRIPTION` | 2,700 characters |
| `CI_MERGE_REQUEST_TITLE`, `CI_ENVIRONMENT_URL`, `CI_RELEASE_NAME`, `GITLAB_USER_NAME` | 255 characters |

2,000 characters are 1,000 references to `$K`, or 500 to `$KEY`. So with no description, the
pipeline is `undecided` when a job has a variable `K` of more than about 10 KB, and a `RUL007`
names the description.

Two things are not counted, because nearly every pipeline would then be `undecided`. GitLab
could refuse such a pipeline although the tool reports it as decided:

- the references in a text for which no limit is known: `CI_DEFAULT_BRANCH`,
  `CI_PROJECT_CLASSIFICATION_LABEL`, `CI_PIPELINE_SCHEDULE_DESCRIPTION`, `GITLAB_USER_EMAIL`, the
  labels, milestone and branches of a merge request, `CI_ENVIRONMENT_NAME`, the variables of an
  external pull request, `TRIGGER_PAYLOAD`, `TRIGGER_REQUEST_BODY`, `KUBECONFIG` and the `KUBE_`
  variables;
- the length of another text that is not given, when only a text that is not given refers to it:
  a description that holds `$CI_COMMIT_MESSAGE` many times.

GitLab's error lists the variables of a circle from the first one that its order of the
variables leads to. The tool gives them in that order when it is certain. When something the
context does not give could change it, the outcome is still `config_error` (exit 1), but the
error is given without the names and there is no `GitLab:` message. A `RUL007` for each such
fact shows the circle and says what to give. The text output puts the `RUL007` facts of one
reader on one line; `--format json` keeps one diagnostic for each:

- whether a variable exists (`ref_protected` is not given);
- a text that people write, that GitLab reads before it reaches the circle and in which it
  follows references: a project description that holds `$B` makes GitLab start with `B`. For a
  circle of the configuration's variables in a push, they are
  `CI_PROJECT_DESCRIPTION`, `CI_PROJECT_TOPICS`, `CI_PROJECT_CLASSIFICATION_LABEL`,
  `CI_CONFIG_PATH` and `KUBECONFIG`, as [`variables`](#variables) entries (`null` for one GitLab
  does not set), and `project.default_branch`. A schedule, a merge request or an `environment`
  adds its own. For a circle of project, group or pipeline variables, `GITLAB_USER_EMAIL` and
  `GITLAB_USER_NAME` count too.

The same holds for the variable named by the error on expanded values beyond 10 MiB, which the
length of a text that is not given can change too.

`explain --why-not JOB --context FILE` prints every clause GitLab evaluates for one job, with
the comparisons of its expressions and the variables it reads. It exits 0 when the job's
decision is made, whatever it is; 2 when it is not; 1 when the configuration is invalid; and
3 when the configuration has no such job after `parallel`. It takes no `PATH`: `-f` gives the
entry file.

Neither accepts `--mode lint` or `--format gitlab`. Not simulated: child pipelines, security
policies, permissions, plan limits other than the 50 needs, and `[skip ci]`. A
`rules:exists:project` is reported not checked (`TOOL001`).

Nor is a pipeline that GitLab can crash on, or cannot save, because of a `!!binary` string or a
null byte, but for the outcome `crash` above. The outcome is `undecided` and `TOOL001` names the job, the keyword and the
cause (exit 2), unless GitLab gives an error of the jobs first. That is the case when:

- a job the rules keep holds a string that is not valid UTF-8 in its script, its variables (the
  global ones it inherits and those of its rule included) or any other keyword that
  GitLab writes in the job's definition. The job is listed as undecided. When its rules leave it
  out, it changes nothing;
- a text that GitLab saves in a column of its own is not valid UTF-8: the name of a job the rules
  keep, its stage name, the name of a job it `needs` in the same pipeline (an optional need that is
  dropped included), or the `workflow:name` once its variables are expanded. GitLab's dry run accepts
  these four, but its database refuses such text when the pipeline is saved. This rests on the
  database's refusal, not on an observed pipeline. A string that GitLab only reads, such as a
  `cache:key:files` beside a `prefix`, changes nothing;
- the configuration has a `workflow:name` and a global variable that is not valid UTF-8;
- non-ASCII `!!binary` text, valid or not, can meet other non-ASCII text: in a tag or a variable
  that refers to another variable, or among the files of a `cache:key:files`;
- a job the rules keep has a null byte in its `cache:key:files_commits`. GitLab crashes before it
  gives the errors of the other jobs.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | No error, and the analysis was complete. For `check`: stages 1 to 8 ran, nothing out of scope was met and the GitLab view holds no error. For `dump`, `trace` and `explain`: stages 1 to 6 (every stage for a `trace` or `explain` answered from the normalised jobs or the builds) |
| 1 | The GitLab view holds a certain error |
| 2 | No certain error, but the result is incomplete: something was not checked (an unsupported include, an unreadable source, an unsupported keyword or expression, an error after one) |
| 3 | Usage error (the usage is printed on standard error), a missing entry file, a path or job that does not exist, a lockfile that does not parse or has another `lockfile_version`, a command or format not implemented in this slice, or an internal error |

`lock` exits 0 when every request is locked, 1 when a certain GitLab error stops include
expansion before every request is known (it keeps an existing lockfile and its store as they
are, but for the entries that no request can match because of a masked value
[below](#lock)), 2 when a request stays unresolved (likewise; without a lockfile it writes
what it resolved), when the analysis is incomplete (it keeps the earlier pins it did
not see), or when `--locked` meets a stale lockfile (it writes nothing at all), and 3 as above.

`simulate` exits 0 when every decision is made, whether or not a pipeline or a job is created
([above](#simulate)).

`diff` exits with the worse of its two sides' `check` exit codes, 1 over 2 over 0, whether
or not they differ; whether they differ is in its output.

`dump --stage merged` prints nothing when GitLab's `Config` raises, on a YAML or include
error: GitLab has no merged configuration then. On an entry error (`KEY` codes) it prints
the merged configuration and exits 1.

## Context file

`--context FILE` reads a JSON object; a field not listed here, or another `schema`, is a usage
error naming the file and the field (exit 3). The file is plain JSON, without comments: a
comment, a trailing comma or anything after the object is a usage error too (exit 3). Field
names are matched with their case, all in lower case: `Pipeline` is not a field. A name written
twice in one object, at any depth (`inputs` and `diffs` included), is a usage error too. A
`null` inside a list of strings (`changed_paths`, `existing_files`, a list of `diffs`, `labels`)
is a usage error too, naming the item (`changed_paths[0]`). The tool reads no environment
variable but the token variable of `lock --allow-network` and, in
[`record-context`](#record-context), which writes such a file, those of the CI job.

```json
{"schema": "gitlab-ci-tool/context/v1",
 "server_fqdn": "gitlab.com",
 "project": {"full_path": "group/app", "sha": "6e1a5c3f9b2d4e8a7c0f1b2a3d4e5f60718293a4",
             "default_branch": "main", "kubernetes_active": false},
 "pipeline": {"source": "merge_request_event", "ref_protected": false,
              "merge_request": {"iid": 7, "source_branch": "feature", "target_branch": "main",
                                "event_type": "detached", "title": "Add x", "draft": false,
                                "labels": ["backend"]}},
 "changed_paths": ["ci/a.yml"],
 "diffs": {"main": ["ci/a.yml"], "gone": null},
 "existing_files": ["Dockerfile", "ci/a.yml"],
 "inputs": {},
 "variables": [
   {"key": "DIR", "value": "ci", "origin": "project", "protected": false,
    "environment_scope": "*", "raw": false, "masked": false, "file": false},
   {"key": "CI_OPEN_MERGE_REQUESTS", "value": null}]}
```

Every field but `schema` is optional. A fact left out is not guessed: a decision that reads it
is undecided, unless this table or the sections below say what leaving it out means.

| Left out | What it means |
|---|---|
| `server_fqdn` | `lock` calls `gitlab.com`. `CI_SERVER_FQDN`, `CI_SERVER_HOST` and `CI_SERVER_PORT` are not set without a `pipeline`, and not known with one |
| `project.full_path`, `project.sha`, `project.default_branch`, `project.kubernetes_active` | The variables [derived](#pipeline) from the field are not known, nor, without `project.default_branch`, what a null `changes:compare_to` compares with |
| `pipeline` | No variable is derived. `simulate` and `explain --why-not` refuse to run (exit 3) |
| `pipeline.ref_protected` | `CI_COMMIT_REF_PROTECTED` and every `protected` variable are not known |
| `pipeline.merge_request.event_type`, `title`, `draft`, `labels` | The matching `CI_MERGE_REQUEST_*` variable is not known |
| `changed_paths`, `diffs`, `existing_files` | [Below](#changed_paths-diffs-and-existing_files) |
| `inputs` | No pipeline input is given, unless [`not_known`](#not_known) says otherwise |
| `not_known` | The file has the pipeline's source and ref, every input, every environment-scoped variable and every variable of yours named like one of GitLab's or the runner's |
| `variables` | Only the derived variables are known ([below](#pipeline)) |

`inputs` are the pipeline inputs given to the entry's `spec:inputs` in `pipeline` mode, with
their JSON types (a number stays a number); `--mode lint` ignores them, as CI Lint takes none.
The context file is then a document of the run: `explain`, `trace` and diagnostics give the
place of an input's value in it (`written at  ctx.json:4:14`), and `where-used ctx.json:4` lists
the values that come from that line.
`variables` are the configuration variables that include locations and `include:rules` read,
and that `simulate` evaluates rules with.
Each fact is given, known to be absent, or not known. An include that reads a fact the context
does not know is neither kept nor dropped: a `RUL007` diagnostic names the fact, `includes`
lists it as not followed, and the exit code is 2.

### not_known

`not_known` lists facts the file does not have. [`record-context`](#record-context) always writes it, as no job
sees them: `"not_known": ["inputs", "environment_scoped_variables", "variables_named_like_job_variables"]`.
It adds `pipeline_source` or `pipeline_ref` when the job's variables
[disagree](#when-the-variables-of-a-job-disagree). Remove a name once you have added the facts, or when there are none:
answers are then certain again. Any other name is a usage error.

| Name | What is undecided |
|---|---|
| `inputs` | In `pipeline` mode, a configuration whose entry file declares an input in `spec:inputs`: it is not loaded. One that declares none is read as usual. The field `inputs` beside this name is a usage error |
| `environment_scoped_variables` | In a job with an `environment`, a rule that reads a variable, and a variable that refers to another. A scoped variable wins over the project's other variables, the configuration's and the predefined ones, so this counts for every name (`CI_COMMIT_BRANCH` too) but one that an entry of origin `pipeline` or `schedule`, or a release, gives. Jobs without an environment, `workflow:rules` and includes never see a scoped variable. Entries with an `environment_scope` may stand beside this name |
| `variables_named_like_job_variables` | What reads a name that GitLab or the runner sets for a job ([below](#names-of-a-job)), or a predefined name whose entry has no `origin`, when no field gives it: the project may have a variable of that name, which wins over GitLab's value in rules, and which rules read before a `$NAME` in it is replaced. Also what reads a predefined name that the configuration's `variables` set too, unless an entry says that it is GitLab's or null: yours wins over the configuration's, and GitLab's does not. An entry of that name settles it when its origin is `pipeline` or `schedule`, or `project` without an `environment_scope`; for a predefined name that no field gives, any `origin` does, `predefined` included. `workflow:rules` read no name in `CI_JOB`, so they stay decided. A variable that only refers to such a name, as `$CI_PROJECT_DIR/.cache` does, leaves nothing undecided: the pipeline that was recorded had no circular reference through it. After a change to the configuration that is an assumption |
| `pipeline_source` | What reads `pipeline.source`, which the file then leaves out: every value of `only:refs` and `except:refs` but `tags` and `branches`, `CI_PIPELINE_SOURCE`, and the variables GitLab sets for one source only. The field beside this name is a usage error |
| `pipeline_ref` | What reads `pipeline.branch`, `pipeline.tag` or `pipeline.merge_request`, which the file then leaves out: `only:refs` and `except:refs`, but for a source that matches and in a merge request pipeline, and the variables derived from the ref. One of the three fields beside this name is a usage error |

#### Names of a job

`CI_JOB_NAME`, `CI_JOB_NAME_SLUG`, `CI_JOB_GROUP_NAME`, `CI_JOB_STAGE` and `CI_NODE_TOTAL`, which rules read with
the value of their own job when the project has no such variable; and these, which rules read as null then:
`CI_JOB_TAGS`, `CI_JOB_ID`, `CI_JOB_URL`, `CI_JOB_STARTED_AT`, `CI_JOB_STARTED_AT_SLUG`, `CI_JOB_RETRY_COUNT`,
`CI_JOB_IMAGE`, `CI_JOB_STATUS`, `CI_JOB_TIMEOUT`, `CI_TRACEPARENT`, `CI_TRACESTATE`, `CI_PIPELINE_ID`, `CI_PIPELINE_URL`,
`CI_REGISTRY_USER`, `CI_DEPLOY_USER`, `CI_DEPENDENCY_PROXY_USER`, `CI_ENVIRONMENT_ID`, `CI_ENVIRONMENT_SLUG`,
`CI_PAGES_URL`, `CI_RUNNER_ID`, `CI_RUNNER_DESCRIPTION`, `CI_RUNNER_TAGS`, `CI_RUNNER_VERSION`, `CI_RUNNER_REVISION`,
`CI_RUNNER_EXECUTABLE_ARCH`, `CI_SERVER`, `CI_SERVER_TLS_CA_FILE`, `CI_PROJECT_DIR`, `CI_BUILDS_DIR`, `CI_CONCURRENT_ID`,
`CI_CONCURRENT_PROJECT_ID`, `CI_SHARED_ENVIRONMENT`, `CI_DISPOSABLE_ENVIRONMENT`, `GITLAB_ENV` and the credentials that
[`record-context`](#record-context) never records.

### pipeline

`source` is one of `push`, `web`, `trigger`, `schedule`, `api`, `pipeline` and
`merge_request_event`; pipelines of any other source are not simulated (exit 3). `webide` is refused
because GitLab builds a Web IDE pipeline from its own terminal configuration, not from
`.gitlab-ci.yml`: `if: $CI_PIPELINE_SOURCE == "webide"` never matches in a pipeline of this file.
Exactly one of `branch`, `tag` and `merge_request` is given (but see `pipeline_ref` in
[`not_known`](#not_known)), `merge_request` exactly with
`merge_request_event`; it needs `iid`, `source_branch` and `target_branch`, and may give
`event_type` (`detached` or `merged_result`), `title`, `draft` and `labels`. GitLab reads `draft`
from the title, so the two must agree when both are given. `ref_protected` says whether the ref is
protected. [`simulate`](#simulate) reads all of it; in the other commands only the variables below
reach a result, through include locations, `include:rules` and `expand_vars`. `--mode lint` ignores
`pipeline`, as CI Lint has none.

With a `pipeline` the tool derives these variables, and only these:

| Variable | Value |
|---|---|
| `CI`, `GITLAB_CI`, `CI_SERVER_NAME` | `true`, `true`, `GitLab` |
| `CI_SERVER_FQDN`, `CI_SERVER_HOST`, `CI_SERVER_PORT` | from `server_fqdn`, when given (the port when it has one) |
| `CI_PIPELINE_SOURCE` | `pipeline.source` |
| `CI_PIPELINE_IID` | empty in includes: GitLab has not numbered the pipeline yet |
| `CI_PIPELINE_NAME`, `CI_PIPELINE_CREATED_AT` | null, whatever `workflow:name` is and even when a predefined entry gives a value: the pipeline has no name and no date yet when GitLab evaluates includes and rules. An entry of another origin, or the configuration, sets a variable of that name as usual |
| `CI_COMMIT_REF_NAME`, `CI_COMMIT_REF_SLUG` | `pipeline.branch`, `pipeline.tag` or the merge request's `source_branch`, and its slug |
| `CI_COMMIT_BRANCH` | `pipeline.branch`; null otherwise |
| `CI_COMMIT_TAG` | `pipeline.tag`; null otherwise, as is `CI_COMMIT_TAG_MESSAGE` |
| `CI_COMMIT_SHA`, `CI_COMMIT_SHORT_SHA` | `project.sha`, when given |
| `CI_COMMIT_REF_PROTECTED` | `pipeline.ref_protected`, when given |
| `CI_DEFAULT_BRANCH`, `CI_DEFAULT_BRANCH_SLUG` | `project.default_branch`, when given |
| `CI_PROJECT_NAME`, `_PATH`, `_PATH_SLUG`, `_NAMESPACE`, `_NAMESPACE_SLUG`, `_ROOT_NAMESPACE`, `_ROOT_NAMESPACE_SLUG` | from `project.full_path`, when given |
| `CI_KUBERNETES_ACTIVE` | `true` or null, as `project.kubernetes_active` says |
| `CI_MERGE_REQUEST_*` | null outside a merge request pipeline; in one, `_IID`, `_REF_PATH`, `_SOURCE_BRANCH_NAME`, `_TARGET_BRANCH_NAME`, `_EVENT_TYPE`, `_TITLE`, `_DRAFT` and `_LABELS` as far as `pipeline.merge_request` gives them. `_LABELS` is null when `labels` is `[]` and the label when there is one. With two or more it is not known: GitLab joins them in the order of its database's collation, which differs between instances, so give `CI_MERGE_REQUEST_LABELS` as a `variables` entry |

A predefined variable that GitLab never sets in such a pipeline (the schedule description
outside a schedule, the upstream IDs unless the source is `pipeline`, external pull request
ones) is null too. So is `CI_TRIGGER_SHORT_TOKEN` for `workflow:rules`, whatever an entry says:
of a trigger pipeline, only job rules see it. Variables set for a job only (`CI_JOB_NAME`, `GITLAB_USER_LOGIN`, …) are
null in includes. Every other predefined variable is not known until a `variables` entry gives
it, with the value `null` if GitLab does not set it. A name that is not predefined is null when
nothing sets it.

### changed_paths, diffs and existing_files

`changed_paths` is the pipeline's changed files for `rules:changes`: `null` means GitLab has
no diff (`changes` then holds), `[]` that nothing changed. When it is left out, there is no
diff without a `pipeline`, for a tag, and for every source but `push` and
`merge_request_event` (with a `pipeline`, an array is then a usage error); otherwise it is not
known. A merge request always has a diff, so `null` is a usage error there. `--mode lint` ignores
`changed_paths`, as CI Lint has no push.

`diffs` maps a ref, exactly as `changes:compare_to` writes it after its variables are expanded,
to the files changed
since the merge base with it, or to `null` when the ref does not resolve, which is GitLab's
error `rules:changes:compare_to is not a valid ref` (`INC026`). A ref that is not listed is
not known: `develop` and `refs/heads/develop` are two keys, so list each name the
configuration uses. `diffs` is read in `--mode lint` too: CI Lint evaluates `compare_to` at the commit
it reads, so for that commit's own branch give an empty list. A null `compare_to` compares with the
default branch: it reads `project.default_branch` and the entry of `diffs` with that name, so in a
pipeline of the default branch give that branch an empty list too.

A `null` diff is a usage error for these refs, which must resolve: `HEAD`,
`project.default_branch` when given, the pipeline's own branch or tag (each of the last two
also under its `refs/heads/` or `refs/tags/` name) and `refs/merge-requests/<iid>/head`.
GitLab creates no pipeline for a ref that does not resolve.

Any other `null` is read, a merge request's source and target branches included. Without
`project.default_branch` no branch is assumed to be the default one, so `{"main": null}` is
read. The recorder cannot record a `null` for those two branches, nor, as it assumes `main`,
that last context.

`existing_files` are the files `exists` matches in the analysed project; without
it, the files under the root.

### variables

An entry with a `key` and no other field says that the variable may be set and that its value is
not known: what reads it, also when only its presence counts, is undecided, whatever a field or
another entry says of that name. As GitLab may mask such a variable, the text of an include error that
quotes a location is not certain: [`simulate`](#simulate) gives the outcome `config_error` without a
`GitLab:` message, and a `RUL007` says why. Any other entry has a `key` and a `value`, and may have:

- `origin`: `predefined`, `instance`, `group`, `project`, `pipeline` or `schedule`; without it,
  `predefined` for a predefined name and `project` otherwise (but see the trigger API below).
  `predefined` with another name is an error, and only a predefined entry may have the value
  `null`. A scheduled pipeline has `schedule` variables and no `pipeline` ones, and no other
  pipeline has `schedule` ones: anything else is an error;
- `protected` (origins `instance`, `group`, `project`): the variable is absent when
  `ref_protected` is false, and not known when it is not given;
- `environment_scope` (origins `group`, `project`): includes have no environment, so they see
  only the scope `*`;
- `raw`, `masked`, `file`.

A predefined entry for a variable derived above must agree with it, or the file is a usage
error naming the key and the field. Of the entries of one key, the highest origin wins:
`predefined`, then `instance`, `group`, `project`, `pipeline`, `schedule`; the file's order
decides only between entries of one origin, the later winning.

A `$NAME` or `%NAME%` in a value is a reference to another variable, which GitLab expands where
it reads expanded values, such as the patterns of `changes` and `exists`, unless the variable is
`raw`. Some predefined variables are lazy: GitLab takes their text as written, so with the tag
`v$A`, `CI_COMMIT_TAG` stays `v$A` where `CI_COMMIT_REF_NAME` is expanded, and a lazy variable
is never part of a circle. They are `CI_COMMIT_MESSAGE`, `CI_COMMIT_MESSAGE_IS_TRUNCATED`,
`CI_COMMIT_TITLE`, `CI_COMMIT_DESCRIPTION`, `CI_COMMIT_TIMESTAMP`, `CI_COMMIT_AUTHOR`,
`CI_COMMIT_USER_LOGIN`, `CI_COMMIT_TAG`, `CI_COMMIT_TAG_MESSAGE`,
`CI_COMMIT_DEFAULT_BRANCH_BASE_SHA`, `CI_MERGE_REQUEST_PIPELINE_BASE_SHA`,
`CI_OPEN_MERGE_REQUESTS`, `CI_KUBERNETES_ACTIVE` and `CI_DEPLOY_FREEZE`. An entry of another
origin with one of these names is an ordinary variable.

GitLab adds a pipeline variable `TRIGGER_PAYLOAD` to every pipeline of the trigger API, and
`TRIGGER_REQUEST_BODY` when a feature flag is on (off by default) and the request has a JSON
body. So with the source `trigger`, or `pipeline` (a trigger job, or the trigger API with a job
token), what reads one of them is not known, also when only its presence counts, until an entry
gives it. `pipeline` is the origin of such an entry when it names none. The value `null` says
that it is not set, as in a pipeline of a trigger job; `TRIGGER_PAYLOAD` is always set with the
source `trigger`, so `null` is an error there. With any other source both are ordinary names.

GitLab refuses to create a pipeline when two entries of origin `pipeline` have the same key, or
when such a key is blank, longer than 255 characters or has a character other than letters,
digits and `_` (spaces around it are removed first). The file is accepted, and the result is
"not checked" (`TOOL001`, exit 2, unless the configuration has an error) with GitLab's message,
as it is about the pipeline and not about the configuration. `--mode lint` does not report it.

`server_fqdn` is the instance's host, with its port when not the protocol's standard one and
its relative URL root. When the file gives it, it is also the value of the predefined
variable `CI_SERVER_FQDN`, so `$CI_SERVER_FQDN/group/project/component@1.0` resolves; an
entry of `variables` with that key wins (with a `pipeline` it must agree). When the file does not give it, `gitlab.com` is the
server `lock` talks to, but it does not become the value of `CI_SERVER_FQDN`. Without a
`pipeline`, set `CI_SERVER_HOST`, `CI_PROJECT_PATH` and the like in `variables`. A
`masked` value never appears in an output or a file the tool writes, in any form: an
external include (remote, project, component, template, or a local file of another project) whose
location, project, ref or address uses a masked variable is never requested nor locked and
is reported not checked (`TOOL001`, feature `include.masked-variable`, exit 2), named as
written. An external include in which a masked value appears literally, with no variable,
gets the same verdict from `check` and `lock`, and its message shows the value masked. A
local include still resolves, and every name the tool prints for it (messages, `includes`,
`dump --provenance`) is the location expanded with the masked value in GitLab's `MaskSecret`
form (`[MASKED]` then `x` up to its byte length). A wildcard built from a masked variable
names each file it matched by that pattern; `where-used` still finds such a file by its
path. A `masked` value must be one GitLab masks: at least 8 characters from `A-Z a-z 0-9`
and `_ + = / @ : . ~ -` (`Ci::Maskable::REGEX`) or, when the variable is `raw`, at least 8
characters of any kind but the space, tab and line breaks of ASCII (`MASK_AND_RAW_REGEX`), so
`secreté1` is accepted; any other is a usage error (exit 3) whose
message names the variable, not its value. A variable
read but not set is listed once in a `LINT008` info diagnostic; the result stays complete,
for the context given.

## record-context

`record-context` runs in a job of a GitLab pipeline and prints on standard output the
[context file](#context-file) of that pipeline, from the job's environment variables and its clone.
It uses no network and no token. The job to add, and what to check before sharing the file, are in
[Record a context file from a pipeline](../how-to/record-a-context-file.md).

| Flag | Meaning |
|---|---|
| `-C DIR` | The job's clone, which `git` reads the changed paths, the commit, the tag and the commit checked out from (default the current directory) |
| `--value NAME` | Record the value of a variable that is otherwise recorded by name (repeatable). For a predefined name it says that the variable is GitLab's own, and for a text people write that it holds no `$NAME`: the entry has `"origin": "predefined"` |
| `--masked-value NAME` | The same, marked `masked`: no command prints the value, but the file holds it (repeatable). The value must be one GitLab masks |

| In the job | In the file |
|---|---|
| A predefined variable GitLab has when it creates the pipeline | The field it stands for, or an entry with its value; the value `null` when the job does not have it. An entry with a value has no `origin`, as a job cannot tell a variable of the project from GitLab's: what reads it is undecided until you remove `variables_named_like_job_variables` from [`not_known`](#not_known), or give the `origin` |
| `CI_JOB_NAME`, `CI_RUNNER_ID` and the other [names of a job](#names-of-a-job) | `variables_named_like_job_variables` in [`not_known`](#not_known), and no entry: a job cannot tell a variable of the project from its own. `--value` refuses them |
| `CI_JOB_MANUAL`, `CI_NODE_INDEX`, `CI_PIPELINE_TRIGGERED`, `CI_ENVIRONMENT_*`, `KUBE_URL`, `KUBE_NAMESPACE`, `CI_RELEASE_*` | An entry with only its `key`, when the job has it, for the same reason (not `CI_PIPELINE_TRIGGERED` in a triggered pipeline, where every rule reads `true`). Nothing otherwise: the project has none either. `--value` refuses them |
| A text people write: `CI_COMMIT_MESSAGE`, `_TITLE`, `_DESCRIPTION`, `_AUTHOR`, `CI_COMMIT_TAG_MESSAGE` | An entry with its value and `"origin": "predefined"` when the commit or the tag in the clone has the same text, without `$` and `%`; else one with only its `key`, unless a flag names it. The runner replaces a `$NAME` in the text, and rules read it as written |
| `CI_PROJECT_DESCRIPTION`, `CI_PROJECT_TOPICS`, `CI_PROJECT_CLASSIFICATION_LABEL`, `CI_PIPELINE_SCHEDULE_DESCRIPTION`, `CI_MERGE_REQUEST_TITLE`, `_DESCRIPTION`, `_MILESTONE`, `_LABELS`, `GITLAB_USER_NAME` | An entry with only its `key`, unless a flag names it: nothing in the job shows whether the text held a `$NAME` |
| `CI_PIPELINE_NAME`, `CI_PIPELINE_CREATED_AT` | An entry with only its `key`, when the job has it: rules see only a variable of the project with that name, and a job cannot tell it from GitLab's own. `--value` refuses them |
| `CI_JOB_TOKEN`, `CI_JOB_JWT`, `CI_JOB_JWT_V1`, `CI_JOB_JWT_V2`, `CI_REGISTRY_PASSWORD`, `CI_REPOSITORY_URL`, `CI_DEPLOY_PASSWORD`, `CI_DEPENDENCY_PROXY_PASSWORD`, `CI_TRIGGER_SHORT_TOKEN`, `CI_RUNNER_SHORT_TOKEN`, `KUBE_TOKEN`, `KUBE_CA_PEM`, `KUBE_CA_PEM_FILE`, `KUBECONFIG` | Nothing, and `--value` refuses them |
| Any other variable: the project's, the image's | An entry with only its `key`, unless a flag names it |
| `GITLAB_USER_EMAIL` | Nothing, unless a flag names it. The user's ID and login are recorded |
| The changes of the push or the merge request | `changed_paths`, when the clone has both commits; `null` for the first push of a branch |

Standard error says, by name and never with a value, which variables were recorded without their value and what was left
out for another reason: `changed_paths` when git cannot compare the two commits; a variable that is
empty where GitLab may have none (`CI_PROJECT_DESCRIPTION`, `CI_PROJECT_CLASSIFICATION_LABEL`,
`CI_PIPELINE_SCHEDULE_DESCRIPTION`, `CI_MERGE_REQUEST_DESCRIPTION`, `CI_MERGE_REQUEST_DIFF_BASE_SHA`); a variable whose
value holds that of a credential above; and a commit message, title, description or similar text
that holds the value of a variable recorded by name. Values under 8 characters are not looked for. `diffs`
and `existing_files` are never recorded. Nor are `inputs`, variables with an environment scope, which the job
does not have, and whether a variable of yours has the name of one of GitLab's: the file says so in [`not_known`](#not_known), and standard error says how to complete it.

### When the variables of a job disagree

GitLab reserves no name: a variable of the instance, the group, the project, the pipeline or the schedule replaces the
predefined one in the job. So a field is recorded only when the other sources of the same fact, as far as the job has them, say
the same. When one does not, the field is left out or named in [`not_known`](#not_known), the variables the tool derives
from it are recorded by `key` when the job has them, and standard error says which variables do not agree.

| Field | Read from | Compared with |
|---|---|---|
| `server_fqdn` | `CI_SERVER_FQDN` | `CI_SERVER_URL` |
| `project.full_path` | `CI_PROJECT_PATH` | `CI_PROJECT_PATH_SLUG`, `CI_PROJECT_URL` |
| `project.sha` | `CI_COMMIT_SHA` | `CI_COMMIT_SHORT_SHA`, the commit checked out in the clone |
| `project.default_branch` | `CI_DEFAULT_BRANCH` | `CI_DEFAULT_BRANCH_SLUG`; `CI_COMMIT_DEFAULT_BRANCH_BASE_SHA`, which only another branch has |
| `project.kubernetes_active`, `pipeline.ref_protected` | `CI_KUBERNETES_ACTIVE`, `CI_COMMIT_REF_PROTECTED` | Only the values GitLab gives them: `true`; `true` or `false` |
| `pipeline.source` | `CI_PIPELINE_SOURCE` | `CI_MERGE_REQUEST_IID`, `CI_PIPELINE_SCHEDULE_DESCRIPTION` and `CI_PIPELINE_TRIGGERED`, each set for one source only; `CI_UPSTREAM_PIPELINE_ID`, set only for `pipeline`; `CI_COMMIT_BEFORE_SHA`, zeros but for a push or a merge request |
| `pipeline.branch` | `CI_COMMIT_BRANCH` | `CI_COMMIT_REF_NAME`, `CI_COMMIT_REF_SLUG`; `CI_COMMIT_TAG` is not set |
| `pipeline.tag` | `CI_COMMIT_TAG` | `CI_COMMIT_REF_NAME`, `CI_COMMIT_REF_SLUG`; `CI_COMMIT_BRANCH` is not set |
| `pipeline.merge_request` | `CI_MERGE_REQUEST_IID`, `CI_MERGE_REQUEST_SOURCE_BRANCH_NAME`, `CI_MERGE_REQUEST_TARGET_BRANCH_NAME` | `CI_MERGE_REQUEST_REF_PATH` for the first, `CI_COMMIT_REF_NAME` and `CI_COMMIT_REF_SLUG` for the second; nothing for the third |
| `changed_paths` | The clone, between `CI_COMMIT_BEFORE_SHA` or `CI_MERGE_REQUEST_DIFF_BASE_SHA` and the commit | `CI_MERGE_REQUEST_PIPELINE_BASE_SHA` for the second, unless the pipeline is of a merged result; nothing for the first. Left out too when the source, the ref or the commit is not known |

Of these pairs GitLab makes the first from the second. When the job has both and they do not agree, neither has a value in the file, only
a `key` (but for a field), and standard error names them: `CI_SERVER_URL` and `CI_SERVER_FQDN`; `CI_SERVER_PROTOCOL`, `CI_API_V4_URL`,
`CI_API_GRAPHQL_URL` and `CI_PROJECT_URL`, each with `CI_SERVER_URL`; `CI_MERGE_REQUEST_PROJECT_URL` and
`CI_MERGE_REQUEST_SOURCE_PROJECT_URL`, each with its `_PATH`; `CI_REGISTRY_IMAGE` and `CI_REGISTRY`; `CI_SERVER_VERSION_MAJOR`,
`_MINOR` and `_PATCH`, each with `CI_SERVER_VERSION`.

A recorded context can still be wrong, and taken for certain, when nothing contradicts a variable of the project, or when
a merge request's target branch or the config path holds `$NAME`:
[what to do](../how-to/record-a-context-file.md#when-a-recorded-context-can-be-wrong).

The exit code is 0, or 3 with nothing on standard output: outside a GitLab CI job, in a job with an
`environment`, for a pipeline of a source that is not [simulated](#pipeline), when a branch, a tag or a
path holds the value of a credential, and when a flag names a variable that is not set, is a job's own, a
credential, a file variable or cannot be masked, or whose value holds that of a credential or of a
variable recorded by name.

## lock

`lock [FILE]` runs stages 1 and 2 as `check` does, with the same flags, and writes
`.gitlab-ci-tool.lock` at the repository root: one entry per external request (a remote
URL, a project file, a project's file list, a component, a template), with its outcome, what
it resolved to and the SHA-256 of its content, which goes to
`.gitlab-ci-tool/store/sha256/<digest>`. Commit both. Every other command reads them and
nothing else: an include with no entry, or a store object whose bytes no longer match, is a
`SRC` error that makes the result incomplete (exit 2); a recorded failure, such as a
missing project file, is GitLab's error for it (exit 1). The format is in
[Lockfile format](lockfile.md); the steps in
[Lock external includes](../how-to/lock-external-includes.md).

| Flag | Meaning |
|---|---|
| `--allow-network` | Resolve the requests not already locked: remote URLs over HTTP, project files, trees and components through the API of `https://<server_fqdn>` (`http://` with `--insecure-http`; the context's, default `gitlab.com`). Without it, a request that needs the network is a `SRC012` error. Templates are always locked from the bundle |
| `--allow-private-network` | Allow loopback, private, link-local, multicast and the other addresses the IANA special-purpose registries reserve (documentation, benchmarking, carrier-grade NAT, …), which are refused otherwise, after DNS resolution. A network that reaches IPv4 through NAT64 (`64:ff9b::/96`) needs it too |
| `--insecure-http` | Call the GitLab server at `http://<server_fqdn>` instead of `https://`, for a local or internal instance without TLS. The token, if any, is sent unencrypted, so it is refused (usage error, exit 3) without both `--allow-network` and `--allow-private-network`, and a server whose address, after DNS resolution, is not loopback, private (RFC 1918, `fc00::/7`) or link-local is a `SRC013` error: nothing is sent. `remote:` includes keep the scheme of their URL. The lockfile does not record it |
| `--update` | Resolve every request again instead of keeping the entries whose object verifies |
| `--token-env NAME` | The environment variable holding the GitLab token (default `GITLAB_TOKEN`); without it, requests are anonymous. The token is sent in the `PRIVATE-TOKEN` header to `server_fqdn` only and written nowhere |

`lock` keeps an entry whose object verifies unless the lockfile is stale (another pinned
GitLab, another `--context`), drops the entries and objects no request uses, and rewrites
the lockfile only when its content, timestamps excluded, changed. It also drops, and names,
an entry that no request can match, with its store object: one that holds a value the context
now marks `masked`, or one whose key holds `[MASKED]`, which an earlier build wrote. It does
so even in a run that keeps the other entries because it is incomplete, a request stays
unresolved or the configuration has an error. Only `--locked` on a stale lockfile leaves
such an entry on disk: it names each one in a `SRC010` error and exits 2; run `lock` without
`--locked` to remove them. A redirect to another
host, a body over `max_yaml_size_bytes`, a file or version list over 2,000 pages of 100, a bundle list over 300, an HTTP 408, 425, 429 or 5xx, a timeout or a
connection error is a `SRC013` error and never an entry; any other HTTP 4xx is locked as
GitLab's error. Without a token, a project the API does not show, or whose repository it
refuses, is a `SRC013` error too: the pipeline's user may see it. With one, it is locked as
`project-not-found`, GitLab's message for a missing project and a hidden one alike. Proxies
are not used. `--format json` lists the entries added, updated, kept, pruned and dropped and
the requests not resolved ([Output formats](output-formats.md#10-lock)); the exit code and
what is written are the same.

A component is resolved as the token's user, in GitLab's order
([ADR-0013](../explanation/decisions/0013-component-version-resolution.md)). When GitLab's
answer depends on what that user cannot see (a project it cannot see or whose code it
cannot read, which the API does not tell from a missing project), the component is a
`SRC013` error, not a guessed entry. A `~latest`, partial, branch or unreleased-tag reference is locked and reported by
`check` as the advisory `LINT010`.

GitLab reads a GitLab-maintained component from the bundles its instance holds before it
looks at the project. `lock` does the same and records the entry with step `bundle`; `check`
then reads it offline like any other. While the instance does not list its bundles through
GraphQL (its `ci_catalog_bundled_components` feature flag is off, the default, or not
readable), `lock` looks up an exact version by itself, and resolves `~latest` or a partial
version from the instance's public bundle list, `GET /api/v4/ci/catalog/bundled_components`.
It takes the highest bundled version that matches, prereleases excluded, and records that
bundle, provided the catalog has no higher match. The list has no filter by project, so
`lock` reads all of it, once per run and at most 300 pages of 100. It is a `SRC013` error when
`lock` cannot tell what GitLab reads:

| Case | Why |
|---|---|
| VERSION is `~latest` or partial, and the bundle list has no matching version, or a lower one than the catalog | The list omits a bundle stored without a digest, so GitLab may read the project, the listed bundle or one not listed |
| VERSION is `~latest` or partial, and the project is not public or the address uses an old path of it | The list omits such a project's bundles, which GitLab still reads |
| VERSION is `~latest` or partial, and the instance does not serve the bundle list, or the list does not end within 300 pages | The bundled versions are unknown |
| VERSION is an exact version that the bundled components API does not serve | GitLab may read the bundle or the project |
| VERSION is `~latest` or partial, no bundle settles it, and the highest match in the catalog is published with and without a `v` (`5.0.0` and `v5.0.0`), on one commit or two. This holds for every catalog component, GitLab-maintained or not | GitLab does not define which of the two it takes, and `component.version` differs between them. An exact version is locked |
| The instance lists the version but does not serve its content, or serves a bundle in another format or with another digest | The content is unknown |
| The bundled component includes other files (`include: local`) and the token's user cannot read the same files in the project at the bundle's commit | The lockfile pins those files as files of the project |

A component that is not GitLab-maintained is taken as never bundled. That assumption is
wrong for a project that lost that level: it keeps its bundles, GitLab still reads them, and
no API shows them while the instance does not list its bundles. `lock` then records what the
catalog says and exits 0, which can be another version than GitLab uses. For a project
removed from the catalog, `~latest` and a partial version are locked as GitLab's error for a
project that is not a catalog resource, and an exact version with an empty
`component.version`, while GitLab reads the bundle. It is an accepted
limit ([ADR-0013](../explanation/decisions/0013-component-version-resolution.md), amendment
of 2026-12-22).

## diff

`diff A B` runs every stage on the entry files `A` and `B` as `check` does, against the
same root (`-C`), context and flags, and compares them at stage `composed`, the configuration
after GitLab's entries: `default:` and `inherit:` are applied, so a change to a shared
template shows on every job it reaches. `diff --rev A..B [FILE]` compares the entry file
(default `.gitlab-ci.yml`) at two git revisions of the repository at the root: the entry,
its local includes, the lockfile and its store are read from each commit through `git`,
never from the working tree. An unknown revision is a usage error (exit 3). `git` runs
offline and on that repository only: inherited `GIT_*` variables (`GIT_DIR`, ...) are
ignored, and a file whose content a partial clone lacks is an unreadable source (`SRC004`,
exit 2), never fetched.

Values are compared, not text: a key moved to an included file, or keys in another order,
is no difference. Jobs, hidden jobs included, are compared by name, in `B`'s order then the
jobs only `A` has; the top-level keys that are not jobs (`stages`, `variables`, `workflow`
as composed, `default` and `include` as merged) are the `global` section. Within a job,
maps are compared key by key and any other value as a whole, so a changed `script` is one
change. Each added (`+`), removed (`-`) or changed (`~`) key prints its value on each side
with its origin as [`explain`](#commands) names it: the file and line, the include chain
and the steps (`extends`, `!reference`, `default`, `normalize`) that brought it there.

```console
$ gitlab-ci-tool diff --rev HEAD~1..HEAD
a: HEAD~1:.gitlab-ci.yml (valid)
b: HEAD:.gitlab-ci.yml (valid)

global
  ~ default.image
    a: "alpine"
      written at  templates/base.yml:2:10
      include     templates/base.yml ← .gitlab-ci.yml (include[0])
    b: "golang"
      written at  templates/base.yml:2:10
      include     templates/base.yml ← .gitlab-ci.yml (include[0])
job build changed (.gitlab-ci.yml:2:1, .gitlab-ci.yml:2:1)
  ~ image.name
    a: "alpine"
      within      image: normalize at templates/base.yml:2:10 {Entry::Image}
      written at  templates/base.yml:2:10
      include     templates/base.yml ← .gitlab-ci.yml (include[0])
    b: "golang"
      …
```

The first lines name each side and its verdict; each side's diagnostics go to standard
error. A side GitLab's `Config` fails on (a YAML or include error) is not compared: `diff`
prints its error after `Not compared:` and exits 1. Where the CI Lint would answer HTTP 500
(`--mode lint`), it shows no error, and the line says so instead. Identical configurations print
`No difference`. `--format json` is described in [Output formats](output-formats.md#9-diff).

## completion

`gitlab-ci-tool completion bash|zsh|fish` prints the completion script of that shell to
standard output and reads no file. No shell, another shell or more than one is a usage
error (exit 3).

The script completes the commands, the flags each command accepts, the values of `--mode`,
`--format` (those of the command) and `dump --stage`, a file after `-f`, `--context`,
`--injections` and as the `FILE` argument, and a directory after `-C`. It does not complete
a value read from the configuration, such as a job name after `--job`, nor, in bash, the
`--flag=value` spelling.

| Shell | For the current session | For every session |
|---|---|---|
| bash | `source <(gitlab-ci-tool completion bash)` | That line in `~/.bashrc`, or the script as `gitlab-ci-tool` in `~/.local/share/bash-completion/completions/` |
| zsh | `source <(gitlab-ci-tool completion zsh)`, after `compinit` | That line in `~/.zshrc` after `compinit`, or the script as `_gitlab-ci-tool` in a directory of `$fpath` |
| fish | `gitlab-ci-tool completion fish \| source` | The script as `gitlab-ci-tool.fish` in `~/.config/fish/completions/` |

`mise run install` installs the three scripts for every user
([harness](harness.md)).

## What `check` does not check

`check` checks the stages in [Architecture](../explanation/architecture.md): loading,
includes, `extends`, `!reference`, the entries of every keyword (`KEY` codes), the
expansion of `parallel` and `parallel:matrix`, `needs:parallel:matrix` included (`NRM001`:
an undefined `$[[ matrix.NAME ]]` in `needs`), the logical checks on the expanded jobs
(`LOG001` to `LOG016`: the job's stage exists, `needs` and `dependencies` point to jobs in
current or prior stages, `environment:on_stop`, `pages:publish`, `identity`, cycles in
`needs`) and GitLab's `Result#builds`, the jobs `check --format gitlab` prints. The EE
keywords `secrets`, `identity` and `dast_configuration` are checked from recorded EE
behaviour (`edition: ee`; no CE behaviour is claimed). `identity: google_cloud` is judged as
on a self-managed instance, where GitLab answers that the feature is not available;
GitLab.com may answer differently.
What it does not check, it reports as a `TOOL001` diagnostic, lists under `Not checked`
(`not_checked` in JSON) and answers with exit 2, never 0. The feature id in brackets is
the one of the [compatibility matrix](gitlab-compatibility.md#matrix):

- a file that is not valid UTF-8 (`YAML010`): GitLab converts a file of a repository from an
  encoding it guesses, which the tool does not reproduce
  ([Known differences](gitlab-compatibility.md#known-differences-by-design));
- the CI expression constructs the tool does not evaluate, such as a regular expression
  compared with `==`, and an input rule's `if` that reads an array input or the variable
  `$inputs` (`expr`);
- a `regexp` of `rules:changes` or `rules:exists`, which GitLab gives to Ruby's engine, that
  uses more than the constructs Ruby and Go read alike: literal characters (any but control
  characters), `.`, `^`, `$`, `\A`, `\z`, `\d`, `\w`, plain classes such as `[a-z]` or `[\w-]`, groups,
  alternation and quantifiers. A look-around, a back-reference, `\s`, `\b`, an inline flag, a
  class inside a class or a bound with a leading zero (`a{01}`) is reported at every use,
  matched or not; in `include:rules`, so is a pattern whose work could come near GitLab's time
  limit, a path that is not UTF-8 or ends in a newline, and, with `compare_to`, a path that is
  not ASCII (`rules.regexp`). A repeat of more than 1000 (`a{1001}`, in a character class too)
  and `\g` are errors, as in GitLab;
- a regular expression of `coverage`, `only` or `except` whose RE2 syntax the tool cannot
  decide (`entry.regexp`): a capture group with a non-ASCII name, more than 1000 nested
  groups, or a pattern so large (more than 100,000 bytes, or repetitions of large classes
  such as `\pL{100}`) that it comes near the size at which RE2 refuses to compile it.
  Everything else is decided as the RE2 of the pinned `re2` gem decides it, `\C` and the
  names of `\p{...}` included, which are not those of Go's `regexp`;
- the few input values, of `spec:inputs` or of a job's `inputs:` keyword, whose coercion
  the tool does not reproduce (a non-ASCII `!!binary` string checked by a `regex`, given to an
  interpolation function or inserted in a larger string, a string that GitLab's JSON parser
  accepts although it is not JSON, such as `01` or one that starts with a comment, a `!!binary`
  string of JSON that is not valid UTF-8, a `!reference`, a decimal of more
  than 15 digits, a `regex` RE2 may treat differently) (`inputs.types`); interpolation with the feature flags
  `ci_limit_interpolated_config_size` or `ci_validate_spec_input_rules` turned on, and with
  `ci_inputs_default_interpolation` turned on, inputs whose defaults read each other in a
  cycle or that have a rule with an `if` (`inputs.defaults`, `interp.limits`);
- in `lint` mode, a configuration on which GitLab crashes because it joins a non-ASCII
  `!!binary` string and other non-ASCII text in one string, or lowercases an error message
  that holds a `!!binary` string that is not valid UTF-8 (`yaml.tags`): the CI Lint API answers HTTP 500 (with `dry_run`, it simulates pipeline
  creation and answers as in `pipeline` mode); in `pipeline` mode it is GitLab's
  catch-all error (`YAML011`), unless the tool cannot tell whether GitLab gets that far.
  Everywhere else such a string is compared as Ruby compares it: it is never equal to the
  text with the same bytes, so `needs: [!!binary "w6k="]` does not name the job `é`;
- in `lint` mode, any other configuration with an error, or one of its first 25 warnings, that
  holds a `!!binary` string that is not valid UTF-8 (`yaml.tags`): the CI Lint API cannot write
  its answer as JSON and answers HTTP 500, so no message is in the GitLab view; in `pipeline`
  mode the message is reported, with the bytes as they are;
- a header's `spec:include` of a file the tool does not resolve, such as one whose location
  uses a masked variable (`spec.include`). A `spec:include` file with no lock entry, or whose
  stored content is missing or altered, reports the same code as any include (`SRC007`, `SRC008`) at the
  `spec.include` entry;
- a `remote`, `project` or `component` include with no lock entry (`SRC007`), whose stored
  content is missing or altered (`SRC008`), or whose lockfile is stale under `--locked`
  (`SRC010`): see [Lock external includes](../how-to/lock-external-includes.md);
- in `lint` mode, a `template:` name that fails GitLab's path check (it climbs out of the
  template directory once URL-decoded, for example), on which the CI Lint returns no result
  (`include.template`); in `pipeline` mode it is GitLab's catch-all error (`INC022`);
- in `lint` mode, a `remote:` URL on which GitLab's HTTP client crashes, so that the CI Lint
  API answers HTTP 500 (`include.remote`); in `pipeline` mode it is GitLab's catch-all error
  (`INC027`). Such a URL has more than 15,000 characters, or Ruby's `URI.parse` refuses it:
  a character outside ASCII, a space outside the query, white space around the URL (the final newline of a block scalar included), a `%`
  that escapes nothing, an unescaped `[`, `]`, `{`, `}` or `|` in the path, a second `#`, an
  unescaped `@` in the credentials, or a bracketed host that is no IP address. Or it has no
  slash after `http:` or `https:`;
- a `remote` include whose lock entry does not say with which charset the server sent it, when it
  is not all ASCII, or names a charset the tool does not read (`include.remote`):
  [charset of a remote file](lockfile.md#charset-of-a-remote-file). In `lint` mode, also one whose
  bytes are invalid in its charset, on which GitLab crashes; in `pipeline` mode it is `INC031`;
- an include that reads a fact the context does not give (`include.rules`,
  `include.variables`): see [Context file](#context-file);
- the `include:rules` clause `exists:project`, or a clause holding a non-ASCII `!!binary` string
  (`include.rules`, or `rules.regexp` for a `regexp`). One such clause is decided in `pipeline`
  mode: an `exists` path that is a non-ASCII `!!binary` string and names a variable with a
  non-ASCII value, on which GitLab crashes (`YAML011`);
- an `include:local` that is a list or a hash holding a `!reference`, which GitLab refuses with
  a message that holds a Ruby object address (`include.local`), and a non-ASCII `!!binary`
  wildcard, `project`, `file`, `ref` or `component` (as a `remote` URL it is refused, or GitLab
  crashes on it: `INC027`);
- a value of a key GitLab validates with a JSON schema (`image:docker`, `image:kubernetes`,
  `environment:kubernetes` `managed_resources` and `dashboard`, `run`) that JSON cannot hold
  as GitLab converts it (a non-finite float, a binary string); every other value is checked
  against GitLab's schema, with GitLab's messages (`keyword.schema`);
- in `lint` mode, a `release` on which GitLab crashes, so that the CI Lint API answers HTTP 500
  (`keyword.release`): a value that is not a hash, or a `released_at` or a `ref` that is not a
  string (a symbol such as `:main` included); in `pipeline` mode it is GitLab's catch-all error
  (`KEY018`), unless the tool cannot tell whether GitLab gets that far;
- in `lint` mode, a `trigger:include` item whose `job` is not a string, on which GitLab crashes
  likewise (`keyword.trigger`); in `pipeline` mode it is `LOG017`;
- in `lint` mode, an include location of any type but `component` that holds a null byte (`"\0"`),
  on which GitLab crashes likewise (`include.local`); in `pipeline` mode it is `INC029`;
- in `lint` mode, a null rule in the `rules` of an include, on which GitLab crashes likewise
  (`include.rules`); in `pipeline` mode it is `INC030`. In `simulate`, a null rule of
  `workflow:rules` (`workflow.rules`): GitLab creates no pipeline and gives no error message;
- in `lint` mode, an input whose `options` is a decimal, a boolean or, in a header, a `!reference`,
  on which GitLab crashes likewise (`inputs.types` in `spec:inputs`, `keyword.inputs` in a job);
  in `pipeline` mode it is `INP017` or `KEY019`;
- a `released_at` in an ISO 8601 form the tool does not parse (`keyword.release`);
- the `gitlab_secrets_manager` provider of `secrets`, which the oracle cannot record
  (`keyword.secrets`);
- `parallel:matrix` value aliases under the feature flag `ci_parallel_matrix_value_alias`
  (`keyword.parallel`), and the normaliser's needs size limit under the feature flag
  `ci_check_limits_during_job_normalization` (`normalize.parallel`);
- a parsed YAML value whose size is too close to `max_yaml_size_bytes` for the tool's
  estimate to decide (`yaml.limits.parsed-size`), and the few YAML constructs the tool
  cannot represent (alias cycles, some Ruby tags).

The status of each feature is in the generated [compatibility
matrix](gitlab-compatibility.md#matrix). To use these answers in a pipeline, see
[Validate a configuration in CI](../how-to/validate-in-ci.md).

## Version

The version printed is, in order of preference:

1. the version set at link time: the release tag for a release binary, the output of
   `git describe --tags --always --dirty` for `mise run build`;
2. the module version recorded by
   `go install github.com/chussenot/gitlab-ci-tool/cmd/gitlab-ci-tool@vX.Y.Z`;
3. `dev`, for a plain `go build` or `go run`.

The second line names the GitLab release the tool reproduces
([ADR-0007](../explanation/decisions/0007-pin-upstream-gitlab-version.md)), read from
`gitlab-pin.yaml` at build time:

```console
$ gitlab-ci-tool version
gitlab-ci-tool v0.1.0
gitlab 19.7.0-ee (e550935b1397)
```
