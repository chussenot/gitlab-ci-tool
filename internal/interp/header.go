// Upstream: lib/gitlab/ci/config/header/root.rb
// Upstream: lib/gitlab/ci/config/header/spec.rb
// Upstream: lib/gitlab/ci/config/header/inputs.rb
// Upstream: lib/gitlab/ci/config/header/input.rb
// Upstream: lib/gitlab/ci/config/header/input/rules.rb
// Upstream: lib/gitlab/ci/config/header/input/rules/rule.rb
// Upstream: lib/gitlab/ci/config/header/component.rb
// Upstream: lib/gitlab/ci/config/header/includes.rb
// Upstream: lib/gitlab/ci/config/header/include.rb
// Upstream: lib/gitlab/ci/config/entry/base_input.rb

package interp

import (
	"fmt"
	"regexp"
	"slices"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/inspect"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// maxInputOptions is BaseInput::ALLOWED_OPTIONS_LIMIT.
const maxInputOptions = 50

// inputTypes is Ci::Inputs::Builder.input_types.
var inputTypes = []string{"array", "boolean", "number", "string"}

// headerRoot is Header::Root.
var headerRoot = &entry.Def{
	Name:     "Root",
	Upstream: "lib/gitlab/ci/config/header/root.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash), entry.AllowedKeys("spec")),
	},
	Children: []entry.Child{
		{Key: "spec", Def: headerSpec, Default: func() *tree.Node {
			return entry.Inject(tree.ErasedMap{}, "spec defaults to {}", "lib/gitlab/ci/config/header/root.rb:16")
		}},
	},
}

// headerSpec is Header::Spec.
var headerSpec = &entry.Def{
	Name:     "Spec",
	Upstream: "lib/gitlab/ci/config/header/spec.rb",
	Kind:     entry.Configurable,
	Attrs:    map[string]func(n *entry.Node) *tree.Node{"config_description": attr("description")},
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("inputs", "include", "component", "description")),
		entry.Validates("config_description", entry.Type(entry.ClassString), entry.Length(entry.LengthOpts{Max: 256})).AllowNil(),
	},
	Children: []entry.Child{
		{Key: "inputs", Def: headerInputs},
		{Key: "include", Def: headerIncludes},
		{Key: "component", Def: headerComponent, Default: func() *tree.Node {
			return entry.Inject([]any{}, "component defaults to []", "lib/gitlab/ci/config/header/spec.rb:31")
		}},
	},
}

// headerIncludes is Header::Includes: BaseIncludes' validations (no
// max_size is given) over Header::Include items.
var headerIncludes = &entry.Def{
	Name:        "Includes",
	Upstream:    "lib/gitlab/ci/config/header/includes.rb",
	Kind:        entry.ComposableArray,
	Validations: []entry.Validation{entry.Validates("config", entry.ArrayOrString())},
	Composable:  func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return headerInclude },
}

// headerInclude is Header::Include: BaseInclude's validations and only its
// common keys.
var headerInclude = &entry.Def{
	Name:                     "Include",
	Upstream:                 "lib/gitlab/ci/config/header/include.rb",
	Kind:                     entry.Configurable,
	SkipConfigHashValidation: func(*entry.Node) bool { return true },
	Validations: []entry.Validation{
		entry.Validates("config", entry.HashOrString()),
		entry.Validate(entry.BaseIncludeChecks),
		entry.Validates("cache", entry.IncludeCache()).If(func(n *entry.Node) bool {
			return isKind(n.Config(), tree.KindMap) && !entry.Blank(n.Attr("cache"))
		}),
		entry.Validates("config", entry.AllowedKeys("local", "file", "remote", "project", "ref", "integrity", "cache")),
	},
}

// headerInputs is Header::Inputs.
var headerInputs = &entry.Def{
	Name:     "Inputs",
	Upstream: "lib/gitlab/ci/config/header/inputs.rb",
	Kind:     entry.ComposableHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validate(func(v *entry.V) {
			c, n := v.Config(), v.Node()
			if isKind(c, tree.KindMap) && c.Len() > n.Profile().MaxSpecInputs && n.FeatureFlag("ci_limit_spec_inputs_count") {
				v.Add("config", fmt.Sprintf("cannot declare more than %d inputs", n.Profile().MaxSpecInputs))
			}
		}),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return headerInput },
}

// headerInput is Header::Input: BaseInput's validations, then Configurable's
// `type: Hash`, then the class's own.
var headerInput = &entry.Def{
	Name:                     "Input",
	Upstream:                 "lib/gitlab/ci/config/header/input.rb",
	Kind:                     entry.Configurable,
	SkipConfigHashValidation: func(*entry.Node) bool { return true }, // run in its place, below
	Attrs: map[string]func(n *entry.Node) *tree.Node{
		"key":               (*entry.Node).Key,
		"input_description": attr("description"),
		"input_options":     attr("options"),
		"input_regex":       attr("regex"),
		"input_type":        attr("type"),
	},
	Validations: []entry.Validation{
		entry.Validates("key", entry.Alphanumeric()),
		entry.Validates("input_description", entry.Alphanumeric()).AllowNil(),
		entry.Validates("input_regex", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("input_type", entry.AllowedValues(inputTypes...)).AllowNil(),
		entry.Validates("input_options", entry.Type(entry.ClassArray)).AllowNil(),
		entry.Validate(func(v *entry.V) {
			o := v.Attr("input_options")
			if isKind(o, tree.KindSeq) {
				if o.Len() > maxInputOptions {
					v.Add("config", fmt.Sprintf("cannot define more than %d options", maxInputOptions))
				}
				for _, it := range o.ItemSlice() {
					if isNil(it) {
						v.Add("config", "options array cannot contain null values")
						break
					}
				}
			}
		}),
		entry.Validates("config", entry.Type(entry.ClassHash)), // Configurable
		entry.Validates("config", entry.Type(entry.ClassHash), entry.AllowedKeys("default", "description", "options", "regex", "type", "rules")),
		entry.Validates("config", entry.MutuallyExclusiveKeys("rules", "options")),
		entry.Validates("config", entry.MutuallyExclusiveKeys("rules", "default")),
	},
	Children: []entry.Child{{Key: "rules", Def: headerInputRules}},
	Value:    (*entry.Node).Config, // BaseInput#value
}

// headerInputRules is Header::Input::Rules; its errors' rewrite is
// rewriteRuleError.
var headerInputRules = &entry.Def{
	Name:        "Rules",
	Upstream:    "lib/gitlab/ci/config/header/input/rules.rb",
	Kind:        entry.ComposableArray,
	Validations: []entry.Validation{entry.Validates("config", entry.Type(entry.ClassArray))},
	Composable:  func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return headerInputRule },
}

// headerInputRule is Header::Input::Rules::Rule. Its `if` is a CI expression:
// the tool does not check them yet (TOOL expr).
var headerInputRule = &entry.Def{
	Name:     "Rule",
	Upstream: "lib/gitlab/ci/config/header/input/rules/rule.rb",
	Attrs:    map[string]func(n *entry.Node) *tree.Node{"if": attr("if"), "options": attr("options")},
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys("if", "options", "default")),
		entry.Validates("if", entry.Expression()).AllowNil(),
		entry.Validates("options", entry.Type(entry.ClassArray)).AllowNil(),
		entry.Validate(func(v *entry.V) {
			if !v.Node().Valid() { // next if errors.any?
				return
			}
			options := v.Attr("options")
			isArray := isKind(options, tree.KindSeq)
			if isArray && options.Len() > maxInputOptions {
				v.Add("config", fmt.Sprintf("cannot define more than %d options", maxInputOptions))
			}
			_, hasDefault := v.Config().Map().Get("default")
			hasOptions := isArray && slices.ContainsFunc(options.ItemSlice(), truthy) // options.any?
			if !hasDefault {
				v.Add("base", "rule must define 'options' with at least one value and a 'default'")
				return
			}
			if !hasOptions {
				return
			}
			dflt, _ := v.Config().Map().Get("default")
			defaults := []*tree.Node{dflt}
			if isKind(dflt, tree.KindSeq) {
				defaults = dflt.ItemSlice()
			}
			ruby34 := v.Node().Profile().RubyAtLeast("3.4")
			for _, d := range arrayMinus(defaults, options.ItemSlice()) {
				s, _ := inspect.ToS(d, ruby34)
				v.Add("base", fmt.Sprintf("default '%s' must be one of the options", s))
			}
		}),
	},
	Value: (*entry.Node).Config,
}

// headerComponent is Header::Component. Its value lists the keys of the
// component data the file reads (header.component).
var headerComponent = &entry.Def{
	Name:     "Component",
	Upstream: "lib/gitlab/ci/config/header/component.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassArray), entry.ArrayOfStrings(), entry.AllowedArrayValues("name", "sha", "version", "reference")),
	},
}

// ruleErrorRE is the pattern Header::Input::Rules#errors rewrites its
// messages with (Ruby's \w is ASCII).
var ruleErrorRE = regexp.MustCompile(`(?:header:spec:inputs:)?([A-Za-z0-9_]+):rules:rule (?:base |config )?(.+)`)

// rewriteRuleError is Rules#errors' gsub on one message.
func rewriteRuleError(msg string) string {
	return ruleErrorRE.ReplaceAllString(msg, "`${1}` input: ${2}")
}

// rulesPath matches the path of a Rules node or below it: spec.inputs.<x>.rules.
func underRules(p prov.Path) bool {
	return p.Len() >= 4 && p.At(0).Key() == "spec" && p.At(1).Key() == "inputs" && p.At(3).Key() == "rules" && !p.At(3).IsIndex()
}

// header is the outcome of composing a spec: header.
type header struct {
	// errs are Header::Root#errors, in GitLab's order.
	errs []failure
	// tools are the TOOL diagnostics of what the tool does not check.
	tools []diag.Diagnostic
	// inputs is header.spec_entry.value[:inputs] (nil when absent): a Map of
	// input name to the input's config.
	inputs *tree.Node
	// include is spec_entry.value[:include] when present? (nil otherwise).
	include *tree.Node
	// component is spec_component_value: the names spec:component lists.
	component []string
}

// composeHeader builds and composes Header::Root over the header document,
// with key "header", as Interpolator#header does.
func composeHeader(doc *tree.Node, prof gitlabversion.Profile) header {
	res := entry.Run(headerRoot, doc, entry.Options{Profile: prof, Key: "header"})
	var h header
	for _, d := range res.Errors {
		text := d.GitLab
		if underRules(d.Path) {
			text = rewriteRuleError(text)
		}
		h.errs = append(h.errs, failure{code: diag.INPHeader, text: text, span: d.Span, uncertain: !d.Certain})
	}
	for _, d := range res.Tools {
		h.tools = append(h.tools, d.WithStage(prov.StageLoaded).WithSeverity(diag.SeverityError))
	}
	if len(h.errs) > 0 || len(h.tools) > 0 || res.Root == nil {
		return h
	}
	if in := res.Root.Child("spec").Child("inputs"); in.Specified() {
		h.inputs = in.Value()
	}
	if inc := res.Root.Child("spec").Child("include"); inc.Specified() && !entry.Blank(inc.Config()) {
		h.include = inc.Config()
	}
	if c := res.Root.Child("spec").Child("component").Config(); isKind(c, tree.KindSeq) {
		for _, it := range c.ItemSlice() {
			if name, ok := it.Text(); ok && !slices.Contains(h.component, name) {
				h.component = append(h.component, name)
			}
		}
	}
	return h
}

func attr(name string) func(n *entry.Node) *tree.Node {
	return func(n *entry.Node) *tree.Node { return n.Attr(name) }
}

func isKind(n *tree.Node, k tree.Kind) bool { return n != nil && n.Kind() == k }

func isNil(n *tree.Node) bool { return n == nil || n.Kind() == tree.KindNull }

// truthy is Ruby truthiness: anything but nil and false.
func truthy(n *tree.Node) bool {
	if isNil(n) {
		return false
	}
	b, ok := n.Bool()
	return !ok || b
}

// arrayMinus is Ruby's Array#-: the items of a not eql? to any item of b,
// duplicates kept, in order.
func arrayMinus(a, b []*tree.Node) []*tree.Node {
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
