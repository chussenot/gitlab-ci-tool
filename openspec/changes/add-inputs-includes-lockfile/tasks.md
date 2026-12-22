# Tasks

Each numbered group is one bead, a child of the Slice 4 epic (`gct-f1m`); the bead id is in
the heading. Groups are in dependency order. `tasks.md` is right about scope, beads about
status ([agent-workflow.md](../../../docs/explanation/agent-workflow.md)). "Cases pass" means
against tier-1 recordings at 19.7.0-ee. Every ported Ruby file gets an `// Upstream:` header
and a line in `docs/upstream-map.yaml`; nothing from `doc/` or `ee/` is copied.

## 1. Specify the slice (gct-vsa)

- [x] 1.1 Write proposal, design and the ten capability deltas of this change from the Ruby at the pin and the research notes; verify `openspec validate add-inputs-includes-lockfile --strict` passes
- [x] 1.2 Specify the lockfile field by field and draft ADR-0014 as `proposed` (index and nav); verify every field of the ADR's table is in the `lockfile` spec
- [x] 1.3 Map every task group to a bead of `gct-f1m`; verify no group lacks a bead id

## 2. Decide how component versions are resolved (gct-3i4)

- [x] 2.1 Record what the code at the pin does for each address form (full version, partial version, `~latest`, tag, branch, SHA, non-catalog project) with oracle evidence, and the owner's decision, as an ADR or an amendment to ADR-0005; verify the `component` lock entry fields of the `lockfile` spec hold the decided resolution
- [x] 2.2 Close the component questions of research/includes.md §11; verify design D12's open question is answered

## 3. Record fixtures for interpolation and the remaining include forms (gct-x6m)

- [ ] 3.1 Add valid and invalid cases for every scenario of the `interpolation` and `include-inputs` specs, under the fixture ids they name; verify each `header.*`, `inputs.*`, `interp.*` and `spec.include` feature id has both
  - Open: each feature id has valid and invalid cases, but under other names than the spec's fixture ids, and no recorded case has more than 10 000 blocks, a null option, a component key not listed or an input rule whose `if` selects the default.
- [ ] 3.2 Add cases for every scenario of `include-rules`, `external-includes` and the wildcard requirement of `local-includes`, external-include cases carrying their lockfile and store objects in the txtar and the oracle stubbing its sources from them; verify each `include.*` feature id has valid and invalid cases
  - Open: each feature id has valid and invalid cases, and those that make a request carry their lockfile, but no recorded case has an `exists` glob with braces, a remote URL with a query string, a remote or component file with `include:` or `spec:include`, or a template with a local include.

## 4. Port Ruby to_s / inspect (gct-jjk)

- [x] 4.1 Port `to_s` and `inspect` for the values interpolation renders (nil, booleans, Integer, Float, String, Symbol, Array, Hash, `!reference`) at Ruby 3.3 and 3.4 into `rubycompat/inspect`; verify a table test recorded from Ruby 3.4.13 and 3.3.14 through the oracle

## 5. Implement interp (gct-wp4)

- [x] 5.1 Port header detection and the `Header::Root`/`Spec`/`Inputs`/`Input`/`Component` entries, and remove the slice-1 header `TOOL`; verify the header scenarios of the `interpolation` spec
- [ ] 5.2 Port `Ci::Inputs` (builder, the four input types, coercion, options, regex, rules through `internal/expr`) and `Interpolation::Inputs`; verify the input scenarios, flags off at their defaults and `TOOL` when turned on
  - Open: an input rule's `if` is checked but never evaluated (`internal/interp/inputs.go`, `matchingRule`): the rule is skipped with no `TOOL`, so the scenario "First matching rule" gives `small`, not `large`.
- [x] 5.3 Port `Template`, `Config`, `Block`, `Access`, `Context`, `FunctionsStack` and the five functions with their limits, rendering through `rubycompat/inspect` at the profile's Ruby; verify the block, access, function and limit scenarios byte-exact
- [x] 5.4 Register the `INP` codes, select and join errors as the interpolator does, and give values `interpolate` and `input-default` derivations; verify `Derivation().Check()` on every value and the `explain-interpolated` golden

## 6. Implement include:inputs and spec:include (gct-5ij)

- [x] 6.1 Pass `include:inputs` to each file's interpolation, record them on the edge, and carry context inputs on the pipeline-mode wrapper include; verify the `include-inputs` scenarios on inputs and the `includes-inputs-json` golden
- [x] 6.2 Port `External::Header::Processor`, its mapper and matcher, the inputs-only file check and the duplicate check, in the declaring file's context; verify the `spec:include` scenarios and that header files count toward `ci_max_includes`

## 7. Implement expr and vars far enough for include:rules (gct-nxr)

- [x] 7.1 Port the expression lexer, parser and evaluator with Ruby truthiness and RE2 regexp literals into `internal/expr` (L1, in `internal/archtest`), `TOOL` for every construct not ported; verify the expression cases used by include and input rules
- [x] 7.2 Port `ExpandVariables.expand`/`expand_existing` and the variable collection the include context needs into `internal/vars`, with masking; verify the expansion table of research/rules-expressions-variables.md §4.1 and the masked-variable scenario

## 8. Implement include:rules, variables in locations and the context file (gct-jde)

- [x] 8.1 Read `--context` as the `evaluation-context` spec says into `internal/evalctx`, and report unset variables in one `info` diagnostic; verify the context goldens and that the engine reads no environment
- [x] 8.2 Port `Entry::Include::Rules`, the mapper's filter and `if`, `exists` (with `rubycompat/fnmatch` from group 9) and `changes` clauses for include context into `internal/rules`; record skipped edges with their rule; verify the `include-rules` scenarios and the `includes-skipped-by-rule` golden
- [x] 8.3 Expand variables in the normaliser and the variables expander as GitLab does, record raw and expanded locations on the edge, and remove the slice-1 `TOOL`s for rules and variables; verify the variable scenarios, the hash-form wildcard quirk among them

## 9. Port File.fnmatch and check include wildcards (gct-80f)

- [x] 9.1 Port `File.fnmatch` with `FNM_PATHNAME | FNM_DOTMATCH | FNM_EXTGLOB` into `rubycompat/fnmatch` for `rules:exists` and `rules:changes` (design D7); verify a table test recorded from Ruby
- [x] 9.2 Check the slice-1 wildcard expansion against the wildcard requirement of the `local-includes` spec, and extend it to locked `project-tree` entries; verify the `include.local.wildcard` cases still pass

## 10. Implement include:template from a vendored bundle (gct-fyu)

- [x] 10.1 Vendor `lib/gitlab/ci/templates/` at the pin as an embedded `templates` source with its upstream path and commit, and port `GlobalTemplateFinder#find` (categories, `SAST`, exclusions, traversal), EE differences from recordings; verify the `include.template` cases offline and a test that the bundle's commit equals the pin
- [x] 10.2 Give templates the reset nested context and their `includes` metadata; verify the 17 corpus templates that include templates pass at O3

## 11. Implement the lockfile, external sources and the lock command (gct-b79)

- [x] 11.1 Implement the lockfile reader and writer and the content store exactly as the `lockfile` spec lists the fields (after the owner accepts ADR-0014), and the `lock` source with digest verification; verify the canonical-form, version and mismatch scenarios
- [x] 11.2 Implement `check`'s handling of missing, failed, stale and unused entries and `--locked`; verify the `check-lock-stale` golden and that no failure ever makes a network call (failing transport)
  - Done in gct-b79: stale, unused and `--locked`, the `check-lock-stale` golden and the failing-transport test (`internal/cli/lock_test.go`); `lock.Reader` returns missing and failed entries, which reach `check` when gct-t5o routes the include stage through it.
  - Done in gct-t5o: the include stage reads `lock.Reader`; missing and altered entries are the `check-remote-not-locked` and `check-lock-digest-mismatch` goldens (`internal/cli/testdata/lockfiles/`), failed entries GitLab's messages.
- [x] 11.3 Implement the `http`, `gitlab` and `gitrepo` sources and the `lock` command with `--allow-network`, `--offline`, `--allow-private-network` and `--token-env`; verify the `lock-*` goldens, determinism apart from timestamps, and a `/security-review` of the `http` source with its findings closed
  - Done in gct-b79: the `http` and `gitlab` sources (`internal/source/online`, httptest only), `lock` with every flag, determinism, and a review of the `http` source (findings closed: `server_fqdn` validated before the token is sent; redirects to another host refused). Open: the `gitrepo` source, and the `lock-*` goldens of remote, project and component includes, which need gct-t5o's include wiring.
  - Done in gct-t5o: the `lock-remote`, `lock-remote-404`, `lock-project-file`, `lock-project-ref-not-found`, `lock-component`, `lock-project-tree` and `lock-network-disabled` goldens (`internal/cli/lock_golden_test.go`, answered in memory); 100.64.0.0/10 is not a public address. The `gitrepo` source landed with 13.2 (gct-khl).
  - Done in gct-f1m.4: components bundled with the instance (goldens `lock-component-bundled`, `lock-component-bundle-unknown`; fakes only, no live probe) and `lock --format json` (golden `lock-json`).

## 12. Implement project, remote, component and artifact includes (gct-t5o)

- [x] 12.1 Port `File::Project`, `File::Remote` (integrity on locked bytes, `cache` as `info`) and the matcher and location expander for them, with nested contexts and metadata; verify the `include.project` and `include.remote` cases offline from a lockfile
- [x] 12.2 Port `File::Component` and the address checks per the decision of group 2, reading the resolution from the lock, and `File::Artifact`'s root-pipeline error; verify the `include.component` and `include.artifact` cases, and that a request without a lock entry is incomplete with a `SRC` diagnostic, never a fetch

## 13. Implement diff (gct-khl)

- [x] 13.1 Implement `diff A B` over two composed trees with provenance per change, in text and JSON, and its exit rule; verify the `diff-*` goldens for added, removed and changed jobs
- [x] 13.2 Implement `diff --rev A..B` through the `gitrepo` source, each side with its own lockfile; verify the `diff-rev-ignores-worktree` golden
  - Done in gct-khl: the `gitrepo` source (`internal/source/gitrepo`, `git rev-parse`, `ls-tree`, `cat-file`), which 11.3 left open; each side's lockfile and the store objects it names are read from the commit.

## 14. Document the slice (gct-52q)

- [x] 14.1 With the docs-curator agent: the lockfile reference, a how-to for offline CI with a committed lockfile, `lock`, `diff` and `--context` in the CLI reference, the new codes, and the regenerated matrix; verify `mise run check-docs` and `mise run docs-build` pass

## Workflow follow-up

- Close the exit gate `gct-jnj` once its criteria are observed on main.
- Archive `add-entry-validation` and `add-remaining-keywords-normalize` before this change.
