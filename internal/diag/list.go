package diag

import (
	"fmt"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// Exit codes of `check` (architecture.md §7).
const (
	// ExitValid: valid, and the analysis was complete.
	ExitValid = 0
	// ExitInvalid: at least one certain GitLab-view error.
	ExitInvalid = 1
	// ExitIncomplete: no certain error, but an unsupported feature or an
	// unavailable source prevented a full analysis.
	ExitIncomplete = 2
	// ExitError: a usage error or an internal error.
	ExitError = 3
)

// List collects the diagnostics of one run in evaluation order, which is
// GitLab's order because the engine runs the stages in GitLab's order. Every
// stage records through Add, so the marking rules of architecture.md §3 and
// §6.1 are applied identically everywhere:
//
//   - Reported: once a GitLab-view error has been recorded by a stage that
//     stops at its first error (StopsAtFirst), every later diagnostic is
//     recorded with Reported false: GitLab would have stopped before it.
//     After a GitLab-view error of the entry stage (StageComposed), which
//     collects all its errors, later diagnostics of that stage stay reported
//     and diagnostics of later stages are not.
//   - Certain: once a diagnostic whose code is Incomplete (an unsupported
//     feature, an unreadable source) has been recorded, every later
//     diagnostic is recorded with Certain false. The incomplete diagnostic
//     itself stays certain.
//   - Crash: when GitLab crashes (Info.Crash), its catch-all error is the only
//     one: what was recorded before it leaves the GitLab view too. With Lint
//     set the crash is recorded as TOOLUnsupported and, when it is certain
//     that GitLab reaches it, CheckLintAnswer empties the GitLab view.
//
// The zero List is empty and ready to use. A List is not safe for concurrent
// use.
type List struct {
	// Lint says that the CI Lint is analysed, which returns no result when
	// GitLab crashes. Set it before the first Add.
	Lint bool

	diags []Diagnostic
	// fatal is the index of the first fatal diagnostic (Diagnostic.Fatal),
	// meaningful when hasFatal is set.
	fatal    int
	hasFatal bool
	// invalidAt is the stage of the first GitLab-view error of a collecting
	// stage, StageNone when there is none.
	invalidAt prov.Stage
	// incomplete is set by the first Incomplete code.
	incomplete bool
	internal   bool
	// crashed says that, with Lint set, the CI Lint certainly answers HTTP 500
	// (GitLab crashes, or cannot write its answer): it shows no message.
	crashed bool
}

// Add applies the marking rules to d, records it and returns it as recorded.
// Add panics if d's code is not registered or d has no valid stage: both are
// programming errors (a LINT or TOOL diagnostic needs WithStage).
func (l *List) Add(d Diagnostic) Diagnostic {
	info := d.Code.Info()
	if !d.Stage.IsValid() {
		panic(fmt.Sprintf("diag: %s recorded without a stage (use WithStage)", d.Code))
	}
	if info.Crash != "" && l.Lint {
		l.crashed = l.crashed || d.Reported && d.Certain && !l.incomplete && !l.hasFatal &&
			(l.invalidAt == prov.StageNone || d.Stage <= l.invalidAt)
		tool := Unsupported(info.Crash, d.Stage, d.Path, d.Span).WithSeverity(SeverityError)
		tool.Message, tool.Related, tool.Deriv = d.Message, d.Related, d.Deriv
		return l.Add(tool)
	}
	if d.Reported && (l.hasFatal || l.invalidAt != prov.StageNone && d.Stage > l.invalidAt) {
		d.Reported = false
	}
	if l.incomplete {
		d.Certain = false
	}
	if d.Reported && d.IsError() {
		switch {
		case d.Fatal():
			l.fatal, l.hasFatal = len(l.diags), true
		case l.invalidAt == prov.StageNone:
			l.invalidAt = d.Stage
		}
	}
	if info.Crash != "" && d.Reported && d.Certain {
		for i := range l.diags {
			l.diags[i].Reported = false
		}
	}
	if info.Incomplete {
		l.incomplete = true
	}
	if d.Code == TOOLInternal {
		l.internal = true
	}
	l.diags = append(l.diags, d)
	return d
}

// AddAll records each of ds in order, as Add does.
func (l *List) AddAll(ds ...Diagnostic) {
	for _, d := range ds {
		l.Add(d)
	}
}

// CheckLintAnswer ends the list of a CI Lint run, once every stage has recorded
// its diagnostics. After a known crash the CI Lint answers HTTP 500: every
// message leaves the GitLab view. Otherwise a message of the answer that is not
// valid UTF-8 (it holds a !!binary string) makes it AnswerNotJSON. The answer
// holds every error and the first maxWarnings warnings.
func (l *List) CheckLintAnswer(maxWarnings int) {
	if l.crashed {
		for i := range l.diags {
			l.diags[i].Reported = false
		}
		return
	}
	warnings := 0
	for _, d := range l.GitLabView() {
		if !d.IsError() {
			if warnings++; warnings > maxWarnings {
				continue
			}
		}
		if utf8.ValidString(d.GitLab) {
			continue
		}
		l.AnswerNotJSON("a message", d.Stage, d.Path, d.Span)
		return
	}
}

// AnswerNotJSON records as TOOLUnsupported that holder, a part of the CI Lint
// answer, holds a !!binary string that is not valid UTF-8, so the answer cannot
// be written as JSON. With Lint set GitLab answers HTTP 500 and none of its
// messages: they all leave the GitLab view.
func (l *List) AnswerNotJSON(holder string, stage prov.Stage, path prov.Path, span *prov.Span) {
	why := "the answer cannot be written as JSON"
	if l.Lint {
		why = "the CI Lint answers HTTP 500, because it cannot write its answer as JSON"
		l.crashed = true
		for i := range l.diags {
			l.diags[i].Reported = false
		}
		if l.hasFatal { // its message is not GitLab's answer either
			l.fatal = len(l.diags)
		}
	}
	l.Add(Unsupported("yaml.tags", stage, path, span).WithSeverity(SeverityError).
		WithMessage(holder + " holds a !!binary string that is not valid UTF-8: " + why))
}

// LintHTTP500 reports that, with Lint set, the CI Lint certainly answers HTTP
// 500: the GitLab view is empty, although Fatal may still return the error the
// run stopped at, which the CI Lint does not show.
func (l *List) LintHTTP500() bool { return l.crashed }

// Len returns the number of diagnostics recorded.
func (l *List) Len() int { return len(l.diags) }

// All returns every diagnostic, in evaluation order: the extended view. The
// slice is newly allocated.
func (l *List) All() []Diagnostic { return append([]Diagnostic(nil), l.diags...) }

// GitLabView returns the diagnostics GitLab would report (Reported), in
// evaluation order. The slice is newly allocated.
func (l *List) GitLabView() []Diagnostic {
	var out []Diagnostic
	for _, d := range l.diags {
		if d.Reported {
			out = append(out, d)
		}
	}
	return out
}

// Extended returns the diagnostics GitLab would not report (Reported false),
// in evaluation order: what the tool adds to the GitLab view. The slice is
// newly allocated.
func (l *List) Extended() []Diagnostic {
	var out []Diagnostic
	for _, d := range l.diags {
		if !d.Reported {
			out = append(out, d)
		}
	}
	return out
}

// HasFatal reports whether GitLab would reject the configuration: a
// GitLab-view error has been recorded, by a stage that stops at it or by the
// entry stage.
func (l *List) HasFatal() bool { return l.hasFatal || l.invalidAt != prov.StageNone }

// Fatal returns the diagnostic GitLab stops at (the first fatal one, see
// Diagnostic.Fatal) and true, or false when no stage has stopped. Errors of
// the entry stage do not stop it: see HasFatal.
func (l *List) Fatal() (Diagnostic, bool) {
	if !l.hasFatal {
		return Diagnostic{}, false
	}
	return l.diags[l.fatal], true
}

// Incomplete reports whether an Incomplete code (an unsupported feature, an
// unreadable source) has been recorded.
func (l *List) Incomplete() bool { return l.incomplete }

// ExitCode returns the exit status of `check` (architecture.md §7). complete
// is the caller's own verdict on the analysis (false when, for example, a
// stage was skipped); the list's Incomplete codes count too.
//
//   - ExitError (3) when an internal error (TOOLInternal) was recorded;
//   - ExitInvalid (1) when a certain error is in the GitLab view;
//   - ExitIncomplete (2) when the analysis is incomplete or the GitLab view
//     only has uncertain errors;
//   - ExitValid (0) otherwise.
func (l *List) ExitCode(complete bool) int {
	if l.internal {
		return ExitError
	}
	uncertain := false
	for _, d := range l.diags {
		if d.Reported && d.IsError() {
			if d.Certain {
				return ExitInvalid
			}
			uncertain = true
		}
	}
	if !complete || l.incomplete || uncertain {
		return ExitIncomplete
	}
	return ExitValid
}
