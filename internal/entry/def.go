// Upstream: lib/gitlab/config/entry/configurable.rb
// Upstream: lib/gitlab/config/entry/simplifiable.rb
// Upstream: lib/gitlab/config/entry/validatable.rb

package entry

import (
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Kind is the GitLab base class or module an entry class builds on.
type Kind uint8

const (
	// Leaf is a Node that includes Validatable: its value is its config,
	// unless the Def says otherwise, and it creates children only in a
	// Compose hook (Jobs, Matrix).
	Leaf Kind = iota
	// Configurable is a Node that includes Configurable (and Attributable):
	// its first validation is `validates :config, type: Hash` and it creates
	// one child per Def.Children entry when it is valid and a mapping.
	Configurable
	// ComposableHash is a subclass of Gitlab::Config::Entry::ComposableHash:
	// it creates one child per key of its config, of the class Def.Composable
	// returns. It has no implicit validation: Ruby keeps `validations` per
	// class, so the base class's `type: Hash` does not reach a subclass (Jobs
	// and Variables declare their own).
	ComposableHash
	// ComposableArray is a subclass of Gitlab::Config::Entry::ComposableArray:
	// it creates one child per item of its flattened config, keyed by the item
	// class name. Like ComposableHash, it does not inherit the base class's
	// `type: Array` (Caches and Needs have none).
	ComposableArray
)

// Def is one GitLab entry class: what a Ruby class declares with `entry`,
// `validations`, `strategy` and its overridden methods. A Def is a value
// built once (a package-level variable) and never modified; nodes point at it.
// The zero value of every field means "as the base class does".
type Def struct {
	// Name is the demodulized Ruby class name ("Stages", "SimpleRetry"). It
	// gives the location of a node without a key and the Entry of normalize
	// derivations ("Entry::Stages"). Required.
	Name string
	// Upstream is the GitLab file of the class, for documentation.
	Upstream string
	// Kind is the base class or module.
	Kind Kind
	// SkipConfigHashValidation is Configurable#skip_config_hash_validation?:
	// when it returns true the implicit `type: Hash` check is skipped.
	SkipConfigHashValidation func(n *Node) bool
	// Validations are the class's `validates` and `validate` declarations, in
	// declaration order, after the implicit check of a Configurable. Put the
	// validations of included modules first, in inclusion order, as Ruby runs
	// them. A Ruby subclass of another entry class (other than Node and the
	// Composable bases) does not inherit its parent's validations either.
	Validations []Validation
	// Children are the `entry` declarations of a Configurable class, in
	// declaration order.
	Children []Child
	// Default is the class method `self.default`: the value a factory uses when
	// the key is absent or null and the declaration gives no default. Build it
	// with Inject.
	Default func() *tree.Node
	// Strategies make the class a Simplifiable: the first strategy whose If
	// holds on the config gives the class of the node, otherwise Unknown does.
	// The node keeps the strategy class's behaviour; Value is the only method
	// a wrapper class may override (as Policy#value does).
	Strategies []Strategy
	// Unknown is the UnknownStrategy class of a Simplifiable. Required when
	// Strategies is set.
	Unknown *Def
	// Composable returns the class of the child created for key and value
	// (ComposableHash#composable_class(name, config); key is nil for a
	// ComposableArray item). Required for the Composable kinds.
	Composable func(n *Node, key, value *tree.Node) *Def
	// ComposableMetadata is ComposableHash#composable_metadata: metadata given
	// to every child, besides name.
	ComposableMetadata func(n *Node) map[string]any
	// Attrs are computed attributes read by validations (a method the Ruby
	// validator delegates to); any other attribute reads config[attr].
	Attrs map[string]func(n *Node) *tree.Node
	// Init runs in the constructor before the :new validations, like the block
	// Root#initialize passes to super (filter_jobs!). It may call SetConfig
	// and SetKey.
	Init func(n *Node)
	// Compose is the block a class passes to super in compose!: it runs when
	// the node is valid, after the declared children are created and before
	// any child is composed. Children it creates with Create are composed
	// after it, in entry order.
	Compose func(n *Node, deps *Node)
	// Inherit is Inheritable#overwrite_entry: for each declared child with
	// Inherit set, the entry to use instead of current (nil when the node has
	// none), or nil. via is the position of the setting that allowed it
	// (inherit:default), zero when implicit. It may call Raise.
	Inherit func(n, deps *Node, key string, current *Node) (inherited *Node, via prov.Span)
	// After runs at the end of compose!, after the :composed validations and
	// inheritance (Processable#validate_against_warnings).
	After func(n *Node, deps *Node)
	// Location overrides Node#location (Retry's strategies).
	Location func(n *Node) string
	// Value overrides Node#value. It must return a node of the tree or a new
	// node with a derivation (Normalized, Inject, Flatten); nil is Ruby nil.
	Value func(n *Node) *tree.Node
	// Errors overrides Node#errors for a class that is not Validatable
	// (UnknownStrategy): the messages, already formatted, in their own case.
	Errors func(n *Node) []string
	// Irrelevant is Node#relevant? returning false (Hidden): the node is left
	// out of its parent's value.
	Irrelevant bool

	unsupported string // feature id, for Unsupported
	undefined   bool   // Entry::Undefined
}

// Child is one `entry key, Class, default:, inherit:, reserved:, metadata:`
// declaration of a Configurable class.
type Child struct {
	// Key is the configuration key (a Symbol in Ruby).
	Key string
	// Def is the class.
	Def *Def
	// Default is the declared default, used instead of the class default when
	// not nil (Factory#with(default:) ignores nil).
	Default func() *tree.Node
	// Inherit marks the entry as inherited from `default:` (Inheritable).
	Inherit bool
	// Reserved marks a root key that is never a job name.
	Reserved bool
	// Metadata is the declared metadata, read by Node.Metadata and Node.Opt.
	Metadata map[string]any
}

// Strategy is one `strategy :Name, if: ->(config) { ... }` of a Simplifiable.
type Strategy struct {
	// Def is the strategy class.
	Def *Def
	// If is the condition, called with the config (nil for Ruby nil).
	If func(config *tree.Node) bool
}

// Context is an ActiveModel validation context.
type Context uint8

const (
	// Always is a validation without `on:`: it runs in every pass.
	Always Context = iota
	// New is `on: :new`, the pass the constructor runs.
	New
	// Composed is `on: :composed`, the pass at the end of compose!.
	Composed
)

// Validation is one `validates` or `validate` declaration.
type Validation struct {
	attrs      []string
	checks     []Check
	custom     func(v *V)
	on         Context
	cond       func(n *Node) bool
	unless     func(n *Node) bool
	allowNil   bool
	allowBlank bool
}

// Validates is `validates :attr, check, check...`: each check runs on the
// attribute, in order. Attribute "config" is the node's config; any other
// reads config[attr] unless Def.Attrs computes it.
func Validates(attr string, checks ...Check) Validation {
	return Validation{attrs: []string{attr}, checks: checks}
}

// ValidatesEach is `validates :a, :b, check...`: each check runs on every
// attribute, check by check (ActiveModel's order).
func ValidatesEach(attrs []string, checks ...Check) Validation {
	return Validation{attrs: append([]string(nil), attrs...), checks: checks}
}

// Validate is a `validate do ... end` block.
func Validate(fn func(v *V)) Validation { return Validation{custom: fn} }

// On restricts the validation to one context (`on: :composed`).
func (v Validation) On(c Context) Validation { v.on = c; return v }

// If is `if: :method?`.
func (v Validation) If(f func(n *Node) bool) Validation { v.cond = f; return v }

// Unless is `unless: :method?`.
func (v Validation) Unless(f func(n *Node) bool) Validation { v.unless = f; return v }

// AllowNil is `allow_nil: true` for every check of the declaration.
func (v Validation) AllowNil() Validation { v.allowNil = true; return v }

// AllowBlank is `allow_blank: true` for every check of the declaration.
func (v Validation) AllowBlank() Validation { v.allowBlank = true; return v }

// Check is one validator of a `validates` declaration (`type: String`,
// `allowed_keys: [...]`). Build checks with the constructors of this package.
type Check struct {
	each       func(p *pass, attr string, value *tree.Node)
	allowNil   bool
	allowBlank bool
	message    string
	skip       string    // feature id of a check the tool does not implement
	what       string    // what the skipped check checks, for the TOOL message
	crash      string    // the Ruby error GitLab raises here (Crash), "" for none
	code       diag.Code // the code of the crash
}

// AllowNil is the validator option `allow_nil: true`.
func (c Check) AllowNil() Check { c.allowNil = true; return c }

// AllowBlank is the validator option `allow_blank: true`.
func (c Check) AllowBlank() Check { c.allowBlank = true; return c }

// WithMessage is the validator option `message:`, for the validators that
// read it (type, presence, absence, inclusion, format, disallowed_keys,
// array_of_strings with: and the ActiveModel built-ins).
func (c Check) WithMessage(m string) Check { c.message = m; return c }

// Skip is a check the tool does not implement (CI expression syntax, an
// Onigmo regexp, a JSON schema): when the attribute has a value it reports one
// TOOL diagnostic for feature (a compatibility-matrix id) saying what is not
// checked, and it makes the diagnostics the check gates uncertain (design D5).
func Skip(feature, what string) Check { return Check{skip: feature, what: what} }

// Crash is a check on which GitLab raises rubyError, which nothing rescues,
// because of what. code is one with Info.Crash.
func Crash(code diag.Code, rubyError, what string) Check {
	return Check{skip: code.Info().Crash, what: what, crash: rubyError, code: code}
}
