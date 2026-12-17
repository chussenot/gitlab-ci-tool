// Upstream: lib/gitlab/ci/config/yaml/loader.rb

package yamlx

import (
	"errors"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// LoadFile is stage 1 for one fetched document, as Ci::Config::Yaml::Loader
// runs it for every file (the entry and each include): MultiDocYaml's split
// and checks (Load, over ParsePiece), then the content document, symbolised.
// It has the contract of include.Loader:
//
//   - a load failure is returned as a nil root and diagnostics whose last one is
//     the fatal error, carrying GitLab's unprefixed message; a YAML syntax
//     error is a diag.YAMLSyntax whose span is libyaml's problem position in
//     the document;
//   - a file without any document is the empty Hash, as the loader returns it;
//   - a file with a spec: header is not loaded: interpolation and inputs are not
//     implemented, so the result is a nil root and a TOOL001 diagnostic raised
//     to error severity (feature header.spec), which makes the including file
//     fail without a GitLab message and the analysis incomplete;
//   - lints (LINT001 duplicate keys) and warnings come with a loaded root.
//
// prof gives max_yaml_size_bytes and max_yaml_depth; the zero Profile means
// gitlabversion.DefaultProfile().
func LoadFile(doc *source.Document, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	if prof.MaxYAMLSizeBytes == 0 && prof.MaxYAMLDepth == 0 {
		prof = gitlabversion.DefaultProfile()
	}
	data := doc.Bytes
	loc := NewLocator(doc.ID, data)
	parse := ParsePiece(loc, Options{Doc: doc.ID, Profile: prof})
	var last *Piece
	tracked := func(p *Piece) (*Document, error) {
		last = p
		return parse(p)
	}
	loaded, err := Load(data, prof.MaxYAMLSizeBytes, tracked)
	if err != nil {
		return nil, loadFailure(err, loc, last)
	}
	if loaded.HasHeader() {
		d := loaded.Docs[loaded.Header]
		span := spanPtr(d.Raw().Span())
		return nil, []diag.Diagnostic{HeaderUnsupported(prov.Path{}, span).WithSeverity(diag.SeverityError)}
	}
	var lints []diag.Diagnostic
	for _, d := range loaded.Docs {
		lints = append(lints, d.Lints()...)
	}
	if loaded.Content < 0 {
		start := prov.PointSpan(loc.Pos(0))
		return tree.NewMap(nil, tree.Meta{Span: start, Deriv: prov.Parse(start, prov.ParseDetail{Tag: "!!map"})}), lints
	}
	root, ds := loaded.Docs[loaded.Content].Load()
	return root, append(lints, ds...)
}

// loadFailure turns an error of Load into the diagnostics LoadFile returns.
func loadFailure(err error, loc *Locator, last *Piece) []diag.Diagnostic {
	var fe *FormatError
	var ce *ConstructError
	switch {
	case errors.As(err, &fe):
		if errors.As(fe.Cause, &ce) && len(ce.Diagnostics) > 0 {
			// The constructor's own diagnostics: positioned, the last one
			// fatal with GitLab's message.
			ds := append([]diag.Diagnostic(nil), ce.Diagnostics...)
			ds[len(ds)-1] = ds[len(ds)-1].WithGitLab(fe.Message)
			return ds
		}
		var span *prov.Span
		var se *SyntaxError
		if errors.As(fe.Cause, &se) && last != nil {
			s := prov.PointSpan(loc.MarkPos(last, se.ProblemMark))
			span = &s
		}
		return []diag.Diagnostic{fe.Diagnostic(prov.Path{}, span)}
	case errors.As(err, &ce):
		return ce.Diagnostics
	case errors.Is(err, ErrInvalidUTF8):
		return []diag.Diagnostic{diag.New(diag.YAMLInvalidUTF8, prov.Path{}, nil)}
	}
	return []diag.Diagnostic{diag.Internal(prov.StageLoaded, err)}
}
