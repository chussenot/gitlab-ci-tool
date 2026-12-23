// Upstream: lib/gitlab/ci/config/external/header/processor.rb
// Upstream: lib/gitlab/ci/config/external/header/mapper.rb
// Upstream: lib/gitlab/ci/config/external/header/mapper/matcher.rb

package include

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// headerSubkeys are Header::Mapper::Matcher's file classes, in its order.
var headerSubkeys = []subkey{{"local", source.KindLocal}, {"remote", source.KindRemote}, {"project", source.KindProject}}

// headerInclude is External::Header::Processor.new(spec, context).perform
// for the `spec:` of a file, in its header_include_context lvl (the
// declaring file's own context, its includer's with
// ci_spec_include_own_context off). It returns processed_spec[:inputs].
//
// The processor's IncludeError is rescued by Interpolator#spec and becomes
// the declaring file's interpolation error, so what it records is captured
// here: its first GitLab-view error is the result's Err, its other errors
// are dropped (GitLab reports one), and its other diagnostics are recorded.
func (p *processor) headerInclude(spec *tree.Node, lvl *level) interp.HeaderResult {
	main, failed, incomplete, aborted := p.opts.Diags, p.failed, p.incomplete, p.aborted
	captured := &diag.List{}
	p.opts.Diags = captured
	files := p.headerFiles(spec, lvl, captured)
	p.opts.Diags, p.failed, p.incomplete, p.aborted = main, failed, incomplete, aborted
	if p.timedOut != nil {
		// Context::TimeoutError is no IncludeError: Interpolator#spec does not
		// rescue it, and it stops the whole tree.
		p.aborted = true
		p.add(*p.timedOut)
		return interp.HeaderResult{Unsure: true}
	}

	hasErr := false
	var cause *diag.Diagnostic
	for _, d := range captured.All() {
		if d.IsError() {
			hasErr = true
			if info, ok := diag.Lookup(d.Code); ok && info.Incomplete && cause == nil {
				// An unlocked or altered file: its own diagnostic says why the
				// header is not resolved. Related is left out, the caller adds
				// the declaring file's chain.
				c := diag.New(d.Code, d.Path, d.Span).WithStage(d.Stage).WithMessage(d.Message)
				cause = &c
			}
			continue
		}
		p.add(d)
	}
	if d, ok := captured.Fatal(); ok && d.Certain {
		if d.Code.Info().Crash != "" { // Interpolator#spec rescues only IncludeError
			d.Related = nil
			return interp.HeaderResult{Unsure: true, Cause: &d}
		}
		return interp.HeaderResult{Err: tree.TextIn(d.GitLab, d.GitLabBinary), Code: diag.INPHeaderInclude}
	}
	if hasErr || captured.Incomplete() {
		return interp.HeaderResult{Unsure: true, Cause: cause}
	}
	inline, _ := spec.Get("inputs")
	if len(files) == 0 {
		// Processor#perform: `return @values if @external_files.empty?`.
		return interp.HeaderResult{Inputs: mapOrNil(inline)}
	}

	// merge_external_files! and append_inline_content! on the inputs key,
	// then validate!.
	var merged *tree.Node
	var keys []*tree.Node
	add := func(in *tree.Node, present bool) bool {
		if !present {
			return true
		}
		if rubyPresent(in) {
			if in.Kind() != tree.KindMap {
				return false // `file_inputs.keys` raises NoMethodError
			}
			keys = slices.AppendSeq(keys, in.Map().Keys())
		}
		merged = deepMergeInputs(merged, in)
		return true
	}
	for _, f := range files {
		in, ok := f.result.Get("inputs")
		if !add(in, ok) {
			return interp.HeaderResult{Unsure: true}
		}
	}
	add(inline, inline != nil && inline.Kind() != tree.KindNull) // `inputs: null` is an unspecified entry
	if dups := duplicateKeys(keys); len(dups) > 0 {
		texts := make([]tree.RubyString, len(dups))
		for i, k := range dups {
			texts[i] = tree.TextOf(k, p.opts.Profile.RubyAtLeast("3.4"))
		}
		names, ok := tree.Join(texts, ", ")
		if !ok {
			d := diag.Crash(diag.YAMLBinaryJoin, prov.StageIncluded, prov.KeyPath("spec", "include"), spanPtr(spec.Span()), "Encoding::CompatibilityError",
				"the error about duplicate inputs joins a non-ASCII !!binary name and another non-ASCII one")
			return interp.HeaderResult{Unsure: true, Cause: &d}
		}
		return interp.HeaderResult{Code: diag.INPDuplicateInputs,
			Err: names.WithText(fmt.Sprintf("Duplicate input keys found: %s. Input keys must be unique across all included files and inline specifications.", names))}
	}
	return interp.HeaderResult{Inputs: mapOrNil(merged)}
}

// headerFiles is Header::Mapper#process then the Verifier, with files that
// are inputs_only!. A mapper error raises before any file is verified.
func (p *processor) headerFiles(spec *tree.Node, lvl *level, captured *diag.List) []*file {
	inc, _ := spec.Get("include")
	// The header entry's value (ComposableArray#value) is flat, unlike the
	// top-level `include`, which is read as written.
	items := includeItems(entry.Flatten(inc), prov.KeyPath("spec", "include"))
	if len(items) == 0 {
		return nil
	}
	locs := p.normalize(items, lvl)
	locs = p.filter(locs, lvl)
	locs = p.expandLocations(locs, lvl)
	locs = p.expandVariables(locs, lvl)
	files := p.matchClasses(locs, lvl, headerSubkeys, "header include")
	if p.aborted || captured.HasFatal() || len(files) == 0 {
		return nil
	}
	for _, f := range files {
		f.inputsOnly = true
	}
	p.verify(files, lvl)
	return files
}

// deepMergeInputs is Hash#deep_merge on the :inputs values: two hashes merge
// (their keys are distinct when validate! passes), anything else replaces.
func deepMergeInputs(cur, next *tree.Node) *tree.Node {
	if cur == nil || cur.Kind() != tree.KindMap || next == nil || next.Kind() != tree.KindMap {
		return next
	}
	b := tree.NewMapBuilder(cur.Len() + next.Len())
	for k, v := range cur.Map().All() {
		b.Set(k, v)
	}
	for k, v := range next.Map().All() {
		b.Set(k, v)
	}
	return tree.NewMap(b.Freeze(), tree.Meta{Span: next.Span(), Deriv: next.Derivation()})
}

// duplicateKeys is `all_input_keys.tally.select { |_, n| n > 1 }.keys`.
func duplicateKeys(keys []*tree.Node) []*tree.Node {
	count := map[tree.KeyID]int{}
	for _, k := range keys {
		count[tree.KeyOf(k)]++
	}
	var out []*tree.Node
	for _, k := range keys {
		id := tree.KeyOf(k)
		if count[id] > 1 {
			out = append(out, k)
			count[id] = 0
		}
	}
	return out
}

// mapOrNil is `inputs || {}` as the interpolator reads it: a hash, or none.
func mapOrNil(n *tree.Node) *tree.Node {
	if n == nil || n.Kind() != tree.KindMap {
		return nil
	}
	return n
}

// unknownHeaderKeys is validate_content_keys!: the keys of a header include
// file other than :inputs, as Array#inspect prints them, "" when unknown_keys.any? is false: there is none, or
// each one is null or false.
func unknownHeaderKeys(content *tree.Node, ruby34 bool) string {
	var unknown []string
	refused := false
	for k := range content.Map().Keys() {
		if name, ok := k.Sym(); ok && name == "inputs" {
			continue
		}
		unknown = append(unknown, rubyInspect(k, ruby34))
		refused = refused || truthy(k)
	}
	if !refused {
		return ""
	}
	return "[" + strings.Join(unknown, ", ") + "]"
}
