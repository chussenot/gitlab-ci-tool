---
title: "Record compatibility fixtures"
description: "Set up the tier-1 oracle (Ruby 3.3.14 and 3.4.13, the pinned GitLab checkout, GitLab's gems) and record the expected results of compatibility cases."
audience: contributors
---

# Record compatibility fixtures

The tier-1 oracle, [`tools/oracle`](../../tools/oracle/README.md), runs GitLab's own CI
configuration code on a compatibility case and writes what GitLab answered into the case's
`expected/gitlab-src@v19.7.0-ee.json`, under each Ruby of the pin
([ADR-0011](../explanation/decisions/0011-ruby-version-is-a-profile-setting.md)). The case layout and the JSON are specified in
[Compatibility fixture format](../reference/fixture-format.md); why GitLab's own code is
the oracle is [ADR-0008](../explanation/decisions/0008-oracle-strategy.md).

Go CI never runs the oracle. It compares against the committed `expected/` files, so you
need this page only to add a case or to re-record after a re-pin.

## 1. Set up

You need the three things `gitlab-pin.yaml` names: both of its Rubies, **3.3.14** (the
default) and **3.4.13**, the GitLab checkout at commit `e550935b…` (tag `v19.7.0-ee`), and
GitLab's locked gems for each Ruby.

```sh
mise install ruby@3.3.14 ruby@3.4.13      # or any installer; mise has both precompiled

export GITLAB_DIR=$HOME/src/gitlab        # an existing checkout, or where to clone one
export ORACLE_BUNDLE_PATH=$HOME/.cache/gitlab-ci-tool/oracle/bundle   # the default
for v in 3.3.14 3.4.13; do PATH="$(mise where ruby@$v)/bin:$PATH" tools/oracle/setup; done
```

`setup` prepares the Ruby on `PATH`, so it runs once per Ruby; Bundler keeps each Ruby's
gems apart (`ruby/3.3.0`, `ruby/3.4.0`) under the one `ORACLE_BUNDLE_PATH`. It is idempotent. It checks that the Ruby is one of the pin, fetches GitLab with
`tools/oracle/fetch` (the pinned commit alone, sparse:
`lib`, `ee/lib`, `gems`, `app/models`, `app/services/ci`, `app/validators`, `config/locales`, the feature-flag definitions and
two initializer directories) if `GITLAB_DIR` has no
checkout (an older checkout needs `git sparse-checkout add app/services/ci` once), refuses a checkout at another commit, and runs `bundle install` into
`ORACLE_BUNDLE_PATH`. Last it answers one small `dry_run` case, so that git fetches the files the
oracle reads outside the sparse directories: no later run needs the network. It never writes into
the work tree of the GitLab checkout.

The gems come from [`tools/oracle/Gemfile`](../../tools/oracle/Gemfile), which reads
GitLab's own `Gemfile.lock` and pins every gem it needs, transitive ones included, to
GitLab's version (81 gems at v19.7.0). GitLab's in-tree gems (`gitlab-utils`,
`gitlab-ci-config`, `gitlab-safe_request_store`) are loaded straight from the checkout.

GitLab's lock also pins libraries that ship with Ruby at another version. Those the
recorder loads come from GitLab's lock too: among them `date`, `strscan`, `cgi`,
`net-http`, `timeout`, `resolv`, `openssl` and `zlib`, which the Gemfile names because no
other gem brings them in. `openssl` and `zlib` are compiled against the system's OpenSSL
and zlib headers (Debian: `libssl-dev`, `zlib1g-dev`). `tools/oracle/test/bundle_test.rb`
runs a case of each mode and fails with the list of loaded libraries that are not at
GitLab's version; run it under each Ruby after a change to the Gemfile or a re-pin:

```sh
for v in 3.3.14 3.4.13; do mise exec ruby@$v -- ruby tools/oracle/test/bundle_test.rb; done
```

What GitLab's lock does not pin is Ruby's own, at the version of the running Ruby: Psych,
`stringio`, `digest`, `set`, `time` and other default gems. Psych is 5.1.2 on Ruby 3.3.14
(what the omnibus image runs) and 5.2.2 on Ruby 3.4.13, both with libyaml 0.2.5.

Without a local Ruby, use the container, one image per Ruby (built from the repository
root; `RUBY_VERSION` defaults to 3.3.14). An image has one Ruby, so it records or checks
that Ruby's answers only and says the other was not found:

```sh
docker build -f tools/oracle/Dockerfile -t gitlab-ci-tool-oracle .
docker build -f tools/oracle/Dockerfile --build-arg RUBY_VERSION=3.4.13 -t gitlab-ci-tool-oracle:ruby-3.4.13 .
docker run --rm -v "$PWD:/work" gitlab-ci-tool-oracle record testdata/compat              # first
docker run --rm -v "$PWD:/work" gitlab-ci-tool-oracle:ruby-3.4.13 record testdata/compat
```

Each build fetches GitLab from gitlab.com, which often refuses while it is busy; `fetch` then
tries again for about ten minutes. To fetch it once for both images, run
`GITLAB_DIR=DIR/gitlab tools/oracle/fetch` and add `--build-context gitlab-checkout=DIR` to each build.

The Dockerfile pins each Ruby's base image by digest, one `FROM` line per Ruby, so a
re-pushed tag does not change the image. To move to a newer base, or to a new Ruby at a
re-pin, put the `Digest:` this prints in that Ruby's `FROM` line, then run
`mise run oracle-check`:

```sh
docker buildx imagetools inspect ruby:3.3.14-slim-bookworm
```

## 2. Write a case

A case is `testdata/compat/<area>/<name>.txtar`: a one-line description, the `area:`,
`features:` and `source:` headers, `case.yaml`, and the repository files. Feature ids come
from the [compatibility matrix](../reference/gitlab-compatibility.md).

```
A local include of a file that is not in the repository is an error naming the file.
area: include
features: [include.local]
source: hand-written
-- case.yaml --
mode: pipeline
-- .gitlab-ci.yml --
include:
  - local: ci/present.yml
  - local: /ci/absent.yml
job:
  script: echo
-- ci/present.yml --
.present:
  image: alpine
```

`case.yaml` keys, all optional:

| Key | Default | Effect in the oracle |
|---|---|---|
| `entry` | `.gitlab-ci.yml` | The project's CI config path |
| `mode` | `pipeline` | `pipeline`: GitLab's pipeline creation, the `include: [{local: <entry>}]` wrapper built by `Gitlab::Ci::ProjectConfig`. `lint`: the raw entry file, as the CI Lint REST API and web page do (`Gitlab::Ci::Lint#legacy_validate`, static). `dry_run`: which jobs a pipeline would have ([below](#add-a-dry_run-case)) |
| `settings` | `{}` | Application settings overriding the defaults, e.g. `{ci_max_includes: 3}` |
| `feature_flags` | `{}` | Flag values overriding `default_enabled`, e.g. `{ci_yaml_dumper_quote_disallowed_scalars: true}` |
| `variables` | `{}` | The CI/CD variables include expansion sees |

What lies outside the repository goes in an optional `external.yaml` member, read by the
oracle and by the lockfile generator ([below](#the-lockfile-of-an-external-case)); it is not a repository file. Every key is optional:

```yaml
remote:                          # URL => the response (status 200, body '' by default)
  https://example.com/ci/build.yml:
    body: |
      build:
        script: make
  https://example.com/ci/missing.yml: {status: 404}
  https://example.com/ci/latin1.yml:
    content_type: text/plain; charset=iso-8859-1   # the response's Content-Type (none)
    body: !!binary Y2Fm6TogMQo=  # !!binary for a body that is not UTF-8
projects:                        # full path => another project of the instance
  my-group/ci-lib:
    default_branch: main         # what HEAD and a project include without ref read (main)
    download_code: true          # whether the pipeline's user may read its code (true)
    refs: {main: 'aaaa…'}        # branch or tag => full commit SHA, quoted
    commits:
      'aaaa…': {templates/build.yml: "build: {script: make}\n"}
changes: [src/app.rb, README.md] # the paths the push changed (a branch update);
                                 # absent: a new branch, so rules:changes is true
compare_to:                      # another branch of the case's own repository =>
  develop: [src/app.rb]          # the paths changed since it, for rules:changes:compare_to
```

A component address names this instance as `localhost/<project path>/<name>@<version>`.
A URL, project, ref or revision the case does not declare is an error of the oracle, never
a guess. These cases are not tier-2 material (`skip-case-environment`).

### The lockfile of an external case

`external.yaml` is the oracle's input: the Ruby needs the outside world itself. The tool
sees that world through a lockfile ([ADR-0014](../explanation/decisions/0014-lockfile-format.md)),
so a case that makes an external request also carries a `.gitlab-ci-tool.lock` member and
one `.gitlab-ci-tool/store/sha256/<hex>` member per found entry, exactly as a repository
would commit them. The replay reads them through `lock.Reader`, the path `check` uses; the
oracle ignores them. They are never written by hand: generate them from `external.yaml`
with the tool's own lock writer, with a fixed clock and tool name, so that regenerating is
byte-stable:

```sh
go test ./internal/compat -run TestCaseLocks -update-locks
```

Run it after adding or changing an `external.yaml`, or when the engine starts making other
requests for a case or the pinned GitLab changes. Without `-update-locks` the same test
fails (it is in `mise run check`) when a committed lockfile differs from what its
`external.yaml` generates. A case that makes no external request (only `changes:`) has no
lock members. A case whose requests all meet an empty world (a project that does not exist)
declares an `external.yaml` holding only a comment, so that the failure is locked too; the
test fails for a case that makes external requests and has no `external.yaml`. A store object must end in a newline, because a txtar member without one can
only be last: end the declared bodies with one (`|`, not `|-`).

Do not put GitLab `doc/` or `ee/` content in a case ([rule for `ee/`](#what-may-be-read-and-committed-from-ee)). The one exception is
`testdata/compat/templates/`: verbatim copies of GitLab's MIT-licensed
`lib/gitlab/ci/templates/**` files (`source: template:<path>`, notice in `NOTICE`), each
the entry file of a `mode: lint` case. A hand-written case that uses
`include: template:` records the template's content in `merged`, so it is a copy too:
avoid it.

### Add a dry_run case

A `mode: dry_run` case records which jobs GitLab creates. It has a `context.json` member, the
[`--context` file](../reference/cli.md#context-file) that says which pipeline, and no
`variables:` in `case.yaml`:

```
A push that changed src/a.go: `changes` holds for its glob, and not for another.
area: rules
features: [simulate, rules.changes]
source: hand-written
-- case.yaml --
mode: dry_run
-- context.json --
{"schema": "gitlab-ci-tool/context/v1",
 "pipeline": {"source": "push", "branch": "main"},
 "changed_paths": ["src/a.go"]}
-- .gitlab-ci.yml --
go: {script: x, rules: [{changes: ["src/*.go"]}]}
docs: {script: x, rules: [{changes: ["docs/*"]}]}
-- src/a.go --
package a
```

Declare the feature `simulate`, and those the case is about. Record it like any other case, and
read the `pipeline` it recorded: every job the case is about should be told apart by being
created or not, by its `when`, its `needs` or its `start_in`. A variable's value is not recorded, so test it in a rule.

The recorder puts GitLab in the context, field by field, or refuses the case and names the field
(`tools/oracle/lib/context.rb`). It never ignores one. It also refuses every file the tool refuses:
both readers are tested on one table of contexts, `internal/evalctx/testdata/contexts.json`. Add a
row there when you change what either accepts.

| Field | In the recorder |
|---|---|
| `server_fqdn`, `project.full_path`, `project.sha` | Refused unless `localhost`, `gitlab-ci-tool/compat` and `0123456789abcdef0123456789abcdef01234567`. Give them when a rule reads a variable that follows from them: the recorder knows them, the tool does not |
| `project.default_branch`, `project.kubernetes_active` | Honoured; `main` and false when absent. With an active cluster, a job that has an `environment` is an error: what the cluster adds to it is not modelled |
| `pipeline.source`, `branch`, `tag` | Honoured, for the sources the tool simulates. A `trigger` pipeline has a trigger whose short token is `abcd`; a `pipeline` one is created by the trigger API with a job token, so it has no `CI_UPSTREAM_*` variable |
| `pipeline.ref_protected` | Honoured; when absent, the default branch is protected and nothing else is |
| `pipeline.merge_request` | Honoured, in one project. `event_type: merged_result` is refused: it needs a licence. `draft` must agree with `title`. What the case does not give has a value all the same: the title `A change` (`Draft: A change` when `draft` is true), no draft, no label, `detached`. The tool calls those facts not known, so give the ones a rule reads |
| `changed_paths` | Honoured for a branch push and a merge request; `null` is a new branch, and refused for a merge request. A list is refused elsewhere, because GitLab has no diff there. A `changes` that reads what the case does not give is an error, but a variable that follows from it is not: without the field, a push has a `CI_COMMIT_BEFORE_SHA` that is not zeros (it is zeros with `null`), and a merge request has a `CI_MERGE_REQUEST_DIFF_ID` and a `CI_MERGE_REQUEST_DIFF_BASE_SHA` (both are unset with `[]`) |
| `diffs` | Honoured, `null` included; reading a ref that is not given is an error. A key is the ref exactly as `compare_to` writes it after its variables are expanded. In the recorder `develop` and `refs/heads/develop` are one branch, so either key serves both and different lists are refused; the tool looks up the name as written, so give every name the configuration uses, with the same list |
| `existing_files` | Refused unless it is the case's repository files: leave it out |
| `inputs` | Honoured |
| `variables` | Every entry needs an `origin`. `instance`, `group`, `project`, `pipeline` and `schedule` ones are honoured, with `protected`, `environment_scope`, `raw`, `file` and `masked`; `environment_scope` on a group variable is refused (it needs a licence). A `predefined` one is checked against the value GitLab computes, and refused when it differs, belongs to a job (but for a `KUBECONFIG` of `null`: no agent is authorised) or names no predefined variable. `CI_PROJECT_DESCRIPTION` is honoured: it is the project's description, which has none otherwise. `CI_OPEN_MERGE_REQUESTS` is honoured: see below. An invalid or repeated key of a `pipeline` variable is GitLab's to refuse: the outcome is `config_error` |

Three things the recorder decides, which no field says:

- With the source `trigger` or `pipeline` it adds the pipeline variable `TRIGGER_PAYLOAD`, as
  `Ci::PipelineTriggerService` does, unless an entry gives it or, for `pipeline`, says `null`. The
  value is the recorder's own (`{"id": "1", "ref": …, "variables": {…}}`): test that it is set, or
  give it. `TRIGGER_REQUEST_BODY` is not added; with its feature flag on, the case must give it or
  say `null`.
- No environment exists yet, so `CI_ENVIRONMENT_TIER` and `CI_ENVIRONMENT_URL` are set only when
  the job writes `deployment_tier` and `url`. In a real project GitLab falls back to those of the
  environment of that name.
- `GITLAB_USER_EMAIL` is `admin@example.com`, the recorder's own value.

A push to a branch that has open merge requests is a push whose context gives
`CI_OPEN_MERGE_REQUESTS`: the recorder opens the merge requests it names, and GitLab's own code
computes the variable from them. The value is what GitLab writes, `gitlab-ci-tool/compat!7`, or up to
four of them joined with commas, the highest number first. Another project path, order or number of
them is refused, and so is any value for a tag. In a merge request pipeline the value also names the
merge request of the pipeline. The context cannot say the target branches: a rule that compares with
one needs it in `diffs`. Without the entry no merge request is open but the pipeline's own; the tool
calls that not known, so give the value, or `null`, when a rule reads it.

The cases `variables/predefined-names-<kind>` show, for each kind of pipeline, which predefined
variables are set, empty or absent, one job per name. `TestPredefinedVariablesInEachContextKind`
(`internal/compat`) requires each kind, exactly the names of the tool's table
(`internal/evalctx/predefined.go`) with `CI_PIPELINE_ID` and `CI_PIPELINE_URL`, and the same
answer from the tool wherever the context decides it. So a name added to the table is added to
the eight cases, and recorded.

Each simulation feature of `tools/compatgen/features.txt` needs a pair of cases: the same
repository files in two contexts for which GitLab answers differently
(`TestSimulationFeaturesHaveTwoContexts`, `internal/compat`).

The table leaves these contexts unrecordable, so what they decide is tested by goldens or unit
tests only: a merged results pipeline and the `environment_scope` of a group variable (both
need a licence); another project path or instance URL (so a nested group, a port, a relative
root, and capitals, `_` or `.` in the path slugs), also as the target of an open merge request.

### What may be read and committed from `ee/`

GitLab's `ee/` directory is under the EE licence (decision gct-czm: excluded;
[ADR-0008](../explanation/decisions/0008-oracle-strategy.md)). EE behaviour is learned
from the oracle's output, not from `ee/` text.

- **Run: allowed.** The oracle loads `ee/lib` and the EE module injection at runtime, from
  the checkout outside this repository, so `secrets:`, `identity:` and the other EE entries
  answer as GitLab EE does. Nothing from `ee/` is copied by this.
- **Read: allowed, to choose inputs.** A contributor may read `ee/` to learn which inputs
  are worth recording. What was read is never reproduced.
- **Commit: nothing.** No line, message template, constant list, identifier list or comment
  from `ee/` goes into Go code, a fixture input, a comment or a page. Error messages, key
  lists and behaviour appear in the repository only as recorded `expected/` output of an
  oracle run, and fixture inputs are written by hand (`source: hand-written`).
- **Name a path: allowed.** A page or an inventory may name an `ee/` file path and line
  range as a pointer (the research pages do). It may not quote what the file holds.
- **Stubs** may read a literal from `ee/` at oracle boot (as they do for `ee/config/feature_flags`
  and two policy services' constants), never embed one in `tools/oracle/`.

## 3. Record

```sh
tools/oracle/oracle run testdata/compat/include/local-missing-file.txtar   # print the JSON
tools/oracle/oracle record testdata/compat                                  # write expected/ files
tools/oracle/oracle job-env testdata/compat > internal/compat/testdata/job-env.json   # after a change to a dry_run case
```

`record` runs once per Ruby of the pin, the default first: the oracle starts itself again
under each Ruby it finds (the one running it, `ORACLE_RUBY_3_3_14`-style variables naming
an interpreter, or `mise where ruby@<version>`) and warns about one it cannot find. The
default Ruby writes `expected/gitlab-src@v19.7.0-ee.json`; another Ruby writes
`expected/gitlab-src@v19.7.0-ee+ruby-3.4.13.json` only when its answer differs, and removes
it when it no longer does. Re-recording the whole corpus, both Rubies, takes about 16 s:

```sh
GITLAB_DIR=... ORACLE_BUNDLE_PATH=... tools/oracle/oracle record testdata/compat
```

It takes files or directories (walked for `*.txtar`), prints one line per case and Ruby
(`recorded`, `unchanged`, `removed` or `default`, `valid` or `invalid`, milliseconds), and
exits non-zero if any case failed to record. It is idempotent: when nothing but the time would change, the
archive is left untouched and the previous `recorded_at` is kept. Commit the archives
with the change that needs them.

## Check that recordings were not edited by hand

```sh
tools/oracle/oracle record --check testdata/compat
```

Re-records every case in memory and writes nothing. For each case whose committed
`expected/` member differs from what GitLab's code answers now (ignoring `recorded_at`),
it prints `DIFFERS <case>: ... differs from GitLab's answer at <field path>` and the
command exits 1; a case with no recording for the pin also fails. It checks under each
pinned Ruby it finds, and says which one it could not: under 3.4.13 a case with no second
recording must answer as the default one does, and a second recording equal to the default
fails too. Given the whole
`testdata/compat`, it also builds what `job-env` would print and fails when
`internal/compat/testdata/job-env.json` differs (`go test`, in `mise run check`, only
checks that the file lists exactly the `dry_run` cases). It passes on the
committed corpus. It needs the oracle environment, so it is not in `mise run check`: the
weekly workflow `.github/workflows/oracle-recheck.yml` builds the container
(`tools/oracle/Dockerfile`) once per Ruby and runs it in each, and `mise run oracle-check`
does the same locally with docker. A failure means either a hand edit (re-record to undo it) or drift.

Both commands refuse to run on a Ruby the pin does not list or another GitLab commit;
`--allow-unpinned` lifts the commit check for experiments, never for committed fixtures.
`--gitlab DIR` overrides `GITLAB_DIR`.

Cost, measured on a 4-vCPU container: about 0.6 s to boot, then 1–20 ms per case (the
first case of a run pays about 180 ms of lazy loading). The 241 cases of
`testdata/compat/` record in about 2 s. A case gives the same result alone or in a batch, in
any order.

## Fuzz the tool against the oracle

[`tools/difffuzz`](../../tools/difffuzz) mutates the committed cases, records them with the
oracle and compares ([what it is for](../explanation/testing.md#25-differential-fuzzing)):

```sh
mise run difffuzz -- -seed 1 -count 5000 -oracle "mise exec ruby@3.3.14 -- tools/oracle/oracle"
```

`-count` or `-duration` (such as `20m`) is the budget. About 100 inputs per second are compared
on a 4-vCPU container. The exit status is 0 without an unknown divergence, and not 0 with one
or a [crash of GitLab](#read-the-refused-inputs) that is not listed, or when the run itself failed.

**Read the run.** `dist/difffuzz/summary.txt` has the counts, then each divergence with the number
of inputs that show it. Beside it, per divergence:

| File | Holds |
|---|---|
| `<class>/<id>.txt` | what differs, the tool's answer, GitLab's, and the seed and input number |
| `<class>/<id>.txtar` | the minimised input with GitLab's recording |
| `<class>/<id>.found.txtar` | the input as it was found |

| Class | Meaning |
|---|---|
| `accept-differs` | one side says valid, the other invalid: the worst one |
| `syntax-text`, `syntax-position` | both report a YAML syntax error, with another text or at another place |
| `error-differs` | both say invalid, with other errors |
| `value-differs` | a value of the result (`merged`, `jobs`, ...) differs |
| `tool-panic` | the tool panicked |

#### Read the refused inputs

The oracle records nothing for some inputs. The summary lists them under `refused by the oracle`,
one group per reason and place (`<file>:<line>`, in GitLab's checkout or in the oracle), with one
minimised input each. Such a `.txtar` has no recording; its `.txt` holds the oracle's reason and
the tool's answer.

| Class | Meaning | Fails the run |
|---|---|---|
| `gitlab-crash` | GitLab's own code raised an exception the recorder does not accept. The signature ends with what the tool does: `answers normally` is a wrong answer if a real GitLab gets there | unless `known.txt` lists it |
| `refused` | A limit of the oracle: text that is not valid UTF-8 (GitLab replaces it before it reads it), something the case does not declare, a crash in mode `lint` that the recorder accepts in mode `pipeline` | no |

For a new `gitlab-crash`, read GitLab's code at that place:

- GitLab can get there, and the tool answers normally: add the exception to `ESCAPING_ERRORS`, as
  narrowly as the others, record a case in mode `pipeline`, and give the tool a crash diagnostic.
- Only the oracle can get there, or the tool already says it does not check the input: add the
  signature and the reason to `known.txt`.

The nightly run's files are in the `difffuzz-findings` artifact of
[`difffuzz.yml`](../../.github/workflows/difffuzz.yml), which commits nothing. Its summary names the
seed: the same `-seed` gives the same inputs here, and `-first N -count 1` input *N* alone, as long
as the committed cases are the same.

**Turn a finding into a case**, before the fix:

1. Copy `<id>.txtar` to `testdata/compat/<area>/<name>.txtar`, and write its description, `area:`
   and `features:` (they are still those of the case it was made from). Tidy the input.
2. Run `tools/oracle/oracle record` on it: it adds the recording of the other Ruby, if that
   differs. `go test ./internal/compat -run TestCompatReplay` now fails on the case.
3. Fix the tool, from the rule in GitLab's source.

When the fix has to wait, add the signature `summary.txt` prints and a reason to
[`tools/difffuzz/known.txt`](../../tools/difffuzz/known.txt), and the case to
`testdata/compat/known-differences.yaml`.

## Calibrate against a real GitLab (tier 2)

Tier 2 ([ADR-0008](../explanation/decisions/0008-oracle-strategy.md)) proves the tier-1
recordings equal what a real GitLab EE says. [`tools/oracle/tier2`](../../tools/oracle/tier2)
starts the pinned container (`gitlab/gitlab-ee@sha256:91c499dd…`, 19.7.0-ee; a minimal
single-node omnibus with Prometheus, the registry and KAS off), waits for `/-/readiness`
(10 minutes at most), creates a root token with `gitlab-rails runner` and a private project,
and sends each case to `POST /projects/:id/ci/lint`. Only Ruby's standard library, Docker
and a free port are needed.

```sh
tools/oracle/tier2 run                  # up, compare, calibrate, down; about 12 minutes
tools/oracle/tier2 up                   # or keep the container: up, compare [--filter SUBSTR] [--limit N], down
tools/oracle/tier2 calibrate            # the dry_run cases, on a container that is up: see below
ruby tools/oracle/test/tier2_test.rb    # the comparison's own tests: no Docker
```

CI runs it weekly and when the script changes: `.github/workflows/oracle-tier2.yml`. The run
fails on any unexplained difference; the annotations give the count and the first eight, the
full list is `differences.txt` in the `tier2-differences` artifact.

What is sent. A **lint-mode** case sends the entry file as `content` (the static check, as
tier 1 does). A **pipeline-mode** case sends the wrapper GitLab builds for a repository CI
file, `include: [{local: <entry>}]`, also static: tier 1 does not model the pipeline chain, so
`dry_run` would add errors it cannot match (a recorded crash is the exception: rule
`undefined-error-id`). A case with other files (or an `include`) is first
committed to the project's `main` branch, replacing the previous case's tree, because local
includes resolve against its head. `settings:` are applied with `PUT /application/settings`
for the case and restored. Compared: `valid`, `errors`, `warnings`, `merged_yaml`, `includes`
(`jobs` are not: the API returns 12 fields, tier 1 the build attributes). The tags of a recording
become what the API's JSON holds: a Symbol and a `!!binary` string are text there.

Explained differences are these named rules (`tools/oracle/lib/tier2.rb`); the report counts
the cases each applied to. Anything else is unexplained.

| Rule | What differs, and why it is not a harness bug |
|---|---|
| `yaml-syntax-other-version` | A YAML syntax error's text is libyaml's and Psych's: it is compared exactly, unless `up` read from the instance a Psych or libyaml version other than the recording's stamp. Then only one error at the recorded line and column is required, and the report names the versions |
| `warnings-cap` | The API returns the first 25 warnings; tier 1 records all |
| `pipeline-wrapper-include` | The wrapper's own `include` of the entry file is listed first by the static lint; pipeline creation hides it (`internal_include_prepended?`), tier 1 matches that |
| `include-type-file` | The API shows an include of type `project` as `file` |
| `include-instance-identity` | `blob`, `raw`, `context_project`, `context_sha` hold the instance URL, project path and commit, which are not tier 1's fixed ones; only their presence is compared |
| `rails-env-key-tag` | In some GitLab processes every key `production` of `merged_yaml` is written `!ruby/string:ActiveSupport::EnvironmentInquirer production`: the symbol `:production` was made from `Rails.env` and keeps its class ([cause](../explanation/research/yaml-and-interpolation.md#a10-a-tagged-key-in-merged_yaml)). It is decided when GitLab starts, so a run has it in all such cases or in none (seen in one run, on 2026-12-23). The tag is left out; the string is compared |
| `predefined-variables` | Tier 1 has no `CI_*` variables; a case with an `include` whose files mention `$CI_…` or `$GITLAB_…` may differ; a single-file case is compared with no tolerance |
| `skip-instance-includes` | `include:remote`, `component` and `project` need the network or another project: not compared |
| `skip-dry-run` | A `mode: dry_run` case: the CI Lint API does not say what a recording holds. `calibrate` compares it ([below](#calibrate-the-pipeline-creation-cases)) |
| `skip-case-environment` | `feature_flags:` and `variables:` in `case.yaml`, and `external.yaml`, are not applied to the instance: not compared |
| `undefined-error-id` | The recording is pipeline creation's catch-all error (`Undefined error (…)`), where the static lint answers HTTP 500. The case is sent with `dry_run`, which simulates pipeline creation; the id in the parentheses is a new one each time and is not compared |
| `skip-undefined-error` | Such a case that also needs what `skip-case-environment` names: not compared |
| `skip-invalid-utf8` | The JSON API carries UTF-8 only: not compared |

First run (2026-12-18, local container): 1,471 cases, 1,469 compared, 2 skipped, 10 cases
unexplained, all tier-1 harness findings. Fixed: `keywords/root-49284cab` (ChronicDuration now
runs in raising mode) and the `help_page_url` stand-in, which dropped the `.md` the real one keeps
(four `lsif` warning cases). Five `yaml/div-*` cases were the Ruby/Psych version difference
between the image (Ruby 3.3.14) and tier 1 (then 3.4.13 only); since
[ADR-0011](../explanation/decisions/0011-ruby-version-is-a-profile-setting.md) the default
recording is 3.3.14's and they agree with no rule (2026-12-18: 1,486 cases, 1,484 compared,
0 unexplained).

No licence is installed, as in tier 1, and a fresh instance has the same flag defaults, so
neither is a rule. A new class of difference gets a rule and a line here, with its reason, or
is fixed in the harness; never a silent tolerance. The tier-3 probe set (gitlab.com) is not
built: it waits for the first bump of the pinned version
([ADR-0008, amendment of 2026-12-23](../explanation/decisions/0008-oracle-strategy.md#amendment-2026-12-23-the-tier-3-probe-set-waits-for-the-first-bump-of-the-pin-accepted-owner)).
Its access is arranged and checked by hand: [Arrange tier-3 access](#arrange-tier-3-access-gitlabcom).

### Calibrate the pipeline creation cases

`mode: dry_run` recordings come from small stand-ins for GitLab's models, and a stand-in can be
wrong without failing. `tools/oracle/tier2 calibrate` asks a real GitLab the same questions:

```sh
tools/oracle/tier2 calibrate                          # every dry_run case; about a minute and a half
tools/oracle/tier2 calibrate --filter variables/      # some of them
tools/oracle/tier2 calibrate --cases DIR --out DIR    # cases of your own, recorded first
```

It needs `git`, and the container running; not `tier2 up`'s token or project, so it also works on
a container that other work uses (`--name`, default `gct-tier2`). It builds each case's
`context.json` as a project of its own in the private group `gctcal`: a Git history in which the
previous commit and the compared refs differ from the head by the paths the context names,
variables, protected refs, and a schedule, trigger, merge request or cluster. The merge requests
that `CI_OPEN_MERGE_REQUESTS` names are opened from the pipeline's branch, in the order of their
numbers, each to a target branch of its own (`calibration/open-<number>`), as GitLab refuses two open
ones with the same branches. The history is
restored from a bundle, as an import does, so no push event and no pipeline is made. Then it calls
`Ci::CreatePipelineService` with `dry_run`, an internal interface of GitLab (accepted in
[ADR-0008](../explanation/decisions/0008-oracle-strategy.md)), all in one `gitlab-rails runner`.

Compared, exactly and in order: the outcome, the messages, and each job's name, stage, `when`,
`allow_failure`, `failure_reason`, `needs` and `start_in`. A field that GitLab's job does not give is a
difference, shown as `(not given)`, even where the recording has `null`. The last lines are each difference (`different:`), each case
that could not be asked because of an error (`failed:`), each case left out (`not buildable:`, with
the reason) and the count. They are also in `calibration.txt` in the output directory. A difference
or a failure exits 1. There is no list of explained differences: a difference is a wrong stand-in
(`lib/dry_run.rb`), or a fact that the context does not say. One thing is not compared: the id in
GitLab's catch-all error, `Undefined error (<id>)`. It is the request's correlation id; the recorder
writes a fixed one, and the `gitlab-rails runner` process has none.

Nothing outside the group changes: the questions are asked in a read-only database session. What
belongs to the whole instance is given to the runner's own process only:

- **Instance variables** are rows in memory. Which of them a job sees, and their precedence, are
  GitLab's code; reading them from the database is not exercised.
- **Feature flags**: a case's `feature_flags`, and `certificate_based_clusters` for
  `kubernetes_active: true`, without which GitLab ignores every cluster.

What it cannot be asked, or answers differently for a reason that is not a stand-in:

- A case with `external.yaml` (the recorder fakes what is outside the repository), with `settings`,
  or whose files name the recorder's own project path or commit is listed as not buildable.
- Merged results pipelines and the environment scope of a group variable need a licence. The
  recorder refuses them, so no such case exists.
- `GITLAB_USER_EMAIL` is the address of the instance's `root`, which GitLab generates; the
  recorder's is `admin@example.com`.
- `TRIGGER_PAYLOAD`: that the trigger API adds it, and when, is read from GitLab's Ruby, not
  observed. `calibrate` gives the creation service the variable the recorder adds; it does not call
  the trigger service, which would start a pipeline.
- The user may set pipeline variables in each project, so GitLab's refusal of a user who may not is
  neither recorded nor compared.
- A case with group variables gets a subgroup, so that no other case sees them. There,
  `CI_PROJECT_ROOT_NAMESPACE` is not `CI_PROJECT_NAMESPACE`.

The group stays, and a second run reuses it: a changed case gets a new project, an unchanged one
keeps its own. Remove it when you are done, and after a change to
`tools/oracle/lib/tier2_dry_run_service.rb`, which builds it:

```sh
docker exec gct-tier2 gitlab-rails runner \
  'Groups::DestroyService.new(Group.find_by_full_path("gctcal"), User.find_by_username("root")).execute'
```

## Mine cases from GitLab's specs

`tools/oracle/mine` fills `testdata/compat/keywords/` from GitLab's own specs, so the
inputs are the ones GitLab's authors thought of. It runs the specs of
`spec/lib/gitlab/ci/config/entry/**` and `spec/lib/gitlab/ci/yaml_processor*` (MIT; never
anything under `doc/` or `ee/`, which it refuses) with a small RSpec stand-in
([`minispec.rb`](../../tools/oracle/lib/minispec.rb): groups, `let`, `where`/`with_them`
tables, shared examples; expectations are not evaluated), under the oracle's own boot,
with a recorder prepended to `Entry::Node`, `Simplifiable`, `YamlProcessor` and `Config`.
Every configuration a spec constructs becomes a candidate; an entry-level input (an
`image:` value) is wrapped into the smallest configuration that uses it; candidates are
de-duplicated by content, tagged with `features:` ids from the keywords they use, and
recorded through `oracle record`. A case that records a logical-validation error
(`logic.*`) is tagged with that id, and one using a keyword of slice 3 or later is tagged
with that keyword's own id (`keyword.release`, `keyword.trigger`, …): neither counts against the slice 2 keyword ids. Cases with `include:` are
skipped (the include forms have their own cases), and a small hand-written seed table
([`mining_seeds.rb`](../../tools/oracle/lib/mining_seeds.rb)) guarantees every core id
one valid and one invalid case; those cases say `source: corpus:tools/oracle/lib/mining_seeds.rb`.
The run fails when a core id lacks either.

```sh
GITLAB_DIR=$HOME/src/gitlab tools/oracle/mine            # ~15 s; updates testdata/compat/keywords/
mise run compat-matrix                                    # replay, regenerate the matrix
```

A run rewrites the cases it generates and deletes a case it did not generate only when
its `source:` line starts with `spec-mined:` or names the seed table, so hand-written cases
stay.

The miner chooses a case's file name and `features:` ids only when it creates the case.
Afterwards it finds the case by the content hash that ends the file name, and keeps the
name, the `features:` line and the recordings; it rewrites the description, the `source:`
line and the input. So the `features:` line of a mined case is yours to correct (add the id
the replay asks for, such as `expr`), and a change to the miner's own tagging rules, or a
logical error that appears at a new pin, does not re-tag the cases that exist. The prefix of
the name says what the miner thought first: many cases are called `keyword-other-*`, after an
id that has since been split per keyword.

At the pin, `mine --no-record` therefore changes nothing. The weekly
`.github/workflows/oracle-recheck.yml` checks that, because it needs GitLab's specs; the
part that does not (the seed cases, the content hash in the names) is in
`tools/oracle/test/minispec_test.rb`, which `oracle-test` runs on pull requests.

At a new pin, `mine` runs against the new checkout and re-records everything; review the
diff like any re-record. Spec files that move or vanish are reported, never fatal. A
case the oracle cannot record is dropped and listed on stderr with the reason.

## 4. What the oracle runs, and what it does not

GitLab is loaded the way its own `spec/fast_spec_helper.rb` loads it: ActiveSupport and
ActiveModel, the in-tree gems, then `spec/rails_autoload.rb`, which sets up Zeitwerk over
`lib/` and `ee/lib/` with GitLab's inflections and `config/initializers/0_inject_enterprise_edition_module.rb`.
EE modules are therefore prepended as on a real EE instance. Every file under
`lib/gitlab/ci/` and `lib/gitlab/config/` runs as shipped, and so do the EE overrides
(`ConfigEE`, the EE `YamlProcessor` and `Result`, the policy contexts). The one exception
is the wait between two attempts at a remote file, in the table below.
One addition to `fast_spec_helper`: `active_support/ordered_hash` is required, because a
production server eager-loads it and it registers a global YAML `!!omap` handler that
changes what the loader returns for `!!omap` (`Invalid YAML syntax`, as GitLab's own
`spec/lib/gitlab/config/loader/yaml_spec.rb` reproduces).

### Initializers

The bootstrap runs GitLab's own `config/initializers` file where one changes what the CI
configuration code answers:

- **`regexp.rb`** sets `Regexp.timeout` to 40 seconds. No regular expression of a
  configuration reaches it: `coverage`, `only`/`except`, `rules:if` patterns and input
  `regex` are RE2 (`Gitlab::UntrustedRegexp`), and `rules:changes:regexp` and
  `rules:exists:regexp` carry their own limits (0.05 s a path, 2 s in all). What it bounds
  is GitLab's own Ruby expressions run over the configuration's text. One that times out
  raises `Regexp::TimeoutError`, as in GitLab, instead of hanging the recording. The tool
  has no such limit
  ([known differences](../reference/gitlab-compatibility.md#known-differences-by-design)).

- **`initializers_before_autoloader/oj.rb`** puts Oj in rails mode, and
  **`active_support_json.rb`** makes `to_json` use it. The CI configuration code reaches Oj
  in three places. The JSON-schema validator (`image:` and `services:` executor options,
  `run:`, `environment:kubernetes`) and the parsing of non-string `spec:inputs` values go
  through `Gitlab::Json`, which passes the mode on every call, so the default changes
  nothing there. The include Matcher prints an entry
  with no known subkey with `location.to_json`, which is Oj only through the second
  initializer; without it the JSON gem answers, and writes some floats otherwise (`1e+16`
  for `10000000000000000.0`, recorded in `include/invalid-entry-unknown-subkey-floats`).

- **`uri.rb`** makes `URI.parse` refuse more than 15,000 characters. The checks of an
  `include:remote` URL (`Gitlab::UrlSanitizer`, on Addressable) never call it, but the
  HTTP client does: HTTParty parses the URL before it connects. The `URI::InvalidURIError`
  is no HTTP error, so nothing in `File::Remote` or `YamlProcessor` rescues it, and pipeline
  creation answers its catch-all `Undefined error (…)`, recorded in
  `include-forms/remote-url-too-long`. The CI Lint has no result there (it answers HTTP 500,
  observed on tier 2 on 2026-12-22 for every case of this kind), so such a case
  cannot be recorded in `lint` mode. Any other URL that `URI.parse` refuses ends the same way
  (a space, a character outside ASCII, a stray `%`: `include-forms/remote-url-*`), unless
  Addressable refuses it first (a port that is not a number, a space in the host): that is the
  ordinary error `does not have a valid address!`. So does `https:x.yml`, which has no path to
  request: HTTParty raises an `ArgumentError`.

### Stand-ins

Only infrastructure is replaced ([`lib/stubs.rb`](../../tools/oracle/lib/stubs.rb),
[`lib/shims/grpc.rb`](../../tools/oracle/lib/shims/grpc.rb),
[`lib/fake_project.rb`](../../tools/oracle/lib/fake_project.rb)). Where a stand-in
carries data, the data is read from the pinned checkout, not copied by hand.

| Replaced | Why | Behaviour in the oracle |
|---|---|---|
| `Gitlab::CurrentSettings` | Needs the `application_settings` table | Column defaults from `db/structure.sql` overlaid by `ApplicationSettingImplementation.defaults`, then `case.yaml` `settings`. A setting with no known default raises |
| `Feature` | Needs Flipper and the database | `default_enabled` from `config/feature_flags` and `ee/config/feature_flags`, then `case.yaml` `feature_flags`; one value per flag, actors ignored. An undefined flag raises |
| `Gitlab::AppLogger`, `Gitlab::AppJsonLogger` | Write log files | No-ops; `Labkit::Fields::CLASS_NAME`, read while a log line is built, is defined |
| `Gitlab::Metrics` | Needs `gitlab-labkit` and Prometheus | No-ops, except `System.monotonic_time` (the include deadline and pipeline logger) |
| `sleep` in `External::File::Remote` | GitLab waits 1 and 2 seconds between its three attempts at a remote file: ten refused URLs are 30 seconds for each Ruby | No wait: `System.monotonic_time` moves by the same seconds, so the include deadline passes where it does on a server. The only method of a CI configuration class that is replaced |
| `Gitlab::ErrorTracking` | Sentry | Records the exception. The case then fails to record, unless GitLab surfaced the exception's message as an error of the result: `Config#expand_config` tracks a `DataTooLargeError` (`The provided YAML is too big`, `The parsed YAML is too big`) and raises it again as a `ConfigError`, which `YamlProcessor` returns as the user-visible error |
| `Gitlab::Routing.url_helpers` | Rails routes | `project_blob_url` and `project_raw_url` for an instance at `http://localhost` (`config/gitlab.yml.example`) |
| `Ci::Build.failure_reasons` | ActiveRecord enum | `Enums::Ci::CommitStatus.failure_reasons`, the file the model's enum is built from |
| `Ci::PipelineMetadata` enums and `NAME_MAX_LENGTH`, `Ci::JobArtifact`, `Ci::BuildNeed`, `Project` constants | ActiveRecord models | The literals, read from the model files |
| `Security::…::ObserveHistogramsService`, two policy services' `PIPELINE_SOURCE` | `ee/app/services`, not autoloaded outside Rails | `measure` yields; the constants are read from the service files |
| `GRPC` (`require 'grpc'`) | The Gitaly client | Error classes only; never raised |
| `Gitlab::HTTP` | The `gitlab-http` gem (HTTParty, the network) | `get` answers the response `external.yaml` declares for the URL, as an `HTTParty::Response` would (`code`, `body`, `nil?` true for an empty body); HTTParty's own `TextEncoder` labels the body with the charset of the declared `content_type`, binary without one. First the real HTTParty and the gem's own `UrlBlocker` read the URL, up to the DNS lookup: a URL that does not parse, a scheme other than `http` and `https`, an invalid port or host name and a cloud metadata address fail as in GitLab, with no declaration. Not modelled, so refused: an undeclared URL, a redirect, a body over `max_bytes`. What `UrlBlocker` decides from the DNS answer on is not run: a declared URL stands for a host that resolves to a public address |
| `Project.where_full_path_in`, `Project.find_by_full_path` | The routes table | The case's own project and those `external.yaml` declares, matched case-insensitively |
| `Ability.allowed?` | DeclarativePolicy over memberships and visibility | `:download_code` on a fake project only: its `download_code` (true unless declared). Any other ability raises |
| `Gitlab.config.gitlab.server_fqdn` | `config/gitlab.yml` | `localhost`, the host of the instance url |
| `Ci::Components::FetchService`, `ServiceResponse` | `app/services`, not autoloaded outside Rails | GitLab's own files, loaded from the checkout; so are `Ci::Catalog::ComponentsProject` (its `ComponentData`), `Packages::SemVer` and `Gitlab::LoopHelpers` (in-tree `gitlab-platform-core`) |
| `Ci::Catalog::BundledResource` | ActiveRecord (`catalog_bundled_resources`) | No row: `by_natural_key` finds nothing, `find_bundled_version` returns nil |
| `Rack::Utils` | Loaded by Rails | `require 'rack/utils'` (`integrity:` compares with `secure_compare`) |
| `FastGettext`'s translations | `locale/`, not in the checkout | The gem GitLab runs with (`gettext_i18n_rails`), its I18n backend included, over a repository that finds nothing: GitLab ships no translation for English. The backend marks a validation message as UTF-8, whatever it holds, which decides how a non-ASCII `!!binary` string in one is lowercased and where GitLab crashes on it |
| `Gitlab.com?` | Reads `Gitlab.config` (`config/gitlab.yml`) | `false`, a self-managed instance: `Gitlab::Saas.enabled?` and `feature_available?` (reached by `identity:`) are then GitLab's own |
| `Rails.application.routes.url_helpers.help_page_url` | Rails routes | `http://localhost/help/<path>` as the caller wrote it (`.md` kept), plus `#anchor` (the `lsif` deprecation warning). `config/routes` is not in the sparse checkout; the shape was calibrated against a real instance by tier 2 |
| `::Commit.reference_valid?` | ActiveRecord model | A match against `Gitlab::Git::Commit::SHA_PATTERN`, as the model does (`release: ref:`) |
| `Ci::Pipeline` | ActiveRecord | Holds project, sha, ref, source; `variables_builder.config_variables` returns the case's `variables`. `changed_paths` is the model's own for a push pipeline (`Gitlab::Git::Push`, run as shipped): with `changes` declared, the pipeline in pipeline mode updates `main` from `fedcba98…`, so the push's changed paths are read; otherwise, and always in lint mode, the branch is new and there are none (`nil`). `modified_paths_since` (`rules:changes:compare_to`) is the model's own over the merge base and the diff the case declares in `compare_to` |
| `project` | ActiveRecord | Fixed path `gitlab-ci-tool/compat`, id 1, default branch `main`; no Auto DevOps override (the instance setting decides); no licence (every licensed EE feature off); `ci_skip_branch_pipelines_for_mrs?` false (column default). The other projects of `external.yaml` get ids 2, 3, … in order. No project is a CI/CD Catalog resource or has a release |
| `project.repository` | Gitaly | The case's files at the fixed commit `0123456789abcdef0123456789abcdef01234567` (another project's: its declared commits): `blobs_at`, `blob_at`, `tree`, `ls_files`, `root_ref_sha`, `search_files_by_wildcard_path`; blobs cut at 10 MiB like `Repository#blobs_at`. `commit(ref)` runs GitLab's `Gitlab::Git::Commit.valid?`, then resolves a declared ref name, `HEAD` or a declared full SHA; ancestry, reflog, `refs/…` and abbreviated SHAs of a declared commit raise; any other name is not found. `find_changed_paths` returns the declared `changes`. A `compare_to` ref is an ancestor of the fixed commit, so it is its own `merge_base`; `diff_stats` returns its declared paths, and none for the fixed commit itself (`compare_to: main`); any other pair raises |
| `Ci::PipelineVariableItem` | A virtual model needing GlobalID and plan limits | An empty class: `Variables::Collection::Item.fabricate` only tests a variable against it. `Ci::HasVariable`, tested beside it, is GitLab's own file |

The repository stand-in is the lowest level that keeps GitLab's include path real:
`External::File::Local#fetch_local_content` calls `project.repository.blobs_at` inside its
own `BatchLoader` batch, so the Mapper, Verifier, `File::Local`, its errors and its
metadata all run unchanged. `Gitlab::Git::Blob` is not used: it needs the
`charlock_holmes` native gem, so the stand-in returns plain blobs with the attributes
include code reads.

Two parts of the repository stand-in decide results, so they follow production closely:

- **Wildcard includes.** `search_files_by_wildcard_path` is `Repository`'s own code (the
  glob turned into an RE2 pattern with `RE2::Regexp.escape`); Gitaly's
  `SearchFilesByName` is replaced by matching that pattern, with the `re2` gem, against
  every path of the case, sorted by bytes as `git ls-tree -r` lists them.
- **Blob data.** `ci_max_total_yaml_size_bytes` is checked against
  `ObjectSpace.memsize_of(file.content.to_s)`, the size of the Ruby string object, not
  of the file. The stand-in builds that string the way production does (Gitaly chunks
  joined, forced to UTF-8, then `::Blob#data`'s `encode`), so the measure is
  production's on the pinned Ruby: 40, 80, 160, 320 or 640 bytes for a file of up to
  614 bytes (the string's slot), and 40 for any larger file (the string shares its
  buffer). The total is kept per level of nesting (`Context#mutate` starts each nested
  context at 0), not over the whole include tree.

### Where a recording can differ from a real GitLab 19.7.0-ee

- **Predefined variables.** A real pipeline sees `CI_PROJECT_PATH`, `CI_COMMIT_REF_NAME`
  and the rest; the oracle sees only the case's `variables`. A case that expands a
  predefined variable in an include path must declare it. Mode `dry_run` has GitLab's own
  predefined variables, of an instance at `http://localhost` with no Pages.
- **Licence and policies.** The instance is EE with no licence and no security
  policies, so licensed EE keywords and policy-injected jobs behave as on the Free tier.
- **Feature flags** are `default_enabled`, as on a fresh self-managed instance; gitlab.com
  enables some earlier. The flags a case read, with their values, are in its `stamp`.
- **Encoding.** Gitaly blobs normally go through `Gitlab::EncodingHelper#encode!`
  (charlock_holmes detection); the oracle passes the bytes as UTF-8. Cases with invalid
  UTF-8 are not faithful: do not record one. The tool reports such a file as not checked
  (`YAML010`). A remote body is the exception: GitLab converts nothing, and the oracle neither.
- **Instance identity.** `blob` and `raw` URLs, `context_project` and `context_sha` in
  `includes` use the fixed values above, not a real instance's.
- **Lint mode** is the static CI Lint (REST API, web page). The GraphQL `ciLint` mutation
  validates through pipeline creation instead (`Gitlab::Ci::Lint#validate`), which is not
  modelled.
- **Gitaly limits.** Gitaly refuses a wildcard pattern longer than 1000 characters
  (after RE2 escaping); the stand-in does not.
- **External includes** answer from `external.yaml`, not from a real server or project.
  Not recordable: component versions of a CI/CD Catalog resource (`~latest`, partial and
  catalog versions: their resolution is the catalog models' queries), GitLab-maintained
  bundled components, a component the user may not read (the service then asks the user
  `external?`, and the oracle has no user), `cache:` on a remote include (`Rails.cache`),
  `rules:changes:compare_to` with a valid ref, and a remote server that redirects.
- **Pipeline creation's catch-all.** An exception GitLab's own code lets escape
  `YamlProcessor` becomes, in pipeline mode, the error `Undefined error (<correlation id>)`
  of `Chain::Config::Process`, with a fixed id of zeros. The exceptions treated this way
  are listed in `ESCAPING_ERRORS` (`tools/oracle/lib/runner.rb`), such as the template
  finder's `PathTraversalAttackError` and the `Encoding::CompatibilityError` of a message that
  joins a non-ASCII `!!binary` string and other non-ASCII text, or the `ArgumentError` of
  lowercasing one that is not valid UTF-8; any other exception fails the case. A `TypeError`, a
  `NoMethodError` or a `JSON::GeneratorError` may also be a gap of the oracle, so each is
  accepted only when the first GitLab file of its backtrace is one where GitLab itself is known
  to raise it: the `release` entry and the ref validator it calls, GitLab's JSON encoder,
  for an `invalid byte sequence` alone `config/loader/multi_doc_yaml.rb` (a remote file its charset makes invalid), for a `NoMethodError` alone the logical checks of `yaml_processor.rb` (a `trigger:include`
  `job` that is not a string), for a call of `size` alone `base_input.rb` (the `options` of an
  input), or, for a call of `each` alone, `build/rules/rule.rb` (a null rule of `include:rules`). The `ArgumentError` of a null byte in an include location is accepted from
  `external/file/base.rb` in the same way. One error is accepted after `Config::Process`, in mode `dry_run`
  (`SEED_CRASH`): the `ArgumentError` of a null byte in the name of an environment, from
  `app/models/concerns/has_environment_scope.rb`. Nothing rescues it, so the recording has the outcome
  `crash` and the error, and `tier2 calibrate` accepts the same error from the creation service. In mode `lint` the CI Lint API answers HTTP 500
  instead, so there is nothing to record and the case fails.
  `tools/oracle/test/runner_test.rb` checks that the same error from another file fails the case.
- **Not reachable** without the network or the database: `include:template` content
  beyond what the checkout holds, `rules:exists` against a real tree. Those are
  tier-2 (Docker) material ([ADR-0008](../explanation/decisions/0008-oracle-strategy.md)).

### Result fields

Every field of the [oracle result](../reference/fixture-format.md#oracle-result) is
produced. Details the format page leaves open:

- `merged` and `includes` are `null` whenever `Gitlab::Ci::Config` raised (a YAML error,
  an include error, an `extends` or `!reference` error), because GitLab has no config
  object then. Validation errors leave both present.
- `stages` and `jobs` are `null` unless the result is valid (`Result#assign_valid_attributes`).
- `warnings` is `YamlProcessor::Result#warnings`, uncapped.
- `yaml_error` is set for a `Psych::SyntaxError` behind the first error, in the entry file
  or an included one; `line` and `column` are Psych's (1-based, relative to the YAML
  document GitLab parsed). Other Psych failures (unknown alias, disallowed class) are
  ordinary errors with `yaml_error: null`.
- Hash keys become strings everywhere, as in `merged_yaml`; a key's original type (a YAML
  1.1 boolean, an integer, a Symbol) is not kept. Symbol *values* are tagged, including
  `includes[].type` (`{"$sym": "local"}`) and `jobs[].scheduling_type`.
- Ruby object addresses in strings are normalised to `0xXXXXXXXX`
  ([fixture format](../reference/fixture-format.md#oracle-result)).
- `merged` has no depth limit of its own: a config as deep as `max_yaml_depth` allows is
  recorded (the JSON gem's default nesting cap of 100 is lifted). Psych itself overflows
  the stack before about 1500 levels, so deeper configs cannot be recorded.
- `stamp.feature_flags` and `stamp.settings` list the flags and settings the case actually
  read, sorted by name, not every flag of the instance.

## Arrange tier-3 access (gitlab.com)

Tier 3 is the gitlab.com probe of [ADR-0008](../explanation/decisions/0008-oracle-strategy.md).
Nothing needs it before the first bump of the pinned version, when the probe set is built; until
then the workflow below only proves that the access works. Only the repository owner can do this:

1. On gitlab.com, create a private, empty project to use as a scratch project.
2. In that project, create a project access token with the `api` scope and the Developer
   role, with a short expiry.
3. In this repository's GitHub settings, create the environment `gitlab`, restricted to the
   `main` branch so that a pull request cannot read it. Add to it the secret
   `GITLAB_COM_TOKEN` (the token) and the variable `GITLAB_COM_PROJECT` (the project's
   numeric id, which is not a secret).
4. Run the `oracle-tier3` workflow by hand (Actions, "Run workflow"). It prints the
   gitlab.com version and lints a one-job configuration in the scratch project; it passes
   when the access works.

The token goes in the secrets only: never in the repository, an issue or a chat. When it
expires, create a new one and replace the secret.
