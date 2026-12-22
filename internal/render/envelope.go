package render

import (
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// SchemaV1 is the value of the "schema" member of every JSON output.
const SchemaV1 = "gitlab-ci-tool/v1"

// JSONEnvelope wraps the output of a command: the one shape of every
// `--format json` output. It is a JSON object with these members, in this
// order, indented by two spaces, ending with a newline:
//
//	{
//	  "schema": "gitlab-ci-tool/v1",
//	  "command": "<command>",
//	  "data": <data>,
//	  "diagnostics": [ <diagnostic>, … ]
//	}
//
// "command" names what produced the output ("dump", "check", …). "data" is
// the command's own result, a JSON value such as MergedJSON's or
// ProvenanceJSON's output, embedded as given (re-indented); nil data gives
// null. data must be valid JSON: JSONEnvelope does not parse it.
//
// "diagnostics" lists diags in the order given (evaluation order: the extended
// view, which contains the GitLab view; "reported" tells which of them GitLab
// would print), [] when none. A diagnostic is:
//
//	{
//	  "code": "EXT004",
//	  "severity": "error",
//	  "stage": "extended",
//	  "message": "<the tool's wording>",
//	  "gitlab_message": "<GitLab's exact text>" | null,
//	  "reported": true,
//	  "certain": true,
//	  "path": "build.script[0]",
//	  "span": <span> | null,
//	  "related": [ {"label": "first definition", "path": "…", "span": <span>}, … ]
//	}
//
// "severity" is error, warning or info; "stage" a prov.Stage name; "path" the
// dotted form of the offending value's path ("" for the whole document);
// "gitlab_message" is null when GitLab does not report the condition;
// "reported" and "certain" are diag.Diagnostic's flags. A span here names the
// document by its display text:
//
//	{"doc": "a.yml", "start": {"line": 3, "col": 8, "offset": 41}, "end": {"line": 3, "col": 12, "offset": 45}}
//
// "span" is null when the position is unknown. names gives the text of a
// document id (see DocNames); nil or "" falls back to "doc0". All text is
// made valid UTF-8. Suggested fixes (diag.Diagnostic.Fixes) and derivations
// are not part of the output.
func JSONEnvelope(command string, data []byte, diags []diag.Diagnostic, names DocName) []byte {
	var sb strings.Builder
	sb.WriteString("{\n  \"schema\": \"" + SchemaV1 + "\",\n  \"command\": ")
	jsonText(&sb, command)
	sb.WriteString(",\n  \"data\": ")
	trimmed := strings.TrimRight(string(data), "\r\n\t ")
	if trimmed == "" {
		sb.WriteString("null")
	} else {
		sb.WriteString(strings.ReplaceAll(trimmed, "\n", "\n  "))
	}
	sb.WriteString(",\n  \"diagnostics\": ")
	sb.Write(DiagnosticsJSON(diags, names))
	sb.WriteString("\n}\n")
	return []byte(sb.String())
}

// DiagnosticsJSON is the "diagnostics" array of JSONEnvelope on its own, as
// indented there, for a command whose data holds several runs' diagnostics
// (diff): each needs its own names.
func DiagnosticsJSON(diags []diag.Diagnostic, names DocName) []byte {
	if len(diags) == 0 {
		return []byte("[]")
	}
	var sb strings.Builder
	sb.WriteByte('[')
	for i, d := range diags {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString("\n    ")
		diagnosticJSON(&sb, d, names)
	}
	sb.WriteString("\n  ]")
	return []byte(sb.String())
}

func diagnosticJSON(sb *strings.Builder, d diag.Diagnostic, names DocName) {
	sb.WriteString("{\n")
	field := func(name string) { sb.WriteString("      \"" + name + "\": ") }
	field("code")
	jsonText(sb, d.Code.String())
	sb.WriteString(",\n")
	field("severity")
	jsonText(sb, d.Severity.String())
	sb.WriteString(",\n")
	field("stage")
	jsonText(sb, d.Stage.String())
	sb.WriteString(",\n")
	field("message")
	jsonText(sb, d.Message)
	sb.WriteString(",\n")
	field("gitlab_message")
	if d.GitLab == "" {
		sb.WriteString("null")
	} else {
		jsonText(sb, d.GitLab)
	}
	fmt.Fprintf(sb, ",\n      \"reported\": %t,\n      \"certain\": %t,\n", d.Reported, d.Certain)
	field("path")
	jsonText(sb, d.Path.Dotted())
	sb.WriteString(",\n")
	field("span")
	if d.Span != nil {
		namedSpan(sb, *d.Span, names)
	} else {
		sb.WriteString("null")
	}
	sb.WriteString(",\n")
	field("related")
	if len(d.Related) == 0 {
		sb.WriteString("[]\n    }")
		return
	}
	sb.WriteByte('[')
	for i, r := range d.Related {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString("\n        {\"label\": ")
		jsonText(sb, r.Label)
		sb.WriteString(`, "path": `)
		jsonText(sb, r.Path.Dotted())
		sb.WriteString(`, "span": `)
		namedSpan(sb, r.Span, names)
		sb.WriteByte('}')
	}
	sb.WriteString("\n      ]\n    }")
}

// namedSpan writes a span with the document named by its display text, or null
// for an invalid span.
func namedSpan(sb *strings.Builder, s prov.Span, names DocName) {
	if !s.IsValid() {
		sb.WriteString("null")
		return
	}
	sb.WriteString(`{"doc": `)
	jsonText(sb, docText(names, s.Start.Doc))
	sb.WriteString(`, "start": `)
	jsonPos(sb, s.Start)
	sb.WriteString(`, "end": `)
	jsonPos(sb, s.End)
	sb.WriteByte('}')
}

// Diagnostics renders diags as plain text, one per line in the order given:
//
//	a.yml:3:8: error EXT004: build: circular dependency detected
//	  a.yml:1:1: first definition
//	  b.yml:7:3: extended by test
//
// The first line is `<document>:<line>:<col>: <severity> <CODE>: <message>`
// where the position is the start of the diagnostic's span, or `-` when the
// position is unknown. Each related site follows on its own line, indented by
// two spaces, as `<document>:<line>:<col>: <label>`. A message that spans
// several lines is written as is. Documents are named as in JSONEnvelope.
// The text ends with a newline, or is empty when there is no diagnostic, and
// depends only on its arguments.
func Diagnostics(diags []diag.Diagnostic, names DocName) string {
	var sb strings.Builder
	where := func(s prov.Span) string {
		if !s.IsValid() {
			return "-"
		}
		return fmt.Sprintf("%s:%d:%d", docText(names, s.Start.Doc), s.Start.Line, s.Start.Col)
	}
	for _, d := range diags {
		pos := "-"
		if d.Span != nil {
			pos = where(*d.Span)
		}
		fmt.Fprintf(&sb, "%s: %s %s: %s\n", pos, d.Severity, d.Code, d.Message)
		for _, r := range d.Related {
			fmt.Fprintf(&sb, "  %s: %s\n", where(r.Span), r.Label)
		}
	}
	return sb.String()
}
