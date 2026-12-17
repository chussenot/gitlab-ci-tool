// Package engine runs the stages of the composition in GitLab's order
// (docs/explanation/architecture.md §3, §5.5). It is the only package that
// knows the stage order: the stage packages are pure functions from a tree to a
// tree plus diagnostics, and Run chains them.
//
// It is layer L3: it imports the stage packages (include, extends, reference,
// edgestages), yamlx for stage 1, and lower layers.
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
// Each of 1–4 raises on its first error; Config rescues it as a ConfigError,
// so the configuration has exactly one error, no merged value, no stages, no
// jobs and no include metadata. Stage 5 cannot fail. Run reproduces this with a
// diag.List: the first fatal GitLab-view error is GitLab's, and every later
// diagnostic is in the extended view only.
//
// Stage 1 runs inside stage 2, per document, as in GitLab: include.Process
// loads the entry file and each include through yamlx.LoadFile. The loaded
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
// # What a Result says about GitLab's verdict
//
// Run implements stages 1–5 only. Typed composition (Entry::Root#compose!:
// jobs, stages, unknown keys, warnings) and the logical validations come later.
// So:
//
//   - When a stage 1–5 error is in the GitLab view (Result.Failed), the result
//     is GitLab's whole verdict: invalid, with exactly that error, no warnings,
//     and merged, stages, jobs and includes null.
//   - Otherwise the merged snapshot is GitLab's Config#to_hash (merged_yaml) and
//     the include graph its include metadata, but GitLab may still reject the
//     configuration in a later stage: Result says nothing about validity,
//     errors or warnings, and ExitCode is that of stages 1–5 alone.
//
// Run reads no clock, no environment and no global state: everything comes in
// through Options, and the same Options give the same Result.
package engine
