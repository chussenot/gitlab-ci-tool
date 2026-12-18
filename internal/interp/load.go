// Upstream: lib/gitlab/ci/config/yaml/loader.rb
// Upstream: lib/gitlab/ci/config/interpolation/interpolator.rb

// Package interp is the rest of stage 1 for one file: the `spec:` header, its
// inputs and the `$[[ ]]` blocks of the content, as
// Gitlab::Ci::Config::Yaml::Loader#load runs Interpolation::Interpolator
// after load_uninterpolated_yaml (research/yaml-and-interpolation.md §B).
//
// A file without a header is returned as yamlx loads it; a `$[[ ]]` block in
// it stays text and gets a LINT002 warning. A file with one is interpolated:
// errors are INP diagnostics, selected and joined as the interpolator does.
// What the tool cannot decide (spec:include, rule conditions, the project's
// variables, some JSON coercions and regular expressions, the feature flags
// that change interpolation) is a TOOL diagnostic at error severity: the file
// is not loaded and the analysis is incomplete.
//
// It is layer L2: include (which loads every file through LoadFile's
// contract) is the one stage package allowed to import it.
package interp

import (
	"errors"
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// LoadFile is stage 1 for one fetched document, Yaml::Loader#load without
// inputs: yamlx.LoadUninterpolated, then interpolation when the file has a
// header. It has the contract of include.Loader: a failure is a nil root and
// diagnostics whose first error carries GitLab's unprefixed message (for an
// interpolation failure, its first three messages joined by ", "); lints and
// warnings come with a loaded root.
//
// The zero Profile means gitlabversion.DefaultProfile().
func LoadFile(doc *source.Document, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	if prof.MaxYAMLSizeBytes == 0 && prof.MaxYAMLDepth == 0 {
		prof = gitlabversion.DefaultProfile()
	}
	hdr, content, ds := yamlx.LoadUninterpolated(doc, prof)
	if content == nil {
		return nil, ds
	}
	res := interpolate(hdr, content, nil, prof)
	switch {
	case res.tool != nil:
		d := diag.Unsupported(res.tool.feature, prov.StageLoaded, prov.Path{}, res.tool.span).
			WithMessage(fmt.Sprintf("%s is not checked (unsupported feature %s): the file is not loaded and the analysis is incomplete from here", res.tool.what, res.tool.feature))
		return nil, append(ds, d.WithSeverity(diag.SeverityError))
	case len(res.tools) > 0:
		return nil, append(ds, res.tools...)
	case len(res.errs) > 0:
		return nil, append(ds, failureDiags(res.errs)...)
	}
	if hdr == nil {
		ds = append(ds, lintBlocks(content)...)
	}
	return res.root, ds
}

// result is what Interpolator#interpolate! leaves.
type result struct {
	root  *tree.Node
	errs  []failure
	tools []diag.Diagnostic // the header's TOOL diagnostics
	tool  *unsure
}

// interpolate is Interpolator.new(config, args, ...).interpolate! for a file
// loaded as header (nil when none) and content; args are the inputs given to
// it (include:inputs), nil for none.
func interpolate(hdr, content, args *tree.Node, prof gitlabversion.Profile) result {
	if args != nil && !isKind(args, tree.KindMap) {
		return result{errs: []failure{{code: diag.INPInputsNotHash, text: "Given inputs must be a hash", span: spanOf(args)}}}
	}
	if args != nil && args.Len() > 0 && hdr == nil {
		return result{errs: []failure{{code: diag.INPInputsWithoutHeader, text: "Given inputs not defined in the `spec` section of the included configuration file", span: spanOf(args)}}}
	}
	if hdr == nil {
		return result{root: content}
	}
	h := composeHeader(hdr, prof)
	if len(h.tools) > 0 {
		return result{tools: h.tools}
	}
	if len(h.errs) > 0 {
		return result{errs: h.errs}
	}
	at := spanOf(hdr)
	for flag, feature := range map[string]string{"ci_inputs_default_interpolation": "inputs.defaults", "ci_limit_interpolated_config_size": "interp.limits"} {
		if prof.FeatureFlag(flag) {
			return result{tool: &unsure{feature, "interpolation with feature flag " + flag + " on", at}}
		}
	}
	if prof.FeatureFlag("ci_validate_spec_input_rules") && hasRules(h.inputs) {
		return result{tool: &unsure{"inputs.defaults", "input rules with feature flag ci_validate_spec_input_rules on", at}}
	}
	ruby34 := prof.RubyAtLeast("3.4")
	in, err := newInputs(h.inputs, args, ruby34)
	if err != nil {
		return result{tool: asUnsure(err)}
	}
	if errs := in.errors(); len(errs) > 0 {
		return result{errs: errs}
	}
	values, err := in.values(tree.Meta{Span: hdr.Span(), Deriv: hdr.Derivation()})
	if err != nil {
		return result{tool: asUnsure(err)}
	}
	t := &template{inputs: values, ruby34: ruby34, limit: prof.MaxInterpolationBlocks, blocks: map[string]*block{}}
	root := t.replace(content)
	switch {
	case t.tool != nil:
		return result{tool: t.tool}
	case len(t.errors()) > 0:
		return result{errs: t.errors()}
	}
	return result{root: root}
}

// asUnsure is the point an inputs error names (every one is an *unsure).
func asUnsure(err error) *unsure {
	u := &unsure{feature: "inputs.types", what: err.Error()}
	errors.As(err, &u)
	return u
}

// hasRules is validate_rules?'s `@entries.values.any?(&:input_rules)`.
func hasRules(inputs *tree.Node) bool {
	if inputs == nil {
		return false
	}
	for _, spec := range inputs.Map().All() {
		if isKind(spec, tree.KindMap) {
			if _, ok := spec.Map().Get("rules"); ok {
				return true
			}
		}
	}
	return false
}

// failureDiags turns the errors of the group that failed into diagnostics:
// the GitLab view holds Interpolator#error_message (the first three joined
// by ", ") on the first, the extended view every message.
func failureDiags(fs []failure) []diag.Diagnostic {
	texts := make([]string, 0, 3)
	for _, f := range fs[:min(3, len(fs))] {
		texts = append(texts, f.text)
	}
	out := make([]diag.Diagnostic, len(fs))
	for i, f := range fs {
		d := diag.New(f.code, prov.Path{}, f.span).WithMessage(f.text)
		if i == 0 {
			d = d.WithGitLab(strings.Join(texts, ", "))
		}
		d.Certain = !f.uncertain
		out[i] = d
	}
	return out
}

// lintBlocks reports the `$[[ ]]` blocks of a file without a header, which
// GitLab leaves as text; blocks reading `matrix` are needs:parallel:matrix's
// and are left out.
func lintBlocks(content *tree.Node) []diag.Diagnostic {
	var out []diag.Diagnostic
	seen := map[*tree.Node]bool{}
	var walk func(p prov.Path, n *tree.Node)
	walk = func(p prov.Path, n *tree.Node) {
		r := n.Resolve()
		switch r.Kind() {
		case tree.KindMap:
			if seen[r] {
				return
			}
			seen[r] = true
			for k, v := range r.Map().All() {
				kp := p.Key(tree.KeyString(k))
				walk(kp, k)
				walk(kp, v)
			}
		case tree.KindSeq:
			if seen[r] {
				return
			}
			seen[r] = true
			for i, it := range r.ItemSlice() {
				walk(p.Index(i), it)
			}
		case tree.KindStr, tree.KindSym:
			s, _ := r.Text()
			if !strings.Contains(s, blockPrefix) {
				return
			}
			for _, m := range blockRE.FindAllStringSubmatch(s, -1) {
				parts := splitPipes(m[1])
				if len(parts) > 0 {
					if ctx, _, _ := strings.Cut(parts[0], "."); ctx == "matrix" {
						continue
					}
				}
				out = append(out, diag.New(diag.LINTInterpolationWithoutHeader, p, spanOf(n)).WithStage(prov.StageLoaded).
					WithMessagef("%s stays as written: GitLab interpolates `$[[ ]]` only in a file with a `spec:` header", m[0]))
				return
			}
		}
	}
	walk(prov.Path{}, content)
	return out
}
