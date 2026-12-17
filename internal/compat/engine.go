package compat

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
)

// Has reports whether f contains every field of g.
func (f Fields) Has(g Fields) bool { return f&g == g }

// YAMLError is a YAML syntax error as reported by the parser. Only Line takes
// part in the comparison (docs/reference/fixture-format.md, Comparison).
type YAMLError struct {
	Line    int
	Column  int
	Problem string
	Context string
}

// Observed is what an engine says about one case: its GitLab view of the
// result. A field is compared with the recorded one only if it is in
// Implemented; the others are ignored whatever they hold.
type Observed struct {
	// Implemented lists the fields this engine produces for this case.
	Implemented Fields
	// Unsupported is set when the engine met a feature it does not implement.
	// The case is then "not-implemented", whatever else is set.
	Unsupported bool

	Valid     bool
	Errors    []string
	Warnings  []string
	YAMLError *YAMLError // nil: no syntax error
	Merged    Value      // Null when loading failed
	Stages    []string   // nil when loading failed (recorded as null)
	Jobs      Value      // an Array, or Null
	Includes  Value      // an Array, or Null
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
