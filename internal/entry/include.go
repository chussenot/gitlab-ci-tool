// Upstream: lib/gitlab/ci/config/entry/concerns/base_include.rb

package entry

import (
	"encoding/base64"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// BaseIncludeChecks is the `validate` block of Concerns::BaseInclude, shared
// by Entry::Include and Header::Include.
func BaseIncludeChecks(v *V) {
	if !isKind(v.Config(), tree.KindMap) {
		return
	}
	if truthy(v.Attr("project")) && Blank(v.Attr("file")) {
		v.Add("config", "must specify the file where to fetch the config from")
	}
	integrity := v.Attr("integrity")
	if !truthy(integrity) {
		return
	}
	if Blank(v.Attr("remote")) {
		v.Add("config", "integrity can only be specified for remote includes")
	}
	s, _ := integrity.Text()
	if !isString(integrity) || !strings.HasPrefix(s, "sha256-") {
		v.Add("config", "integrity hash must start with 'sha256-'")
		return
	}
	if !strictBase64(strings.TrimPrefix(s, "sha256-")) {
		v.Add("config", "integrity hash must be base64 encoded")
	}
}

// strictBase64 is Base64.strict_decode64 not raising: padded, canonical, no
// line breaks.
func strictBase64(s string) bool {
	if strings.ContainsAny(s, "\r\n") {
		return false
	}
	_, err := base64.StdEncoding.Strict().DecodeString(s)
	return err == nil
}

// truthy is Ruby truthiness: not nil, not false.
func truthy(v *tree.Node) bool {
	if isNil(v) {
		return false
	}
	b, ok := v.Bool()
	return !ok || b
}
