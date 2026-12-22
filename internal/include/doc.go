// Package include is stage 2 of the engine: it resolves include: the way
// GitLab 19.7's External::Processor does, recursively and per file, merges the
// documents in GitLab's order, and records why each document is part of the
// configuration (docs/explanation/architecture.md §3, §5.1;
// docs/explanation/research/includes.md).
//
// It is layer L2. It fetches documents through a source.Resolver, registers
// them in a source.Registry, and loads each one through a Loader (stage 1,
// which GitLab runs per included file), so it does not depend on the YAML
// layer's implementation.
//
// # What is reproduced
//
// For each file's include list, in GitLab's order:
//
//   - the Normalizer: a string is a local path, or a remote URL when
//     UrlSanitizer.valid? says so; a hash is kept; anything else fails with
//     "Each include must be a hash or a string"; include: null and [] are
//     no includes at all;
//   - the Filter: include:rules validated as Entry::Include::Rules and
//     evaluated by internal/rules against Options.Variables, ChangedPaths and
//     the listed files; a dropped include is an EdgeSkipped edge naming the
//     deciding rule. A template's includes see no variables and no project;
//   - the LocationExpander (project file arrays;
//     local wildcards matched like Repository#search_files_by_wildcard_path
//     against the files a source.Lister lists, without the including file
//     itself) and the VariablesExpander (a string include is expanded twice,
//     as the Normalizer expands it too); unset variables read are listed in
//     one LINT008 info diagnostic. Every string shown for a location is
//     derived from its view: the same expansion with masked values in their
//     MaskSecret form (param.shown); identity checks compare the real
//     location. An external include a masked variable went into is never
//     requested (lockGet: TOOL001 include.masked-variable);
//   - the Matcher: exactly one of local, project, remote, template, artifact,
//     component, with GitLab's two messages (the location printed with
//     to_json);
//   - the Verifier's passes: every include that passed the rules counts
//     towards ci_max_includes,
//     repeats included and with no cycle detection, so a cycle ends with
//     "Maximum of N nested includes are allowed!"; the location's YAML
//     extension; the file's presence ("does not exist", "is empty"); loading
//     with the "`location`: " prefix on loader errors; "contains no
//     configuration"; the recursive expansion of the file's own includes;
//     and ci_max_total_yaml_size_bytes, which GitLab applies per include list;
//   - the Processor: the first error of the first invalid file is GitLab's,
//     except that errors raised while expanding a nested list, and the
//     limits, surface as soon as they happen; then {} deep-merged with each
//     file in order, then with the file's own content, and include deleted —
//     unless the list resolved to no file, when the content is returned as
//     is, include: included.
//
// Local paths keep GitLab's rules (source.LocalPath): a leading slash is
// removed, nothing else is normalised, so "./a.yml" and "a/../b.yml" do not
// exist. Paths are relative to the repository root at every level.
//
// # Modes
//
// ModePipeline (the default) reproduces pipeline creation, which wraps the
// entry file in a synthetic `include: [{local: <entry>}]`: the entry is then
// an include itself, so its errors are those of an included file and the
// include: key never survives. ModeLint reproduces the static CI Lint, which
// processes the raw entry content: an empty entry is "Please provide content
// of .gitlab-ci.yml" and the entry's loader errors are unprefixed.
//
// # Diagnostics
//
// Diagnostics are recorded in GitLab's evaluation order in a diag.List, whose
// rules mark the first fatal one as GitLab's and the rest as the extended
// view. After a failing include the stage carries on without it, so that the
// extended view lists every include error found; only the include limit stops
// everything, as a cycle would otherwise never end. The tool adds LINT006
// (an include cycle), LINT007 (a file included more than once) and LINT005
// (a symbolic link), which GitLab does not report.
//
// include:template reads the bundle of GitLab's templates vendored in
// internal/source (File::Template): its location checks and messages, and the
// reset of the project for the includes of a template, whose local: includes
// fail with "does not have project!".
//
// include:project, remote and component read Options.External, the lockfile
// (internal/source/lock; external.go): each request is looked up by its
// expanded key, a recorded failure is GitLab's message for it (a certain
// error), and a request with no entry or an unverified object is a SRC
// diagnostic and is not followed, which makes the result incomplete. The
// includes of a project or component file run in that project at the locked
// SHA (their local: files and wildcards read the lock too); those of a remote
// or template file have no project. include:artifact is GitLab's
// root-pipeline error.
//
// The rules clauses internal/rules does not evaluate (changes:compare_to,
// regexp globs, exists:project) each produce a TOOL001 diagnostic with their
// feature id, and the include is skipped: the result is then incomplete.
//
// # Inputs and spec:include
//
// With an ArgsLoader, each file is loaded with its include's inputs: (the
// pipeline wrapper's are Options.Inputs, in pipeline mode only), recorded on
// its edge, and with the resolver of its header's spec:include:
// External::Header::Processor in the file's own context, whose files are
// edges of the declaring file, counted towards ci_max_includes, loaded but
// not include-expanded, and hold only inputs. Its error is the declaring
// file's interpolation error, so it carries that file's "`location`: "
// prefix. A component file with spec:include is refused before its header is
// checked (INC025), with a message that has no prefix.
//
// # Provenance
//
// Every document is registered once per inclusion, so a file included twice
// has two DocIDs, and every value keeps the position it was written at.
// Merging records an override derivation for each replaced value (its Edge
// names the include that supplied the winner) and an include-merge derivation
// for each map merged from several documents, the root included.
//
// # Total size
//
// GitLab sums ObjectSpace.memsize_of of each file's content string, per include
// list, for ci_max_total_yaml_size_bytes; rubyStringMemsize reproduces the
// recorded Ruby 3.4.13 values from the byte size. A wildcard against a
// Resolver that is not a source.Lister is reported as TOOL001.
package include
