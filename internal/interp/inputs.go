// Upstream: lib/ci/inputs/builder.rb
// Upstream: lib/ci/inputs/base_input.rb
// Upstream: lib/ci/inputs/string_input.rb
// Upstream: lib/ci/inputs/number_input.rb
// Upstream: lib/ci/inputs/boolean_input.rb
// Upstream: lib/ci/inputs/array_input.rb
// Upstream: lib/ci/inputs/rules_evaluator.rb
// Upstream: lib/gitlab/ci/config/interpolation/inputs.rb

package interp

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/inspect"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/untrusted"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// failure is one GitLab error message of interpolation, with its code and
// where it was written.
type failure struct {
	code diag.Code
	text string
	span *prov.Span
	// uncertain marks a message whose exact text the tool is not sure of.
	uncertain bool
}

// unsure is a point the tool cannot decide: the file is not checked.
type unsure struct {
	feature, what string
	span          *prov.Span
}

func (u *unsure) Error() string { return u.what }

// input is one Ci::Inputs::BaseInput.
type input struct {
	name  *tree.Node // the key under spec:inputs
	label string     // name.to_s
	typ   string     // array, boolean, number or string
	spec  *tree.Node // the input's Hash
	errs  []failure
}

// inputs is Interpolation::Inputs over a Ci::Inputs::Builder.
type inputs struct {
	all     []*input
	errs    []failure // the builder's own
	params  *tree.Node
	paramsE []failure
	ruby34  bool
}

// newInputs builds the inputs of specs (a Hash of name to spec, or nil) and
// validates params (the given inputs, a Hash or nil), as Interpolation::Inputs.new
// does. A point it cannot decide is returned as *unsure.
func newInputs(specs, params *tree.Node, ruby34 bool) (*inputs, error) {
	in := &inputs{params: params, ruby34: ruby34}
	if specs != nil {
		for name, spec := range specs.Map().All() {
			label := toS(name, ruby34)
			typ := inputType(spec)
			if typ == "" {
				in.errs = append(in.errs, failure{code: diag.INPInputSpec,
					text: fmt.Sprintf("unknown input specification for `%s` (valid types: %s)", label, strings.Join(inputTypes, ", ")), span: spanOf(name)})
				continue
			}
			in.all = append(in.all, &input{name: name, label: label, typ: typ, spec: spec})
		}
	}
	for _, it := range in.all {
		if err := it.validateParam(in.param(it), ruby34); err != nil {
			return nil, err
		}
	}
	if params != nil {
		var unknown []string
		for k := range params.Map().Keys() {
			if !slicesContainsKey(in.all, k) {
				unknown = append(unknown, toS(k, ruby34))
			}
		}
		if len(unknown) > 0 {
			in.paramsE = append(in.paramsE, failure{code: diag.INPUnknownInputs, text: "unknown input arguments: " + strings.Join(unknown, ", "), span: spanOf(params)})
		}
	}
	return in, nil
}

func slicesContainsKey(all []*input, k *tree.Node) bool {
	for _, it := range all {
		if tree.KeyOf(it.name) == tree.KeyOf(k) {
			return true
		}
	}
	return false
}

// errors is Interpolation::Inputs#errors.
func (in *inputs) errors() []failure {
	out := append(append([]failure(nil), in.paramsE...), in.errs...)
	for _, it := range in.all {
		out = append(out, it.errs...)
	}
	return out
}

// param is params[input.name].
func (in *inputs) param(it *input) *tree.Node {
	if in.params == nil {
		return nil
	}
	v, _ := in.params.Map().Lookup(it.name)
	return v
}

// values is Interpolation::Inputs#to_hash: each input's actual value, keyed
// by its name, in a Hash with meta m.
func (in *inputs) values(m tree.Meta) (*tree.Node, error) {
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

// orderIrrelevant reports whether Builder#ordered_inputs with
// interpolate_defaults changes nothing the tool models: no input rule has an
// `if` (whose condition reads the inputs resolved before it) and the inputs
// their defaults read (Template.input_names) form no cycle, which GitLab
// reports as an error.
func (in *inputs) orderIrrelevant() bool {
	byName := map[string]*input{}
	for _, it := range in.all {
		byName[it.label] = it
	}
	deps := map[string][]string{}
	for _, it := range in.all {
		values := []*tree.Node{}
		if d, ok := it.get("default"); ok {
			values = append(values, d)
		}
		for _, r := range it.rules() {
			if !isKind(r, tree.KindMap) {
				continue
			}
			if _, ok := r.Map().Get("if"); ok {
				return false
			}
			if d, ok := r.Map().Get("default"); ok {
				values = append(values, d)
			}
		}
		for _, v := range values {
			for _, name := range defaultInputNames(v) {
				if byName[name] != nil {
					deps[it.label] = append(deps[it.label], name)
				}
			}
		}
	}
	state := map[string]int{} // 1 on the path, 2 done
	var cyclic func(n string) bool
	cyclic = func(n string) bool {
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

// defaultInputNames is Template.input_names: the inputs the blocks of a
// String read, an indexed access reading its array.
func defaultInputNames(v *tree.Node) []string {
	s, ok := v.Str()
	if !ok || !strings.Contains(s, "$[[") {
		return nil
	}
	var out []string
	for _, m := range blockRE.FindAllStringSubmatch(s, -1) {
		data, _, _ := strings.Cut(m[1], "|")
		parts := strings.SplitN(strings.TrimSpace(data), ".", 3)
		if len(parts) < 2 || parts[0] != "inputs" {
			continue
		}
		name, _, _ := strings.Cut(parts[1], "[")
		out = append(out, name)
	}
	return out
}

// inputType is the type Builder picks for spec (TYPES.find matches?), "" for
// none.
func inputType(spec *tree.Node) string {
	if !isKind(spec, tree.KindMap) {
		return "" // a Hash, ComposableHash makes nil one
	}
	t, ok := spec.Map().Get("type")
	if !ok {
		return "string"
	}
	s, isStr := t.Str()
	for _, name := range inputTypes {
		if isStr && s == name {
			return name
		}
	}
	return ""
}

func (it *input) get(key string) (*tree.Node, bool) { return it.spec.Map().Get(key) }

// rules is BaseInput#rules: nil unless the spec has a non-nil rules key.
func (it *input) rules() []*tree.Node {
	r, ok := it.get("rules")
	if !ok || isNil(r) {
		return nil
	}
	return r.ItemSlice()
}

// required is !default_value_present?.
func (it *input) required() bool {
	if _, ok := it.get("default"); ok {
		return false
	}
	for _, r := range it.rules() {
		if isKind(r, tree.KindMap) {
			if _, ok := r.Map().Get("default"); ok {
				return false
			}
		}
	}
	return true
}

// matchingRule is RulesEvaluator#matching_rule: the first rule without an
// `if` (a rule with one is reported TOOL expr by the header).
func (it *input) matchingRule() *tree.Node {
	for _, r := range it.rules() {
		if c, ok := r.Map().Get("if"); !ok || !truthy(c) {
			return r
		}
	}
	return nil
}

// resolvedDefault is BaseInput#resolved_default; nil for Ruby nil.
func (it *input) resolvedDefault() *tree.Node {
	d, _ := it.get("default")
	if it.rules() == nil {
		return d
	}
	if r := it.matchingRule(); r != nil {
		if v, ok := r.Map().Get("default"); ok && !isNil(v) {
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
	if r := it.matchingRule(); r != nil {
		if v, ok := r.Map().Get("options"); ok && truthy(v) {
			return v
		}
	}
	o, _ := it.get("options")
	return o
}

func (it *input) error(code diag.Code, msg string, at *tree.Node) {
	sp := spanOf(at)
	if sp == nil {
		sp = spanOf(it.name)
	}
	it.errs = append(it.errs, failure{code: code, text: fmt.Sprintf("`%s` input: %s", it.label, msg), span: sp})
}

// emptyWithRules is `param = nil if param.is_a?(String) && param.empty? && rules`.
func (it *input) emptyWithRules(p *tree.Node) *tree.Node {
	if p == nil {
		return nil
	}
	if s, ok := p.Str(); ok && s == "" && it.rules() != nil {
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
		sp := prov.Spec{Op: prov.OpInputDefault, Stage: prov.StageLoaded, Detail: prov.InputDefaultDetail{Input: it.label}}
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
	return retarget(v, tree.Meta{Span: d.Span(), Tag: v.Tag(), Style: v.Style(), Deriv: deriv(v)}), nil
}

// coerced is coerced_value of a non-nil value.
func (it *input) coerced(v *tree.Node, ruby34 bool) (*tree.Node, error) {
	if isKind(v, tree.KindBytes) {
		return nil, &unsure{"inputs.types", "a binary String input value", spanOf(v)}
	}
	if it.typ == "string" {
		switch v.Kind() {
		case tree.KindStr:
			return v, nil
		case tree.KindRef:
			return nil, &unsure{"inputs.types", "the to_s of a !reference input value", spanOf(v)}
		}
		s, ok := inspect.ToS(v, ruby34)
		if !ok {
			return nil, &unsure{"inputs.types", "the to_s of a value holding a !reference", spanOf(v)}
		}
		return tree.NewStr(s, tree.Meta{Span: v.Span(), Deriv: v.Derivation()}), nil
	}
	c, err := coerceJSON(v)
	if err != nil {
		return nil, &unsure{"inputs.types", fmt.Sprintf("GitLab's JSON coercion of the %s input value", it.typ), spanOf(v)}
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
	opts := allowed.ItemSlice()
	switch it.typ {
	case "string":
		s, _ := v.Str()
		for _, o := range opts {
			os, ok := inspect.ToS(o, ruby34)
			if !ok {
				return &unsure{"inputs.types", "the to_s of a !reference option", spanOf(o)}
			}
			if os == s {
				return nil
			}
		}
		it.error(diag.INPInputOptions, fmt.Sprintf("`%s` cannot be used because it is not in the list of allowed options", s), raw)
	case "number":
		for _, o := range opts {
			if rubyEq(o, v) {
				return nil
			}
		}
		s, ok := inspect.ToS(v, ruby34)
		if !ok {
			return &unsure{"inputs.types", "the to_s of a !reference input value", spanOf(v)}
		}
		it.error(diag.INPInputOptions, fmt.Sprintf("`%s` cannot be used because it is not in the list of the allowed options", s), raw)
	case "array":
		if !isKind(v, tree.KindSeq) {
			return nil
		}
		invalid := arrayMinus(v.ItemSlice(), opts)
		if len(invalid) == 0 {
			return nil
		}
		s, ok := rubyJoin(invalid, ", ", ruby34)
		if !ok {
			return &unsure{"inputs.types", "the to_s of a !reference input value", spanOf(v)}
		}
		it.error(diag.INPInputOptions, s+" cannot be used because it is not in the list of allowed options", raw)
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
	s, _ := v.Str()
	pattern, ok := re.Str()
	if !ok {
		return &unsure{"inputs.types", "a regex that is not a String", spanOf(re)}
	}
	valid, certain := untrusted.Verdict(pattern)
	if !certain || strings.Contains(pattern, `\C`) {
		return &unsure{"inputs.types", "the RE2 regular expression " + inspect.String(pattern), spanOf(re)}
	}
	if !valid {
		it.error(diag.INPInputRegex, "invalid regular expression", re)
		return nil
	}
	rx, err := regexp.Compile(pattern)
	if err != nil {
		return &unsure{"inputs.types", "the RE2 regular expression " + inspect.String(pattern), spanOf(re)}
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

// rubyJoin is Array#join: each item's to_s, a nested Array joined in place.
func rubyJoin(items []*tree.Node, sep string, ruby34 bool) (string, bool) {
	parts := make([]string, 0, len(items))
	for _, it := range items {
		var s string
		var ok bool
		if isKind(it, tree.KindSeq) {
			s, ok = rubyJoin(it.ItemSlice(), sep, ruby34)
		} else {
			s, ok = inspect.ToS(it, ruby34)
		}
		if !ok {
			return "", false
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, sep), true
}

// toS is to_s of a name; a Reference has no reproducible one, but an input
// name never is one.
func toS(n *tree.Node, ruby34 bool) string {
	s, _ := inspect.ToS(n, ruby34)
	return s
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

// retarget returns v's value as a new node with meta m (a whole-node value
// placed where it is used).
func retarget(v *tree.Node, m tree.Meta) *tree.Node {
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
		s, _ := v.Sym()
		return tree.NewSym(s, m)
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
