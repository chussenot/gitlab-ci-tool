// Package engine runs the stages of the composition in GitLab's order
// (docs/explanation/architecture.md §3, §5.5). It is the only package that
// knows the stage order: the stage packages are pure functions from a tree to a
// tree plus diagnostics, and Run chains them.
//
// It is layer L3: it imports the stage packages (include, extends, reference,
// edgestages, inject, entry and its keywords, normalize, logic), yamlx for stage 1,
// and lower layers.
//
// # Stage order
//
// Gitlab::Ci::Config#build_config (lib/gitlab/ci/config.rb), called from
// expand_config in the constructor, runs:
//
//  1. Config::Yaml::Loader (load, per file);
//  2. Config::External::Processor (include), which loads every included file
//     through the same loader;
//  3. Config::Extendable (extends);
//  4. Config::Yaml::Tags::Resolver (!reference);
//  5. Config::Stages#inject_edge_stages! (.pre / .post).
//
// With recorded injections, inject.Apply (stage 5b) then adds the server-side
// content to the merged tree.
//
// then builds Entry::Root (stage 6, entry.Run with keyword.Root), and
// YamlProcessor, once Config is valid, runs Config::Normalizer (stage 7,
// normalize.Run) and run_logical_validations! (stage 8, logic.Validate on the
// normalised jobs). The normaliser's errors are one GitLab error, raised
// before stage 8, which then does not run. Of a valid result, Run builds
// Result#builds (builds.go) from the normalised jobs.
//
// Each of 1–4 raises on its first error; Config rescues it as a ConfigError,
// so the configuration has exactly one error, no merged value, no stages, no
// jobs and no include metadata. Stage 5 cannot fail. Run reproduces this with a
// diag.List: the first fatal GitLab-view error is GitLab's, and every later
// diagnostic is in the extended view only.
//
// Stage 1 runs inside stage 2, per document, as in GitLab: include.Process
// loads the entry file and each include through interp.LoadFile. The loaded
// snapshot is the entry document's tree as stage 1 returned it.
//
// # Recovery
//
// After a fatal error the engine carries on, on the recovered tree each stage
// returns (failing includes skipped, broken extends edges dropped, failed
// references replaced by null), so that the extended view lists what GitLab
// would only report one fix at a time. Run stops early only when a stage has no
// tree to hand on (the entry file could not be loaded, the include limit was
// reached), when Options.Stop says so, when ctx is done, or after a panic.
//
// # Completeness
//
// Result.Complete is false when the include stage met an unsupported include
// form or an unreadable source, when any Incomplete diagnostic (TOOL001,
// SRC…) was recorded, and after an internal error. A panic in a stage is
// recovered and recorded as TOOL002 (diag.Internal); Run then stops.
//
// # After a simulation
//
// simulate.Run works on the Result of Run and updates three of its fields:
//
//   - Last is prov.StageSimulate, whatever it could decide.
//   - Complete is also false when the simulation recorded an Incomplete
//     diagnostic: a fact the context does not give (RUL007), or something it does
//     not simulate (TOOL001). A false from Run stays, also when GitLab refuses the
//     context's variables and the answer is certain.
//   - ExitCode is still Diags.ExitCode(Complete), now the verdict on the pipeline.
//     Diags then holds what is an error of the pipeline: when GitLab refuses the
//     variables, that error (RUL009) comes first, in place of the TOOL001 of Run,
//     and is the whole GitLab view; when include:rules leave out every job, the
//     error about it is only an info, or uncertain when something is not checked.
//
// # What a Result says about GitLab's verdict
//
//   - When a stage 1–5 error is in the GitLab view, or stage 6 raised (an
//     InheritError) (Result.Failed), the result is GitLab's whole verdict:
//     invalid, with exactly that error, no warnings, and merged, stages, jobs
//     and includes null. Stage 6 does not run after a stage 1–5 error.
//   - Otherwise stage 6 adds its errors (all in the GitLab view), warnings and
//     TOOL diagnostics, stage 7 its one joined error (NRM) and stage 8 its
//     logical errors (the first in the GitLab view: GitLab raises it). When
//     no stage reported a GitLab-view error, Result.Builds is Result#builds
//     (nil, with a TOOL diagnostic, when a job holds a key of EE code).
//     Merged is Config#to_hash: the merged
//     snapshot with the in-place rewrites of the entries Config#jobs reads
//     (keyword.InPlace) when stage 6 has no error. Those rewrites carry
//     stage-6 derivations, so they are not in the merged snapshot; the
//     composed snapshot is keyword.Composed. ExitCode is check's verdict
//     (design D1 of change add-entry-validation): 0 only when every stage
//     ran, nothing was out of scope and no error is in the GitLab view.
//
// Run reads no clock, no environment and no global state: everything comes in
// through Options, and the same Options give the same Result.
package engine
