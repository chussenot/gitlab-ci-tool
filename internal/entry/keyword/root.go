// Upstream: lib/gitlab/ci/config/entry/root.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// rootAllowedKeys is Root::ALLOWED_KEYS.
var rootAllowedKeys = []string{"default", "include", "before_script", "image", "services",
	"after_script", "variables", "stages", "cache", "workflow"}

// Placeholders for the classes Root declares that other beads implement; the
// orchestrator replaces each with the real Def at merge.
var (
	defaultPlaceholder  = entry.Unsupported("keyword.core.default")  // Entry::Default (gct-i59)
	includesPlaceholder = entry.Unsupported("include.local")         // Entry::Includes: removed by stage 2, never specified here
	commandsPlaceholder = entry.Unsupported("keyword.core.script")   // Entry::Commands (gct-6sa)
	imagePlaceholder    = entry.Unsupported("keyword.core.image")    // Entry::Image (gct-kgc)
	servicesPlaceholder = entry.Unsupported("keyword.core.services") // Entry::Services (gct-kgc)
	cachesPlaceholder   = entry.Unsupported("keyword.core.cache")    // Entry::Caches (gct-kgc)
)

// emptyHash is the `default: {}` of Root's default and workflow entries.
func emptyHash() *tree.Node {
	return entry.Inject(tree.ErasedMap{}, "declared default {}", "lib/gitlab/ci/config/entry/root.rb:28-30")
}

// Root is Entry::Root, the whole configuration. Its constructor moves the
// jobs out of its config (Root#filter_jobs!); it composes them last, as the
// `jobs` entry (Root#compose_jobs!).
var Root = &entry.Def{
	Name:     "Root",
	Upstream: "lib/gitlab/ci/config/entry/root.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys(rootAllowedKeys...)),
	},
	Children: []entry.Child{
		{Key: "default", Def: defaultPlaceholder, Default: emptyHash},
		{Key: "include", Def: includesPlaceholder, Reserved: true},
		{Key: "before_script", Def: commandsPlaceholder, Reserved: true},
		{Key: "image", Def: imagePlaceholder, Reserved: true},
		{Key: "services", Def: servicesPlaceholder, Reserved: true},
		{Key: "after_script", Def: commandsPlaceholder, Reserved: true},
		{Key: "variables", Def: Variables, Reserved: true,
			Metadata: map[string]any{"allowed_value_data": []string{"value", "description", "expand", "options"}}},
		{Key: "stages", Def: Stages, Reserved: true},
		{Key: "cache", Def: cachesPlaceholder, Reserved: true},
		{Key: "workflow", Def: Workflow, Default: emptyHash},
	},
	Init: filterJobs,
	Compose: func(n, _ *entry.Node) {
		jobs, _ := n.Get("jobs_config").(*tree.Node)
		n.Create(entry.Spec{Def: Jobs, Value: jobs, Key: entry.SymKey("jobs"), Path: n.Path()})
	},
}

// filterJobs is Root#filter_jobs!: every key but the reserved ones that
// classifies as a job, or is not an allowed key, is a job; the config keeps
// the rest.
func filterJobs(n *entry.Node) {
	cfg := n.Config()
	if cfg == nil || cfg.Kind() != tree.KindMap {
		return
	}
	reserved := map[string]bool{}
	for _, c := range n.Def().Children {
		if c.Reserved {
			reserved[c.Key] = true
		}
	}
	allowed := map[string]bool{}
	for _, k := range rootAllowedKeys {
		allowed[k] = true
	}
	jobs, rest := tree.NewMapBuilder(0), tree.NewMapBuilder(0)
	for k, v := range cfg.Map().All() {
		sym, isSym := k.Sym()
		switch {
		case isSym && reserved[sym]:
			rest.Set(k, v)
		case findJobType(k, v) != nil || !isSym || !allowed[sym]:
			jobs.Set(k, v)
		default:
			rest.Set(k, v)
		}
	}
	n.Set("jobs_config", jobs.Node(n.Normalized(cfg)))
	if jobs.Len() > 0 {
		n.SetConfig(rest.Node(n.Normalized(cfg)))
	}
}
