// Upstream: lib/gitlab/ci/config/entry/job_input.rb
// Upstream: lib/gitlab/ci/config/entry/base_input.rb
// Upstream: lib/ci/inputs/builder.rb
// Upstream: lib/gitlab/config/entry/composable_hash.rb

package keyword

import (
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/inputs"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const jobInputUpstream = "lib/gitlab/ci/config/entry/job_input.rb"

// inputAttr reads an attribute BaseInput declares with prefix: :input.
func inputAttr(name string) func(n *entry.Node) *tree.Node {
	return func(n *entry.Node) *tree.Node { return n.Attr(name) }
}

// JobInput is Entry::JobInput, one input of a job's `inputs:`. Only its
// structure is checked here; Job's composed validation checks a default
// against its type (jobInputsBuilt).
var JobInput = &entry.Def{
	Name:     "JobInput",
	Upstream: jobInputUpstream,
	Attrs: map[string]func(n *entry.Node) *tree.Node{
		"key":               (*entry.Node).Key,
		"input_default":     inputAttr("default"),
		"input_description": inputAttr("description"),
		"input_options":     inputAttr("options"),
		"input_regex":       inputAttr("regex"),
		"input_type":        inputAttr("type"),
	},
	Validations: []entry.Validation{
		// BaseInput's `included` block first, then the class's own.
		entry.Validates("key", entry.Alphanumeric()),
		entry.Validates("input_description", entry.Alphanumeric()).AllowNil(),
		entry.Validates("input_regex", entry.Type(entry.ClassString)).AllowNil(),
		entry.Validates("input_type", entry.AllowedValues(inputs.Types...)).AllowNil(),
		entry.Validates("input_options", entry.Type(entry.ClassArray)).AllowNil(),
		entry.Validate(entry.InputOptionsChecks(diag.KEYInputOptionsCrash)),
		entry.Validates("config", entry.Type(entry.ClassHash), entry.AllowedKeys("default", "description", "options", "regex", "type")),
		entry.Validate(func(v *entry.V) {
			if isKind(v.Config(), tree.KindMap) && isNil(v.Attr("default")) {
				v.Add("base", "must have a default value")
			}
		}),
	},
	Value: func(n *entry.Node) *tree.Node {
		t := n.Attr("type")
		if !truthy(t) {
			t = entry.Inject("string", "input type defaults to string", jobInputUpstream+":23")
		}
		return merged(n, n.Config(), false, kv{"type", t})
	},
}

// JobInputs is the ComposableHash a job declares for `inputs:`, with
// JobInput as its composable class.
var JobInputs = &entry.Def{
	Name:     "ComposableHash",
	Upstream: "lib/gitlab/config/entry/composable_hash.rb",
	Kind:     entry.ComposableHash,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Type(entry.ClassHash)),
	},
	Composable: func(*entry.Node, *tree.Node, *tree.Node) *entry.Def { return JobInput },
}
