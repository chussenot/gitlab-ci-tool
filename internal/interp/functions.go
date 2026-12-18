// Upstream: lib/gitlab/ci/config/interpolation/functions_stack.rb
// Upstream: lib/gitlab/ci/config/interpolation/functions/base.rb
// Upstream: lib/gitlab/ci/config/interpolation/functions/truncate.rb
// Upstream: lib/gitlab/ci/config/interpolation/functions/expand_vars.rb
// Upstream: lib/gitlab/ci/config/interpolation/functions/posix_escape.rb
// Upstream: lib/gitlab/ci/config/interpolation/functions/split.rb
// Upstream: lib/gitlab/ci/config/interpolation/functions/default.rb
// Upstream: lib/expand_variables.rb

package interp

import (
	"math/big"
	"regexp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// function is one function of a block, matched by FunctionsStack#build_stack.
type function struct {
	name string
	args []string // the pattern's groups; "" for a group that did not take part
	set  []bool   // whether each group took part
	run  func(t *template, v *tree.Node, b *block, at *tree.Node, f *function) (*tree.Node, []string)
}

// functionDef is one class of FunctionsStack::FUNCTIONS. Ruby's \s is
// spelt out: Go's lacks \v.
type functionDef struct {
	name string
	re   *regexp.Regexp
	run  func(t *template, v *tree.Node, b *block, at *tree.Node, f *function) (*tree.Node, []string)
}

// functions is FunctionsStack::FUNCTIONS, in matching order.
var functions = []functionDef{
	{"truncate", regexp.MustCompile(`^truncate\([ \t\n\v\f\r]*([0-9]+)[ \t\n\v\f\r]*,[ \t\n\v\f\r]*([0-9]+)[ \t\n\v\f\r]*\)?$`), truncate},
	{"expand_vars", regexp.MustCompile(`^expand_vars$`), expandVars},
	{"posix_escape", regexp.MustCompile(`^posix_escape$`), posixEscape},
	{"split", regexp.MustCompile(`^split\('([^']*)'\)$`), split},
	{"default", regexp.MustCompile(`^default\((?:'([^']*)'|([A-Za-z0-9_.\[\]-]+))\)$`), dflt},
}

// buildStack is FunctionsStack#build_stack.
func buildStack(exprs []string) ([]*function, []string) {
	var out []*function
	var errs []string
	for i, e := range exprs {
		var def *functionDef
		var m []int
		for j := range functions {
			if m = functions[j].re.FindStringSubmatchIndex(e); m != nil {
				def = &functions[j]
				break
			}
		}
		if def == nil {
			errs = append(errs, "no function matching `"+e+"`: check that the function name, arguments, and types are correct")
			continue
		}
		if def.name == "split" && i < len(exprs)-1 {
			errs = append(errs, "split() must be the last function in a chain (it returns an array, not a string)")
			continue
		}
		f := &function{name: def.name, run: def.run}
		for g := 1; g < len(m)/2; g++ {
			ok := m[2*g] >= 0
			f.set = append(f.set, ok)
			if ok {
				f.args = append(f.args, e[m[2*g]:m[2*g+1]])
			} else {
				f.args = append(f.args, "")
			}
		}
		out = append(out, f)
	}
	return out, errs
}

// derived returns a new String with v's position and derivation: a
// function's result is still the input's value.
func derived(s string, v *tree.Node) *tree.Node {
	return tree.NewStr(s, tree.Meta{Span: v.Span(), Deriv: v.Derivation()})
}

// truncate is Functions::Truncate: input_value[offset, length] in characters,
// both clamped to the size.
func truncate(_ *template, v *tree.Node, _ *block, _ *tree.Node, f *function) (*tree.Node, []string) {
	s, ok := v.Str()
	if !ok {
		return nil, []string{"invalid input type: truncate can only be used with string inputs"}
	}
	r := []rune(s)
	offset, length := clampDigits(f.args[0], len(r)), clampDigits(f.args[1], len(r))
	return derived(string(r[offset:min(offset+length, len(r))]), v), nil
}

// clampDigits is digits.to_i.clamp(0, size).
func clampDigits(digits string, size int) int {
	i, _ := new(big.Int).SetString(digits, 10)
	if !i.IsInt64() || i.Int64() > int64(size) {
		return size
	}
	return int(i.Int64())
}

// variableRE is ExpandVariables::VARIABLES_REGEXP.
var variableRE = regexp.MustCompile(`\$[a-zA-Z_][a-zA-Z0-9_]*|\$\{[a-zA-Z_][a-zA-Z0-9_]*\}|%[a-zA-Z_][a-zA-Z0-9_]*%`)

// expandVars is Functions::ExpandVars. Without a variable reference the value
// is unchanged; with one, the result depends on the project's variables
// (predefined, project, group, instance, masked or not), which the tool does
// not know.
func expandVars(t *template, v *tree.Node, _ *block, at *tree.Node, _ *function) (*tree.Node, []string) {
	s, ok := v.Str()
	if !ok {
		return nil, []string{"invalid input type: expand_vars can only be used with string inputs"}
	}
	if variableRE.MatchString(s) {
		t.unsure("interp.functions", "expand_vars on a value that references variables (the project's variables are not known)", at)
		return nil, nil
	}
	return v, nil
}

// posixEscape is Functions::PosixEscape: Shellwords.shellescape.
func posixEscape(_ *template, v *tree.Node, _ *block, _ *tree.Node, _ *function) (*tree.Node, []string) {
	s, ok := v.Str()
	if !ok {
		return nil, []string{"invalid input type: posix_escape can only be used with string inputs"}
	}
	if s == "" {
		return derived("''", v), nil
	}
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\n':
			b.WriteString("'\n'")
		case r < 0x80 && (r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || strings.ContainsRune("_-.,:+/@", r)):
			b.WriteRune(r)
		default:
			b.WriteByte('\\')
			b.WriteRune(r)
		}
	}
	return derived(b.String(), v), nil
}

// split is Functions::Split: input_value.split(separator), each part
// stripped, the empty ones dropped. A separator of one space splits on runs
// of white space, as String#split does.
func split(_ *template, v *tree.Node, _ *block, _ *tree.Node, f *function) (*tree.Node, []string) {
	s, ok := v.Str()
	if !ok {
		return nil, []string{"invalid input type: split can only be used with string inputs"}
	}
	sep := f.args[0]
	if sep == "" {
		return nil, []string{"invalid argument: separator cannot be empty"}
	}
	var parts []string
	if sep == " " {
		parts = strings.FieldsFunc(s, func(r rune) bool { return r == ' ' || r >= '\t' && r <= '\r' })
	} else {
		parts = strings.Split(s, sep)
	}
	items := []*tree.Node{}
	for _, p := range parts {
		if p = rubyStrip(p); p != "" {
			items = append(items, derived(p, v))
		}
	}
	return tree.NewSeq(items, tree.Meta{Span: v.Span(), Deriv: v.Derivation()}), nil
}

// dflt is Functions::Default: the fallback (a literal, or a value read like
// a block's) when the value is nil or "". The fallback is read first, always.
func dflt(t *template, v *tree.Node, b *block, at *tree.Node, f *function) (*tree.Node, []string) {
	var fallback *tree.Node
	if f.set[0] {
		fallback = tree.NewStr(f.args[0], tree.Meta{Span: at.Span(), Deriv: at.Derivation()})
	} else {
		acc := t.access(f.args[1])
		if len(acc.errs) > 0 {
			msgs := make([]string, len(acc.errs))
			for i, e := range acc.errs {
				msgs[i] = "invalid argument: " + e
			}
			return nil, msgs
		}
		fallback = acc.value
		for _, name := range acc.inputs {
			if !containsString(b.inputs, name) {
				b.inputs = append(b.inputs, name)
			}
		}
		b.derivs = append(b.derivs, fallback.Derivation())
	}
	if s, ok := v.Str(); isNil(v) || ok && s == "" {
		return fallback, nil
	}
	return v, nil
}
