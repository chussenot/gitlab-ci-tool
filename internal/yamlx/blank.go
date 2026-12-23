// Upstream: lib/gitlab/config/loader/yaml.rb

package yamlx

import (
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Blank is Object#blank? on a loaded value (Yaml#blank?): nil and false; a
// String that String#blank? calls blank (rstr.Blank); an empty Symbol, Array
// or Hash. Numbers, true and !reference objects are not blank.
func Blank(n *tree.Node) bool {
	switch n.Kind() {
	case tree.KindNull:
		return true
	case tree.KindBool:
		b, _ := n.Bool()
		return !b
	case tree.KindStr, tree.KindTmpl, tree.KindBytes:
		t, _ := n.Text()
		return rstr.Blank(t)
	case tree.KindSym:
		t, _ := n.Text()
		return t == ""
	case tree.KindSeq, tree.KindMap:
		return n.Len() == 0
	}
	return false
}
