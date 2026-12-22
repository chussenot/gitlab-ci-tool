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
	// Outcome is the result: OutcomeIncluded, OutcomeExcluded, a
	// "when:<value>" string such as "when:manual" or "when:delayed", or
	// OutcomeUndecided or OutcomeFailed when the rules gave no result.
	Outcome string
	// Default reports that nothing was written to decide: no rules, no
	// workflow:rules, or the default only. Clauses is then empty.
	Default bool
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
	// OutcomeUndecided: a clause read a fact the context does not give, or
	// one the tool does not evaluate. Matched is nil and the last clause
	// traced is the one that caused it (ADR-0015).
	OutcomeUndecided = "undecided"
	// OutcomeFailed: GitLab raises an error while it evaluates the rules.
	// Matched is nil and the last clause traced carries GitLab's message.
	OutcomeFailed = "failed"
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

// ClauseResult is the result of one clause: true, false, or undecided when the
// clause reads a fact the context does not give. It is not a boolean, so an
// undecided clause cannot be read as one that did not match (ADR-0015). The
// zero value is ResultUndecided: a result nobody set is never taken for false.
type ClauseResult uint8

// The clause results.
const (
	ResultUndecided ClauseResult = iota
	ResultFalse
	ResultTrue
)

// ResultOf is the decided result b.
func ResultOf(b bool) ClauseResult {
	if b {
		return ResultTrue
	}
	return ResultFalse
}

// String is the result as the outputs spell it.
func (r ClauseResult) String() string {
	switch r {
	case ResultTrue:
		return "true"
	case ResultFalse:
		return "false"
	}
	return "undecided"
}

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
	// Result is the clause's result.
	Result ClauseResult
	// Reason explains a result that Vars and Files do not: no diff, an empty
	// diff, the comparison limit, the missing fact, or GitLab's error message.
	Reason string
	// Vars are the variables an if: expression read, in order of first read.
	Vars []VarRead
	// Files are the files a changes: or exists: clause matched, sorted.
	Files []string
}

// VarState says whether a variable existed when a rule read it. It is not a
// boolean, so a variable the context does not give cannot be read as one that
// does not exist (ADR-0015). The zero value is VarUnknown.
type VarState uint8

// The variable states.
const (
	// VarUnknown: GitLab sets the variable and the context does not give it.
	VarUnknown VarState = iota
	// VarUndefined: the variable certainly does not exist; GitLab reads null.
	VarUndefined
	// VarDefined: the variable exists and Value is its value.
	VarDefined
)

// String is the state as the outputs spell it.
func (s VarState) String() string {
	switch s {
	case VarDefined:
		return "defined"
	case VarUndefined:
		return "undefined"
	}
	return "unknown"
}

// VarRead is one variable read during rule evaluation, and where its value
// came from.
type VarRead struct {
	// Name is the variable name, without "$".
	Name string
	// Value is the value read; meaningful only when State is VarDefined.
	Value string
	// State says whether the variable existed.
	State VarState
	// Source labels where the value came from: "--context push.json",
	// "predefined", "job variables", "global variables", "rules:variables".
	Source string
	// Origin is the derivation of the value when it was defined in the
	// configuration; nil for runtime sources.
	Origin *Derivation
	// Shadowed are the definitions the one read hid, highest precedence first.
	Shadowed []VarDef
}

// VarDef is a definition of a variable that lost to one of higher precedence.
type VarDef struct {
	// Source labels the definition, as VarRead.Source does.
	Source string
	// Origin is its derivation when it is written in the configuration; nil
	// for runtime sources.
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
