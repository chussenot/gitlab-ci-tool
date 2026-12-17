package prov

// Decision records one rule evaluation: workflow:rules, a job's rules,
// include:rules, or only/except (docs/explanation/provenance.md §5). Rule
// evaluation produces decisions, not values, so a Decision is the provenance
// of "why is this job (or include, or pipeline) in or out?".
//
// A Decision is plain data built by the rule evaluator and not modified
// afterwards.
type Decision struct {
	// Subject is what was decided about: "workflow", "build" (a job),
	// "include[2]" (an include entry, as a path).
	Subject Path
	// Outcome is the result: OutcomeIncluded, OutcomeExcluded, or a
	// "when:<value>" string such as "when:manual" or "when:delayed".
	Outcome string
	// Matched is the 0-based index of the rule that matched, or nil when no
	// rule matched (the outcome is then the evaluator's default).
	Matched *int
	// Clauses is the trace of every clause evaluated, in evaluation order,
	// across all rules tried (including the rules that did not match).
	Clauses []ClauseTrace
	// Context identifies the evaluation context the decision read.
	Context ContextRef
	// Pos is the position of the matching rule; zero when no rule matched.
	Pos Span
}

// Outcome values shared by every kind of decision. Job decisions may also
// use "when:<value>".
const (
	OutcomeIncluded = "included"
	OutcomeExcluded = "excluded"
)

// MatchedRule returns the index of the matching rule and true, or -1 and
// false when no rule matched.
func (d Decision) MatchedRule() (int, bool) {
	if d.Matched == nil {
		return -1, false
	}
	return *d.Matched, true
}

// ClauseKind names a rule clause.
type ClauseKind string

// The clause kinds, as spelled in the configuration.
const (
	ClauseIf        ClauseKind = "if"
	ClauseChanges   ClauseKind = "changes"
	ClauseExists    ClauseKind = "exists"
	ClauseVariables ClauseKind = "variables" // rules:variables applied by a matching rule
	ClauseOnly      ClauseKind = "only"
	ClauseExcept    ClauseKind = "except"
)

// ClauseTrace is the evaluation of one clause of one rule.
type ClauseTrace struct {
	// Rule is the 0-based index of the rule the clause belongs to.
	Rule int
	// Kind is the clause kind.
	Kind ClauseKind
	// Pos is the position of the clause's value in the source.
	Pos Span
	// Expr is the clause's source text: the if: expression, or the
	// changes:/exists: patterns joined by ", ".
	Expr string
	// Result is the clause's outcome.
	Result bool
	// Vars are the variables an if: expression read, in order of first read.
	Vars []VarRead
	// Files are the files a changes: or exists: clause matched, sorted.
	Files []string
}

// VarRead is one variable read during rule evaluation, and where its value
// came from.
type VarRead struct {
	// Name is the variable name, without "$".
	Name string
	// Value is the value read; meaningful only when Defined.
	Value string
	// Defined reports whether the variable existed.
	Defined bool
	// Source labels where the value came from: "--context push.json",
	// "predefined", "job variables", "global variables", "rules:variables".
	Source string
	// Origin is the derivation of the value when it was defined in the
	// configuration; nil for runtime sources.
	Origin *Derivation
}

// ContextRef identifies the evaluation context a decision was made against
// and the context values it read.
type ContextRef struct {
	// Label names the context as the user supplied it, for example
	// "--context push.json" or "defaults".
	Label string
	// Read lists the context values read, in order of first read.
	Read []VarRead
}
