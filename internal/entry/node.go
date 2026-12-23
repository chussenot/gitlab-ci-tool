// Upstream: lib/gitlab/config/entry/node.rb
// Upstream: lib/gitlab/config/entry/factory.rb
// Upstream: lib/gitlab/config/entry/configurable.rb
// Upstream: lib/gitlab/config/entry/attributable.rb
// Upstream: lib/gitlab/config/entry/validatable.rb
// Upstream: lib/gitlab/config/entry/composable_hash.rb
// Upstream: lib/gitlab/config/entry/composable_array.rb
// Upstream: lib/gitlab/config/entry/simplifiable.rb
// Upstream: lib/gitlab/config/entry/inheritable.rb
// Upstream: lib/gitlab/config/entry/undefined.rb
// Upstream: lib/gitlab/config/entry/unspecified.rb

package entry

import (
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// Node is one entry: an instance of a Def built from a config value, with
// its key, parent and children. Nodes are built by Run and by the factories
// of their parents, never directly; they are not safe for concurrent use
// while Run is composing.
type Node struct {
	def       *Def
	wraps     []*Def // Simplifiable wrappers, outermost first
	s         *session
	config    *tree.Node // nil is Ruby nil
	key       *tree.Node // nil: no key
	parent    *Node
	path      prov.Path
	metadata  map[string]any
	dflt      *tree.Node // node.default
	specified bool       // false for Unspecified and Undefined

	entries []slot

	msgs       []message // the validator's errors, from the last pass
	warnings   []warning
	skipped    map[string]bool // attributes whose check was skipped
	skippedNew bool            // a check of the :new pass was skipped

	value     *tree.Node
	valueDone bool
	state     map[string]any
}

// slot is one entry of a node: @entries[key] in Ruby.
type slot struct {
	id    string
	key   *tree.Node // the key the parent holds it under; nil for none
	node  *Node
	via   prov.Span // inheritance: the setting that allowed it
	inher bool      // the entry was inherited (a node of another parent)
}

// symID and keyID name entries: declared and Symbol keys by name.
func symID(name string) string { return "s:" + name }

func slotID(key *tree.Node, i int) string {
	if key == nil {
		return fmt.Sprintf("#%d", i)
	}
	if s, ok := key.Sym(); ok && !key.IsBinary() {
		return symID(s)
	}
	return "k:" + string(tree.KeyOf(key))
}

// Spec describes a child for Node.Create, as a Ruby factory chain does
// (Factory.new(def).value(value).with(key:, parent:, default:).metadata(...)).
type Spec struct {
	// Def is the class.
	Def *Def
	// Value is the config; nil (or a null) makes the child unspecified.
	Value *tree.Node
	// Key is the child's key, a node of the tree or SymKey; nil for none.
	Key *tree.Node
	// Path is where Value is in the merged tree.
	Path prov.Path
	// Default replaces the class default when not nil.
	Default *tree.Node
	// Metadata is the child's metadata.
	Metadata map[string]any
}

// create is Factory#create!.
func (s *session) create(parent *Node, sp Spec) *Node {
	dflt := sp.Default
	if dflt == nil && sp.Def.Default != nil {
		dflt = sp.Def.Default()
	}
	if !isNil(sp.Value) {
		return s.fabricate(parent, sp.Def, sp.Value, sp, dflt, true)
	}
	if dflt == nil {
		return s.fabricate(parent, undefinedDef, nil, sp, nil, false)
	}
	return s.fabricate(parent, sp.Def, dflt, sp, dflt, false)
}

// fabricate is Factory#fabricate, the constructor of the class (Simplifiable
// dispatch included) and its :new validation.
func (s *session) fabricate(parent *Node, def *Def, value *tree.Node, sp Spec, dflt *tree.Node, specified bool) *Node {
	var wraps []*Def
	for len(def.Strategies) > 0 {
		if def.Unknown == nil {
			panic("entry: " + def.Name + " has strategies and no Unknown")
		}
		wraps = append(wraps, def)
		next := def.Unknown
		for _, st := range def.Strategies {
			if st.If(value) {
				next = st.Def
				break
			}
		}
		def = next
	}
	n := &Node{def: def, wraps: wraps, s: s, config: value, key: sp.Key, parent: parent, path: sp.Path, dflt: dflt, specified: specified}
	if len(sp.Metadata) > 0 {
		n.metadata = make(map[string]any, len(sp.Metadata))
		for k, v := range sp.Metadata {
			if v != nil { // Factory#metadata compacts
				n.metadata[k] = v
			}
		}
	}
	if def.Init != nil {
		def.Init(n)
	}
	if def.unsupported != "" && specified {
		s.unsupported(n, Skip(def.unsupported, "keyword `"+n.KeyName()+"`"), "config")
	}
	if n.validatable() {
		n.validate(New)
	}
	if _, ok := tree.Join(n.keyTexts(), ""); !ok && def.Errors != nil && slices.ContainsFunc(def.Errors(n), func(s string) bool { return strings.HasPrefix(s, n.Location()) }) {
		n.s.unsupported(n, mixedMessage, "config")
	}
	return n
}

// validatable reports whether the class includes Validatable.
func (n *Node) validatable() bool { return !n.def.undefined && n.def.Errors == nil }

// compose is compose!(deps), through every module of the class: the gate on
// validity, the children, the Compose hook, the children's compose!, the
// :composed validations, inheritance, then After.
func (n *Node) compose(deps *Node) {
	if n.def.undefined {
		return
	}
	if n.Valid() {
		n.createChildren()
		if n.def.Compose != nil {
			n.def.Compose(n, deps)
		}
		for i := 0; i < len(n.entries); i++ {
			n.entries[i].node.compose(deps)
		}
	}
	if n.validatable() && (!n.FeatureFlag("ci_config_skip_unneeded_composed_validation") || n.def.hasComposedValidations()) {
		n.validate(Composed)
	}
	n.inherit(deps)
	if n.def.After != nil {
		n.def.After(n, deps)
	}
}

func (d *Def) hasComposedValidations() bool {
	for _, v := range d.Validations {
		if v.on == Composed {
			return true
		}
	}
	return false
}

// createChildren creates the children of the Configurable and Composable
// kinds.
func (n *Node) createChildren() {
	switch n.def.Kind {
	case Configurable:
		if !isKind(n.config, tree.KindMap) {
			return
		}
		for _, c := range n.def.Children {
			key := SymKey(c.Key)
			e, ok := n.config.Map().Entry(key)
			if ok {
				key = e.Key
			}
			var dflt *tree.Node
			if c.Default != nil {
				dflt = c.Default()
			}
			n.put(symID(c.Key), key, n.s.create(n, Spec{Def: c.Def, Value: e.Value, Key: key, Path: n.path.Key(c.Key), Default: dflt, Metadata: c.Metadata}))
		}
	case ComposableHash:
		for k, v := range n.config.Map().All() {
			def := n.def.Composable(n, k, v)
			if def == nil {
				panic("entry: Missing Composable class in " + n.def.Name)
			}
			if isNil(v) { // config.nil? ? {} : config
				v = tree.NewMap(nil, n.Normalized(v))
			}
			meta := map[string]any{}
			if n.def.ComposableMetadata != nil {
				for mk, mv := range n.def.ComposableMetadata(n) {
					meta[mk] = mv
				}
			}
			meta["name"] = k
			n.Create(Spec{Def: def, Value: v, Key: k, Path: n.path.Key(tree.KeyString(k)), Metadata: meta})
		}
	case ComposableArray:
		var def *Def
		var key *tree.Node
		for _, it := range flattenItems(n.config, n.path) {
			if def == nil {
				if def = n.def.Composable(n, nil, nil); def == nil {
					panic("entry: Missing Composable class in " + n.def.Name)
				}
				key = strKey(underscore(def.Name))
			}
			n.put(slotID(nil, len(n.entries)), key, n.s.create(n, Spec{Def: def, Value: it.node, Key: key, Path: it.path}))
		}
	}
}

type item struct {
	node *tree.Node
	path prov.Path
}

// flattenItems is `[config].flatten` with the path of each item.
func flattenItems(n *tree.Node, p prov.Path) []item {
	if !isKind(n, tree.KindSeq) {
		return []item{{n, p}}
	}
	var out []item
	for i, it := range n.Items() {
		out = append(out, flattenItems(it, p.Index(i))...)
	}
	return out
}

// inherit is Inheritable#inherit!.
func (n *Node) inherit(deps *Node) {
	if n.def.Inherit == nil || deps == nil {
		return
	}
	for _, c := range n.def.Children {
		if !c.Inherit {
			continue
		}
		got, via := n.def.Inherit(n, deps, c.Key, n.Child(c.Key))
		if !got.Specified() {
			continue
		}
		key := SymKey(c.Key)
		if i := n.slot(symID(c.Key)); i >= 0 {
			key = n.entries[i].key
		}
		n.put(symID(c.Key), key, got)
		i := n.slot(symID(c.Key))
		n.entries[i].via, n.entries[i].inher = via, true
	}
}

// put stores child under id, in place when id is already there (Ruby Hash
// assignment), at the end otherwise.
func (n *Node) put(id string, key *tree.Node, child *Node) {
	n.valueDone = false
	if i := n.slot(id); i >= 0 {
		n.entries[i] = slot{id: id, key: key, node: child}
		return
	}
	n.entries = append(n.entries, slot{id: id, key: key, node: child})
}

func (n *Node) slot(id string) int {
	for i, e := range n.entries {
		if e.id == id {
			return i
		}
	}
	return -1
}

// Create builds a child with Spec's factory semantics and stores it as the
// entry of its key (replacing the entry with the same key, in place), as a
// Compose hook does (Jobs, Root#compose_jobs!, Matrix). It returns the child.
func (n *Node) Create(sp Spec) *Node {
	if sp.Def == nil {
		panic("entry: Create without a Def")
	}
	child := n.s.create(n, sp)
	n.put(slotID(sp.Key, len(n.entries)), sp.Key, child)
	return child
}

// Delete removes the entry of a Symbol key (@entries.delete(:only)).
func (n *Node) Delete(key string) {
	if i := n.slot(symID(key)); i >= 0 {
		n.valueDone = false
		n.entries = append(n.entries[:i], n.entries[i+1:]...)
	}
}

// Def returns the node's class: the strategy chosen for a Simplifiable.
func (n *Node) Def() *Def { return n.def }

// Config returns the config, nil for Ruby nil. It is the tree node the entry
// was built from (or the default, for an unspecified child).
func (n *Node) Config() *tree.Node {
	if n == nil {
		return nil
	}
	return n.config
}

// SetConfig replaces the config, as Root#filter_jobs! does; for Init only.
func (n *Node) SetConfig(c *tree.Node) { n.config = c }

// Key returns the key node, nil when the node has none.
func (n *Node) Key() *tree.Node { return n.key }

// KeyName returns the key's to_s, "" without a key.
func (n *Node) KeyName() string { return toSRuby(n.key, n.Profile().RubyAtLeast("3.4")) }

// SetKey replaces the key (Caches sets @key = nil); for Init only.
func (n *Node) SetKey(k *tree.Node) { n.key = k }

// Parent returns the parent, nil for the root.
func (n *Node) Parent() *Node { return n.parent }

// Path returns where the config is in the merged tree.
func (n *Node) Path() prov.Path { return n.path }

// Default returns node.default: the declared or class default the factory
// had, nil when none.
func (n *Node) Default() *tree.Node { return n.dflt }

// Metadata returns the node's own metadata[key].
func (n *Node) Metadata(key string) any { return n.metadata[key] }

// Opt is Node#opt: metadata[key], else the parent's opt.
func (n *Node) Opt(key string) any {
	for m := n; m != nil; m = m.parent {
		if v, ok := m.metadata[key]; ok && v != nil {
			return v
		}
	}
	return nil
}

// Profile returns the GitLab profile: settings and feature flags.
func (n *Node) Profile() gitlabversion.Profile { return n.s.profile }

// FeatureFlag reports whether a feature flag is on in the profile.
func (n *Node) FeatureFlag(name string) bool { return n.s.profile.FeatureFlag(name) }

// Get returns a value Set stored on the node (state a Ruby class keeps in an
// instance variable, such as Root's jobs_config).
func (n *Node) Get(key string) any { return n.state[key] }

// Set stores state on the node.
func (n *Node) Set(key string, v any) {
	if n.state == nil {
		n.state = map[string]any{}
	}
	n.state[key] = v
}

// Specified is specified?: false for a nil node, an absent or null key (an
// Unspecified or Undefined node).
func (n *Node) Specified() bool { return n != nil && n.specified }

// Relevant is relevant?.
func (n *Node) Relevant() bool {
	return n != nil && !n.def.Irrelevant && !n.def.undefined && n.def.unsupported == ""
}

// Leaf is leaf?: no entries.
func (n *Node) Leaf() bool { return len(n.entries) == 0 }

// Child returns entries[key] for a Symbol key, nil when there is none (Ruby's
// node[key] returns an Undefined there; every method of Node treats nil as
// one).
func (n *Node) Child(key string) *Node {
	if n == nil {
		return nil
	}
	if i := n.slot(symID(key)); i >= 0 {
		return n.entries[i].node
	}
	return nil
}

// ChildAt returns the entry stored under a key node of any type.
func (n *Node) ChildAt(key *tree.Node) *Node {
	if n == nil {
		return nil
	}
	if i := n.slot(slotID(key, -1)); i >= 0 {
		return n.entries[i].node
	}
	return nil
}

// Children returns the entries in order (descendants).
func (n *Node) Children() []*Node {
	out := make([]*Node, len(n.entries))
	for i, e := range n.entries {
		out[i] = e.node
	}
	return out
}

// Defined is the helper key_defined?.
func (n *Node) Defined(key string) bool { return n.Child(key).Specified() }

// ChildValue is the helper key_value: the child's value when it is valid,
// nil otherwise (the default's value for an unspecified child).
func (n *Node) ChildValue(key string) *tree.Node {
	c := n.Child(key)
	if c == nil || !c.Valid() {
		return nil
	}
	return c.Value()
}

// Attr is an Attributable reader: config[name] when the config is a Hash.
func (n *Node) Attr(name string) *tree.Node {
	if !isKind(n.config, tree.KindMap) {
		return nil
	}
	v, _ := n.config.Get(name)
	return v
}

// Has is has_name?: the config is a Hash with the key.
func (n *Node) Has(name string) bool { return hasSym(n.config, name) }

// HasValue is has_name_value?: the key is there and not nil.
func (n *Node) HasValue(name string) bool { return n.Has(name) && !isNil(n.Attr(name)) }

// attr is read_attribute_for_validation: config, a computed attribute or an
// Attributable reader.
func (n *Node) attr(name string) *tree.Node {
	if name == "config" {
		return n.config
	}
	if f, ok := n.def.Attrs[name]; ok {
		return f(n)
	}
	return n.Attr(name)
}

// raised is an exception GitLab's Config rescues into its only error.
type raised struct {
	msg  string
	path prov.Path
}

// Raise aborts the whole composition with msg as GitLab's only error and no
// warnings, as raising Inheritable::InheritError does.
func (n *Node) Raise(msg string) { panic(raised{msg: msg, path: n.path}) }

// Location is Node#location: the keys of the ancestors and the node's own
// key joined by ":", a nil key dropped, a blank own key replaced by the class
// name.
func (n *Node) Location() string {
	if n.def.Location != nil {
		return n.def.Location(n)
	}
	ruby34 := n.Profile().RubyAtLeast("3.4")
	name := className(n.def.Name)
	if !blank(n.key) {
		name = keyPart(n.key, ruby34)
	}
	var parts []string
	for a := n.parent; a != nil; a = a.parent {
		if !isNil(a.key) {
			parts = append(parts, keyPart(a.key, ruby34))
		}
	}
	for i, j := 0, len(parts)-1; i < j; i, j = i+1, j-1 {
		parts[i], parts[j] = parts[j], parts[i]
	}
	return strings.Join(append(parts, name), ":")
}

// keyTexts are the keys Location joins, none when the class has a location of
// its own.
func (n *Node) keyTexts() []tree.RubyString {
	if n.def.Location != nil {
		return nil
	}
	var out []tree.RubyString
	for a := n; a != nil; a = a.parent {
		if !isNil(a.key) {
			out = append(out, flatTexts([]*tree.Node{a.key}, false)...)
		}
	}
	return out
}

// keyPart is a key as Array#join writes it: a nested Array is joined too.
func keyPart(k *tree.Node, ruby34 bool) string {
	if isKind(k, tree.KindSeq) {
		s, _ := join(k.ItemSlice(), ":", ruby34)
		return s.String()
	}
	return toSRuby(k, ruby34)
}

// AddWarning is add_warning: the message is located now.
func (n *Node) AddWarning(msg string) {
	n.warnings = append(n.warnings, warning{text: n.Location() + " " + msg, path: n.path})
}

// Valid is valid?: no error on the node or below it.
func (n *Node) Valid() bool {
	if n == nil || n.def.undefined {
		return true
	}
	if n.def.Errors != nil {
		return len(n.def.Errors(n)) == 0
	}
	if len(n.msgs) > 0 {
		return false
	}
	for _, e := range n.entries {
		if !e.node.Valid() {
			return false
		}
	}
	return true
}

// Errors returns errors: the node's messages then its entries' errors,
// recursively, formatted as GitLab reports them.
func (n *Node) Errors() []string {
	var out []string
	n.reports(nil, func(r report) { out = append(out, r.text.String()) })
	return out
}

// Warnings returns warnings: the node's then its entries', recursively.
func (n *Node) Warnings() []string {
	var out []string
	n.warningReports(nil, func(r report) { out = append(out, r.text.String()) })
	return out
}

// Value is the node's value: the Def's Value (a Simplifiable wrapper's
// first), else Node#value: the config for a leaf, else the map of the
// specified and relevant entries' values. A ComposableArray's value is the
// list of its entries' values.
func (n *Node) Value() *tree.Node {
	if n == nil {
		return nil
	}
	if n.valueDone {
		return n.value
	}
	var v *tree.Node
	switch f := n.valueFunc(); {
	case f != nil:
		v = f(n)
	case n.def.Kind == ComposableArray:
		v = n.arrayValue()
	case n.Leaf():
		v = n.config
	default:
		v = n.hashValue()
	}
	n.value, n.valueDone = v, true
	return v
}

func (n *Node) valueFunc() func(*Node) *tree.Node {
	for _, w := range n.wraps {
		if w.Value != nil {
			return w.Value
		}
	}
	return n.def.Value
}

// hashValue is Node#value of a node with entries.
func (n *Node) hashValue() *tree.Node {
	b := tree.NewMapBuilder(len(n.entries))
	src := n.config.Map()
	same := isKind(n.config, tree.KindMap)
	i := 0
	for j, e := range n.entries {
		if !e.node.Specified() || !e.node.Relevant() {
			continue
		}
		v := e.inherited(e.node.Value())
		if v == nil {
			v = n.nilValue()
		}
		key := e.key
		if key == nil {
			key = tree.NewInt(int64(j), tree.Meta{Deriv: n.injected("entry index")})
		}
		if same && (i >= src.Len() || src.At(i).Key != key || src.At(i).Value != v) {
			same = false
		}
		b.Set(key, v)
		i++
	}
	if same && i == src.Len() {
		return n.config
	}
	return b.Node(n.Normalized(n.config))
}

// inherited wraps v, a value of the slot's entry, in a `default` derivation
// when the entry was inherited.
func (e slot) inherited(v *tree.Node) *tree.Node {
	if !e.inher || v == nil {
		return v
	}
	return v.WithDerivation(prov.New(prov.Spec{
		Op: prov.OpDefault, Stage: prov.StageComposed, Inputs: []*prov.Derivation{v.Derivation()},
		Detail: prov.DefaultDetail{Key: toS(e.key), Inherit: e.via},
	}))
}

// Inherited returns v, a value read from the entry of key (its Value, or a
// value computed from it), in a `default` derivation when that entry was
// inherited from `default:` (or, for Default, from the top level); v
// otherwise. A Value override that reads its children's values gives each
// inherited one its derivation with it, as Node#value does for a Hash.
func (n *Node) Inherited(key string, v *tree.Node) *tree.Node {
	if i := n.slot(symID(key)); i >= 0 {
		return n.entries[i].inherited(v)
	}
	return v
}

// arrayValue is ComposableArray#value.
func (n *Node) arrayValue() *tree.Node {
	items := make([]*tree.Node, 0, len(n.entries))
	same := isKind(n.config, tree.KindSeq) && n.config.Len() == len(n.entries)
	for i, e := range n.entries {
		v := e.node.Value()
		if v == nil {
			v = n.nilValue()
		}
		if same && n.config.Item(i) != v {
			same = false
		}
		items = append(items, v)
	}
	if same {
		return n.config
	}
	return tree.NewSeq(items, n.Normalized(n.config))
}

// nilValue is the nil an entry's value holds in Ruby.
func (n *Node) nilValue() *tree.Node {
	return tree.NewNull(tree.Meta{Deriv: n.injected("nil value")})
}

func (n *Node) injected(reason string) *prov.Derivation {
	return prov.Inject(prov.StageComposed, prov.InjectDetail{Reason: reason + " of Entry::" + n.def.Name, Upstream: n.def.Upstream})
}

// undefinedDef is Entry::Undefined.
var undefinedDef = &Def{Name: "Undefined", Upstream: "lib/gitlab/config/entry/undefined.rb", undefined: true}
