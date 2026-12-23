// Upstream: lib/gitlab/ci/config/yaml/loader.rb
// Upstream: lib/gitlab/ci/config/interpolation/interpolator.rb
// Upstream: lib/gitlab/ci/config/external/file/component.rb:64-88

// Package interp is the rest of stage 1 for one file: the `spec:` header, its
// inputs and the `$[[ ]]` blocks of the content, as
// Gitlab::Ci::Config::Yaml::Loader#load runs Interpolation::Interpolator
// after load_uninterpolated_yaml (research/yaml-and-interpolation.md §B).
//
// A file without a header is returned as yamlx loads it; a `$[[ ]]` block in
// it stays text and gets a LINT002 warning. A file with one is interpolated:
// errors are INP diagnostics, selected and joined as the interpolator does.
// spec:include is resolved by the caller (Args.Header, internal/include).
// What the tool cannot decide (spec:include without a caller, some rule
// conditions, some JSON coercions and regular
// expressions, the feature flags that change interpolation) is a TOOL
// diagnostic at error severity: the file is not loaded and the analysis is
// incomplete.
//
// It is layer L2: include (which loads every file through LoadFile's
// contract) is the one stage package allowed to import it.
package interp

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/inputs"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// LoadFile is stage 1 for one fetched document, Yaml::Loader#load without
// inputs and without an include context (Load with zero Args).
func LoadFile(doc *source.Document, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	return Load(doc, Args{}, prof)
}

// Args are what File::Base#content_result gives Yaml::Loader besides the
// content: the include's inputs and the file's own include context.
type Args struct {
	// Inputs is the include's `inputs:` node as written, nil for none.
	Inputs *tree.Node
	// InputsNotKnown, when set, says that inputs may be given that Inputs does
	// not hold. It is told where the header is when the header declares inputs:
	// Load then returns nothing.
	InputsNotKnown func(at *prov.Span)
	// Header resolves the header's spec:include in header_include_context
	// (External::Header::Processor): the file's own context, its includer's
	// with ci_spec_include_own_context off; nil when
	// there is no context, and spec:include is then a TOOL diagnostic.
	Header func(spec *tree.Node) HeaderResult
	// Component is the component data of the file's context (a component
	// file and its local includes): a Map with the Symbol keys name, sha,
	// version and reference; nil elsewhere, where it is empty. It is called
	// only when the header's spec:component lists a key.
	Component func() *tree.Node
	// ComponentAddress is the masked address of a component file itself (""
	// for any other file, its local includes too): its header may not have
	// spec:include.
	ComponentAddress string
	// Variables are the yaml_context's variables (the includer's context),
	// which expand_vars reads; Unset, when set, is told each variable
	// expand_vars reads that is not among them.
	Variables vars.Collection
	Unset     func(name string)
}

// HeaderResult is what External::Header::Processor#perform leaves.
type HeaderResult struct {
	// Inputs is processed_spec[:inputs]: the header files' inputs, then the
	// inline ones. Nil means none.
	Inputs *tree.Node
	// Err is the IncludeError message the processor raised, "" for none; Code
	// is its diagnostic code.
	Err  tree.RubyString
	Code diag.Code
	// Unsure is set when the tool cannot tell what the processor does (an
	// include it does not resolve): the file is not checked.
	Unsure bool
	// Cause, with Unsure, is the diagnostic that says why (an unlocked file's
	// SRC007): it is reported in place of the TOOL001 spec.include.
	Cause *diag.Diagnostic
}

// Load is stage 1 for one fetched document, Yaml::Loader#load:
// yamlx.LoadUninterpolated, then interpolation with args when the file has a
// header. It has the contract of include.Loader: a failure is a nil root and
// diagnostics whose first error carries GitLab's unprefixed message (for an
// interpolation failure, its first three messages joined by ", "); lints and
// warnings come with a loaded root.
//
// The zero Profile means gitlabversion.DefaultProfile().
func Load(doc *source.Document, args Args, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	if prof.MaxYAMLSizeBytes == 0 && prof.MaxYAMLDepth == 0 {
		prof = gitlabversion.DefaultProfile()
	}
	hdr, content, ds := yamlx.LoadUninterpolated(doc, prof)
	if content == nil {
		return nil, ds
	}
	res := interpolate(hdr, content, args, prof)
	switch {
	case res.tool != nil && res.tool.Crash:
		return nil, append(ds, diag.Crash(diag.YAMLBinaryJoin, prov.StageLoaded, prov.Path{}, res.tool.Span, "Encoding::CompatibilityError", res.tool.What))
	case res.tool != nil:
		d := diag.Unsupported(res.tool.Feature, prov.StageLoaded, prov.Path{}, res.tool.Span).
			WithMessage(fmt.Sprintf("%s is not checked (unsupported feature %s): the file is not loaded and the analysis is incomplete from here", res.tool.What, res.tool.Feature))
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

// failure is one GitLab error message of interpolation; unsure is a point the
// tool cannot decide: the file is not checked.
type (
	failure = inputs.Failure
	unsure  = inputs.Unsure
)

// result is what Interpolator#interpolate! leaves.
type result struct {
	root  *tree.Node
	errs  []failure
	tools []diag.Diagnostic // the header's TOOL diagnostics, or the one that stopped its spec:include
	tool  *unsure
}

// interpolate is Interpolator.new(config, args, ...).interpolate! for a file
// loaded as header (nil when none) and content; a.Inputs are the inputs given
// to it (include:inputs), nil for none; a.Header resolves spec:include, nil
// when the file has no include context.
func interpolate(hdr, content *tree.Node, a Args, prof gitlabversion.Profile) result {
	args, inc := a.Inputs, a.Header
	if a.ComponentAddress != "" && hdr != nil {
		// File::Component#validate_component_spec!, which runs before the
		// header and the inputs are checked; a null include counts.
		if spec, ok := hdr.Get("spec"); ok && isKind(spec, tree.KindMap) {
			if _, ok := spec.Get("include"); ok {
				return result{errs: []failure{{Code: diag.INCComponentSpecInclude, Text: tree.Text(fmt.Sprintf("Component `%s` cannot use `spec:include`. This keyword is not supported in components", a.ComponentAddress)), Span: spanOf(spec)}}}
			}
		}
	}
	if args != nil && !isKind(args, tree.KindMap) {
		return result{errs: []failure{{Code: diag.INPInputsNotHash, Text: tree.Text("Given inputs must be a hash"), Span: spanOf(args)}}}
	}
	if args != nil && args.Len() > 0 && hdr == nil {
		return result{errs: []failure{{Code: diag.INPInputsWithoutHeader, Text: tree.Text("Given inputs not defined in the `spec` section of the included configuration file"), Span: spanOf(args)}}}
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
	if prof.FeatureFlag("ci_limit_interpolated_config_size") {
		return result{tool: &unsure{Feature: "interp.limits", What: "interpolation with feature flag ci_limit_interpolated_config_size on", Span: at}}
	}
	if prof.FeatureFlag("ci_validate_spec_input_rules") && hasRules(h.inputs) {
		return result{tool: &unsure{Feature: "inputs.defaults", What: "input rules with feature flag ci_validate_spec_input_rules on", Span: at}}
	}
	// Interpolator#spec, run by #inputs: an IncludeError is the first error
	// and the inputs are then {}.
	specInputs, specErrs := h.inputs, []failure(nil)
	if h.include != nil {
		spec, _ := hdr.Get("spec")
		if inc == nil {
			return result{tool: &unsure{Feature: "spec.include", What: "spec:include outside an include context", Span: spanOf(h.include)}}
		}
		hr := inc(spec)
		switch {
		case hr.Unsure && hr.Cause != nil:
			return result{tools: []diag.Diagnostic{*hr.Cause}}
		case hr.Unsure:
			return result{tool: &unsure{Feature: "spec.include", What: "spec:include of a file the tool does not resolve", Span: spanOf(h.include)}}
		case hr.Err != tree.RubyString{}:
			specInputs, specErrs = nil, []failure{{Code: hr.Code, Text: hr.Err, Span: spanOf(h.include)}}
		default:
			specInputs = hr.Inputs
		}
	}
	if a.InputsNotKnown != nil && (specErrs != nil || specInputs != nil && specInputs.Len() > 0) {
		a.InputsNotKnown(at)
		return result{}
	}
	ruby34 := prof.RubyAtLeast("3.4")
	in, err := inputs.New(specInputs, args, ruby34)
	if err != nil {
		return result{tool: asUnsure(err)}
	}
	if prof.FeatureFlag("ci_inputs_default_interpolation") && !in.OrderIrrelevant(defaultInputNames) {
		return result{tool: &unsure{Feature: "inputs.defaults", What: "inputs whose defaults or rules depend on each other in a cycle or through an `if`, with feature flag ci_inputs_default_interpolation on", Span: at}}
	}
	if specErrs = append(specErrs, in.Errors()...); len(specErrs) > 0 {
		return result{errs: specErrs}
	}
	values, err := in.Values(tree.Meta{Span: hdr.Span(), Deriv: hdr.Derivation()})
	if err != nil {
		return result{tool: asUnsure(err)}
	}
	t := &template{inputs: values, indifferent: in.Indifferent, component: componentData(a.Component, h.component), vars: a.Variables, unset: a.Unset, ruby34: ruby34, limit: prof.MaxInterpolationBlocks, blocks: map[string]*block{}}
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
	u := &unsure{Feature: "inputs.types", What: err.Error()}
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
// by ", ") on the first, the extended view every message. Where that join raises
// they are the crash alone.
func failureDiags(fs []failure) []diag.Diagnostic {
	texts := make([]tree.RubyString, 0, 3)
	for _, f := range fs[:min(3, len(fs))] {
		texts = append(texts, f.Text)
	}
	joined, ok := tree.Join(texts, ", ")
	if !ok {
		d := diag.Crash(diag.YAMLBinaryJoin, prov.StageLoaded, prov.Path{}, fs[0].Span, "Encoding::CompatibilityError",
			"the errors about the header and its inputs are joined, a non-ASCII !!binary string and other non-ASCII text among them")
		d.Certain = !slices.ContainsFunc(fs[:len(texts)], func(f failure) bool { return f.Uncertain })
		return []diag.Diagnostic{d}
	}
	out := make([]diag.Diagnostic, len(fs))
	for i, f := range fs {
		d := diag.New(f.Code, prov.Path{}, f.Span).WithMessage(f.Text.String())
		if i == 0 {
			d = d.WithGitLab(joined.String())
			d.GitLabBinary = joined.IsBinary()
		}
		d.Certain = !f.Uncertain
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

// componentData is Interpolator#component_data: the context's component data
// sliced to the keys spec:component lists, in their order.
func componentData(component func() *tree.Node, keys []string) *tree.Node {
	if component == nil || len(keys) == 0 {
		return emptyComponent
	}
	data := component()
	b := tree.NewMapBuilder(len(keys))
	for k, v := range data.Map().All() {
		if name, _ := k.Sym(); slices.Contains(keys, name) {
			b.Set(k, v)
		}
	}
	return tree.NewMap(b.Freeze(), tree.Meta{Span: data.Span(), Deriv: data.Derivation()})
}
