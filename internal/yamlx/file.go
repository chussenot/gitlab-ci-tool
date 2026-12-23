// Upstream: lib/gitlab/ci/config/yaml/loader.rb

package yamlx

import (
	"errors"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// LoadUninterpolated is stage 1 for one fetched document up to
// interpolation, as Ci::Config::Yaml::Loader#load_uninterpolated_yaml runs it
// for every file (the entry and each include): MultiDocYaml's split and
// checks (Load, over ParsePiece), then the documents it keeps, symbolised. It
// returns the spec: header document (nil when the file has none) and the
// content document; internal/interp interpolates them. The contract is
// include.Loader's:
//
//   - a load failure is returned as nil documents and diagnostics whose last
//     one is the fatal error, carrying GitLab's unprefixed message; a YAML
//     syntax error is a diag.YAMLSyntax whose span is libyaml's problem
//     position in the document;
//   - a file without any document has the empty Hash as content, as the
//     loader returns it;
//   - lints (LINT001 duplicate keys) and warnings of every kept document come
//     with the loaded documents.
//
// prof gives max_yaml_size_bytes and max_yaml_depth; the zero Profile means
// gitlabversion.DefaultProfile().
func LoadUninterpolated(doc *source.Document, prof gitlabversion.Profile) (header, content *tree.Node, ds []diag.Diagnostic) {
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
	loaded, err := Load(data, prof.MaxYAMLSizeBytes, doc.Binary, tracked)
	if err != nil {
		return nil, nil, loadFailure(err, doc, loc, last)
	}
	for _, d := range loaded.Docs {
		ds = append(ds, d.Lints()...)
	}
	if loaded.HasHeader() {
		h, hds := loaded.Docs[loaded.Header].Load()
		ds = append(ds, hds...)
		if h == nil {
			return nil, nil, ds
		}
		header = h
	}
	if loaded.Content < 0 {
		start := prov.PointSpan(loc.Pos(0))
		return header, tree.NewMap(nil, tree.Meta{Span: start, Deriv: prov.Parse(start, prov.ParseDetail{Tag: "!!map"})}), ds
	}
	root, cds := loaded.Docs[loaded.Content].Load()
	return header, root, append(ds, cds...)
}

// loadFailure turns an error of Load into the diagnostics LoadUninterpolated
// returns.
func loadFailure(err error, doc *source.Document, loc *Locator, last *Piece) []diag.Diagnostic {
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
		// No GitLab message, so no parity to keep. The name is in the message
		// too: the "Not checked" list shows no position.
		name := doc.Display
		if name == "" {
			name = "the file"
		}
		off := invalidUTF8Offset(loc.data)
		sp := prov.PointSpan(loc.Pos(off))
		return []diag.Diagnostic{diag.New(diag.YAMLInvalidUTF8, prov.Path{}, &sp).
			WithMessagef("%s is not valid UTF-8: the first invalid sequence is at byte offset %d", name, off)}
	}
	return []diag.Diagnostic{diag.Internal(prov.StageLoaded, err)}
}

// invalidUTF8Offset returns the offset of the first byte of data that does not
// start a valid UTF-8 sequence, or len(data).
func invalidUTF8Offset(data []byte) int {
	for i := 0; i < len(data); {
		r, n := utf8.DecodeRune(data[i:])
		if r == utf8.RuneError && n == 1 {
			return i
		}
		i += n
	}
	return len(data)
}
