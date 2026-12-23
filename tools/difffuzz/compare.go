package main

import (
	"fmt"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// The classes of a finding (docs/how-to/record-compatibility-fixtures.md).
const (
	classAccept   = "accept-differs"
	classText     = "syntax-text"
	classPosition = "syntax-position"
	classError    = "error-differs"
	classValue    = "value-differs"
	classPanic    = "tool-panic"
)

var classes = []string{classAccept, classText, classPosition, classError, classValue, classPanic, classCrash, classRefused}

// verdict is the comparison of one recorded input.
type verdict struct {
	class      string // "" when nothing the tool claims differs
	signature  string // equal for two inputs that show the same divergence
	mismatches []string
	notChecked []string // why the tool gives no answer, or part of one
	syntax     bool     // GitLab reports a YAML syntax error
	compared   bool     // and the tool's text for it was compared
	valid      bool     // GitLab accepts the input
	tool       string   // the tool's answer, to read
	gitlab     string   // GitLab's, to read
}

// verdictOf judges what the oracle made of archive.
func (z *fuzzer) verdictOf(archive string, rec recording) (verdict, error) {
	if rec.refused != "" {
		return judgeRefused(archive, rec, z.pin, z.engine)
	}
	return judge(rec.archive, z.pin, z.engine)
}

// judge compares the engine's answer with the recording in archive, as the
// replay of internal/compat does. It fails when archive is not a recorded case.
func judge(archive string, pin compat.Pin, engine compat.Engine) (verdict, error) {
	c, err := compat.ParseCase(archive, pin)
	if err != nil {
		return verdict{}, err
	}
	if c.Expected == nil {
		return verdict{}, fmt.Errorf("no recording")
	}
	exp := c.Expected
	v := verdict{syntax: exp.YAMLError != nil, valid: exp.Valid}
	v.gitlab = fmt.Sprintf("valid: %t\n%s", exp.Valid, list("errors", exp.Errors)+list("warnings", exp.Warnings))
	obs, panicked := runEngine(engine, c)
	if panicked != "" {
		v.class, v.mismatches, v.tool = classPanic, []string{panicked}, panicked
		v.signature = signature(v.class, firstLine(panicked))
		return v, nil
	}
	v.tool = answer(obs)
	if obs.Unsupported {
		v.notChecked = reasons(obs)
		return v, nil
	}
	out := compat.Compare(exp, obs)
	v.compared = v.syntax && out.Compared.Has(compat.FieldYAMLError)
	if len(out.Mismatches) == 0 {
		if exp.Recorded&^out.Compared != 0 {
			v.notChecked = reasons(obs)
		}
		return v, nil
	}
	v.mismatches = out.Mismatches
	first := out.Mismatches[0]
	switch {
	case out.Compared.Has(compat.FieldValid) && exp.Valid != obs.Valid:
		// The errors say more than "valid: want true, got false".
		v.class, first = classAccept, fmt.Sprintf("GitLab %q, tool %q", exp.Errors, obs.Errors)
	case exp.YAMLError != nil && obs.YAMLError != nil && (exp.YAMLError.Line != obs.YAMLError.Line || exp.YAMLError.Column != obs.YAMLError.Column):
		v.class = classPosition
		if slices.Equal(withoutNumbers(exp.Errors), withoutNumbers(obs.Errors)) {
			first = fmt.Sprintf("%q at another position", exp.Errors)
		} else {
			first = fmt.Sprintf("GitLab %q, tool %q", exp.Errors, obs.Errors)
		}
	case exp.YAMLError != nil && obs.YAMLError != nil:
		v.class = classText
	case exp.YAMLError != nil || !slices.Equal(exp.Errors, obs.Errors) && out.Compared.Has(compat.FieldErrors):
		v.class = classError
	default:
		v.class = classValue
	}
	v.signature = signature(v.class, first)
	return v, nil
}

// runEngine is the engine's answer, or the panic it ended in.
// shortcut: a run that never ends, or overflows Go's stack, stops the fuzzer; the batch it was in is
// left in <out>/work. Run the engine in a child process if that happens.
func runEngine(engine compat.Engine, c *compat.Case) (obs compat.Observed, panicked string) {
	defer func() {
		if p := recover(); p != nil {
			panicked = fmt.Sprintf("panic: %v\n%s", p, debug.Stack())
		}
	}()
	return engine.Run(c), ""
}

// reasons are why the tool gives no answer, the facts a context does not give as one.
func reasons(obs compat.Observed) []string {
	out := []string{}
	for _, why := range obs.Blocked {
		if strings.HasPrefix(why, "case.context.") {
			why = "case.context"
		}
		if !slices.Contains(out, why) {
			out = append(out, why)
		}
	}
	if len(out) == 0 {
		return []string{"unknown"}
	}
	return out
}

func answer(obs compat.Observed) string {
	if obs.Unsupported {
		return "not checked: " + strings.Join(reasons(obs), ", ") + "\n"
	}
	valid := "not checked"
	if obs.Implemented.Has(compat.FieldValid) {
		valid = fmt.Sprint(obs.Valid)
	}
	return "valid: " + valid + "\n" + list("errors", obs.Errors) + list("warnings", obs.Warnings) + list("not checked because of", obs.Blocked)
}

func list(name string, items []string) string {
	var b strings.Builder
	for _, s := range items {
		fmt.Fprintf(&b, "%s: %q\n", name, s)
	}
	return b.String()
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

var (
	numbers = regexp.MustCompile(`[0-9]+`)
	quoted  = regexp.MustCompile("`[^`]*`")
	jobName = regexp.MustCompile(`jobs:[^"]*? (config|dependencies|needs)\b`)
	// A value's mismatch (compat.Diff): the field, the path, then what differs.
	valueAt = regexp.MustCompile(`^(\w+) (.*?): (want|missing key|unexpected key|key order)`)
	lastKey = regexp.MustCompile(`\.([A-Za-z_][A-Za-z0-9_-]*)[^.]*$`)
)

func withoutNumbers(in []string) []string {
	out := make([]string, len(in))
	for i, s := range in {
		out[i] = numbers.ReplaceAllString(s, "#")
	}
	return out
}

// signature names a divergence: its class and its first mismatch without what
// changes from one input to the next (positions, names, values).
func signature(class, mismatch string) string {
	if class == classValue {
		if m := valueAt.FindStringSubmatch(mismatch); m != nil {
			mismatch = m[1] + " " + m[3]
			if k := lastKey.FindStringSubmatch(m[2]); k != nil {
				mismatch = m[1] + " " + k[1] + ": " + m[3]
			}
		}
	}
	mismatch = quoted.ReplaceAllString(mismatch, "`*`")
	mismatch = jobName.ReplaceAllString(mismatch, "jobs:* $1")
	return class + ": " + numbers.ReplaceAllString(mismatch, "#")
}
