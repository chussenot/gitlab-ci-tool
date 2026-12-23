package compat

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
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
//   - a recorded YAML syntax error: the engine must report exactly one error,
//     flagged as a YAML syntax error (YAMLError set), at the same line and
//     column and with the same text. This reads both errors and yaml_error, so
//     it runs only when both are implemented, and then counts as comparing both;
//   - merged, jobs, composed: exact, object key order included;
//   - pipeline: exact (design D9 of the pipeline simulation change).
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
			if d := compareSyntaxError(exp, obs); d != "" {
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
		if d := Diff(exp.Stages, obs.Stages); d != "" {
			fail("stages %s", d)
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
	if mark(FieldPipeline) {
		o.Mismatches = append(o.Mismatches, diffPipeline(exp.Pipeline, obs.Pipeline)...)
	}
	return o
}

// maskPaths returns v without the members at paths; everything else, key
// order included, is kept.
func maskPaths(v Value, paths []prov.Path) Value {
	for _, p := range paths {
		v = without(v, p.Segments())
	}
	return v
}

func without(v Value, segs []prov.Segment) Value {
	if v.Kind != Object || len(segs) == 0 || segs[0].IsIndex() {
		return v
	}
	i := slices.IndexFunc(v.Members, func(m Member) bool { return m.Key == segs[0].Key() })
	if i < 0 {
		return v
	}
	ms := slices.Clone(v.Members)
	if len(segs) == 1 {
		ms = slices.Delete(ms, i, i+1)
	} else {
		ms[i].Value = without(ms[i].Value, segs[1:])
	}
	return Value{Kind: Object, Members: ms}
}

// compareSyntaxError wants exactly one error, a YAML syntax error, at the
// recorded line and column and with the recorded text.
func compareSyntaxError(exp *Expected, obs Observed) string {
	want := exp.YAMLError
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
	return diffStrings("errors", exp.Errors, obs.Errors)
}

// objectAddress is the oracle's OBJECT_ADDRESS (tools/oracle/lib/encode.rb).
// The tool's own placeholder address (tree.ReferenceToS) counts as one, also
// once GitLab's message formatting has downcased it.
var objectAddress = regexp.MustCompile(`(#(?:<|\\u003c)[A-Za-z_][A-Za-z0-9_:]*:0x)[0-9a-fA-FxX]+`)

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
	obs.Errors, obs.Warnings, obs.Stages = strs(obs.Errors), strs(obs.Warnings), normalizeValue(obs.Stages)
	obs.Merged, obs.Jobs, obs.Includes = normalizeValue(obs.Merged), normalizeValue(obs.Jobs), normalizeValue(obs.Includes)
	obs.Composed = normalizeValue(obs.Composed)
	if obs.Pipeline != nil {
		p := *obs.Pipeline
		p.Errors = strs(p.Errors)
		obs.Pipeline = &p
	}
	return obs
}

func normalizeValue(v Value) Value {
	switch v.Kind {
	case String, Sym:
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
