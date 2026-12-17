package compat

import "fmt"

// Outcome is the result of comparing one observed result with the recorded one.
type Outcome struct {
	Compared   Fields   // the fields that were actually compared
	Mismatches []string // one line per differing field, first difference only
}

// Compare applies the comparison policies of docs/reference/fixture-format.md
// to the fields the engine implements:
//
//   - valid, stages, includes: exact;
//   - errors, warnings: exact and ordered;
//   - a recorded YAML syntax error: the engine must report one on the same
//     line; the wording is not compared, so errors is not compared either;
//   - merged, jobs: exact, object key order included.
func Compare(exp *Expected, obs Observed) Outcome {
	var o Outcome
	mark := func(f Fields) bool {
		if !obs.Implemented.Has(f) {
			return false
		}
		o.Compared |= f
		return true
	}
	fail := func(format string, a ...any) { o.Mismatches = append(o.Mismatches, fmt.Sprintf(format, a...)) }

	if mark(FieldValid) && exp.Valid != obs.Valid {
		fail("valid: want %t, got %t", exp.Valid, obs.Valid)
	}
	// Syntax-error wording is libyaml's: compare the category and the line.
	if mark(FieldYAMLError) {
		switch {
		case exp.YAMLError == nil && obs.YAMLError != nil:
			fail("yaml_error: want none, got a syntax error at line %d", obs.YAMLError.Line)
		case exp.YAMLError != nil && obs.YAMLError == nil:
			fail("yaml_error: want a syntax error at line %d, got none", exp.YAMLError.Line)
		case exp.YAMLError != nil && exp.YAMLError.Line != obs.YAMLError.Line:
			fail("yaml_error: want line %d, got line %d", exp.YAMLError.Line, obs.YAMLError.Line)
		}
	}
	if exp.YAMLError == nil && mark(FieldErrors) {
		if d := diffStrings("errors", exp.Errors, obs.Errors); d != "" {
			fail("%s", d)
		}
	}
	if mark(FieldWarnings) {
		if d := diffStrings("warnings", exp.Warnings, obs.Warnings); d != "" {
			fail("%s", d)
		}
	}
	if mark(FieldMerged) {
		if d := Diff(exp.Merged, obs.Merged); d != "" {
			fail("merged %s", d)
		}
	}
	if mark(FieldStages) {
		switch {
		case (exp.Stages == nil) != (obs.Stages == nil):
			fail("stages: want %s, got %s", stagesText(exp.Stages), stagesText(obs.Stages))
		default:
			if d := diffStrings("stages", exp.Stages, obs.Stages); d != "" {
				fail("%s", d)
			}
		}
	}
	if mark(FieldJobs) {
		if d := Diff(exp.Jobs, obs.Jobs); d != "" {
			fail("jobs %s", d)
		}
	}
	if mark(FieldIncludes) {
		if d := Diff(exp.Includes, obs.Includes); d != "" {
			fail("includes %s", d)
		}
	}
	// A recorded syntax error leaves nothing to compare in errors: do not
	// count a field that was skipped.
	if exp.YAMLError != nil {
		o.Compared &^= FieldErrors
	}
	return o
}

func stagesText(s []string) string {
	if s == nil {
		return "null"
	}
	return fmt.Sprintf("%q", s)
}

func diffStrings(name string, want, got []string) string {
	for i := 0; i < len(want) && i < len(got); i++ {
		if want[i] != got[i] {
			return fmt.Sprintf("%s[%d]: want %q, got %q", name, i, want[i], got[i])
		}
	}
	if len(want) != len(got) {
		return fmt.Sprintf("%s: want %d entries %q, got %d %q", name, len(want), want, len(got), got)
	}
	return ""
}
