package keyword_test

import (
	"errors"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/logic"
	"github.com/chussenot/gitlab-ci-tool/internal/normalize"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// wholeKnown are the complete cases (no TOOL diagnostic) whose result does
// not match GitLab's yet, with the reason.
var wholeKnown = map[string]string{}

// wholeMustMatch are cases that must match GitLab exactly: those of the
// stage-8 dependencies check (four errors, two valid).
var wholeMustMatch = map[string]bool{
	"keywords/keyword-other-3ecbb224": true, "keywords/keyword-other-a87dafb7": true,
	"keywords/keyword-other-cb680d2d": true, "keywords/keyword-other-fa1924a0": true,
	"keywords/keyword-other-740c891d": true, "keywords/keyword-other-c3f6298b": true,
}

// wholeOutcome compares Entry::Root and the logical validation on a case's
// merged configuration with GitLab's recording: errors, warnings, composed
// stages and jobs. It returns "" when they are equal, else the first
// difference.
func wholeOutcome(f fixture, res *entry.Result, logical []diag.Diagnostic) string {
	if got, want := gitlabErrors(res, logical), f.exp.Errors; !equalStrings(got, want) {
		return "errors " + quoteAll(got) + ", GitLab " + quoteAll(want)
	}
	if got := res.WarningMessages(); !equalStrings(got, f.exp.Warnings) && len(got)+len(f.exp.Warnings) > 0 {
		return "warnings " + quoteAll(got) + ", GitLab " + quoteAll(f.exp.Warnings)
	}
	if f.exp.Composed.Kind == compat.Null {
		return ""
	}
	for _, k := range []string{"stages", "jobs"} {
		exp, _ := f.exp.Composed.Get(k)
		if d := compat.Diff(exp, toValue(res.Root.Child(k).Value())); d != "" {
			return "composed " + k + ": " + d
		}
	}
	return ""
}

// gitlabErrors is GitLab's errors: the entry stage's, else the first logical
// error, which GitLab raises.
func gitlabErrors(res *entry.Result, logical []diag.Diagnostic) []string {
	if got := res.Messages(); len(got) > 0 {
		return got
	}
	for _, d := range logical {
		if m := d.Code.Mnemonic(); m == "LOG" || m == "NRM" {
			return []string{d.GitLab}
		}
	}
	return nil
}

// logicalComplete reports whether no logical TOOL diagnostic comes before
// GitLab's first logical error (or at all, when there is none).
func logicalComplete(logical []diag.Diagnostic) bool {
	for _, d := range logical {
		if d.Code == diag.TOOLUnsupported {
			return false
		}
		if d.Code.Mnemonic() == "LOG" {
			return true
		}
	}
	return true
}

func quoteAll(s []string) string {
	q := make([]string, len(s))
	for i, x := range s {
		q[i] = "\"" + x + "\""
	}
	return "[" + strings.Join(q, " ") + "]"
}

// subsequence reports whether every certain diagnostic of got appears in
// want, in order.
func subsequence(got []string, want []string) bool {
	i := 0
	for _, g := range got {
		for i < len(want) && want[i] != g {
			i++
		}
		if i == len(want) {
			return false
		}
		i++
	}
	return true
}

// TestWholeConfigurationAgainstGitLab runs Entry::Root on the merged
// configuration of every keywords case GitLab reached the entry stage on. A
// complete result (no TOOL diagnostic) must be GitLab's exactly: errors in
// text, count and order (an inherited node's error once per holder),
// warnings, composed stages and jobs. An incomplete one must not report a
// certain error GitLab does not.
func TestWholeConfigurationAgainstGitLab(t *testing.T) {
	var match, incomplete, failing, before int
	tools := map[string]int{}
	var failed []string
	var cases [][2]string
	for _, name := range fixtureNames(t, "*") {
		cases = append(cases, [2]string{"keywords", name})
	}
	entryCases, _ := filepath.Glob(filepath.Join("..", "..", "..", "testdata", "compat", "entry", "*.txtar"))
	for _, p := range entryCases {
		cases = append(cases, [2]string{"entry", strings.TrimSuffix(filepath.Base(p), ".txtar")})
	}
	if len(entryCases) == 0 {
		t.Fatal("no case in testdata/compat/entry")
	}
	for _, c := range cases {
		name := c[0] + "/" + c[1]
		f, err := tryLoadCase(c[0], c[1])
		if errors.Is(err, errStages) {
			before++ // the tool stopped before the entry stage (GitLab too: the replay checks it)
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		res := entry.Run(keyword.Root, f.merged, entry.Options{Profile: f.profile})
		if res.Value() != nil {
			checkComposed(t, res.Value())
		}
		var logical []diag.Diagnostic
		if !res.Raised && len(res.Errors) == 0 {
			nr := normalize.Run(res.Root.Child("jobs").Value(), f.profile)
			if msg, _ := nr.Message(); len(nr.Errors) > 0 {
				logical = []diag.Diagnostic{diag.New(diag.NRMMatrixVariable, prov.Path{}, nil).WithGitLab(msg.String())}
			} else {
				logical = logic.Validate(res, nr.Jobs, nr.Shared)
			}
		}
		why := wholeOutcome(f, res, logical)
		if wholeMustMatch[name] && (why != "" || !res.Complete() || !logicalComplete(logical)) {
			t.Errorf("%s: must match GitLab exactly: complete %v, %s", name, res.Complete() && logicalComplete(logical), why)
		}
		switch {
		case !res.Complete() || !logicalComplete(logical):
			incomplete++
			var certain []string
			for _, d := range append(append([]diag.Diagnostic(nil), res.Tools...), logical...) {
				if d.Code == diag.TOOLUnsupported {
					tools[d.Feature]++
				}
			}
			for _, d := range res.Errors {
				if d.Certain {
					certain = append(certain, d.GitLab)
				}
			}
			for _, d := range logical {
				if d.Certain && d.Code.Mnemonic() == "LOG" {
					certain = append(certain, d.GitLab)
					break // GitLab raises at the first
				}
			}
			if !subsequence(certain, f.exp.Errors) {
				t.Errorf("%s: incomplete, and certain errors %q are not among GitLab's %q", name, certain, f.exp.Errors)
			}
		case why == "":
			match++
			if r, ok := wholeKnown[name]; ok {
				t.Errorf("%s: matches GitLab now; remove it from wholeKnown (%s)", name, r)
			}
		default:
			failing++
			failed = append(failed, name)
			if _, ok := wholeKnown[name]; !ok {
				t.Errorf("%s: %s", name, why)
			}
		}
	}
	feats := make([]string, 0, len(tools))
	for k, v := range tools {
		feats = append(feats, k+"="+itoa(v))
	}
	sort.Strings(feats)
	t.Logf("whole configurations: %d match GitLab exactly, %d incomplete (TOOL %s), %d failing %v, %d stopped before the entry stage",
		match, incomplete, strings.Join(feats, " "), failing, failed, before)
}

func itoa(i int) string {
	s := ""
	for ; i >= 10; i /= 10 {
		s = string(rune('0'+i%10)) + s
	}
	return string(rune('0'+i)) + s
}
