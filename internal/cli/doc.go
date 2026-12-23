// Package cli implements the gitlab-ci-tool commands (docs/explanation/
// architecture.md §7, openspec/specs/cli (archived change add-local-composition)). It is
// layer L5: it wires the engine, render and explain together, and with source
// it is the only package that does I/O (it reads the working tree through
// source.NewWorktree and writes the streams it is given).
//
// Main is the whole program minus the process: the command line, the standard
// streams and the tool version come in, the exit code comes out, so tests drive
// it directly and cmd/gitlab-ci-tool is a one-line wrapper.
//
// # Commands
//
//	dump      the tree after a stage, optionally with provenance
//	includes  the include graph
//	explain   where one value comes from
//	trace     the derivation of one job, key by key
//	where-used  what a source line contributes to
//	check     both diagnostic views; valid only when every check ran
//	version   the tool and pinned GitLab versions
//	lock      pin the external includes in the lockfile
//	diff      two composed configurations, compared
//	record-context  the context file of a CI job's pipeline, from its environment
//	simulate  not implemented in this slice (exit 3)
//
// # Output and exit codes
//
// Standard output carries only the result. In text mode diagnostics of the
// commands other than check go to standard error; in JSON mode they are part of
// the envelope (render.JSONEnvelope). Exit codes follow diag: 0 valid, 1 a
// certain GitLab-view error, 2 incomplete (an unsupported feature or an
// unreadable source), 3 usage or internal error. check judges stages 1–8
// (design D1 of change add-entry-validation); dump from the merged stage on,
// trace, explain and where-used judge stages 1–6; includes stages 1–5. Output is a function of the files and the arguments only.
package cli
