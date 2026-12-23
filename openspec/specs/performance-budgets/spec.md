# performance-budgets Specification

## Purpose

Defines the performance budgets of the engine: the workloads measured, how a budget is derived
from a baseline, and what enforces it (`internal/bench`, `mise run bench-budgets`, the nightly
`bench.yml`). The measured values are in `docs/explanation/testing.md` §7.

## Requirements

### Requirement: Budgets cover named workloads
The benchmarks SHALL run the engine's every stage on the Auto-DevOps template, a synthetic configuration of 1,000 jobs and a `parallel:matrix` of 200 jobs. Each of the three SHALL have a budget on time and on allocations, derived from a measured baseline. `docs/explanation/testing.md` SHALL state the baselines, the budgets and the rule that derives them, and a test SHALL fail when it disagrees with the enforced values.

#### Scenario: A budget changes in one place
- **WHEN** the enforced budget of a workload differs from the one in `docs/explanation/testing.md`
- **THEN** `mise run test` fails

### Requirement: A workload over its budget fails a nightly job
`mise run bench-budgets` SHALL fail, naming the workload, the measure and the budget, when a workload takes more time or allocations than its budget. A scheduled workflow SHALL run it every night. `mise run check` SHALL NOT compare times, which depend on the machine's load.

#### Scenario: A workload over budget
- **WHEN** `mise run bench-budgets` measures a workload above its budget
- **THEN** it exits non-zero and prints the workload, the measured value and the budget

### Requirement: GitLab's own configuration is measured from a checkout
The benchmark of GitLab's own CI configuration SHALL read it from the directory that `GITLAB_MONOREPO_DIR` names and SHALL be skipped when the variable is unset. The repository SHALL NOT hold a copy of that configuration for this benchmark.

#### Scenario: No checkout
- **WHEN** the benchmarks run without `GITLAB_MONOREPO_DIR`
- **THEN** that benchmark is skipped and says which variable to set
