// Upstream: lib/gitlab/ci/config/entry/base_input.rb

package entry

import (
	"fmt"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// MaxInputOptions is BaseInput::ALLOWED_OPTIONS_LIMIT.
const MaxInputOptions = 50

// InputOptionsChecks is the `validate` block of BaseInput on the attribute
// input_options, shared by Header::Input and JobInput. crash is the code of the
// NoMethodError `input_options&.size` raises on what has no size.
func InputOptionsChecks(crash diag.Code) func(v *V) {
	return func(v *V) {
		o := v.Attr("input_options")
		size, ok := rubySize(o)
		if !ok {
			v.Check("input_options", Crash(crash, "NoMethodError", "an input whose `options` is a number with a decimal point, a boolean or a !reference"))
			return
		}
		if size > MaxInputOptions {
			v.Add("config", fmt.Sprintf("cannot define more than %d options", MaxInputOptions))
		}
		if isKind(o, tree.KindSeq) {
			for _, it := range o.ItemSlice() {
				if isNil(it) {
					v.Add("config", "options array cannot contain null values")
					break
				}
			}
		}
	}
}

// rubySize is `n&.size.to_i`; ok is false when n's class has no such method.
func rubySize(n *tree.Node) (size int, ok bool) {
	if isNil(n) {
		return 0, true
	}
	switch n.Kind() {
	case tree.KindSeq, tree.KindMap:
		return n.Len(), true
	case tree.KindStr, tree.KindSym, tree.KindBytes, tree.KindTmpl:
		return tree.TextOf(n, false).Len(), true
	case tree.KindInt: // the bytes of the number, 8 at least
		b, _ := n.BigInt()
		return max(8, (b.BitLen()+7)/8), true
	}
	return 0, false
}
