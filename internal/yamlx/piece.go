package yamlx

// The constructor as the splitter's ParseFunc: Load(data, max,
// ParsePiece(loc, opts)) runs MultiDocYaml with real documents.

import (
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// ConstructError is a piece GitLab fails to load with an exception its
// loader does not turn into a FormatError (invalid UTF-8, an uncaught Ruby
// error), or that the tool cannot model: Diagnostics hold what the tool
// says, the last being the reason.
type ConstructError struct {
	Diagnostics []diag.Diagnostic
}

func (e *ConstructError) Error() string {
	if len(e.Diagnostics) == 0 {
		return "yamlx: construct failed"
	}
	return e.Diagnostics[len(e.Diagnostics)-1].String()
}

// asError turns Construct's or LoadRaw's fatal diagnostic into the error
// Load expects: a *FormatError for a GitLab-visible failure, otherwise a
// *ConstructError.
func asError(diags []diag.Diagnostic) error {
	last := diags[len(diags)-1]
	if last.GitLab != "" {
		return &FormatError{Code: last.Code, Message: last.GitLab, Cause: &ConstructError{Diagnostics: diags}}
	}
	return &ConstructError{Diagnostics: diags}
}

// ParsePiece returns a ParseFunc that constructs each piece with Construct,
// positions mapped through loc (the Locator of the whole document) and the
// settings of opts (its Offset, Line, Col and MarkPos are replaced per
// piece). A Document's Lints and Warnings keep the non-fatal diagnostics.
func ParsePiece(loc *Locator, opts Options) ParseFunc[*Document] {
	return func(p *Piece) (*Document, error) {
		o := opts
		o.MarkPos = func(m libyaml.Mark) prov.Pos {
			return loc.MarkPos(p, Mark{Line: m.Line, Column: m.Column, Index: m.Index, Offset: m.Offset})
		}
		o.Binary = p.Binary
		d, diags := Construct(p.Text, o)
		if d == nil {
			return nil, asError(diags)
		}
		d.lints = diags
		return d, nil
	}
}

// Lints returns the non-fatal diagnostics of the construction (LINT001
// duplicate keys) when the document came from ParsePiece.
func (d *Document) Lints() []diag.Diagnostic { return d.lints }

// Check is load_raw! for Load: nil, or the *FormatError GitLab raises
// (Warnings keeps the TOOL warnings).
func (d *Document) Check() error {
	_, diags := d.LoadRaw()
	for _, x := range diags {
		if x.IsError() {
			return asError(diags)
		}
	}
	return nil
}

// Warnings returns LoadRaw's non-fatal diagnostics.
func (d *Document) Warnings() []diag.Diagnostic {
	_, diags := d.LoadRaw()
	var out []diag.Diagnostic
	for _, x := range diags {
		if !x.IsError() {
			out = append(out, x)
		}
	}
	return out
}

// HasSpec reports whether the raw Hash has a key that deep_symbolize_keys
// turns into :spec.
func (d *Document) HasSpec() bool {
	m := d.raw.Map()
	if m == nil {
		return false
	}
	for k := range m.All() {
		switch k.Kind() {
		case tree.KindStr, tree.KindSym, tree.KindBytes:
			if t, _ := k.Text(); t == "spec" {
				return true
			}
		}
	}
	return false
}
