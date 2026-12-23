package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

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
	format, err := c.checkFormat([]string{"text", "json", "gitlab", "codequality"}, nil)
	if err != nil {
		return 0, err
	}
	s, err := c.run(inv, pos, prov.StageNone)
	if err != nil {
		return 0, err
	}
	// Design D1: 0 only when stages 1–8 ran, nothing was out of scope and no
	// error is in the GitLab view; 1 on a certain error; 2 otherwise.
	code := exitFor(s)
	complete := s.res.Complete && !s.res.Diags.Incomplete()
	if format == "gitlab" {
		data, code, err := lintAnswer(s, code)
		if err != nil {
			return 0, err
		}
		_, _ = fmt.Fprintf(inv.stdout, "%s\n", data)
		return code, nil
	}
	if format == "codequality" {
		diags := s.res.Diags.All()
		if c.injections == "" {
			// "No injection file was given" is about the run, not a finding in
			// the code: in a merge request it would show on every project.
			diags = slices.DeleteFunc(diags, func(d diag.Diagnostic) bool { return d.Code == diag.TOOLInjections })
		}
		data, err := render.CodeQuality(diags, s.entry, s.repoPath, s.names, inv.secrets.scrub)
		if err != nil {
			return 0, failf("check: %v", err)
		}
		_, _ = inv.stdout.Write(data)
		return code, nil
	}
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
	sb.WriteString("\n")
	switch code {
	case diag.ExitValid:
		sb.WriteString("The configuration is valid: every stage ran and nothing out of scope was met.\n")
	case diag.ExitInvalid:
		sb.WriteString("The configuration is invalid.\n")
	}
	if nc := notChecked(s); len(nc) > 0 {
		sb.WriteString("Not checked (the result may differ from GitLab's, so this configuration is not reported as valid):\n")
		for _, m := range nc {
			sb.WriteString("  - " + m + "\n")
		}
	} else if code == diag.ExitIncomplete {
		sb.WriteString("The GitLab view holds only uncertain errors: this configuration is not reported as valid.\n")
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
	Verdict    string         `json:"verdict"`
	ExitCode   int            `json:"exit_code"`
	Complete   bool           `json:"complete"`
	GitLabView []checkMessage `json:"gitlab_view"`
	NotChecked []string       `json:"not_checked"`
}

// notChecked is what the analysis left unchecked: the message of each
// diagnostic whose code makes it incomplete (an unsupported feature, an
// unreadable source), in diagnostic order.
func notChecked(s *session) []string {
	out := []string{}
	for _, d := range s.res.Diags.All() {
		if d.Code.Info().Incomplete {
			out = append(out, d.Message)
		}
	}
	return out
}

func newCheckData(s *session, code int, complete bool) checkData {
	d := checkData{ExitCode: code, Complete: complete, GitLabView: []checkMessage{}, NotChecked: notChecked(s)}
	switch code {
	case diag.ExitValid:
		d.Verdict = "valid"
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

// repoPath is the path of a document that is a file of the repository, "" for
// any other (an external include, the context file).
func (s *session) repoPath(id prov.DocID) string {
	for _, d := range s.res.Registry.Docs() {
		if d.ID == id && d.Project == "" && (d.Kind == source.KindRoot || d.Kind == source.KindLocal) {
			return d.Location
		}
	}
	return ""
}
