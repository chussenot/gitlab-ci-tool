package compat

import "github.com/chussenot/gitlab-ci-tool/internal/prov"

// Fields is a set of the result fields an engine can produce.
type Fields uint

// The comparable fields of a result. An engine lists the ones it implements in
// [Observed.Implemented]; only those are compared.
const (
	FieldValid Fields = 1 << iota
	FieldErrors
	FieldWarnings
	FieldYAMLError
	FieldMerged
	FieldStages
	FieldJobs
	FieldIncludes
	// FieldComposed is the entry stage's output at O2 (Config#stages, Config#jobs).
	FieldComposed
	// FieldPipeline is the outcome and the created jobs (O4), of dry_run cases.
	FieldPipeline
)

// Has reports whether f contains every field of g.
func (f Fields) Has(g Fields) bool { return f&g == g }

var fieldNames = []struct {
	f    Fields
	name string
}{
	{FieldValid, "valid"}, {FieldErrors, "errors"}, {FieldWarnings, "warnings"},
	{FieldYAMLError, "yaml_error"}, {FieldMerged, "merged"}, {FieldStages, "stages"},
	{FieldJobs, "jobs"}, {FieldComposed, "composed"}, {FieldIncludes, "includes"},
	{FieldPipeline, "pipeline"},
}

// Names returns the recording's names of the fields in f, in recording order.
func (f Fields) Names() []string {
	out := []string{}
	for _, n := range fieldNames {
		if f.Has(n.f) {
			out = append(out, n.name)
		}
	}
	return out
}

// YAMLError is a YAML syntax error as reported by the parser. Line and Column
// take part in the comparison; Problem and Context do not, the message in the
// errors holds them (docs/reference/fixture-format.md, Comparison).
type YAMLError struct {
	Line    int
	Column  int
	Problem string
	Context string
}

// Observed is what an engine says about one case: its GitLab view of the
// result. A field is compared with the recorded one only if it is in
// Implemented; the others are ignored whatever they hold. A case passes only
// when every field the recording holds is compared and matches: a recorded
// field the engine does not implement, null included, leaves the case
// "not-implemented" (docs/reference/fixture-format.md, Comparison).
//
// Claim a field only for a value the engine computes. A recorded null is a
// value: GitLab reports stages and jobs as null for every invalid result, so
// an engine that implements that rule (processing stops at the first error)
// may claim FieldStages and FieldJobs on the results it finds invalid, while
// not claiming them on valid ones it cannot compose yet.
//
// On a recorded YAML syntax error, errors and yaml_error are compared together:
// they count as compared only when both are claimed.
type Observed struct {
	// Implemented lists the fields this engine produces for this case.
	Implemented Fields
	// Unsupported is set when the engine met a feature it does not implement.
	// The case is then "not-implemented", whatever else is set.
	Unsupported bool
	// Blocked says why the engine does not claim every field it could: the
	// feature ids of the TOOL diagnostics it met, or a reason of its own
	// (such as "case.variables"). The runner reports it on a case that is
	// not implemented, so every such case has a counted reason.
	Blocked []string

	Valid     bool
	Errors    []string // GitLab's messages; Ruby object addresses are normalised before comparing
	Warnings  []string
	YAMLError *YAMLError // nil: no syntax error
	Merged    Value      // Null when loading failed
	// MaskedPaths are paths of merged (such as build.artifacts.reports)
	// removed on both sides before comparing: GitLab's typed entries rewrite
	// them in place and the entry stage could not settle how
	// (internal/entryrewrite).
	MaskedPaths []prov.Path
	Stages      Value // null when loading failed
	Jobs        Value // an Array, or Null
	Includes    Value // an Array, or Null
	Composed    Value // {stages, jobs}, or Null
	Pipeline    *Pipeline
}

// Engine is the thing under test: it computes its GitLab view of a case.
// Run must be deterministic and must not modify the case.
type Engine interface {
	Run(c *Case) Observed
}

// StubEngine implements nothing: every case it runs is "not-implemented". It
// keeps the replay pipeline exercised, end to end, before any engine exists.
type StubEngine struct{}

// Run reports that nothing is implemented.
func (StubEngine) Run(*Case) Observed { return Observed{Unsupported: true} }
