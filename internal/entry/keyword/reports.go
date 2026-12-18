// Upstream: lib/gitlab/ci/config/entry/reports.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// reportsAllowedKeys is Reports::ALLOWED_KEYS.
var reportsAllowedKeys = []string{"junit", "codequality", "sast", "secret_detection", "dependency_scanning",
	"container_scanning", "dast", "performance", "browser_performance", "load_performance", "license_scanning",
	"metrics", "lsif", "dotenv", "terraform", "accessibility", "coverage_fuzzing", "api_fuzzing",
	"cluster_image_scanning", "requirements", "requirements_v2", "coverage_report", "cyclonedx", "annotations",
	"repository_xray", "sarif"}

// reportsPathKeys are the reports validated as `array_of_strings_or_string`,
// in declaration order (sast twice, as in Ruby).
var reportsPathKeys = []string{"junit", "api_fuzzing", "coverage_fuzzing", "sast", "sast", "secret_detection",
	"dependency_scanning", "container_scanning", "cluster_image_scanning", "dast", "performance",
	"browser_performance", "load_performance", "license_scanning", "metrics", "lsif", "dotenv", "terraform",
	"accessibility", "requirements", "requirements_v2", "cyclonedx", "annotations", "repository_xray", "sarif"}

// lsifDocsURL is help_page_url('user/project/code_intelligence.md') on the
// oracle's host.
// shortcut: the host is the recording's (http://localhost); a real instance
// writes its own external URL there.
const lsifDocsURL = "http://localhost/help/user/project/code_intelligence.md"

// Reports is Entry::Reports, `artifacts:reports`. Its value is the config
// without nulls, every report but a mapping wrapped in an Array.
var Reports = &entry.Def{
	Name:     "Reports",
	Upstream: "lib/gitlab/ci/config/entry/reports.rb",
	Kind:     entry.Configurable,
	Validations: func() []entry.Validation {
		vs := []entry.Validation{
			entry.Validates("config", entry.Type(entry.ClassHash)),
			entry.Validates("config", entry.AllowedKeys(reportsAllowedKeys...)),
		}
		for _, k := range reportsPathKeys {
			vs = append(vs, entry.Validates(k, entry.ArrayOfStringsOrString()).AllowNil())
		}
		return vs
	}(),
	Children: []entry.Child{{Key: "coverage_report", Def: CoverageReport}},
	Compose: func(n *entry.Node, _ *entry.Node) { // warn_on_deprecated_lsif
		if !n.HasValue("lsif") {
			return
		}
		for a := n.Parent(); a != nil; a = a.Parent() {
			if k := a.Key(); k != nil && k.Kind() == tree.KindSym {
				if s, _ := k.Sym(); s == "code_intelligence_go" {
					return
				}
			}
		}
		n.AddWarning("uses `lsif`, which is deprecated in 19.7. Code Intelligence is planned for removal in 20.0. " +
			"See " + lsifDocsURL)
	},
	Value: func(n *entry.Node) *tree.Node {
		cfg := n.Config()
		if !assetIsMap(cfg) {
			return cfg
		}
		replace := map[string]*tree.Node{}
		for k, v := range cfg.Map().All() {
			if !assetNil(v) && !assetIsMap(v) && !assetIsSeq(v) {
				replace[tree.KeyString(k)] = assetArray(n, v)
			}
		}
		return assetCompact(n, replace)
	},
}
