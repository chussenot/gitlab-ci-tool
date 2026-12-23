package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/explain"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source/gitrepo"
)

// sideNames are the names of diff's sides, in order.
var sideNames = [2]string{"a", "b"}

// diffSide is one side of diff: its label and its run.
type diffSide struct {
	label string
	s     *session
}

// runDiff is `diff A B` and `diff --rev A..B [FILE]` (openspec semantic-diff
// spec, design D13): both sides run every stage as check does and are
// compared at stage composed. The exit code is the worse of the sides' check
// exit codes; whether they differ is in the output.
func runDiff(inv *invocation) (int, error) {
	fs := newFlagSet("diff")
	c := &config{cmd: "diff"}
	c.register(fs)
	rev := fs.String("rev", "", "A..B")
	pos, help, err := parse(fs, inv.args)
	if err != nil {
		return 0, err
	}
	if help {
		fmt.Fprint(inv.stdout, usageText)
		return 0, nil
	}
	format, err := c.checkFormat([]string{"text", "json"}, nil)
	if err != nil {
		return 0, err
	}
	var sides [2]diffSide
	if *rev != "" {
		ra, rb, ok := strings.Cut(*rev, "..")
		if !ok || ra == "" || rb == "" || strings.HasPrefix(rb, ".") {
			return 0, briefUsagef("diff", "--rev %q: want A..B, two revisions", *rev)
		}
		entry := c.file
		if entry == "" && len(pos) > 0 {
			entry = pos[0]
		}
		if entry == "" {
			entry = include.DefaultEntry
		}
		for i, r := range []string{ra, rb} {
			repo, err := gitrepo.Open(inv.ctx, c.dir, r)
			var re *gitrepo.RevisionError
			if errors.As(err, &re) {
				return 0, briefUsagef("diff", "--rev: %v", err)
			}
			if err != nil {
				return 0, failf("--rev: %v", err)
			}
			side := *c
			side.rev = repo
			side.side = sideNames[i]
			s, err := side.run(inv, pos, prov.StageNone)
			if err != nil {
				return 0, err
			}
			sides[i] = diffSide{label: r + ":" + entry, s: s}
		}
	} else {
		if len(pos) != 2 {
			return 0, usagef("diff", "diff needs two entry files, A and B, or --rev A..B [FILE]")
		}
		if c.file != "" {
			return 0, usagef("diff", "-f/--file goes with --rev; without it, give the two entry files")
		}
		for i := range sides {
			side := *c
			side.side = sideNames[i]
			s, err := side.run(inv, pos[i:i+1], prov.StageNone)
			if err != nil {
				return 0, err
			}
			sides[i] = diffSide{label: pos[i], s: s}
		}
	}
	a, b := sides[0], sides[1]
	code := worse(a.s.res.ExitCode, b.s.res.ExitCode)
	d := &explain.Diff{Global: []explain.Change{}, Jobs: []explain.JobDiff{}}
	compared := !stopped(a.s) && !stopped(b.s)
	if compared {
		d = explain.Compare(diffSideOf(a.s), diffSideOf(b.s))
	}
	if format == "json" {
		var data bytes.Buffer
		enc := json.NewEncoder(&data)
		enc.SetEscapeHTML(false) // messages hold <unknown>, as the envelope prints them
		enc.SetIndent("", "  ")
		if err := enc.Encode(diffData{
			Changed: d.Changed, Compared: compared, A: sideData(a), B: sideData(b), Global: d.Global, Jobs: d.Jobs,
		}); err != nil {
			return 0, failf("diff: %v", err)
		}
		// Each side's diagnostics are in data: their documents are the side's.
		_, _ = inv.stdout.Write(render.JSONEnvelope("diff", data.Bytes(), nil, nil))
		return code, nil
	}
	var sb strings.Builder
	for i, x := range sides {
		name := sideNames[i]
		fmt.Fprintf(&sb, "%s: %s (%s)\n", name, x.label, verdict(x.s.res.ExitCode))
		if text := render.Diagnostics(x.s.res.Diags.All(), x.s.names); text != "" {
			fmt.Fprintf(inv.stderr, "%s: %s\n  %s\n", name, x.label, strings.ReplaceAll(strings.TrimSuffix(text, "\n"), "\n", "\n  "))
		}
	}
	sb.WriteString("\n")
	switch {
	case !compared:
		for i, x := range sides {
			if stopped(x.s) {
				fmt.Fprintf(&sb, "Not compared: %s failed: %s\n", sideNames[i], failure(x.s))
			}
		}
	case !d.Changed:
		sb.WriteString("No difference: both configurations compose to the same values.\n")
	default:
		sb.WriteString(d.Text())
	}
	_, _ = fmt.Fprint(inv.stdout, sb.String())
	return code, nil
}

// worse is the worse of two check exit codes: 1 over 2 over 0.
func worse(a, b int) int {
	switch {
	case a == diag.ExitInvalid || b == diag.ExitInvalid:
		return diag.ExitInvalid
	case a == diag.ExitIncomplete || b == diag.ExitIncomplete:
		return diag.ExitIncomplete
	}
	return max(a, b)
}

// stopped reports a side stopped by a fatal error: GitLab's Config raised,
// so there is no composed configuration to compare.
func stopped(s *session) bool { return s.res.Failed() || s.res.Composed() == nil }

// failure is the GitLab message of a stopped side's fatal error.
func failure(s *session) string {
	if s.res.Diags.LintHTTP500() { // the CI Lint shows no error
		return "the CI Lint answers HTTP 500"
	}
	if d, ok := s.res.Diags.Fatal(); ok {
		if d.GitLab != "" {
			return d.GitLab
		}
		return d.Message
	}
	return "no composed configuration"
}

func diffSideOf(s *session) explain.DiffSide {
	return explain.DiffSide{Composed: s.res.Composed(), Merged: s.res.Merged(), Graph: s.graph}
}

func verdict(code int) string {
	switch code {
	case diag.ExitValid:
		return "valid"
	case diag.ExitInvalid:
		return "invalid"
	case diag.ExitIncomplete:
		return "incomplete"
	}
	return "error"
}

type diffSideData struct {
	Label       string          `json:"label"`
	Verdict     string          `json:"verdict"`
	ExitCode    int             `json:"exit_code"`
	Diagnostics json.RawMessage `json:"diagnostics"`
}

type diffData struct {
	Changed  bool              `json:"changed"`
	Compared bool              `json:"compared"`
	A        diffSideData      `json:"a"`
	B        diffSideData      `json:"b"`
	Global   []explain.Change  `json:"global"`
	Jobs     []explain.JobDiff `json:"jobs"`
}

func sideData(x diffSide) diffSideData {
	code := x.s.res.ExitCode
	return diffSideData{Label: x.label, Verdict: verdict(code), ExitCode: code, Diagnostics: render.DiagnosticsJSON(x.s.res.Diags.All(), x.s.names)}
}
