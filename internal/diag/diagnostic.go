package diag

import (
	"errors"
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// Diagnostic is one finding (architecture.md §6.1, ADR-0006). It refers to
// values by path, position and derivation, never by tree node, so that diag
// stays below tree in the layering.
//
// Build one with New (or Unsupported, Internal) and the With* methods, which
// return modified copies; record it in a List, which applies the marking
// rules shared by every stage (Reported, Certain).
type Diagnostic struct {
	// Code identifies the condition.
	Code Code
	// Severity defaults to the code's registered severity.
	Severity Severity
	// Stage is the stage that found the condition. It defaults to the code's
	// stage; codes any stage may emit (LINT, TOOL) need WithStage.
	Stage prov.Stage
	// Message is the tool's own wording. It defaults to the code's title.
	Message string
	// GitLab is the exact message GitLab emits for this occurrence, or ""
	// when GitLab does not report the condition.
	GitLab string
	// GitLabBinary: GitLab holds this message as a binary (ASCII-8BIT) String, so
	// joining it with other non-ASCII text raises (tree.Join).
	GitLabBinary bool
	// Reported tells whether the diagnostic is part of the GitLab view
	// (reported_by_gitlab): GitLab reports the condition (GitLab != "", but for
	// an error of internal/simulate whose text is not reproduced) and would get
	// that far given its stop-at-first-fatal behaviour. List.Add
	// clears it for a diagnostic recorded after a fatal GitLab-view error.
	Reported bool
	// Certain is false when an unsupported feature or an unavailable source
	// precedes the diagnostic in GitLab's order, so that GitLab might stop
	// earlier or see something else. List.Add clears it after the first
	// incomplete point.
	Certain bool
	// Path is the address of the offending value; the root when the
	// diagnostic is about a whole document.
	Path prov.Path
	// Span is where the offending text was written, or nil when unknown (a
	// value GitLab synthesises, a document that could not be read).
	Span *prov.Span
	// Related lists other relevant sites: the other definitions of a
	// duplicate, the extends chain, the include chain.
	Related []Related
	// Deriv is the derivation of the offending value, or nil.
	Deriv *prov.Derivation
	// Fixes lists suggested corrections.
	Fixes []Suggestion
	// Feature is the compatibility feature id (gitlab-compatibility.md) of a
	// TOOLUnsupported diagnostic, such as "include.project"; "" otherwise.
	Feature string
}

// Related is a site related to a diagnostic.
type Related struct {
	// Label says what the site is ("first definition", "extended by
	// build", "included from").
	Label string
	// Span is where the site was written.
	Span prov.Span
	// Path addresses the site's value; the root (zero Path) when the site is
	// not a value, such as an include entry's document.
	Path prov.Path
}

// Suggestion is a proposed correction.
type Suggestion struct {
	// Message describes the fix in a sentence.
	Message string
	// Span, when not nil, is the text to replace with Replacement for the
	// fix to be applied mechanically; nil for advice only.
	Span *prov.Span
	// Replacement is the text that replaces Span.
	Replacement string
}

// New returns a diagnostic of code c about the value at path, written at span
// (nil when unknown; the span is copied). Severity, Stage and Message come
// from the registry; Certain is true and Reported false until WithGitLab sets
// a GitLab message. New panics if c is not registered or is retired.
func New(c Code, path prov.Path, span *prov.Span) Diagnostic {
	info := c.Info()
	if info.Retired {
		panic(fmt.Sprintf("diag: retired code %s", c))
	}
	d := Diagnostic{
		Code:     c,
		Severity: info.Severity,
		Stage:    info.Stage,
		Message:  info.Title,
		Certain:  true,
		Path:     path,
	}
	if span != nil {
		s := *span
		d.Span = &s
	}
	return d
}

// Unsupported returns a TOOLUnsupported diagnostic for the compatibility
// feature id feature (an id of docs/reference/gitlab-compatibility.md, such
// as "include.project"), met by stage at path and span. Recording it in a List
// makes the analysis incomplete. Unsupported panics if feature is not a
// well-formed feature id.
func Unsupported(feature string, stage prov.Stage, path prov.Path, span *prov.Span) Diagnostic {
	if !featureIDOK(feature) {
		panic(fmt.Sprintf("diag: malformed feature id %q", feature))
	}
	d := New(TOOLUnsupported, path, span).WithStage(stage)
	d.Feature = feature
	d.Message = fmt.Sprintf("unsupported feature %s: the analysis is incomplete from here", feature)
	return d
}

// correlationID stands for the request's correlation id (Labkit) in GitLab's
// catch-all error, different on every real request: the oracle's fixed one.
const correlationID = "00000000000000000000000000"

// Crash returns a diagnostic of code c (one with Info.Crash), met by stage at
// path and span: what makes GitLab raise rubyError, which nothing rescues.
func Crash(c Code, stage prov.Stage, path prov.Path, span *prov.Span, rubyError, what string) Diagnostic {
	return New(c, path, span).WithStage(stage).WithGitLab("Undefined error ("+correlationID+")").
		WithMessagef("%s: GitLab itself crashes here (%s): pipeline creation answers only its catch-all error, with another id each time, and the CI Lint HTTP 500", what, rubyError)
}

// Internal returns a TOOLInternal diagnostic for err, met by stage. Its
// message is the error's text.
func Internal(stage prov.Stage, err error) Diagnostic {
	if err == nil {
		err = errors.New("unknown internal error")
	}
	return New(TOOLInternal, prov.Path{}, nil).WithStage(stage).WithMessage("internal error: " + err.Error())
}

// WithGitLab returns d with GitLab message msg and Reported set, or, when msg
// is "", with no GitLab message and Reported cleared.
func (d Diagnostic) WithGitLab(msg string) Diagnostic {
	d.GitLab = msg
	d.Reported = msg != ""
	return d
}

// WithGitLabf is WithGitLab with a formatted message.
func (d Diagnostic) WithGitLabf(format string, args ...any) Diagnostic {
	return d.WithGitLab(fmt.Sprintf(format, args...))
}

// WithMessage returns d with Message msg.
func (d Diagnostic) WithMessage(msg string) Diagnostic {
	d.Message = msg
	return d
}

// WithMessagef is WithMessage with a formatted message.
func (d Diagnostic) WithMessagef(format string, args ...any) Diagnostic {
	return d.WithMessage(fmt.Sprintf(format, args...))
}

// WithSeverity returns d with severity s.
func (d Diagnostic) WithSeverity(s Severity) Diagnostic {
	d.Severity = s
	return d
}

// WithStage returns d with stage s.
func (d Diagnostic) WithStage(s prov.Stage) Diagnostic {
	d.Stage = s
	return d
}

// WithDeriv returns d with derivation deriv.
func (d Diagnostic) WithDeriv(deriv *prov.Derivation) Diagnostic {
	d.Deriv = deriv
	return d
}

// WithRelated returns d with r appended to its related sites. d's slice is
// not shared with the result.
func (d Diagnostic) WithRelated(r ...Related) Diagnostic {
	d.Related = append(append([]Related(nil), d.Related...), r...)
	return d
}

// WithFix returns d with s appended to its suggestions. d's slice is not
// shared with the result; spans are copied.
func (d Diagnostic) WithFix(s ...Suggestion) Diagnostic {
	out := append([]Suggestion(nil), d.Fixes...)
	for _, f := range s {
		if f.Span != nil {
			sp := *f.Span
			f.Span = &sp
		}
		out = append(out, f)
	}
	d.Fixes = out
	return d
}

// IsError reports whether d has SeverityError.
func (d Diagnostic) IsError() bool { return d.Severity == SeverityError }

// Fatal reports whether d stops GitLab: an error of the GitLab view
// (Reported) found by a stage that raises on its first error (see
// StopsAtFirst), or on which GitLab crashes.
func (d Diagnostic) Fatal() bool {
	return d.Reported && d.IsError() && (StopsAtFirst(d.Stage) || d.Code.Info().Crash != "")
}

// String returns a one-line summary for debugging and test output:
// "EXT004 error extended build: message [gitlab: …]".
func (d Diagnostic) String() string {
	s := fmt.Sprintf("%s %s %s", d.Code, d.Severity, d.Stage)
	if !d.Path.IsRoot() {
		s += " " + d.Path.Dotted()
	}
	if d.Span != nil {
		s += " " + d.Span.Start.String()
	}
	s += ": " + d.Message
	if d.GitLab != "" {
		s += fmt.Sprintf(" [gitlab: %q]", d.GitLab)
	}
	if !d.Reported {
		s += " (extended)"
	}
	if !d.Certain {
		s += " (uncertain)"
	}
	return s
}

// StopsAtFirst reports whether GitLab stops processing at the first error of
// stage s (processing-pipeline.md §4): load, include, extends and reference
// raise one error; normalisation joins its errors into one; logical
// validation raises on the first failing job; rule evaluation raises too.
// Only the entry stage (StageComposed) collects every error of the stage,
// and then stops before the next stage.
func StopsAtFirst(s prov.Stage) bool { return s != prov.StageComposed }
