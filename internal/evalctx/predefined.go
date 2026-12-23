// Upstream: app/models/project.rb
// Upstream: app/models/merge_request.rb
// Upstream: app/models/project_auto_devops.rb
// Upstream: app/models/ci/external_pull_request.rb
// Upstream: app/models/clusters/platforms/kubernetes.rb
// Upstream: lib/gitlab/ci/variables/builder.rb
// Upstream: lib/gitlab/ci/variables/builder/pipeline.rb
// Upstream: lib/gitlab/ci/variables/builder/release.rb

package evalctx

import (
	"slices"
	"strconv"
	"strings"
)

// The table of the predefined names of the pin: every name GitLab can set while
// a pipeline is created, when it sets it and the Ruby line that says so. How a
// value follows from the context is Context.Predefined (and, for the names of a
// job, internal/vars). Names only a runner sets while a job runs are not
// predefined at creation time, and EE ones are not listed.

// Predefined is one row of the table.
type Predefined struct {
	Name string
	// File and Line are the Ruby that sets it, at the pin.
	File string
	Line int
	// When says in which pipelines or jobs GitLab sets it.
	When string
	// Job: set for jobs (and some for workflow rules), never in GitLab's
	// config_variables, which include locations and include:rules read.
	Job bool
}

// Table is the rows, in the order GitLab's builder appends the variables
// (scoped_variables_for_pipeline_seed); internal/vars puts the user's and the
// release's after the configuration's, as it does.
var Table = slices.Concat(
	rows(true, "lib/gitlab/ci/variables/builder.rb", "jobs",
		`CI_JOB_NAME:232 CI_JOB_NAME_SLUG:233 CI_JOB_GROUP_NAME:234 CI_JOB_STAGE:235`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "manual and delayed jobs",
		`CI_JOB_MANUAL:238`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "a created job, after rules",
		`CI_JOB_TAGS:208 CI_TRACEPARENT:278 CI_TRACESTATE:279`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "triggered pipelines",
		`CI_PIPELINE_TRIGGERED:241 CI_TRIGGER_SHORT_TOKEN:242`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "parallel jobs",
		`CI_NODE_INDEX:245`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "jobs",
		`CI_NODE_TOTAL:248`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "jobs with an environment",
		`CI_ENVIRONMENT_NAME:251 CI_ENVIRONMENT_ACTION:254 CI_ENVIRONMENT_TIER:257 CI_ENVIRONMENT_URL:262`),
	rows(false, "app/models/project.rb", "always",
		`CI:2896 GITLAB_CI:2897 CI_SERVER_FQDN:2898 CI_SERVER_URL:2899 CI_SERVER_HOST:2900
		CI_SERVER_PORT:2901 CI_SERVER_PROTOCOL:2902 CI_SERVER_SHELL_SSH_HOST:2903
		CI_SERVER_SHELL_SSH_PORT:2904 CI_SERVER_NAME:2905 CI_SERVER_VERSION:2906
		CI_SERVER_VERSION_MAJOR:2907 CI_SERVER_VERSION_MINOR:2908 CI_SERVER_VERSION_PATCH:2909
		CI_SERVER_REVISION:2910 GITLAB_FEATURES:2870 CI_PROJECT_ID:2871 CI_PROJECT_NAME:2872
		CI_PROJECT_TITLE:2873 CI_PROJECT_DESCRIPTION:2874 CI_PROJECT_TOPICS:2875 CI_PROJECT_PATH:2876
		CI_PROJECT_PATH_SLUG:2877 CI_PROJECT_NAMESPACE:2878 CI_PROJECT_NAMESPACE_SLUG:2879
		CI_PROJECT_NAMESPACE_ID:2880 CI_PROJECT_ROOT_NAMESPACE:2881 CI_PROJECT_ROOT_NAMESPACE_SLUG:2882
		CI_PROJECT_URL:2883 CI_PROJECT_VISIBILITY:2884 CI_PROJECT_REPOSITORY_LANGUAGES:2885
		CI_PROJECT_CLASSIFICATION_LABEL:2886 CI_DEFAULT_BRANCH:2887 CI_DEFAULT_BRANCH_SLUG:2888
		CI_CONFIG_PATH:2889`),
	rows(false, "app/models/project.rb", "with Pages enabled",
		`CI_PAGES_DOMAIN:2918 CI_PAGES_HOSTNAME:2919`),
	rows(false, "app/models/project.rb", "with the container registry enabled",
		`CI_REGISTRY:2958 CI_REGISTRY_IMAGE:2960`),
	rows(false, "app/models/project.rb", "with the dependency proxy enabled",
		`CI_DEPENDENCY_PROXY_SERVER:2940 CI_DEPENDENCY_PROXY_GROUP_IMAGE_PREFIX:2942
		CI_DEPENDENCY_PROXY_DIRECT_GROUP_IMAGE_PREFIX:2948`),
	rows(false, "app/models/project_auto_devops.rb", "with Auto DevOps enabled",
		`AUTO_DEVOPS_EXPLICITLY_ENABLED:19 STAGING_ENABLED:43 INCREMENTAL_ROLLOUT_ENABLED:44
		INCREMENTAL_ROLLOUT_MODE:45`),
	rows(false, "app/models/project.rb", "always",
		`CI_API_V4_URL:2925 CI_API_GRAPHQL_URL:2926 CI_TEMPLATE_REGISTRY_HOST:2932`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "always",
		`CI_PIPELINE_IID:50 CI_PIPELINE_SOURCE:51`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "a created pipeline, after rules",
		`CI_PIPELINE_CREATED_AT:52 CI_PIPELINE_NAME:53`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "scheduled pipelines",
		`CI_PIPELINE_SCHEDULE_DESCRIPTION:56`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "with a source ref path",
		`CI_CONFIG_REF_URI:60`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "with a commit",
		`CI_COMMIT_SHA:69 CI_COMMIT_SHORT_SHA:70 CI_COMMIT_BEFORE_SHA:71 CI_COMMIT_REF_NAME:72
		CI_COMMIT_REF_SLUG:73`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "branch pipelines",
		`CI_COMMIT_BRANCH:74`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "branch pipelines off the default branch",
		`CI_COMMIT_DEFAULT_BRANCH_BASE_SHA:75`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "with a commit",
		`CI_COMMIT_MESSAGE:77 CI_COMMIT_MESSAGE_IS_TRUNCATED:78 CI_COMMIT_TITLE:79
		CI_COMMIT_DESCRIPTION:80 CI_COMMIT_REF_PROTECTED:81 CI_COMMIT_TIMESTAMP:82 CI_COMMIT_AUTHOR:83
		CI_COMMIT_USER_LOGIN:84`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "tag pipelines",
		`CI_COMMIT_TAG:91 CI_COMMIT_TAG_MESSAGE:95`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "merge request pipelines",
		`CI_MERGE_REQUEST_EVENT_TYPE:109 CI_MERGE_REQUEST_SOURCE_BRANCH_SHA:110
		CI_MERGE_REQUEST_TARGET_BRANCH_SHA:111 CI_MERGE_REQUEST_DIFF_ID:114
		CI_MERGE_REQUEST_DIFF_BASE_SHA:115 CI_MERGE_REQUEST_PIPELINE_BASE_SHA:119`),
	rows(false, "app/models/merge_request.rb", "merge request pipelines",
		`CI_MERGE_REQUEST_ID:2475 CI_MERGE_REQUEST_IID:2476 CI_MERGE_REQUEST_REF_PATH:2477
		CI_MERGE_REQUEST_PROJECT_ID:2478 CI_MERGE_REQUEST_PROJECT_PATH:2479
		CI_MERGE_REQUEST_PROJECT_URL:2480 CI_MERGE_REQUEST_TARGET_BRANCH_NAME:2481
		CI_MERGE_REQUEST_TARGET_BRANCH_PROTECTED:2482 CI_MERGE_REQUEST_TITLE:2483
		CI_MERGE_REQUEST_DRAFT:2484 CI_MERGE_REQUEST_DESCRIPTION:2487
		CI_MERGE_REQUEST_DESCRIPTION_IS_TRUNCATED:2488 CI_MERGE_REQUEST_ASSIGNEES:2489
		CI_MERGE_REQUEST_MILESTONE:2490 CI_MERGE_REQUEST_LABELS:2491 CI_MERGE_REQUEST_SQUASH_ON_MERGE:2492
		CI_MERGE_REQUEST_SOURCE_PROJECT_ID:3523 CI_MERGE_REQUEST_SOURCE_PROJECT_PATH:3524
		CI_MERGE_REQUEST_SOURCE_PROJECT_URL:3525 CI_MERGE_REQUEST_SOURCE_BRANCH_NAME:3526
		CI_MERGE_REQUEST_SOURCE_BRANCH_PROTECTED:3527`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "pipelines started by another pipeline",
		`CI_UPSTREAM_PIPELINE_ID:132 CI_UPSTREAM_PROJECT_ID:133 CI_UPSTREAM_JOB_ID:134`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "with open merge requests",
		`CI_OPEN_MERGE_REQUESTS:28`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "on a FIPS instance",
		`CI_GITLAB_FIPS_MODE:33`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "with an active Kubernetes integration",
		`CI_KUBERNETES_ACTIVE:35`),
	rows(false, "lib/gitlab/ci/variables/builder/pipeline.rb", "during a deploy freeze",
		`CI_DEPLOY_FREEZE:36`),
	rows(false, "app/models/ci/external_pull_request.rb", "external pull request pipelines",
		`CI_EXTERNAL_PULL_REQUEST_IID:79 CI_EXTERNAL_PULL_REQUEST_SOURCE_REPOSITORY:80
		CI_EXTERNAL_PULL_REQUEST_TARGET_REPOSITORY:81 CI_EXTERNAL_PULL_REQUEST_SOURCE_BRANCH_SHA:82
		CI_EXTERNAL_PULL_REQUEST_TARGET_BRANCH_SHA:83 CI_EXTERNAL_PULL_REQUEST_SOURCE_BRANCH_NAME:84
		CI_EXTERNAL_PULL_REQUEST_TARGET_BRANCH_NAME:85`),
	rows(true, "app/models/clusters/platforms/kubernetes.rb", "jobs of a project with a Kubernetes cluster or agent",
		`KUBE_URL:99 KUBE_CA_PEM:103 KUBE_CA_PEM_FILE:104 KUBE_TOKEN:111 KUBE_NAMESPACE:112`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "jobs of a project with a Kubernetes cluster or agent",
		`KUBECONFIG:138`),
	rows(true, "lib/gitlab/ci/variables/builder.rb", "jobs and workflow rules, with a user",
		`GITLAB_USER_ID:147 GITLAB_USER_EMAIL:148 GITLAB_USER_LOGIN:149 GITLAB_USER_NAME:150`),
	rows(true, "lib/gitlab/ci/variables/builder/release.rb", "tag pipelines with a release",
		`CI_RELEASE_DESCRIPTION:25 CI_RELEASE_NAME:30`),
)

func rows(job bool, file, when, names string) []Predefined {
	var out []Predefined
	for _, f := range strings.Fields(names) {
		name, line, _ := strings.Cut(f, ":")
		n, _ := strconv.Atoi(line)
		out = append(out, Predefined{Name: name, File: file, Line: n, When: when, Job: job})
	}
	return out
}

var configNames, jobNames = func() (config, job map[string]bool) {
	config, job = map[string]bool{}, map[string]bool{}
	for _, r := range Table {
		if r.Job {
			job[r.Name] = true
		} else {
			config[r.Name] = true
		}
	}
	return config, job
}()

// IsPredefined reports whether name is in the table of predefined names.
func IsPredefined(name string) bool { return configNames[name] || jobNames[name] }
