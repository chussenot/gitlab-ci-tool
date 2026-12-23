# Tasks

Each numbered group is one bead, a child of the Slice 5 epic (`gct-b43`); the bead id is in
the heading. Groups are in dependency order. `tasks.md` is right about scope, beads about
status ([agent-workflow.md](../../../docs/explanation/agent-workflow.md)). Every ported Ruby
file gets an `// Upstream:` header and a line in `docs/upstream-map.yaml`; nothing from `doc/`
or `ee/` is copied. ADR-0015 was accepted on 2026-12-22: the groups that write
`Decision` fields (5, 6, 7) use the types of `internal/prov/decision.go`.

## 1. Specify the slice (gct-4na)

- [x] 1.1 Write proposal, design and the capability deltas of this change from the Ruby at the pin and the research notes; verify `openspec validate add-pipeline-simulation --strict` passes
- [x] 1.2 Specify the context file field by field; verify every field of design D2's example has a requirement in `evaluation-context`
- [x] 1.3 Draft ADR-0015 as `proposed`, in the index and the navigation; verify `mise run check-docs`
- [x] 1.4 Map every task group to a bead of `gct-b43`; verify no group lacks a bead id
- [x] 1.5 Apply ADR-0015 as accepted (three-valued clause result and variable state) to `internal/prov/decision.go`, provenance.md §5 and the `provenance` delta; verify `go test ./internal/prov`

## 2. Choose and build the O4 oracle (gct-djd)

- [x] 2.1 Compare the two routes on the same cases (branch, tag, merge request, schedule; `rules`, `workflow:rules`, a missing need) and record the choice and its limits as an amendment to ADR-0008; verify design open questions 1 to 3 are answered in this change (all but `start_in`, of question 3, which stays open in the design)
- [x] 2.2 Settle the fixture layout (open question 4) in the fixture format and testing pages, and write the recorder; verify a recorded case lists the outcome, the created jobs and their `when`, and that recording twice changes nothing
- [x] 2.3 Settle open question 6 by recording both cases; verify the two scenarios of the `simulation` spec match, or correct them

## 3. Record the simulation fixtures (gct-g29)

- [x] 3.1 Record the fixtures the specs name under `rules/`, `workflow-rules/`, `only-except/`, `variables/` and `simulate/`, each with its context file; verify each names feature ids and a source
- [x] 3.2 Add the feature ids missing from `tools/compatgen/features.txt` (needs pruning) and the coverage test; verify each simulation feature id has cases in at least two contexts with different answers
- [x] 3.3 List the scenarios the oracle cannot record; verify each has a golden instead and its spec scenario says so

## 4. Complete evalctx and the --context file (gct-0uw)

- [x] 4.1 Read the new fields, with the usage errors of the `evaluation-context` spec, keeping slice-4 files valid; verify the `context-*` goldens, a round trip, and that every slice-4 context test still passes
- [x] 4.2 Expose each fact as given, known to be absent, or not known; verify the `changed_paths` scenarios for push, tag and schedule
- [x] 4.3 Give `include:rules` the diffs and the undecided state (`include-rules` delta); verify `includes-compare-to` and `check-undecided-include`

## 5. Complete vars: precedence, ordering and expansion (gct-lup)

- [x] 5.1 Write the table of predefined names with their Ruby lines, and derive the values the context determines, slugs included; verify the predefined-variable scenarios and that no row lacks a source line
- [x] 5.2 Build the collections for the include, workflow and job contexts by origin, protection, environment scope and `inherit:variables`; verify the precedence scenarios
- [x] 5.3 Port the sorted expansion with raw and file variables, cycles and the size limit; verify the expansion scenarios
- [x] 5.4 Return, with each value, its source and the sources it shadowed (ADR-0015); verify the `simulate-shadowed-variable` golden

## 6. Complete expr: tracing the full language (gct-8pl)

- [x] 6.1 Check the evaluator against the `expressions` spec and record the cases missing from its 213 (387 since); verify the token limit and the syntax errors of `rules:if`, `workflow` and `only:variables`
- [x] 6.2 Return the trace of an evaluation (variables read, comparisons, where a pattern came from) and stop at a variable that is not known; verify `simulate-expr-trace` and `simulate-expr-short-circuit`

## 7. Complete rules: job rules, only/except, workflow:rules (gct-q5k)

- [x] 7.1 Evaluate job `rules` with all clauses and attributes, the undecided and failed outcomes included; verify the `job-rules` scenarios
- [x] 7.2 Evaluate `changes:compare_to` from the context, and the `regexp` subset of design D8 for `include:rules` too; verify a table test of the subset recorded from Ruby, and `TOOL` for each excluded construct
- [x] 7.3 Port the four policies and the default `only`; verify the `only-except` scenarios
- [x] 7.4 Evaluate `workflow:rules` in its own context; verify the `workflow-rules` scenarios
- [x] 7.5 Verify that every decision names the rule, the clause and the values read, by a test over every simulation fixture

## 8. Implement simulate and its command (gct-dqc)

- [x] 8.1 Implement `internal/simulate`: workflow, jobs, `needs`, parse failures, the empty pipeline, the outcome; verify the `simulation` scenarios
- [x] 8.2 Register the `RUL` codes, the one for a missing fact among them, and regenerate the diagnostics page; verify the `diagnostics` scenarios and `mise run diag-docs-check`
- [x] 8.3 Add the `simulate` command, text and JSON, and `explain --why-not`; verify the `simulate-*` and `explain-why-not*` goldens, the exit codes, and that no masked value appears
- [x] 8.4 Compare O4 in the runner; verify every recorded case passes or is a listed known difference, and that an undecided one does not pass

## 9. Document the slice (gct-lsv)

- [ ] 9.1 With the docs-curator agent: the context file reference, `simulate` and `--why-not` in the CLI reference, the JSON shape in the output formats, what is not simulated (design D11), and the regenerated matrix; verify `mise run check-docs` and `mise run docs-build` pass
- [ ] 9.2 Write the `simulate` tutorial; verify its commands run in CI
- [ ] 9.3 Update the architecture and provenance pages, which say that `simulate` does not exist; verify no page still says so

## Workflow follow-up

- Close the exit gate `gct-fhn` once its criteria are observed on main: every slice-5 fixture
  passes at O4 or is a listed known difference, and a decision record explains each inclusion
  and exclusion.
- Archive the three earlier changes named in the design's migration plan before this one.
