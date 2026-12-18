// Package entry is a port of GitLab's entry framework (lib/gitlab/config/entry/):
// the tree of typed nodes GitLab builds from the merged configuration, their
// validations, the order and text of their messages, their composed values,
// and inheritance from `default:`. The keyword classes themselves live in
// internal/entry/keyword; this package knows none of them.
//
// It is layer L1: it imports internal/tree, internal/prov, internal/diag,
// internal/gitlabversion and internal/rubycompat only.
//
// # Model
//
// A Ruby entry class is a [Def], a value declared once as a package-level
// variable; a node built from it is a [Node]. Defining a keyword is declaring
// a Def; parents name their children's Defs in [Child] declarations, so a new
// class is registered by the variable that holds it and the parent that
// lists it, nothing else. The Ruby modules map to fields:
//
//   - Node and Validatable: Kind Leaf, Validations.
//   - Configurable (+ Attributable): Kind Configurable, Children (the `entry`
//     declarations), SkipConfigHashValidation; attributes are config[attr] or
//     Attrs.
//   - ComposableHash / ComposableArray subclasses: those Kinds, Composable,
//     ComposableMetadata.
//   - Simplifiable: Strategies and Unknown (the UnknownStrategy class).
//   - Inheritable: Child.Inherit and Inherit (overwrite_entry).
//   - Overridden methods: Init (constructor block), Compose (the block given to
//     super in compose!), After (code after super), Location, Value, Errors,
//     Irrelevant (relevant? false), Default (self.default).
//
// Ruby keeps `validations` per class: a subclass does not inherit its parent's
// (the Composable bases' `type:` checks included). Declare in Validations what
// the Ruby validator of that very class holds: validations of included
// modules first, in inclusion order, then the class's own, then EE's.
//
// # Lifecycle
//
// [Run] builds a root node, or one node at a location given by
// Options.Ancestors and Options.Key, as Gitlab::Ci::Config does:
//
//  1. Factory#create!: a non-null value builds the class (strategy dispatch
//     included); a null or absent one builds the declared or class default,
//     unspecified, or an undefined node when there is none.
//  2. The constructor: Init, then the :new validations.
//  3. compose!(deps): when the node is valid, its declared children are
//     created (Configurable, when the config is a Hash) or one child per key or
//     item (Composable kinds); then Compose; then every child is composed, in
//     creation order. Then, valid or not, the :composed validations (every
//     validation without `on:` again, plus the :composed ones; skipped with
//     feature flag ci_config_skip_unneeded_composed_validation when the class
//     has none), then inheritance, then After.
//
// A validation pass first clears the node's messages, as ActiveModel's valid?
// does. A node invalid at :new creates no child, so its descendants report
// nothing.
//
// # Messages
//
// GitLab's errors are a node's own messages, then its children's in creation
// order, recursively; nothing is de-duplicated, and an entry reached through
// inheritance reports its errors (and warnings) under every holder. A
// validator message is "<location> <Attribute> <message>" (no attribute for
// "base") lowercased with Ruby's downcase, then `jobs <name> config should
// implement` gets underscores. A location is the non-nil keys of the ancestors
// and the node's own key (or its humanised class name) joined by ":". Errors
// overrides keep their own text and case; warnings keep their case.
//
// Each message is a diag.Diagnostic with a KEY code (the check it comes
// from), GitLab's text, the path and span of the value it is about, and, for
// a message repeated through inheritance, the holder in Related.
//
// # Checks the tool does not implement
//
// A keyword declared with [Unsupported], or a check declared with [Skip]
// ([Expression] on a construct internal/expr does not reproduce; [JSONSchema] on a value it cannot convert), reports one TOOL diagnostic at its value and
// makes the result incomplete; the tool does not guess its errors or value.
// Following design D5, a KEY diagnostic is uncertain when a skipped check
// belongs to the :new validation of an ancestor of its node (the ancestor
// might have been invalid and hidden it), or when the validation producing it
// read, through [V], a value whose check was skipped. Callers must add Errors
// and Warnings to a diag.List before Tools ([Result.Diagnostics] is in that
// order), because List.Add marks everything after a TOOL diagnostic uncertain.
//
// # Values and provenance
//
// A node's value is its config when it has no children, else the Hash of its
// specified and relevant children's values (inherited ones wrapped in a
// `default` derivation). Value overrides must return the tree's own nodes, or
// new nodes built with [Node.Normalized] (op normalize, inputs the source
// nodes), [Inject] (op inject, a value GitLab adds with no source) or
// [Flatten]; every composed node passes Derivation().Check(). Hash keys are
// [SymKey] Symbols, as in Ruby.
//
// # Worked example: Stages and Stage
//
// Entry::Stages (lib/gitlab/ci/config/entry/stages.rb) is a Node with one
// validation, a class default and a value override:
//
//	class Stages < ::Gitlab::Config::Entry::Node
//	  include ::Gitlab::Config::Entry::Validatable
//	  validations do
//	    validates :config, nested_array_of_strings: { max_level: MAX_NESTING_LEVEL }
//	  end
//	  def self.default
//	    Config::Stages.wrap_with_edge_stages %w[build test deploy]
//	  end
//	  def value
//	    @config.flatten
//	  end
//	end
//
// It is, in internal/entry/keyword/stages.go:
//
//	var Stages = &entry.Def{
//		Name: "Stages",
//		Validations: []entry.Validation{
//			entry.Validates("config", entry.NestedArrayOfStrings(stagesMaxNesting)),
//		},
//		Default: func() *tree.Node {
//			return entry.Inject([]string{".pre", "build", "test", "deploy", ".post"},
//				"default stage list", "lib/gitlab/ci/config/entry/stages.rb:19-21")
//		},
//		Value: func(n *entry.Node) *tree.Node { return entry.Flatten(n.Config()) },
//	}
//
// (the real one also sets Def.Upstream) and Root lists it with
// entry.Child{Key: "stages", Def: keyword.Stages}. A
// Configurable class lists its `entry` declarations in Children, puts
// `validates :config, allowed_keys: ...` and the other declarations in
// Validations in Ruby order, and writes a `validate do ... end` block with
// [Validate], reading through [V] (V.Defined is key_defined?, V.ChildValue
// key_value) and adding with V.Add. A Simplifiable lists its `strategy`
// declarations in Strategies, most often with Unknown overriding Errors.
//
// # Testing a class
//
// internal/entry/keyword/fixture_test.go (package keyword_test) loads a mined
// case of testdata/compat/keywords, runs stages 1-5 on it and runs one class
// on one value of the merged configuration at GitLab's location:
//
//	f := loadFixture(t, "stage-1e164095")
//	res := f.run(keyword.Stage, prov.KeyPath("job", "stage"), []string{"jobs", "job"}, "stage")
//	// res.Messages() must equal f.errorsAt("jobs:job:stage"), GitLab's
//	// recorded errors at that location; checkComposed(t, res.Value()).
//
// For a value written in the test, run the class on YAML loaded with
// yamlx.LoadDocument, as validators_test.go does. Expected messages must come
// from GitLab (a recorded case, or the Ruby class run on the same value), never
// from reading the Ruby.
package entry
