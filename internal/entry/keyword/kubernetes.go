// Upstream: lib/gitlab/ci/config/entry/kubernetes.rb

package keyword

import "github.com/chussenot/gitlab-ci-tool/internal/entry"

func kubernetesPresent(attr string) func(n *entry.Node) bool {
	return func(n *entry.Node) bool { return !assetBlank(n.Attr(attr)) }
}

// kubernetesAgentRequired is Kubernetes#agent_required?.
func kubernetesAgentRequired(n *entry.Node) bool {
	if !assetBlank(n.Attr("flux_resource_path")) || !assetBlank(n.Attr("dashboard")) {
		return true
	}
	mr := n.Attr("managed_resources")
	enabled := assetGet(mr, "enabled")
	if enabled == nil {
		return false
	}
	b, ok := enabled.Bool()
	return ok && b
}

// Kubernetes is Entry::Kubernetes, `environment:kubernetes`.
// managed_resources and dashboard are JSON schemas the tool does not check.
var Kubernetes = &entry.Def{
	Name:     "Kubernetes",
	Upstream: "lib/gitlab/ci/config/entry/kubernetes.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash), entry.Presence()),
		entry.Validates("config", entry.AllowedKeys("namespace", "agent", "flux_resource_path", "managed_resources", "dashboard")),
		entry.Validates("namespace", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("namespace", entry.Presence()).If(kubernetesPresent("flux_resource_path")),
		entry.Validates("agent", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("agent", entry.Presence()).If(kubernetesAgentRequired),
		entry.Validates("flux_resource_path", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("managed_resources", entry.JSONSchema("json-schema",
			"the managed_resources JSON schema (environment:kubernetes:managed_resources)")).AllowNil(),
		entry.Validates("dashboard", entry.JSONSchema("json-schema",
			"the dashboard JSON schema (environment:kubernetes:dashboard)")).If(kubernetesPresent("dashboard")),
		entry.Validate(func(v *entry.V) {
			dashboard := v.Attr("dashboard")
			if !assetBlank(v.Attr("namespace")) && !assetBlank(assetGet(dashboard, "namespace")) {
				v.Add("namespace", "cannot be specified when dashboard.namespace is set")
			}
			if !assetBlank(v.Attr("flux_resource_path")) && !assetBlank(assetGet(dashboard, "flux_resource_path")) {
				v.Add("flux_resource_path", "cannot be specified when dashboard.flux_resource_path is set")
			}
		}),
	},
}
