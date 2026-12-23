# Tasks

Bead: gct-crr. Each item names the command that showed the behaviour, run with the binary
built from 20bef1e; `check 'YAML'` stands for `dist/gitlab-ci-tool check FILE` on a file
holding that YAML.

## 1. Output (entry-stage, cli)

- [x] 1.1 `jobs` key: `check --format gitlab 'build: {script: [make]}'` prints a `jobs` list and no `not_checked`, exit 0
- [x] 1.2 `dump --stage normalized 'a: {script: x}'` prints the normalised jobs, exit 0
- [x] 1.3 What is still not checked: `check 'a: {script: [echo], secrets: {S: {gitlab_secrets_manager: {name: n}}}}'`, exit 2
- [x] 1.4 Expressions: `check` with a rule `{if: '$X =~ /\C/'}`, exit 2 and `TOOL001`; with `{if: '$X =='}`, exit 1 and `rule if invalid expression syntax`
- [x] 1.5 Regexps: `check` and `check --format gitlab` with a rule `{changes: {regexp: x}}`, exit 2, `not_checked` and no `jobs` key
- [x] 1.6 `release: x`: `check --format gitlab` alone, exit 2 and `errors: []`; with another job `when: bogus`, exit 1, that error, `jobs: []` and `not_checked`
- [x] 1.7 `release:assets` is checked: `check 'a: {script: x, release: {tag_name: v, description: d, assets: {links: {name: n, url: u}}}}'`, exit 1
- [x] 1.8 Unlocked include: `check` and `check --format gitlab` on `include: [{remote: "https://example.com/x.yml"}]`, exit 2, the errors after it uncertain

## 2. Entries (entry-job, entry-framework, entry-assets, default-inheritance, entry-trigger, entry-job-options)

- [x] 2.1 Trigger: `check 'a: {trigger: {project: g/p, foo: 1}}'`, exit 1, `config contains unknown keys: foo`
- [x] 2.2 Need's `parallel`: `check` with `needs: [{job: a, parallel: 2}]`, exit 1, `needs config cannot use "parallel: <number>".`
- [x] 2.3 `only:variables`: `check` with `only: {variables: ['$X ==']}`, exit 1, `only variables invalid expression syntax`
- [x] 2.4 Rule clauses: `check` with `changes: {regexp: x}` and with `exists: {regexp: x}`, exit 2; `dump --stage composed 'a: {script: x, rules: null}'` prints no `only`
- [x] 2.5 Certainty: `check 'a: {script: [echo], release: x, stage: 1}'`, exit 1, the stage error certain; `check` with `release: {tag_name: v, description: d, released_at: 1, assets: {foo: 1}}`, exit 2, the `assets` errors uncertain
- [x] 2.6 Schemas: `check` with `image: {name: i, docker: {foo: 1}}` and with `environment: {name: e, kubernetes: {agent: a:b, dashboard: {foo: 1}}}`, exit 1, no `TOOL`
- [x] 2.7 Defaults: `check` with `default: {hooks: {foo: 1}, id_tokens: {T: {}}}`, exit 1, no `TOOL`
- [x] 2.8 `trigger:include` rules: `check` with a rule `{if: '$X =='}`, exit 1
- [x] 2.9 Job inputs: `check` with `inputs: {n: {type: number, default: 1}}`, exit 0; with `{env: {description: d}}`, exit 1; with 51 inputs and with 51 options, exit 1

## 3. Logical validation

- [x] 3.1 `check` on `a` with `parallel: 2` and `b` with `dependencies: [a, ghost]`: `undefined dependency: ghost` is certain, exit 1
- [x] 3.2 `check` with `rules: [{if: '$X =~ /\C/', needs: [unknown_job]}]`: the need error is uncertain, exit 2

## 4. Composition (yaml-loading, interpolation, include-rules, local-includes, edge-stages, provenance, diagnostics)

- [x] 4.1 Headers: `dump --stage merged` on a file with `spec: {inputs: {x: {default: a}}}` interpolates; `dump --stage loaded` on `spec:\n  inputs:\n---\n` prints the `spec` key as content; fixture `header/three-documents` keeps the last document
- [x] 4.2 `check` on `x: {<<: !reference [.a], script: x}`, exit 3; `testdata/compat/known-differences.yaml` is empty
- [x] 4.3 `compare_to`: `check` without a context, exit 2, "neither kept nor dropped"; `includes --context internal/cli/testdata/fixtures/context-simulate/compare-to.json`, which gives `diffs`, keeps or skips the include, exit 0
- [x] 4.4 Default stages: `dump --stage composed 'a: {script: x}'` prints the five stages
- [x] 4.5 Operations: `dump --provenance --format json` at `merged`, `composed` and `normalized`, and `trace --job` for `inherit-variables`, print the seventeen listed; `prov.PolicyInject` has no caller outside tests
- [x] 4.6 Mnemonics: `docs/reference/diagnostics.md`, generated from the code; document kinds: `internal/source/document.go`

## 5. Parity (entry-parity, compat-comparison)

- [x] 5.1 `dist/compat-results.json`, written by the compat run: the statuses are `pass` and `not-implemented` only, and `not_compared` is on five `not-implemented` cases (`entry.regexp`), on no passing one; `composed` is compared by `internal/compat/compare.go`
