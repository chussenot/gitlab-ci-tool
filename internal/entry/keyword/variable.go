// Upstream: lib/gitlab/ci/config/entry/variable.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Variable is Entry::Variable, one variable: a scalar (SimpleVariable) or a
// Hash (ComplexVariable).
var Variable = &entry.Def{
	Name:     "Variable",
	Upstream: "lib/gitlab/ci/config/entry/variable.rb",
	Strategies: []entry.Strategy{
		{Def: SimpleVariable, If: isScalar},
		{Def: ComplexVariable, If: func(c *tree.Node) bool { return c != nil && c.Kind() == tree.KindMap }},
	},
	Unknown: variableUnknown,
}

// variableKey is the `key` attribute both strategies validate.
var variableKey = map[string]func(n *entry.Node) *tree.Node{"key": (*entry.Node).Key}

// SimpleVariable is Variable::SimpleVariable; its value is config.to_s.
var SimpleVariable = &entry.Def{
	Name:     "SimpleVariable",
	Upstream: "lib/gitlab/ci/config/entry/variable.rb",
	Attrs:    variableKey,
	Validations: []entry.Validation{
		entry.Validates("key", entry.Alphanumeric()),
		entry.Validates("config", entry.Scalar()),
	},
	Value: func(n *entry.Node) *tree.Node { return toSNode(n, n.Config()) },
}

// ComplexVariable is Variable::ComplexVariable: a Hash with the data keys the
// context allows (opt(:allowed_value_data)); its value is config[:value].to_s.
var ComplexVariable = &entry.Def{
	Name:     "ComplexVariable",
	Upstream: "lib/gitlab/ci/config/entry/variable.rb",
	Attrs: map[string]func(n *entry.Node) *tree.Node{
		"key":                (*entry.Node).Key,
		"config_value":       func(n *entry.Node) *tree.Node { return n.Attr("value") },
		"config_description": func(n *entry.Node) *tree.Node { return n.Attr("description") },
		"config_expand":      func(n *entry.Node) *tree.Node { return n.Attr("expand") },
		"config_options":     func(n *entry.Node) *tree.Node { return n.Attr("options") },
	},
	Validations: []entry.Validation{
		entry.Validates("key", entry.Alphanumeric()),
		entry.Validates("config_value", entry.Scalar()).AllowNil(),
		entry.Validates("config_description", entry.Alphanumeric()).AllowNil(),
		entry.Validates("config_expand", entry.Boolean()).AllowNil(),
		entry.Validates("config_options", entry.ArrayOfStrings()).AllowNil(),
		entry.Validate(func(v *entry.V) {
			allowed, _ := v.Node().Opt("allowed_value_data").([]string)
			if len(allowed) > 0 {
				var extra []*tree.Node
				for k := range v.Config().Map().Keys() {
					if s, ok := k.Sym(); !ok || !contains(allowed, s) {
						extra = append(extra, k)
					}
				}
				if len(extra) > 0 {
					if s, ok := v.Join("config", extra); ok {
						v.Add("config", "uses invalid data keys: "+s)
					}
				}
			} else {
				v.Add("config", "must be a string")
			}
			if opts := v.Attr("config_options"); optionsExclude(opts, v.Attr("config_value")) {
				v.Add("config", "value must be present in options")
			}
		}),
	},
	Value: func(n *entry.Node) *tree.Node { return toSNode(n, n.Attr("value")) },
}

// variableUnknown is Variable::UnknownStrategy; its message has no location.
var variableUnknown = &entry.Def{
	Name:     "UnknownStrategy",
	Upstream: "lib/gitlab/ci/config/entry/variable.rb",
	Errors: func(*entry.Node) []string {
		return []string{"variable definition must be either a string or a hash"}
	},
}

// isScalar is ScalarValidator.validate.
func isScalar(c *tree.Node) bool {
	if c == nil {
		return false
	}
	switch c.Kind() {
	case tree.KindStr, tree.KindBytes, tree.KindTmpl, tree.KindSym, tree.KindInt, tree.KindFloat, tree.KindBool:
		return true
	}
	return false
}

// toSNode is v.to_s as a value of n: v itself when it is a String, else a new
// String normalized from it ("" for nil, from n's config).
func toSNode(n *entry.Node, v *tree.Node) *tree.Node {
	if isStr(v) {
		return v
	}
	if v == nil || v.Kind() == tree.KindNull {
		return tree.NewStr("", n.Normalized(n.Config()))
	}
	return tree.NewStr(tree.KeyString(v), n.Normalized(v))
}

// optionsExclude is `config_options.present? && config_options.exclude?(config_value)`
// for an Array (==, so 1 matches 1.0), a Hash (a key) and a String (a
// substring of a String value).
func optionsExclude(opts, value *tree.Node) bool {
	if opts == nil {
		return false
	}
	switch opts.Kind() {
	case tree.KindSeq:
		if opts.Len() == 0 {
			return false
		}
		for _, it := range opts.ItemSlice() {
			if rubyEq(it, value) {
				return false
			}
		}
		return true
	case tree.KindMap:
		if opts.Len() == 0 {
			return false
		}
		if value == nil || value.Kind() == tree.KindNull {
			return !hasNilKey(opts)
		}
		_, ok := opts.Map().Lookup(value)
		return !ok
	case tree.KindStr, tree.KindBytes:
		s, val := tree.TextOf(opts, false), tree.TextOf(value, false)
		_, compatible := tree.Join([]tree.RubyString{s, val}, "")
		if rstr.Blank(s.String()) || !isStr(value) || !compatible {
			// shortcut: Ruby raises for a non-String value or another encoding here
			// (a GitLab 500, not a message); a blank String is not present.
			return false
		}
		return !strings.Contains(s.String(), val.String())
	}
	// shortcut: Ruby raises NoMethodError for exclude? on other present values;
	// options is already reported as not an array of strings.
	return false
}

func hasNilKey(m *tree.Node) bool {
	for k := range m.Map().Keys() {
		if k.Kind() == tree.KindNull {
			return true
		}
	}
	return false
}

// rubyEq is Ruby's == between two config values: numbers compare by value,
// anything else as tree.Equal (eql?); nil equals only nil.
func rubyEq(a, b *tree.Node) bool {
	an, bn := a == nil || a.Kind() == tree.KindNull, b == nil || b.Kind() == tree.KindNull
	if an || bn {
		return an && bn
	}
	if af, ok := num(a); ok {
		bf, ok := num(b)
		return ok && af == bf
	}
	return tree.Equal(a, b)
}

func num(n *tree.Node) (float64, bool) {
	switch n.Kind() {
	case tree.KindInt:
		i, ok := n.Int()
		return float64(i), ok
	case tree.KindFloat:
		return n.Float()
	}
	return 0, false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
