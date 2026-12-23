// Upstream: app/validators/json_schemas/codeclimate.json

package render

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// codeQualityEntry is one degradation of a Code Quality report. GitLab's
// schema (codeclimate.json lines 1-35) requires description, fingerprint,
// severity (any string) and location; check_name is an extra property it
// allows.
type codeQualityEntry struct {
	Description string `json:"description"`
	CheckName   string `json:"check_name"`
	Fingerprint string `json:"fingerprint"`
	Severity    string `json:"severity"`
	Location    struct {
		Path  string `json:"path"`
		Lines struct {
			Begin int `json:"begin"`
		} `json:"lines"`
	} `json:"location"`
}

// CodeQuality renders diags as a GitLab Code Quality report, one entry per
// diagnostic in the order given, ending with a newline.
//
// repoPath gives the repository path of a document, "" for one that is no
// file of the repository; such a diagnostic, and one with no position, takes
// entry (the root configuration file) and line 1, the former starting its
// description with where it really is. scrub removes masked values: it is
// applied here too, so that no fingerprint is the hash of one.
//
// The fingerprint hashes the code, the document, the path and the message,
// no line or column. GitLab keeps one degradation per fingerprint, so a repeat
// also hashes its ordinal.
func CodeQuality(diags []diag.Diagnostic, entry string, repoPath func(prov.DocID) string, names DocName, scrub func(string) string) ([]byte, error) {
	out := make([]codeQualityEntry, 0, len(diags))
	seen := map[string]int{}
	for _, d := range diags {
		e := codeQualityEntry{Description: scrub(d.Message), CheckName: d.Code.String(), Severity: codeQualitySeverity(d)}
		e.Location.Path, e.Location.Lines.Begin = entry, 1
		doc, where := entry, ""
		if d.Span != nil && d.Span.IsValid() {
			if p := repoPath(d.Span.Start.Doc); p != "" {
				doc, e.Location.Path, e.Location.Lines.Begin = p, p, int(d.Span.Start.Line)
			} else {
				doc = docText(names, d.Span.Start.Doc)
				where = fmt.Sprintf("%s:%d: ", doc, d.Span.Start.Line)
			}
		}
		key := strings.Join([]string{e.CheckName, scrub(doc), scrub(d.Path.Dotted()), e.Description}, "\x00")
		n := seen[key]
		seen[key] = n + 1
		e.Fingerprint = fmt.Sprintf("%x", sha256.Sum256([]byte(key+"\x00"+strconv.Itoa(n))))
		e.Description = where + e.Description
		out = append(out, e)
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

// codeQualitySeverity maps to GitLab's severities (blocker, critical, major,
// minor, info, unknown: Ci::Reports::CodequalityReports::SEVERITY_PRIORITIES).
func codeQualitySeverity(d diag.Diagnostic) string {
	switch {
	case d.Severity == diag.SeverityError && d.Certain:
		return "critical"
	case d.Severity == diag.SeverityError:
		return "major"
	case d.Severity == diag.SeverityWarning:
		return "minor"
	default:
		return "info"
	}
}
