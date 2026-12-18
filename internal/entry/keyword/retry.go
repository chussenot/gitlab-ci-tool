// Upstream: lib/gitlab/ci/config/entry/retry.rb
// Upstream: app/models/concerns/enums/ci/commit_status.rb

package keyword

import (
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// failureReasons are the keys of Enums::Ci::CommitStatus.failure_reasons
// (Ci::Build.failure_reasons), in order.
var failureReasons = []string{
	"unknown_failure", "script_failure", "api_failure", "stuck_or_timeout_failure",
	"runner_system_failure", "missing_dependency_failure", "runner_unsupported",
	"stale_schedule", "job_execution_timeout", "archived_failure", "unmet_prerequisites",
	"scheduler_failure", "data_integrity_failure", "forward_deployment_failure",
	"user_blocked", "project_deleted", "ci_quota_exceeded", "pipeline_loop_detected",
	"no_matching_runner", "trace_size_exceeded", "builds_disabled",
	"environment_creation_failure", "deployment_rejected", "failed_outdated_deployment_job",
	"job_execution_server_timeout", "stuck_pending_with_matching_runners",
	"stuck_pending_no_matching_runners", "no_updates_running", "no_updates_canceling",
	"server_timeout_running", "server_timeout_canceling", "runner_configuration_error",
	"runner_external_dependency_failure", "runner_interrupted",
	"runtime_environment_unavailable", "rules_parse_failure",
	"protected_environment_failure", "insufficient_bridge_permissions",
	"downstream_bridge_project_not_found", "invalid_bridge_trigger",
	"upstream_bridge_project_not_found", "insufficient_upstream_permissions",
	"bridge_pipeline_is_child_pipeline", "downstream_pipeline_creation_failed",
	"secrets_provider_not_found", "reached_max_descendant_pipelines_depth",
	"ip_restriction_failure", "reached_max_pipeline_hierarchy_size",
	"reached_downstream_pipeline_trigger_rate_limit", "duo_workflow_not_allowed",
	"job_router_failure", "job_token_expired", "id_token_burned_project_path",
	"downstream_project_trigger_resolved_to_empty", "secrets_manager_access_denied",
	"duo_workflow_connection_failure", "pipeline_variables_file_missing",
	"secrets_manager_source_not_accessible", "id_token_target_audience_not_allowed",
}

// failureReasonAliases are the keys of
// Enums::Ci::CommitStatus.failure_reason_aliases, in order.
var failureReasonAliases = []string{"stuck_or_timeout_failure", "job_execution_timeout"}

// retryWhen is FullRetry.possible_retry_when_values.
var retryWhen = append(append([]string(nil), failureReasons...), "always")

func retryLocation(*entry.Node) string { return "retry" }

// Retry is Entry::Retry, a job's `retry:`: an Integer (SimpleRetry) or a Hash
// (FullRetry). Its messages are located at "retry", with no job path.
var Retry = &entry.Def{
	Name:     "Retry",
	Upstream: "lib/gitlab/ci/config/entry/retry.rb",
	Strategies: []entry.Strategy{
		{Def: SimpleRetry, If: func(c *tree.Node) bool { return isKind(c, tree.KindInt) }},
		{Def: FullRetry, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: retryUnknown,
}

// SimpleRetry is Entry::Retry::SimpleRetry: an integer from 0 to 2; its
// value is {max: n}.
var SimpleRetry = &entry.Def{
	Name:     "SimpleRetry",
	Upstream: "lib/gitlab/ci/config/entry/retry.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false, kv{"max", n.Config()})
	},
	Location: retryLocation,
}

// FullRetry is Entry::Retry::FullRetry: {max, when, exit_codes}.
var FullRetry = &entry.Def{
	Name:     "FullRetry",
	Upstream: "lib/gitlab/ci/config/entry/retry.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("max", "when", "exit_codes")),
		entry.Validates("max", entry.Numericality(true, entry.GreaterThanOrEqualTo(0), entry.LessThanOrEqualTo(2))).AllowNil(),
		entry.Validates("when", entry.ArrayOfStringsOrString()).AllowNil(),
		entry.Validates("when", entry.AllowedArrayValues(retryWhen...)).AllowNil().
			If(func(n *entry.Node) bool { return isKind(n.Attr("when"), tree.KindSeq) }),
		entry.Validates("when", entry.Inclusion(retryWhen...)).AllowNil().
			If(func(n *entry.Node) bool { return isStr(n.Attr("when")) }),
		entry.Validates("exit_codes", entry.ArrayOfIntegersOrInteger()).AllowNil(),
	},
	Compose: func(n, _ *entry.Node) {
		// warn_on_deprecated_retry_when_values: Array.wrap(when) & aliases.
		var deprecated []string
		w := n.Attr("when")
		items := []*tree.Node{w}
		if isKind(w, tree.KindSeq) {
			items = w.ItemSlice()
		}
		for _, a := range failureReasonAliases {
			for _, it := range items {
				if strEq(it, a) {
					deprecated = append(deprecated, a)
					break
				}
			}
		}
		if len(deprecated) > 0 {
			n.AddWarning("uses deprecated `when` value(s): " + strings.Join(deprecated, ", ") + ". " +
				"These match the more specific failure reasons that replaced them; " +
				"migrate to those reasons. See https://docs.gitlab.com/ci/yaml/#retrywhen")
		}
	},
	Value: func(n *entry.Node) *tree.Node {
		var pairs []kv
		if w := n.Attr("when"); truthy(w) {
			pairs = append(pairs, kv{"when", wrap(n, w)})
		}
		codes := n.Attr("exit_codes")
		if truthy(codes) {
			pairs = append(pairs, kv{"exit_codes", wrap(n, codes)})
		} else if n.Has("exit_codes") {
			pairs = append(pairs, kv{"exit_codes", drop})
		}
		return merged(n, n.Config(), false, pairs...)
	},
	Location: retryLocation,
}

// retryUnknown is Entry::Retry::UnknownStrategy.
var retryUnknown = &entry.Def{
	Name:     "UnknownStrategy",
	Upstream: "lib/gitlab/ci/config/entry/retry.rb",
	Location: func(*entry.Node) string { return "retry config" },
	Errors: func(n *entry.Node) []string {
		return []string{n.Location() + " has to be either an integer or a hash"}
	},
}
