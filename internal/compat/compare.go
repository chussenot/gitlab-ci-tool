package compat

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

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
//   - a recorded YAML syntax error (the category policy): the engine must
//     report exactly one error, flagged as a YAML syntax error (YAMLError set),
//     at the same line and column; the wording is not compared. This reads
//     both errors and yaml_error, so it runs only when both are implemented,
//     and then counts as comparing both;
//   - merged, jobs, composed: exact, object key order included.
//
// Ruby object addresses in the engine's strings are normalised first, as the
// oracle normalises GitLab's (see normalizeAddresses).
func Compare(exp *Expected, obs Observed) Outcome {
	obs = normalizeObserved(obs)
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
	if exp.YAMLError != nil {
		if mark(FieldYAMLError | FieldErrors) {
			if d := compareSyntaxError(exp.YAMLError, obs); d != "" {
				fail("%s", d)
			}
		}
	} else {
		if mark(FieldYAMLError) && obs.YAMLError != nil {
			fail("yaml_error: want none, got a syntax error at line %d", obs.YAMLError.Line)
		}
		if mark(FieldErrors) {
			if d := diffStrings("errors", exp.Errors, obs.Errors); d != "" {
				fail("%s", d)
			}
		}
	}
	if mark(FieldWarnings) {
		if d := diffStrings("warnings", exp.Warnings, obs.Warnings); d != "" {
			fail("%s", d)
		}
	}
	if mark(FieldMerged) {
		if d := Diff(maskPaths(exp.Merged, obs.MaskedPaths), maskPaths(obs.Merged, obs.MaskedPaths)); d != "" {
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
	if mark(FieldComposed) {
		if d := Diff(exp.Composed, obs.Composed); d != "" {
			fail("composed %s", d)
		}
	}
	if mark(FieldIncludes) {
		if d := Diff(exp.Includes, obs.Includes); d != "" {
			fail("includes %s", d)
		}
	}
	return o
}

// maskPaths returns v without the job-relative "key:subkey" paths in each
// top-level member that is an object; everything else, key order included, is
// kept.
func maskPaths(v Value, paths []string) Value {
	if len(paths) == 0 || v.Kind != Object {
		return v
	}
	out := Value{Kind: Object}
	for _, m := range v.Members {
		if m.Value.Kind == Object {
			var job []Member
			for _, path := range paths {
				k, sub, _ := strings.Cut(path, ":")
				i := slices.IndexFunc(m.Value.Members, func(x Member) bool { return x.Key == k })
				if i < 0 || m.Value.Members[i].Value.Kind != Object {
					continue
				}
				if job == nil {
					job = slices.Clone(m.Value.Members)
				}
				inner := slices.DeleteFunc(slices.Clone(job[i].Value.Members), func(x Member) bool { return x.Key == sub })
				job[i].Value = Value{Kind: Object, Members: inner}
			}
			if job != nil {
				m.Value = Value{Kind: Object, Members: job}
			}
		}
		out.Members = append(out.Members, m)
	}
	return out
}

// compareSyntaxError is the category policy: exactly one error, a YAML
// syntax error, at the recorded line and column.
func compareSyntaxError(want *YAMLError, obs Observed) string {
	switch {
	case obs.YAMLError == nil && len(obs.Errors) == 0:
		return fmt.Sprintf("yaml_error: want a syntax error at line %d column %d, got no error", want.Line, want.Column)
	case obs.YAMLError == nil:
		return fmt.Sprintf("yaml_error: want a syntax error at line %d column %d, got another kind of error: %q", want.Line, want.Column, obs.Errors[0])
	case len(obs.Errors) != 1:
		return fmt.Sprintf("errors: want exactly one error, the syntax error, got %d %q", len(obs.Errors), obs.Errors)
	case want.Line != obs.YAMLError.Line || want.Column != obs.YAMLError.Column:
		return fmt.Sprintf("yaml_error: want line %d column %d, got line %d column %d", want.Line, want.Column, obs.YAMLError.Line, obs.YAMLError.Column)
	}
	return ""
}

// objectAddress is the oracle's OBJECT_ADDRESS (tools/oracle/lib/encode.rb).
var objectAddress = regexp.MustCompile(`(#<[A-Za-z_][A-Za-z0-9_:]*:0x)[0-9a-fA-F]+`)

// normalizeAddresses replaces the address in a Ruby object's default inspect,
// #<Name:0x00007f...>, by 0xXXXXXXXX, as the oracle does with GitLab's output
// (docs/reference/fixture-format.md, Oracle result).
func normalizeAddresses(s string) string {
	return objectAddress.ReplaceAllString(s, "${1}XXXXXXXX")
}

// normalizeObserved returns obs with addresses normalised in every string the
// oracle normalises: errors, warnings, stages, and the strings and object keys
// of merged, jobs and includes. Nothing the engine returned is modified.
func normalizeObserved(obs Observed) Observed {
	strs := func(in []string) []string {
		if in == nil {
			return nil
		}
		out := make([]string, len(in))
		for i, s := range in {
			out[i] = normalizeAddresses(s)
		}
		return out
	}
	obs.Errors, obs.Warnings, obs.Stages = strs(obs.Errors), strs(obs.Warnings), strs(obs.Stages)
	obs.Merged, obs.Jobs, obs.Includes = normalizeValue(obs.Merged), normalizeValue(obs.Jobs), normalizeValue(obs.Includes)
	obs.Composed = normalizeValue(obs.Composed)
	return obs
}

func normalizeValue(v Value) Value {
	switch v.Kind {
	case String:
		v.Str = normalizeAddresses(v.Str)
	case Array:
		items := make([]Value, len(v.Items))
		for i, it := range v.Items {
			items[i] = normalizeValue(it)
		}
		v.Items = items
	case Object:
		members := make([]Member, len(v.Members))
		for i, m := range v.Members {
			members[i] = Member{normalizeAddresses(m.Key), normalizeValue(m.Value)}
		}
		v.Members = members
	}
	return v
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
