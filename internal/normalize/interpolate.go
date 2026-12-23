// Upstream: lib/gitlab/ci/config/interpolation/matrix_interpolator.rb

package normalize

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// matrixExpr is MatrixInterpolator::MATRIX_EXPRESSION_REGEXP (an RE2 regexp
// upstream too).
var matrixExpr = regexp.MustCompile(`(\$\[\[\s*matrix\.([a-zA-Z0-9_-]+)\s*\]\])`)

// interpolate is Normalizer#apply_matrix_interpolation: needs with each
// $[[ matrix.NAME ]] replaced by NAME's value among vars, or needs itself,
// unchanged, when nothing matched or a name is missing (the errors are then
// recorded for job).
func (nz *normalizer) interpolate(job tree.RubyString, vars, needs *tree.Node) *tree.Node {
	var errs []Error
	out := nz.interpolateValue(vars, needs, func(at *tree.Node, name string) {
		errs = append(errs, Error{Job: job.String(), Message: job.WithText(fmt.Sprintf("%s job: '%s' does not exist in matrix configuration", job, name)), At: at})
	})
	if len(errs) > 0 {
		nz.res.Errors = append(nz.res.Errors, errs...)
		return needs
	}
	return out
}

// interpolateValue is MatrixInterpolator#interpolate_value; it returns n
// itself when nothing changed.
func (nz *normalizer) interpolateValue(vars, n *tree.Node, missing func(*tree.Node, string)) *tree.Node {
	switch n.Kind() {
	case tree.KindStr, tree.KindBytes:
		return nz.interpolateString(vars, n, missing)
	case tree.KindMap:
		b := n.Map().Builder()
		changed := false
		for k, v := range n.Map().All() {
			if w := nz.interpolateValue(vars, v, missing); w != v {
				b.Set(k, w)
				changed = true
			}
		}
		if changed {
			return n.WithMap(b.Freeze())
		}
	case tree.KindSeq:
		items := n.ItemSlice()
		changed := false
		for i, v := range items {
			if w := nz.interpolateValue(vars, v, missing); w != v {
				items[i], changed = w, true
			}
		}
		if changed {
			return n.WithItems(items)
		}
	}
	return n
}

// interpolateString is MatrixInterpolator#interpolate_string.
func (nz *normalizer) interpolateString(vars, n *tree.Node, missing func(*tree.Node, string)) *tree.Node {
	result := nz.toS(n)
	matches := matrixExpr.FindAllStringSubmatch(result.String(), -1)
	if len(matches) == 0 {
		return n
	}
	inputs := []*prov.Derivation{n.Derivation()}
	for _, m := range matches {
		v, ok := mapOf(vars).GetStr(m[2])
		if !ok {
			missing(n, m[2])
			continue
		}
		inputs = append(inputs, v.Derivation())
		repl := nz.toS(v)
		result = nz.join(n, "", result, repl).WithText(gsub(result.String(), m[1], repl.String()))
	}
	return result.Str(tree.Meta{Span: n.Span(), Tag: n.Tag(), Style: n.Style(), Deriv: prov.New(prov.Spec{
		Op: prov.OpNormalize, Stage: prov.StageNormalized, Inputs: inputs,
		Detail: prov.NormalizeDetail{Entry: "Interpolation::MatrixInterpolator"},
	})})
}

// gsub is Ruby's String#gsub(pattern, replacement) with a String pattern:
// every occurrence replaced, the replacement's backslash sequences expanded
// (\0 and \& the match, \1 to \9 empty, \` and \' the pre- and post-match,
// \\ a backslash).
func gsub(s, pat, repl string) string {
	if !strings.Contains(repl, `\`) {
		return strings.ReplaceAll(s, pat, repl)
	}
	var b strings.Builder
	last := 0
	for i := strings.Index(s, pat); i >= 0; {
		start, end := last+i, last+i+len(pat)
		b.WriteString(s[last:start])
		for j := 0; j < len(repl); j++ {
			c := repl[j]
			if c != '\\' || j+1 == len(repl) {
				b.WriteByte(c)
				continue
			}
			j++
			switch d := repl[j]; {
			case d == '0' || d == '&':
				b.WriteString(s[start:end])
			case d >= '1' && d <= '9':
			case d == '`':
				b.WriteString(s[:start])
			case d == '\'':
				b.WriteString(s[end:])
			case d == '\\':
				b.WriteByte('\\')
			default:
				// shortcut: \k<name> is kept as written; Ruby has no named group to read here either.
				b.WriteByte('\\')
				b.WriteByte(d)
			}
		}
		last = end
		i = strings.Index(s[last:], pat)
	}
	b.WriteString(s[last:])
	return b.String()
}
