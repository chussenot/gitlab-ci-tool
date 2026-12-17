// Upstream: lib/gitlab/config/loader/yaml.rb

package yamlx

import (
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Blank is ActiveSupport's Object#blank? on a loaded value (Yaml#blank?):
// nil and false; a String that is empty or only white space (Unicode
// White_Space; ASCII white space for a binary String); an empty Symbol,
// Array or Hash. Numbers, true and !reference objects are not blank.
func Blank(n *tree.Node) bool {
	switch n.Kind() {
	case tree.KindNull:
		return true
	case tree.KindBool:
		b, _ := n.Bool()
		return !b
	case tree.KindStr, tree.KindTmpl:
		t, _ := n.Text()
		return strings.TrimFunc(t, unicode.IsSpace) == ""
	case tree.KindBytes:
		t, _ := n.Text()
		return strings.Trim(t, " \t\n\v\f\r") == ""
	case tree.KindSym:
		t, _ := n.Text()
		return t == ""
	case tree.KindSeq, tree.KindMap:
		return n.Len() == 0
	}
	return false
}
