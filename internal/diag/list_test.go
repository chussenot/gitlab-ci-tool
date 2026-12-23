package diag

import (
	"errors"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

func span(line int32) *prov.Span {
	return &prov.Span{
		Start: prov.Pos{Line: line, Col: 1, Offset: 0},
		End:   prov.Pos{Line: line, Col: 2, Offset: 1},
	}
}

func root() prov.Path { return prov.Path{} }

func TestNewDefaults(t *testing.T) {
	sp := span(3)
	d := New(EXTCircular, root().Key("build"), sp)
	sp.Start.Line = 99
	if d.Span.Start.Line != 3 {
		t.Error("New did not copy the span")
	}
	if d.Severity != SeverityError || d.Stage != prov.StageExtended || d.Message != "Circular extends chain" {
		t.Errorf("defaults: %v", d)
	}
	if d.Reported || !d.Certain || d.GitLab != "" {
		t.Errorf("Reported %v Certain %v GitLab %q", d.Reported, d.Certain, d.GitLab)
	}
	d = d.WithGitLabf("%s: circular dependency detected in `extends`", "build")
	if !d.Reported || d.GitLab != "build: circular dependency detected in `extends`" {
		t.Errorf("WithGitLabf: %v", d)
	}
	if d.WithGitLab("").Reported {
		t.Error("WithGitLab(\"\") left Reported set")
	}
}

func TestWithCopies(t *testing.T) {
	a := New(LINTDuplicateKey, root(), nil).WithRelated(Related{Label: "first"})
	b := a.WithRelated(Related{Label: "second"})
	c := a.WithRelated(Related{Label: "third"})
	if len(a.Related) != 1 || b.Related[1].Label != "second" || c.Related[1].Label != "third" {
		t.Errorf("WithRelated shares storage: %v %v %v", a.Related, b.Related, c.Related)
	}
	sp := span(1)
	f := a.WithFix(Suggestion{Message: "rename", Span: sp, Replacement: "x"})
	sp.Start.Line = 7
	if f.Fixes[0].Span.Start.Line != 1 || len(a.Fixes) != 0 {
		t.Error("WithFix did not copy")
	}
}

func TestUnsupportedAndInternal(t *testing.T) {
	d := Unsupported("include.project", prov.StageIncluded, root().Key("include").Index(0), nil)
	if d.Code != TOOLUnsupported || d.Feature != "include.project" || d.Stage != prov.StageIncluded || d.Reported {
		t.Errorf("Unsupported: %v", d)
	}
	if !strings.Contains(d.Message, "include.project") {
		t.Error(d.Message)
	}
	i := Internal(prov.StageExtended, errors.New("boom"))
	if i.Code != TOOLInternal || i.Message != "internal error: boom" {
		t.Errorf("Internal: %v", i)
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("malformed feature id accepted")
			}
		}()
		Unsupported("Not An Id", prov.StageIncluded, root(), nil)
	}()
}

func TestAddWithoutStagePanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("LINT diagnostic without a stage was recorded")
		}
	}()
	var l List
	l.Add(New(LINTDuplicateKey, root(), nil))
}

// gl returns a GitLab-view error of code c.
func gl(c Code) Diagnostic { return New(c, root(), nil).WithGitLab("msg " + string(c)) }

func reported(ds []Diagnostic) []Code {
	var out []Code
	for _, d := range ds {
		if d.Reported {
			out = append(out, d.Code)
		}
	}
	return out
}

func codes(ds []Diagnostic) string {
	var s []string
	for _, d := range ds {
		s = append(s, string(d.Code))
	}
	return strings.Join(s, " ")
}

func TestFatalStopsLaterReports(t *testing.T) {
	var l List
	l.Add(New(LINTDuplicateKey, root(), nil).WithStage(prov.StageLoaded))
	l.Add(gl(SRCNotFound))
	got := l.Add(gl(EXTCircular))
	if got.Reported {
		t.Error("error after a fatal include error is still reported")
	}
	if got.GitLab == "" {
		t.Error("marking dropped the GitLab message")
	}
	if !l.HasFatal() {
		t.Error("HasFatal false")
	}
	if f, ok := l.Fatal(); !ok || f.Code != SRCNotFound {
		t.Errorf("Fatal() = %v, %v", f, ok)
	}
	if v := codes(l.GitLabView()); v != "SRC001" {
		t.Errorf("GitLab view %q", v)
	}
	if v := codes(l.Extended()); v != "LINT001 EXT004" {
		t.Errorf("extended view %q", v)
	}
	if v := codes(l.All()); v != "LINT001 SRC001 EXT004" {
		t.Errorf("all %q", v)
	}
}

// TestCrash: what GitLab found before it crashes is lost, in any stage; an
// uncertain crash takes nothing back; the CI Lint has no result.
func TestCrash(t *testing.T) {
	crash := Crash(YAMLBinaryJoin, prov.StageLogic, root(), nil, "Encoding::CompatibilityError", "x")
	warning := gl(KEYWarning).WithSeverity(SeverityWarning)
	var l List
	l.Add(warning)
	l.Add(crash)
	l.Add(gl(LOGCycle))
	if f, ok := l.Fatal(); !ok || f.Code != YAMLBinaryJoin || codes(l.GitLabView()) != "YAML011" || l.ExitCode(true) != ExitInvalid {
		t.Errorf("Fatal() = %v, %v, GitLab view %v", f, ok, l.GitLabView())
	}
	l = List{}
	l.Add(warning)
	l.Add(Unsupported("expr", prov.StageComposed, root(), nil))
	l.Add(crash)
	if codes(l.GitLabView()) != "KEY016 YAML011" || l.ExitCode(true) != ExitIncomplete {
		t.Errorf("uncertain: GitLab view %v", l.GitLabView())
	}
	l = List{Lint: true}
	if d := l.Add(crash); d.Code != TOOLUnsupported || d.Feature != "yaml.tags" || d.Reported || l.ExitCode(true) != ExitIncomplete {
		t.Errorf("lint: %v", d)
	}
	// A known crash empties the CI Lint's view, errors found after it included;
	// one behind an incomplete code is not known.
	l = List{Lint: true}
	l.Add(warning)
	l.Add(crash)
	l.Add(gl(SRCNotFound))
	if l.CheckLintAnswer(25); len(l.GitLabView()) != 0 || len(l.All()) != 3 || l.ExitCode(true) != ExitIncomplete {
		t.Errorf("lint, known crash: GitLab view %v", l.GitLabView())
	}
	if !l.LintHTTP500() {
		t.Error("lint, known crash: no HTTP 500")
	}
	l = List{Lint: true}
	l.AnswerNotJSON("a job", prov.StageLogic, root(), nil)
	if !l.LintHTTP500() {
		t.Error("lint, answer not JSON: no HTTP 500")
	}
	l = List{Lint: true}
	l.Add(warning)
	l.Add(Unsupported("expr", prov.StageComposed, root(), nil))
	l.Add(crash)
	if l.LintHTTP500() {
		t.Error("lint, uncertain crash: HTTP 500")
	}
	if l.CheckLintAnswer(25); codes(l.GitLabView()) != "KEY016" {
		t.Errorf("lint, uncertain crash: GitLab view %v", l.GitLabView())
	}
}

func TestFatalSameStageStillStops(t *testing.T) {
	var l List
	l.Add(gl(INCInvalidEntry))
	if d := l.Add(gl(INCMaxIncludes)); d.Reported {
		t.Error("second include error reported: GitLab raises the first")
	}
}

func TestWarningsAreNotFatal(t *testing.T) {
	var l List
	l.Add(gl(SRCNotFound).WithSeverity(SeverityWarning))
	if d := l.Add(gl(EXTCircular)); !d.Reported {
		t.Error("a warning stopped the GitLab view")
	}
}

// composedError stands for a KEY diagnostic (entry stage), registered later.
func composedError() Diagnostic {
	return gl(SRCNotFound).WithStage(prov.StageComposed)
}

func TestEntryStageCollectsAll(t *testing.T) {
	var l List
	l.Add(composedError())
	second := l.Add(composedError())
	later := l.Add(gl(EXTCircular).WithStage(prov.StageLogic))
	if !second.Reported {
		t.Error("second entry-stage error not reported: the entry stage collects all")
	}
	if later.Reported {
		t.Error("logic-stage error reported after entry-stage errors")
	}
	if !l.HasFatal() {
		t.Error("HasFatal false after entry errors")
	}
	if _, ok := l.Fatal(); ok {
		t.Error("Fatal() reports a stop: entry errors do not stop the stage and the logic error was not reported")
	}
}

func TestIncompleteMakesLaterUncertain(t *testing.T) {
	var l List
	before := l.Add(New(LINTDuplicateKey, root(), nil).WithStage(prov.StageLoaded))
	u := l.Add(Unsupported("include.project", prov.StageIncluded, root(), nil))
	after := l.Add(gl(EXTCircular))
	if !before.Certain || !u.Certain || after.Certain {
		t.Errorf("certain: before %v unsupported %v after %v", before.Certain, u.Certain, after.Certain)
	}
	if !after.Reported {
		t.Error("an uncertain error is still part of the GitLab view")
	}
	if !l.Incomplete() {
		t.Error("Incomplete false")
	}
	if got := reported(l.All()); len(got) != 1 {
		t.Errorf("reported %v", got)
	}
}

func TestExitCode(t *testing.T) {
	for _, tc := range []struct {
		name     string
		add      []Diagnostic
		complete bool
		want     int
	}{
		{"empty", nil, true, ExitValid},
		{"empty incomplete", nil, false, ExitIncomplete},
		{"extended only", []Diagnostic{New(LINTDuplicateKey, root(), nil).WithStage(prov.StageLoaded)}, true, ExitValid},
		{"certain error", []Diagnostic{gl(EXTCircular)}, true, ExitInvalid},
		{"certain error, incomplete", []Diagnostic{gl(EXTCircular)}, false, ExitInvalid},
		{"error then unsupported", []Diagnostic{gl(SRCNotFound), Unsupported("extends", prov.StageExtended, root(), nil)}, true, ExitInvalid},
		{"unsupported then error", []Diagnostic{Unsupported("include.project", prov.StageIncluded, root(), nil), gl(EXTCircular)}, true, ExitIncomplete},
		{"unsupported", []Diagnostic{Unsupported("include.project", prov.StageIncluded, root(), nil)}, true, ExitIncomplete},
		{"read error", []Diagnostic{New(SRCRead, root(), nil)}, true, ExitIncomplete},
		{"internal", []Diagnostic{gl(EXTCircular), Internal(prov.StageExtended, nil)}, true, ExitError},
		{"gitlab warning", []Diagnostic{gl(SRCNotFound).WithSeverity(SeverityWarning)}, true, ExitValid},
	} {
		var l List
		l.AddAll(tc.add...)
		if got := l.ExitCode(tc.complete); got != tc.want {
			t.Errorf("%s: ExitCode = %d, want %d", tc.name, got, tc.want)
		}
	}
}

func TestString(t *testing.T) {
	d := New(EXTCircular, root().Key("build"), span(2)).WithGitLab("x")
	want := `EXT004 error extended build doc0:2:1: Circular extends chain [gitlab: "x"]`
	if got := d.String(); got != want {
		t.Errorf("String() = %q, want %q", got, want)
	}
}
