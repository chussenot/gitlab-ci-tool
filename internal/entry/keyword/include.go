// Upstream: lib/gitlab/ci/config/entry/includes.rb
// Upstream: lib/gitlab/ci/config/entry/include.rb
// Upstream: lib/gitlab/ci/config/entry/include/rules.rb
// Upstream: lib/gitlab/ci/config/entry/include/rules/rule.rb
// Upstream: lib/gitlab/ci/config/entry/concerns/base_include.rb
// Upstream: lib/gitlab/ci/config/entry/concerns/base_includes.rb

package keyword

import (
	"encoding/base64"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Includes is Entry::Includes: a string or an array of Include, as the root
// `include:` and a trigger's `include:` hold them. A trigger gives it
// max_size 3. Fetching what it names is stage 2's work; this validates it.
var Includes = &entry.Def{
	Name:     "Includes",
	Upstream: "lib/gitlab/ci/config/entry/includes.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOrString()),
		entry.Validate(func(v *entry.V) {
			limit, _ := v.Node().Opt("max_size").(int)
			if c := v.Config(); limit > 0 && isKind(c, tree.KindSeq) && c.Len() > limit {
				v.Add("config", "is too long (maximum is "+strconv.Itoa(limit)+")")
			}
		}),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return Include },
}

// includeAllowedKeys is Include::ALLOWED_KEYS.
var includeAllowedKeys = []string{"local", "file", "remote", "project", "ref", "integrity", "cache",
	"template", "artifact", "inputs", "job", "rules", "component"}

func includeIsHash(n *entry.Node) bool { return isKind(n.Config(), tree.KindMap) }

// Include is Entry::Include, one include: a string or a Hash.
var Include = &entry.Def{
	Name:     "Include",
	Upstream: "lib/gitlab/ci/config/entry/include.rb",
	Kind:     entry.Configurable,
	// BaseInclude#skip_config_hash_validation? is true.
	SkipConfigHashValidation: func(*entry.Node) bool { return true },
	Validations: []entry.Validation{
		// BaseInclude's validations, then the class's own.
		entry.Validates("config", entry.HashOrString()),
		entry.Validate(baseIncludeChecks),
		entry.Validates("cache", entry.IncludeCache()).If(func(n *entry.Node) bool {
			return includeIsHash(n) && !entry.Blank(n.Attr("cache"))
		}),
		entry.Validates("config", entry.AllowedKeys(includeAllowedKeys...)),
		entry.Validate(func(v *entry.V) {
			if includeIsHash(v.Node()) && truthy(v.Attr("artifact")) && entry.Blank(v.Attr("job")) {
				v.Add("config", "must specify the job where to fetch the artifact from")
			}
		}),
		entry.Validates("rules", entry.ArrayOfHashes()).AllowNil(),
	},
	Children: []entry.Child{{Key: "rules", Def: IncludeRules}},
}

// baseIncludeChecks is the `validate` block of Concerns::BaseInclude.
func baseIncludeChecks(v *entry.V) {
	if !includeIsHash(v.Node()) {
		return
	}
	if truthy(v.Attr("project")) && entry.Blank(v.Attr("file")) {
		v.Add("config", "must specify the file where to fetch the config from")
	}
	integrity := v.Attr("integrity")
	if !truthy(integrity) {
		return
	}
	if entry.Blank(v.Attr("remote")) {
		v.Add("config", "integrity can only be specified for remote includes")
	}
	s, _ := integrity.Text()
	if !isStr(integrity) || !strings.HasPrefix(s, "sha256-") {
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

// IncludeRules is Entry::Include::Rules: an array of IncludeRule.
var IncludeRules = &entry.Def{
	Name:     "Rules",
	Upstream: "lib/gitlab/ci/config/entry/include/rules.rb",
	Kind:     entry.ComposableArray,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.Type(entry.ClassArray)),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return IncludeRule },
}

// IncludeRule is Entry::Include::Rules::Rule, one rule of an include:
// {if, exists, when, changes}.
var IncludeRule = &entry.Def{
	Name:     "Rule",
	Upstream: "lib/gitlab/ci/config/entry/include/rules/rule.rb",
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Presence()),
		entry.Validates("config", entry.Type(entry.ClassHash)),
		entry.Validates("config", entry.AllowedKeys("if", "exists", "when", "changes")),
		entry.Validates("if", entry.Expression()).AllowNil(),
		entry.Validates("when", entry.AllowedValues("never", "always")).AllowNil(),
	},
	Children: []entry.Child{
		{Key: "changes", Def: Changes},
		{Key: "exists", Def: Exists, Metadata: map[string]any{"disable_simple_exists_paths_limit": true}},
	},
	// config.merge(changes:, exists:).compact: what External::Rules evaluates.
	Value: func(n *entry.Node) *tree.Node {
		val := func(key string) *tree.Node {
			c := n.Child(key)
			if !c.Specified() {
				return nil
			}
			if !c.Relevant() {
				return n.Attr(key)
			}
			return n.ChildValue(key)
		}
		return merged(n, n.Config(), true, kv{"changes", val("changes")}, kv{"exists", val("exists")})
	},
}
