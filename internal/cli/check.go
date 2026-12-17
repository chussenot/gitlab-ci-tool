package cli

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
)

// noValidation is said by every check: slice 1 composes and merges the
// configuration but does not validate keywords, so no result of check is
// "valid".
const noValidation = "Keyword validation is not implemented in this slice: this configuration is not reported as valid."

func runCheck(inv *invocation) (int, error) {
	fs := newFlagSet("check")
	c := &config{cmd: "check"}
	c.register(fs)
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	if c.format == "gitlab" {
		return 0, failf("--format gitlab (the CI Lint JSON) is not implemented in this slice: it arrives with keyword validation")
	}
	format, err := c.checkFormat([]string{"text", "json"}, nil)
	if err != nil {
		return 0, err
	}
	s, err := c.run(inv, pos, prov.StageNone)
	if err != nil {
		return 0, err
	}
	noteTypedRewrites(s.res)
	// The one exit code check never has in this slice is 0.
	code := exitFor(s)
	if code == diag.ExitValid {
		code = diag.ExitIncomplete
	}
	complete := s.res.Complete && !s.res.Diags.Incomplete()
	if format == "json" {
		data, err := json.MarshalIndent(newCheckData(s, code, complete), "", "  ")
		if err != nil {
			return 0, failf("check: %v", err)
		}
		envelope(inv, s, "check", data)
		return code, nil
	}
	var sb strings.Builder
	sb.WriteString("GitLab view\n-----------\n")
	view := s.res.Diags.GitLabView()
	if len(view) == 0 {
		sb.WriteString("  nothing reported\n")
	}
	for _, d := range view {
		sb.WriteString("  " + d.Severity.String() + ": " + strings.ReplaceAll(d.GitLab, "\n", "\n  ") + "\n")
		if !d.Certain {
			sb.WriteString("    (uncertain: an unsupported feature or an unreadable source comes before it)\n")
		}
	}
	sb.WriteString("\nExtended view\n-------------\n")
	if text := render.Diagnostics(s.res.Diags.All(), s.names); text == "" {
		sb.WriteString("  nothing reported\n")
	} else {
		sb.WriteString("  " + strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n  ") + "\n")
	}
	sb.WriteString("\n" + noValidation + "\n")
	if !complete {
		sb.WriteString("The analysis is also incomplete: an unsupported feature or an unreadable source was met, so the result may differ from GitLab's.\n")
	}
	_, _ = fmt.Fprint(inv.stdout, sb.String())
	return code, nil
}

type checkMessage struct {
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Certain  bool   `json:"certain"`
}

type checkData struct {
	Verdict           string         `json:"verdict"`
	ExitCode          int            `json:"exit_code"`
	KeywordValidation string         `json:"keyword_validation"`
	Complete          bool           `json:"complete"`
	GitLabView        []checkMessage `json:"gitlab_view"`
}

func newCheckData(s *session, code int, complete bool) checkData {
	d := checkData{ExitCode: code, KeywordValidation: "not-implemented", Complete: complete, GitLabView: []checkMessage{}}
	switch code {
	case diag.ExitInvalid:
		d.Verdict = "invalid"
	case diag.ExitError:
		d.Verdict = "error"
	default:
		d.Verdict = "incomplete"
	}
	for _, g := range s.res.Diags.GitLabView() {
		d.GitLabView = append(d.GitLabView, checkMessage{Severity: g.Severity.String(), Message: g.GitLab, Certain: g.Certain})
	}
	return d
}
