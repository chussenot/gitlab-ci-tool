// Upstream: lib/ci/inputs/builder.rb
// Upstream: lib/ci/inputs/base_input.rb
// Upstream: lib/ci/inputs/string_input.rb
// Upstream: lib/ci/inputs/number_input.rb
// Upstream: lib/ci/inputs/boolean_input.rb
// Upstream: lib/ci/inputs/array_input.rb
// Upstream: lib/ci/inputs/rules_evaluator.rb
// Upstream: lib/gitlab/ci/config/interpolation/inputs.rb

// Package inputs is Ci::Inputs::Builder and its four input types: the typing
// of `spec:inputs` (run by internal/interp) and of a job's `inputs:` (run by
// internal/entry/keyword). It sits below both, so neither imports the other.
package inputs

import (
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/expr"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/inspect"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/untrusted"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Types is Ci::Inputs::Builder.input_types.
var Types = []string{"array", "boolean", "number", "string"}

// Failure is one GitLab error message of the inputs or of interpolation, with
// its code and where it was written.
type Failure struct {
	Code diag.Code
	Text tree.RubyString
	Span *prov.Span
	// Uncertain marks a message whose exact text the tool is not sure of.
	Uncertain bool
}

// Unsure is a point the tool cannot decide: what holds it is not checked.
// Feature is its compatibility-matrix id.
type Unsure struct {
	Feature, What string
	Span          *prov.Span
	// Crash: GitLab raises Encoding::CompatibilityError here (diag.YAMLBinaryJoin).
	Crash bool
}

func (u *Unsure) Error() string { return u.What }

// input is one Ci::Inputs::BaseInput.
type input struct {
	name  *tree.Node      // the key under spec:inputs
	label tree.RubyString // name.to_s
	typ   string          // array, boolean, number or string
	spec  *tree.Node      // the input's Hash, with String keys (indifferent)
	match *tree.Node      // RulesEvaluator#matching_rule, nil for none
	errs  []Failure
}

// Inputs is Interpolation::Inputs over a Ci::Inputs::Builder.
type Inputs struct {
	all     []*input
	errs    []Failure // the builder's own
	params  *tree.Node
	paramsE []Failure
	ruby34  bool
	hwia    map[*tree.Map]bool // the specs' Hashes, HashWithIndifferentAccess in GitLab
}

// New builds the inputs of specs (a Hash of name to spec, or nil) and
// validates params (the given inputs, a Hash or nil), as Interpolation::Inputs.new
// does; with nil params it is Builder.new(specs) then validate_input_params!({}),
// what a job's `inputs:` runs. A point it cannot decide is returned as *Unsure.
func New(specs, params *tree.Node, ruby34 bool) (*Inputs, error) {
	in := &Inputs{params: params, ruby34: ruby34, hwia: map[*tree.Map]bool{}}
	memo := map[*tree.Node]*tree.Node{}
	if specs != nil {
		for name, spec := range specs.Map().All() {
			label := tree.TextOf(name, ruby34)
			typ := inputType(spec)
			if typ == "" {
				in.errs = append(in.errs, Failure{Code: diag.INPInputSpec,
					Text: label.WithText(fmt.Sprintf("unknown input specification for `%s` (valid types: %s)", label, strings.Join(Types, ", "))), Span: spanOf(name)})
				continue
			}
			in.all = append(in.all, &input{name: name, label: label, typ: typ, spec: in.indifferent(spec, memo)})
		}
	}
	for i, it := range in.all {
		// GitLab evaluates the rules of every input that has some, for its
		// default or for its actual value.
		var err error
		if it.match, err = in.matchingRule(i); err != nil {
			return nil, err
		}
		if err := it.validateParam(in.param(it), ruby34); err != nil {
			return nil, err
		}
	}
	if params != nil {
		var unknown []tree.RubyString
		for k := range params.Map().Keys() {
			if !slicesContainsKey(in.all, k) {
				unknown = append(unknown, tree.TextOf(k, ruby34))
			}
		}
		if len(unknown) > 0 {
			names, ok := tree.Join(unknown, ", ")
			if !ok {
				return nil, raises(params)
			}
			in.paramsE = append(in.paramsE, Failure{Code: diag.INPUnknownInputs, Text: names.WithText("unknown input arguments: " + names.String()), Span: spanOf(params)})
		}
	}
	return in, nil
}

// raises is the point where GitLab raises on a message about the value at.
func raises(at *tree.Node) *Unsure {
	return &Unsure{Feature: "yaml.tags", What: "an error about an input joins a non-ASCII !!binary string and other non-ASCII text", Span: spanOf(at), Crash: true}
}

// indifferent is BaseInput#initialize's spec.with_indifferent_access: each
// Symbol key of n, of a Hash in it and of a Hash in an Array in it is a String,
// so a default or an option prints and compares with String keys; other keys, a
// key's own content and a !reference are left as they are. The params get no
// such conversion.
func (in *Inputs) indifferent(n *tree.Node, memo map[*tree.Node]*tree.Node) *tree.Node {
	if out, ok := memo[n]; ok {
		return out
	}
	out := n
	switch {
	case n.IsAlias():
		if t := in.indifferent(n.Target(), memo); t != n.Target() {
			out = tree.NewAlias(t, n.Span(), "").WithDerivation(n.Derivation())
		}
	case n.Kind() == tree.KindSeq:
		items, changed := n.ItemSlice(), false
		for i, it := range items {
			items[i] = in.indifferent(it, memo)
			changed = changed || items[i] != it
		}
		if changed {
			out = n.WithItems(items)
		}
	case n.Kind() == tree.KindMap:
		b := tree.NewMapBuilder(n.Len())
		for k, v := range n.Map().All() {
			if k.Kind() == tree.KindSym { // Symbol#name keeps the encoding
				k = tree.ToStr(k, tree.Meta{Span: k.Span(), Tag: k.Tag(), Style: k.Style(), Deriv: k.Derivation()})
			}
			b.Set(k, in.indifferent(v, memo))
		}
		out = n.WithMap(b.Freeze())
		in.hwia[out.Map()] = true
	}
	memo[n] = out
	return out
}

// Indifferent reports whether the Hash n of a value of Values comes from an
// input's spec: a Symbol then finds its String keys.
func (in *Inputs) Indifferent(n *tree.Node) bool { return in.hwia[n.Map()] }

func slicesContainsKey(all []*input, k *tree.Node) bool {
	for _, it := range all {
		if tree.KeyOf(it.name) == tree.KeyOf(k) {
			return true
		}
	}
	return false
}

// Errors is Interpolation::Inputs#errors (Builder#errors when no params were
// given).
func (in *Inputs) Errors() []Failure {
	out := append(append([]Failure(nil), in.paramsE...), in.errs...)
	for _, it := range in.all {
		out = append(out, it.errs...)
	}
	return out
}

// param is params[input.name].
func (in *Inputs) param(it *input) *tree.Node {
	if in.params == nil {
		return nil
	}
	v, _ := in.params.Map().Lookup(it.name)
	return v
}

// Values is Interpolation::Inputs#to_hash: each input's actual value, keyed
// by its name, in a Hash with meta m.
func (in *Inputs) Values(m tree.Meta) (*tree.Node, error) {
	b := tree.NewMapBuilder(len(in.all))
	for _, it := range in.all {
		v, err := it.actualValue(in.param(it), in.ruby34)
		if err != nil {
			return nil, err
		}
		b.Set(it.name, v)
	}
	return b.Node(m), nil
}

// OrderIrrelevant reports whether Builder#ordered_inputs with
// interpolate_defaults changes nothing the tool models: no input rule has an
// `if` (whose condition reads the inputs resolved before it) and the inputs
// their defaults read (inputNames, Template.input_names) form no cycle, which
// GitLab reports as an error.
func (in *Inputs) OrderIrrelevant(inputNames func(*tree.Node) []string) bool {
	byName := map[tree.RubyString]*input{}
	for _, it := range in.all {
		byName[it.label] = it
	}
	deps := map[tree.RubyString][]tree.RubyString{}
	for _, it := range in.all {
		values := []*tree.Node{}
		if d, ok := it.get("default"); ok {
			values = append(values, d)
		}
		for _, r := range it.rules() {
			if !isKind(r, tree.KindMap) {
				continue
			}
			if _, ok := r.Map().GetStr("if"); ok {
				return false
			}
			if d, ok := r.Map().GetStr("default"); ok {
				values = append(values, d)
			}
		}
		for _, v := range values {
			for _, name := range inputNames(v) {
				if name := tree.Text(name); byName[name] != nil {
					deps[it.label] = append(deps[it.label], name)
				}
			}
		}
	}
	state := map[tree.RubyString]int{} // 1 on the path, 2 done
	var cyclic func(n tree.RubyString) bool
	cyclic = func(n tree.RubyString) bool {
		switch state[n] {
		case 1:
			return true
		case 2:
			return false
		}
		state[n] = 1
		for _, d := range deps[n] {
			if cyclic(d) {
				return true
			}
		}
		state[n] = 2
		return false
	}
	for _, it := range in.all {
		if cyclic(it.label) {
			return false
		}
	}
	return true
}

// inputType is the type Builder picks for spec (TYPES.find matches?), "" for
// none.
func inputType(spec *tree.Node) string {
	if isNil(spec) {
		return "string" // of a spec:include file: the header's ComposableHash makes nil a Hash
	}
	if !isKind(spec, tree.KindMap) {
		return ""
	}
	t, ok := spec.Map().Get("type")
	if !ok {
		return "string"
	}
	for _, name := range Types {
		if isStr(t) && tree.TextOf(t, false) == tree.Text(name) {
			return name
		}
	}
	return ""
}

func (it *input) get(key string) (*tree.Node, bool) { return it.spec.Map().GetStr(key) }

// rules is BaseInput#rules: nil unless the spec has a non-nil rules key; an
// empty Array is not nil.
func (it *input) rules() []*tree.Node {
	r, ok := it.get("rules")
	if !ok || isNil(r) {
		return nil
	}
	return append([]*tree.Node{}, r.ItemSlice()...)
}

// required is !default_value_present?.
func (it *input) required() bool {
	if _, ok := it.get("default"); ok {
		return false
	}
	for _, r := range it.rules() {
		if isKind(r, tree.KindMap) {
			if _, ok := r.Map().GetStr("default"); ok {
				return false
			}
		}
	}
	return true
}

// matchingRule is RulesEvaluator#matching_rule for the i-th input: its first
// rule without an `if` or whose `if` is true. An `if` that does not parse is
// false (the header reports one of its own inputs, but not of a spec:include
// file); one the tool cannot evaluate is an *Unsure.
func (in *Inputs) matchingRule(i int) (*tree.Node, error) {
	it := in.all[i]
	list, _ := it.get("rules")
	if !isNil(list) && !isKind(list, tree.KindSeq) {
		return nil, &Unsure{Feature: "inputs.defaults", What: "input `rules` that is not an array", Span: spanOf(list)}
	}
	for _, r := range it.rules() {
		if !isKind(r, tree.KindMap) {
			return nil, &Unsure{Feature: "inputs.defaults", What: "an input rule that is not a hash", Span: spanOf(r)}
		}
		cond, _ := r.Map().GetStr("if")
		if !truthy(cond) {
			return r, nil
		}
		text := tree.TextOf(cond, in.ruby34)
		if !isStr(cond) || text.IsBinary() {
			return nil, &Unsure{Feature: "expr", What: "an input rule's `if` that is not a text string", Span: spanOf(cond)}
		}
		var unsure error // the first read the evaluator has no value for
		trace, err := expr.Truthful(text.String(), expr.Env{
			Variables: func(name string) prov.VarRead {
				if name == "inputs" && unsure == nil {
					// The evaluator's variables are {inputs: {...}}: every other one is null.
					unsure = &Unsure{Feature: "expr", What: "an input rule's `if` reading `$inputs`, the hash of the inputs,", Span: spanOf(cond)}
				}
				return prov.VarRead{State: prov.VarUndefined}
			},
			Inputs: func(name string) (expr.Value, bool) {
				v, err := in.currentInput(i, name)
				switch {
				case err != nil:
				case isNil(v):
					return expr.Value{}, true
				case isStr(v) && !tree.TextOf(v, in.ruby34).IsBinary():
					return expr.StringValue(tree.KeyString(v)), true
				case isKind(v, tree.KindBool):
					b, _ := v.Bool()
					return expr.BoolValue(b), true
				default:
					if n, ok := number(v); ok {
						s, _ := inspect.ToS(v, in.ruby34)
						return expr.NumberValue(n, s), true
					}
					err = &Unsure{Feature: "expr", What: fmt.Sprintf("an input rule's `if` reading input `%s`, whose value is not a text string, a number, a boolean or null,", name), Span: spanOf(cond)}
				}
				if unsure == nil {
					unsure = err
				}
				return expr.Value{}, false
			},
		})
		if unsure != nil {
			return nil, unsure
		}
		if err != nil {
			return nil, &Unsure{Feature: "expr", What: "an input rule's `if`: " + err.Error(), Span: spanOf(cond)}
		}
		if trace.Result == prov.ResultTrue {
			return r, nil
		}
	}
	return nil, nil
}

// currentInput is current_inputs[name] while the i-th input is resolved
// (Builder#resolve_inputs): the actual value of an input declared before it,
// else the value given under that name, uncoerced; nil for neither.
func (in *Inputs) currentInput(i int, name string) (*tree.Node, error) {
	for _, it := range in.all[:i] {
		if it.label == tree.Text(name) {
			return it.actualValue(in.param(it), in.ruby34)
		}
	}
	if in.params == nil {
		return nil, nil
	}
	v, _ := in.params.Map().Get(name)
	return v, nil
}

// resolvedDefault is BaseInput#resolved_default; nil for Ruby nil.
func (it *input) resolvedDefault() *tree.Node {
	d, _ := it.get("default")
	if it.rules() == nil {
		return d
	}
	if r := it.match; r != nil {
		if v, ok := r.Map().GetStr("default"); ok && !isNil(v) {
			return v
		}
	}
	return d
}

// allowedOptions is `rules ? resolved_options : options`; nil for Ruby nil.
func (it *input) allowedOptions() *tree.Node {
	if it.rules() == nil {
		o, _ := it.get("options")
		return o
	}
	if r := it.match; r != nil {
		if v, ok := r.Map().GetStr("options"); ok && truthy(v) {
			return v
		}
	}
	o, _ := it.get("options")
	return o
}

// error is BaseInput#error of a message the tool wrote.
func (it *input) error(code diag.Code, msg string, at *tree.Node) {
	_ = it.errorText(code, tree.Text(msg), at) // ASCII: it joins any name
}

// errorText is BaseInput#error; the error returned is where GitLab raises.
func (it *input) errorText(code diag.Code, msg tree.RubyString, at *tree.Node) error {
	text, ok := tree.Join([]tree.RubyString{it.label, msg}, "")
	if !ok {
		return raises(at)
	}
	sp := spanOf(at)
	if sp == nil {
		sp = spanOf(it.name)
	}
	it.errs = append(it.errs, Failure{Code: code, Text: text.WithText(fmt.Sprintf("`%s` input: %s", it.label, msg)), Span: sp})
	return nil
}

// emptyWithRules is `param = nil if param.is_a?(String) && param.empty? && rules`.
func (it *input) emptyWithRules(p *tree.Node) *tree.Node {
	if p == nil {
		return nil
	}
	if isStr(p) && tree.KeyString(p) == "" && it.rules() != nil {
		return nil
	}
	return p
}

// validateParam is BaseInput#validate_param!.
func (it *input) validateParam(param *tree.Node, ruby34 bool) error {
	param = it.emptyWithRules(param)
	if it.required() && isNil(param) {
		it.error(diag.INPInputRequired, "required value has not been provided", nil)
	}
	if len(it.errs) > 0 {
		return nil
	}
	if d := it.resolvedDefault(); !it.required() && !isNil(d) {
		if err := it.runValidations(d, true, ruby34); err != nil {
			return err
		}
	}
	if !isNil(param) {
		return it.runValidations(param, false, ruby34)
	}
	return nil
}

// actualValue is BaseInput#actual_value. A default gets an input-default
// derivation.
func (it *input) actualValue(param *tree.Node, ruby34 bool) (*tree.Node, error) {
	param = it.emptyWithRules(param)
	if !isNil(param) {
		return it.coerced(param, ruby34)
	}
	d := it.resolvedDefault()
	deriv := func(from *tree.Node) *prov.Derivation {
		sp := prov.Spec{Op: prov.OpInputDefault, Stage: prov.StageLoaded, Detail: prov.InputDefaultDetail{Input: it.label.String()}}
		sp.Inputs = []*prov.Derivation{from.Derivation()}
		if s := from.Span(); s.IsValid() {
			sp.Pos = &s
		}
		return prov.New(sp)
	}
	if d == nil {
		// default: null (or rules' nil): coerced_value(nil).
		from := it.name
		if v, ok := it.get("default"); ok {
			from = v
		}
		m := tree.Meta{Span: from.Span(), Deriv: deriv(from)}
		if it.typ == "string" {
			return tree.NewStr("", m), nil // nil.to_s
		}
		return tree.NewNull(m), nil
	}
	v, err := it.coerced(d, ruby34)
	if err != nil {
		return nil, err
	}
	return Retarget(v, tree.Meta{Span: d.Span(), Tag: v.Tag(), Style: v.Style(), Deriv: deriv(v)}), nil
}

// coerced is coerced_value of a non-nil value.
func (it *input) coerced(v *tree.Node, ruby34 bool) (*tree.Node, error) {
	if it.typ == "string" {
		switch v.Kind() {
		case tree.KindStr, tree.KindBytes:
			return v, nil
		case tree.KindRef:
			return nil, &Unsure{Feature: "inputs.types", What: "the to_s of a !reference input value", Span: spanOf(v)}
		}
		s, ok := inspect.ToS(v, ruby34)
		if !ok {
			return nil, &Unsure{Feature: "inputs.types", What: "the to_s of a value holding a !reference", Span: spanOf(v)}
		}
		return tree.NewStr(s, tree.Meta{Span: v.Span(), Deriv: v.Derivation()}), nil
	}
	if isKind(v, tree.KindSeq) && holdsBinary(v) {
		return v, nil // its inspect has a \x escape, which Oj refuses
	}
	if isKind(v, tree.KindSeq) && holds(v, func(n *tree.Node) bool { return isKind(n, tree.KindBytes) }) {
		// Every !!binary String left is ASCII only.
		if holds(v, func(n *tree.Node) bool { return isKind(n, tree.KindMap) && n.Len() > 0 }) {
			return v, nil // a Hash's inspect is not JSON: the Strings stay binary
		}
		if holds(v, ojRefuses) {
			return v, nil
		}
		// Else parsed JSON holds text Strings. Any other inspect that is not
		// JSON stays not checked below.
		if ojReads(v) {
			v = asText(v)
		}
	}
	c, err := coerceJSON(v)
	if err != nil {
		return nil, &Unsure{Feature: "inputs.types", What: fmt.Sprintf("GitLab's JSON coercion of the %s input value", it.typ), Span: spanOf(v)}
	}
	return c, nil
}

// runValidations is BaseInput#run_validations.
func (it *input) runValidations(raw *tree.Node, isDefault bool, ruby34 bool) error {
	v, err := it.coerced(raw, ruby34)
	if err != nil {
		return err
	}
	which := "provided"
	if isDefault {
		which = "default"
	}
	// validate_type
	switch {
	case it.typ == "number" && !isKind(v, tree.KindInt) && !isKind(v, tree.KindFloat):
		it.error(diag.INPInputType, which+" value is not a number", raw)
	case it.typ == "boolean" && !isKind(v, tree.KindBool):
		it.error(diag.INPInputType, which+" value is not a boolean", raw)
	case it.typ == "array" && !isKind(v, tree.KindSeq):
		it.error(diag.INPInputType, which+" value is not an array", raw)
	}
	if err := it.validateOptions(v, raw, ruby34); err != nil {
		return err
	}
	return it.validateRegex(v, raw, which)
}

// validateOptions is validate_options of each input type.
func (it *input) validateOptions(v, raw *tree.Node, ruby34 bool) error {
	if it.typ == "boolean" {
		if o, _ := it.get("options"); truthy(o) {
			it.error(diag.INPInputOptions, "Options can only be used with string, number, and array inputs", raw)
		}
		return nil
	}
	allowed := it.allowedOptions()
	if !truthy(allowed) || !truthy(v) {
		return nil
	}
	if it.typ == "array" && !isKind(v, tree.KindSeq) {
		return nil
	}
	if !isKind(allowed, tree.KindSeq) {
		// Only a spec:include file, which no header checked, has them.
		return &Unsure{Feature: "inputs.types", What: "input `options` that are not an array", Span: spanOf(allowed)}
	}
	opts := allowed.ItemSlice()
	switch it.typ {
	case "string":
		s := tree.TextOf(v, ruby34)
		for _, o := range opts {
			if _, ok := inspect.ToS(o, ruby34); !ok {
				return &Unsure{Feature: "inputs.types", What: "the to_s of a !reference option", Span: spanOf(o)}
			}
			if tree.TextOf(o, ruby34) == s {
				return nil
			}
		}
		return it.errorText(diag.INPInputOptions, s.WithText(fmt.Sprintf("`%s` cannot be used because it is not in the list of allowed options", s)), raw)
	case "number":
		for _, o := range opts {
			if rubyEq(o, v) {
				return nil
			}
		}
		if _, ok := inspect.ToS(v, ruby34); !ok {
			return &Unsure{Feature: "inputs.types", What: "the to_s of a !reference input value", Span: spanOf(v)}
		}
		s := tree.TextOf(v, ruby34)
		return it.errorText(diag.INPInputOptions, s.WithText(fmt.Sprintf("`%s` cannot be used because it is not in the list of the allowed options", s)), raw)
	case "array":
		invalid := ArrayMinus(v.ItemSlice(), opts)
		if len(invalid) == 0 {
			return nil
		}
		texts, ok := joined(invalid, ruby34)
		if !ok {
			return &Unsure{Feature: "inputs.types", What: "the to_s of a !reference input value", Span: spanOf(v)}
		}
		s, ok := tree.Join(texts, ", ")
		if !ok {
			return raises(v)
		}
		return it.errorText(diag.INPInputOptions, s.WithText(s.String()+" cannot be used because it is not in the list of allowed options"), raw)
	}
	return nil
}

// validateRegex is validate_regex of each input type.
func (it *input) validateRegex(v, raw *tree.Node, which string) error {
	re, provided := it.get("regex")
	if !provided {
		return nil
	}
	if it.typ != "string" {
		it.error(diag.INPInputRegex, "RegEx validation can only be used with string inputs", raw)
		return nil
	}
	text := tree.TextOf(re, false)
	if !isStr(re) || text.IsBinary() || tree.TextOf(v, false).IsBinary() {
		return &Unsure{Feature: "inputs.types", What: "a regex or its value that is not a text String", Span: spanOf(re)}
	}
	s, pattern := tree.KeyString(v), text.String()
	valid, certain := untrusted.Verdict(pattern)
	if !certain || strings.Contains(pattern, `\C`) {
		return &Unsure{Feature: "inputs.types", What: "the RE2 regular expression " + inspect.String(pattern), Span: spanOf(re)}
	}
	if !valid {
		it.error(diag.INPInputRegex, "invalid regular expression", re)
		return nil
	}
	rx, err := regexp.Compile(pattern)
	if err != nil {
		return &Unsure{Feature: "inputs.types", What: "the RE2 regular expression " + inspect.String(pattern), Span: spanOf(re)}
	}
	if !rx.MatchString(s) {
		it.error(diag.INPInputRegex, which+" value does not match required RegEx pattern", raw)
	}
	return nil
}

// rubyEq is Ruby's == between two values of the tree: numbers by value
// whatever their class, arrays item by item, anything else as eql?.
func rubyEq(a, b *tree.Node) bool {
	if fa, ok := number(a); ok {
		fb, ok := number(b)
		return ok && fa.Cmp(fb) == 0
	}
	if isKind(a, tree.KindSeq) && isKind(b, tree.KindSeq) {
		x, y := a.ItemSlice(), b.ItemSlice()
		if len(x) != len(y) {
			return false
		}
		for i := range x {
			if !rubyEq(x[i], y[i]) {
				return false
			}
		}
		return true
	}
	return tree.Equal(a, b)
}

// number is the exact value of an Integer or a finite Float.
func number(n *tree.Node) (*big.Float, bool) {
	switch {
	case isKind(n, tree.KindInt):
		i, _ := n.BigInt()
		return new(big.Float).SetInt(i), true
	case isKind(n, tree.KindFloat):
		f, _ := n.Float()
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, false
		}
		return new(big.Float).SetFloat64(f), true
	}
	return nil, false
}

// joined are the Strings Array#join joins: each item's to_s, a nested Array's
// items in place. ok is false for one that cannot be reproduced.
func joined(items []*tree.Node, ruby34 bool) (texts []tree.RubyString, ok bool) {
	for _, it := range items {
		switch {
		case !isKind(it, tree.KindSeq):
			if _, ok := inspect.ToS(it, ruby34); !ok {
				return nil, false
			}
			texts = append(texts, tree.TextOf(it, ruby34))
		case it.Len() == 0:
			texts = append(texts, tree.Text(""))
		default:
			sub, ok := joined(it.ItemSlice(), ruby34)
			if !ok {
				return nil, false
			}
			texts = append(texts, sub...)
		}
	}
	return texts, true
}

func isKind(n *tree.Node, k tree.Kind) bool { return n != nil && n.Kind() == k }

// holdsBinary reports a non-ASCII !!binary String anywhere in n.
func holdsBinary(n *tree.Node) bool {
	return holds(n, func(n *tree.Node) bool { return tree.TextOf(n, false).IsBinary() })
}

// holds reports whether f is true of n or of anything in it.
func holds(n *tree.Node, f func(*tree.Node) bool) bool {
	switch n.Kind() {
	case tree.KindSeq:
		if slices.ContainsFunc(n.ItemSlice(), func(it *tree.Node) bool { return holds(it, f) }) {
			return true
		}
	case tree.KindMap:
		for k, v := range n.Map().All() {
			if holds(k, f) || holds(v, f) {
				return true
			}
		}
	}
	return f(n)
}

// asText is n, an Array with no non-empty Hash in it, with its !!binary
// Strings as text ones.
func asText(n *tree.Node) *tree.Node {
	m := tree.Meta{Span: n.Span(), Deriv: n.Derivation()}
	switch n.Kind() {
	case tree.KindBytes:
		b, _ := n.Bytes()
		return tree.NewStr(string(b), m)
	case tree.KindSeq:
		items := n.ItemSlice()
		for i, it := range items {
			items[i] = asText(it)
		}
		return tree.NewSeq(items, m)
	}
	return n
}

// refusedEscape is an escape of Ruby's inspect that Oj rejects: \#, \a, \v,
// \e and, in a binary String, \x.
var refusedEscape = regexp.MustCompile(`^"(?:[^\\]|\\[^#avex])*\\[#avex]`)

// ojRefuses reports an item that makes Oj reject the inspect of the Array
// holding it: nil, a Symbol, or a String inspected with a refusedEscape.
func ojRefuses(n *tree.Node) bool {
	if n.Kind() == tree.KindNull || n.Kind() == tree.KindSym {
		return true
	}
	if !isStr(n) {
		return false
	}
	s, ok := inspect.Value(n, false)
	return ok && refusedEscape.MatchString(s)
}

// ojReads reports whether Oj reads the inspect of the Array n: each item's is a
// JSON text, or NaN, Infinity or -Infinity, which Oj reads too.
func ojReads(n *tree.Node) bool {
	return !holds(n, func(it *tree.Node) bool {
		if f, ok := it.Float(); isKind(it, tree.KindSeq) || ok && (math.IsNaN(f) || math.IsInf(f, 0)) {
			return false
		}
		s, ok := inspect.Value(it, false)
		return !ok || !json.Valid([]byte(s))
	})
}

// isStr is is_a?(String).
func isStr(n *tree.Node) bool { return isKind(n, tree.KindStr) || isKind(n, tree.KindBytes) }

func isNil(n *tree.Node) bool { return n == nil || n.Kind() == tree.KindNull }

// truthy is Ruby truthiness: anything but nil and false.
func truthy(n *tree.Node) bool {
	if isNil(n) {
		return false
	}
	b, ok := n.Bool()
	return !ok || b
}

// ArrayMinus is Ruby's Array#-: the items of a not eql? to any item of b,
// duplicates kept, in order.
func ArrayMinus(a, b []*tree.Node) []*tree.Node {
	var out []*tree.Node
	for _, x := range a {
		found := false
		for _, y := range b {
			if tree.Equal(x, y) {
				found = true
				break
			}
		}
		if !found {
			out = append(out, x)
		}
	}
	return out
}

func spanOf(n *tree.Node) *prov.Span {
	if n == nil {
		return nil
	}
	if s := n.Span(); s.IsValid() {
		return &s
	}
	return nil
}

// Retarget returns v's value as a new node with meta m (a whole-node value
// placed where it is used).
func Retarget(v *tree.Node, m tree.Meta) *tree.Node {
	switch v.Kind() {
	case tree.KindNull:
		return tree.NewNull(m)
	case tree.KindBool:
		b, _ := v.Bool()
		return tree.NewBool(b, m)
	case tree.KindInt:
		i, _ := v.BigInt()
		if i.IsInt64() {
			return tree.NewInt(i.Int64(), m)
		}
		return tree.NewBigInt(i, m)
	case tree.KindFloat:
		f, _ := v.Float()
		return tree.NewFloat(f, m)
	case tree.KindStr:
		s, _ := v.Str()
		return tree.NewStr(s, m)
	case tree.KindSym:
		return tree.ToSym(v, m)
	case tree.KindBytes:
		b, _ := v.Bytes()
		return tree.NewBytes(b, m)
	case tree.KindSeq:
		return tree.NewSeq(v.ItemSlice(), m)
	case tree.KindMap:
		return tree.NewMap(v.Resolve().Map(), m)
	}
	return v.WithDerivation(m.Deriv) // a Ref keeps its identity
}
