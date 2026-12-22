// Upstream: lib/gitlab/ci/variables/helpers.rb
// Upstream: lib/gitlab/ci/pipeline/seed/build.rb

package vars

import (
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// FromYAML is Helpers.transform_to_array on variables a composed
// configuration holds: a Hash of name => value or name => {value:, raw:} (the
// root's, a rule's), or the Array of {key:, value:, raw:} it made of one (a
// job's build attributes). source labels them ("global variables", "job
// variables", "rules:variables").
func FromYAML(n *tree.Node, source string) []Variable {
	if n == nil {
		return nil
	}
	var out []Variable
	// data is the value itself, or the Hash that holds it.
	add := func(name string, data, value, raw *tree.Node) {
		v := Variable{Key: name, Source: source, Origin: data.Derivation()}
		if value != nil {
			text := tree.TextOf(value, false) // the entries made it a String
			v.Value, v.Origin = text.String(), value.Derivation()
			if text.IsBinary() {
				// GitLab compares it with UTF-8 text, or raises.
				v.Value, v.Need = "", "the text of a non-ASCII !!binary string"
			}
		}
		if raw != nil {
			v.Raw, _ = raw.Bool()
		}
		out = append(out, v)
	}
	switch n.Kind() {
	case tree.KindMap:
		for k, data := range n.Map().All() {
			if data.Kind() != tree.KindMap {
				add(tree.KeyString(k), data, data, nil)
				continue
			}
			add(tree.KeyString(k), data, get(data, "value"), get(data, "raw"))
		}
	case tree.KindSeq:
		for _, data := range n.ItemSlice() {
			add(tree.KeyString(get(data, "key")), data, get(data, "value"), get(data, "raw"))
		}
	}
	return out
}

// JobOf is what a job's predefined variables follow from, read from its build
// attributes (Result#build_attributes).
func JobOf(build *tree.Node) Job {
	options := get(build, "options")
	j := Job{
		Name: text(build, "name"), Stage: text(build, "stage"), When: text(build, "when"),
		Instance: number(options, "instance"), Parallel: number(get(options, "parallel"), "total"),
	}
	// `attributes[:environment].present?`
	if name := text(build, "environment"); !blank(name) {
		e := get(options, "environment")
		j.Environment = &Environment{Name: name, Action: text(e, "action"), Tier: text(e, "deployment_tier"), URL: text(e, "url")}
	}
	return j
}

// InheritanceOf is a job's root_variables_inheritance, from its build
// attributes: true (also when it has none), false or the names.
func InheritanceOf(build *tree.Node) Inheritance {
	n := get(build, "root_variables_inheritance")
	if n == nil {
		return Inheritance{All: true}
	}
	in := Inheritance{}
	in.All, _ = n.Bool()
	if n.Kind() == tree.KindSeq {
		for _, it := range n.ItemSlice() {
			in.Only = append(in.Only, tree.KeyString(it))
		}
	}
	return in
}

// get is hash[key] where n is a Hash; nil for a null value.
func get(n *tree.Node, key string) *tree.Node {
	if n == nil || n.Kind() != tree.KindMap {
		return nil
	}
	if v, ok := n.Get(key); ok && v.Kind() != tree.KindNull {
		return v
	}
	return nil
}

func text(n *tree.Node, key string) string { return tree.TextOf(get(n, key), false).String() }

func number(n *tree.Node, key string) int {
	v := get(n, key)
	if v == nil {
		return 0
	}
	i, _ := v.Int()
	return int(i)
}
