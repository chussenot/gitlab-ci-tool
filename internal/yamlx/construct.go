// Upstream: lib/gitlab/config/loader/yaml.rb
// Upstream: lib/gitlab/ci/config/yaml/tags/base.rb

package yamlx

// The constructor: a port of Psych::Visitors::ToRuby (psych 5.2.2,
// lib/psych/visitors/to_ruby.rb) as GitLab's safe_load runs it, building
// tree nodes with provenance instead of Ruby objects. Method names follow
// ToRuby's (visit*, register, revive_hash) so the two read side by side.
//
// Where Ruby raises, the constructor panics with a *failure that run
// recovers; the first one ends the load, as the first Ruby exception does.

import (
	"errors"
	"fmt"
	"math/big"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// constructor holds the state of one document's construction.
type constructor struct {
	l *locator
	// anchors is ToRuby's @st: the latest registration of each anchor.
	anchors map[string]*anchorEntry
	// placeholders are the alias nodes made for an alias to a collection
	// still being built (Ruby's object then contains itself), each with the
	// collection it stands for.
	placeholders map[*tree.Node]*progress
	// bytesCap is the capacity Ruby allocated for each !!binary string.
	bytesCap map[*tree.Node]int
	lints    []diag.Diagnostic
	// ruby34 selects Psych 5.2.2's scalar rules (Ruby 3.4), else 5.1.2's.
	ruby34 bool
}

// anchorEntry is a registered anchor: a finished value, or a collection in
// progress.
type anchorEntry struct {
	node *tree.Node
	prog *progress
}

// progress is a collection between its registration and its end.
type progress struct {
	kind  tree.Kind // KindSeq, KindMap or KindRef
	items []*tree.Node
	ms    *mapState
	meta  tree.Meta
	// final is the finished collection: the object a placeholder alias is
	// in Ruby, where the collection contains itself.
	final *tree.Node
}

// snapshot returns the collection's contents so far, which is what an alias
// to it sees when it is used as a merge source.
func (p *progress) snapshot() *tree.Node {
	switch p.kind {
	case tree.KindSeq:
		return tree.NewSeq(p.items, p.meta)
	case tree.KindMap:
		return tree.NewMap(p.ms.freeze(), p.meta)
	}
	return tree.NewRef(tree.NewNull(p.meta), p.meta)
}

func newConstructor(l *locator, ruby34 bool) *constructor {
	return &constructor{
		l:            l,
		ruby34:       ruby34,
		anchors:      map[string]*anchorEntry{},
		placeholders: map[*tree.Node]*progress{},
		bytesCap:     map[*tree.Node]int{},
	}
}

// run builds the value of root (nil root: the empty stream, nil). A failure
// is returned rather than raised.
func (c *constructor) run(root *ynode) (v *tree.Node, err *failure) {
	defer func() {
		if r := recover(); r != nil {
			f, ok := r.(*failure)
			if !ok {
				panic(r)
			}
			v, err = nil, f
		}
	}()
	if root == nil {
		sp := c.l.span(libyaml.Mark{}, libyaml.Mark{})
		return tree.NewNull(tree.Meta{Span: sp, Deriv: prov.Parse(sp, prov.ParseDetail{Tag: "!!null"})}), nil
	}
	return c.accept(root, nil), nil
}

// raise panics with f, located at n and path unless it already is.
func (c *constructor) raise(err error, n *ynode, path *lpath) {
	var f *failure
	if !errors.As(err, &f) {
		f = uncaught("RuntimeError", err.Error())
	}
	if !f.located {
		f.node, f.path, f.located = n, path, true
	}
	panic(f)
}

func (c *constructor) span(n *ynode) prov.Span { return c.l.span(n.start, n.end) }

// accept is ToRuby#accept: visit, then apply the !!omap domain type.
func (c *constructor) accept(n *ynode, path *lpath) *tree.Node {
	var v *tree.Node
	switch n.typ {
	case libyaml.Scalar:
		v = c.visitScalar(n, path)
	case libyaml.SequenceStart:
		v = c.visitSequence(n, path)
	case libyaml.MappingStart:
		v = c.visitMapping(n, path)
	default:
		return c.visitAlias(n, path)
	}
	if isOmapDomain(n.tag) {
		v = c.omapDomain(v, n, path)
	}
	return v
}

// visitAlias is ToRuby#visit_Psych_Nodes_Alias.
func (c *constructor) visitAlias(n *ynode, path *lpath) *tree.Node {
	e, ok := c.anchors[n.anchor]
	if !ok {
		c.raise(&failure{kind: failUnknownAnchor, arg: n.anchor}, n, path)
	}
	sp := c.span(n)
	if e.node != nil {
		return tree.NewAlias(e.node, sp, n.anchor)
	}
	a := tree.NewAlias(e.prog.snapshot(), sp, n.anchor)
	c.placeholders[a] = e.prog
	return a
}

// register is ToRuby#register for a finished value.
func (c *constructor) register(n *ynode, v *tree.Node) {
	if n.anchor != "" {
		c.anchors[n.anchor] = &anchorEntry{node: v}
	}
}

// registerProgress registers a collection before its children are built;
// finish completes the entry, which the anchor may no longer name.
func (c *constructor) registerProgress(n *ynode, p *progress) *anchorEntry {
	if n.anchor == "" {
		return nil
	}
	e := &anchorEntry{prog: p}
	c.anchors[n.anchor] = e
	return e
}

func finish(e *anchorEntry, v *tree.Node) {
	if e != nil {
		e.prog.final = v
		e.node, e.prog = v, nil
	}
}

// ---- scalars ----

// visitScalar is ToRuby#visit_Psych_Nodes_Scalar: register(o, deserialize(o)).
func (c *constructor) visitScalar(n *ynode, path *lpath) *tree.Node {
	v := c.deserialize(n, path)
	c.register(n, v)
	return v
}

// deserialize is ToRuby#deserialize.
func (c *constructor) deserialize(n *ynode, path *lpath) *tree.Node {
	switch n.tag {
	case tagReference:
		// Reference#init_with: coder.scalar is the raw text.
		return c.refNode(n, c.textNode(n, n.value))
	case tagTimeWithZone:
		c.raise(disallowed("ActiveSupport::TimeWithZone"), n, path)
	}
	if n.quoted {
		return c.textNode(n, n.value)
	}
	if n.tag == "" {
		return c.tokenized(n, path)
	}
	tag := n.tag
	switch {
	case tag == "!binary" || tag == yamlTagPrefix+"binary":
		b, capacity := unpackBase64(n.value)
		v := c.tokenNode(n, token{kind: tree.KindBytes, s: string(b), rule: ruleTagBinary})
		c.bytesCap[v] = capacity
		return v
	case tag == yamlTagPrefix+"str" || reStrTag.MatchString(tag):
		cls, _, _ := submatch(reStrTag, tag)
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		case rc == rcReference:
			c.raise(noMethod("replace", "an instance of "+referenceClass), n, path)
		}
		return c.textNode(n, n.value)
	case tag == "!ruby/object:BigDecimal":
		c.raise(disallowed("BigDecimal"), n, path)
	case tag == "!ruby/object:DateTime":
		c.raise(disallowed("DateTime"), n, path)
	case tag == "!ruby/encoding":
		if !rubyEncodingNames[strings.ToLower(n.value)] {
			c.raise(argumentError("unknown encoding name - "+n.value), n, path)
		}
		c.raise(unsupported("yaml.tags", "!ruby/encoding builds an Encoding object, which the tool does not represent"), n, path)
	case tag == "!ruby/object:Complex":
		c.raise(disallowed("Complex"), n, path)
	case tag == "!ruby/object:Rational":
		c.raise(disallowed("Rational"), n, path)
	case tag == "!ruby/class" || tag == "!ruby/module":
		rc, err := resolveClass(n.value)
		if err != nil {
			c.raise(err, n, path)
		}
		if rc == rcNone {
			return c.tokenNode(n, token{kind: tree.KindNull, rule: ruleTagClassNull})
		}
		c.raise(unsupported("yaml.tags", tag+" builds a Class object, which the tool does not represent"), n, path)
	case tag == yamlTagPrefix+"float" || tag == "!float":
		return c.tagFloat(n, path)
	case tag == "!ruby/regexp":
		c.raise(disallowed("Regexp"), n, path)
	case tag == "!ruby/range":
		c.raise(disallowed("Range"), n, path)
	case reSymTag.MatchString(tag):
		return c.tokenNode(n, token{kind: tree.KindSym, s: n.value, rule: ruleTagSymbol})
	}
	return c.tokenized(n, path)
}

// tokenized is the value of ScalarScanner#tokenize(o.value).
func (c *constructor) tokenized(n *ynode, path *lpath) *tree.Node {
	tok, err := tokenize(n.value, c.ruby34)
	if err != nil {
		c.raise(err, n, path)
	}
	return c.tokenNode(n, tok)
}

// tagFloat is `Float(@ss.tokenize(o.value))` for !!float and !float.
func (c *constructor) tagFloat(n *ynode, path *lpath) *tree.Node {
	tok, err := tokenize(n.value, c.ruby34)
	if err != nil {
		c.raise(err, n, path)
	}
	switch tok.kind {
	case tree.KindFloat:
	case tree.KindInt:
		tok.f, _ = new(big.Float).SetInt(tok.i).Float64()
	case tree.KindStr:
		f, ok := rubyFloat(tok.s, c.ruby34)
		if !ok {
			c.raise(argumentError("invalid value for Float(): "+fmt.Sprintf("%q", tok.s)), n, path)
		}
		tok.f = f
	case tree.KindNull:
		c.raise(uncaught("TypeError", "can't convert nil into Float"), n, path)
	case tree.KindBool:
		c.raise(uncaught("TypeError", fmt.Sprintf("can't convert %t into Float", tok.b)), n, path)
	default:
		c.raise(uncaught("TypeError", "can't convert Symbol into Float"), n, path)
	}
	return c.tokenNode(n, token{kind: tree.KindFloat, f: tok.f, rule: ruleTagFloat})
}

// ---- sequences ----

// visitSequence is ToRuby#visit_Psych_Nodes_Sequence.
func (c *constructor) visitSequence(n *ynode, path *lpath) *tree.Node {
	switch n.tag {
	case tagReference:
		// coder.seq = o.children.map { |c| accept c }; never registered.
		items := c.acceptItems(n, path)
		return c.refNode(n, tree.NewSeq(items, c.collMeta(n, "!!seq")))
	case tagTimeWithZone:
		c.raise(disallowed("ActiveSupport::TimeWithZone"), n, path)
	case "":
		return c.registerEmpty(n, path)
	case "!omap", yamlTagPrefix + "omap":
		return c.visitOmapSequence(n, path)
	}
	if cls, ok, _ := submatch(reSeqClassTag, n.tag); ok {
		rc, err := resolveClass(cls)
		switch {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcNone:
			c.raise(noMethod("allocate", "nil"), n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		}
		if len(n.children) == 0 {
			c.raise(unsupported("yaml.tags", n.tag+" builds a Reference without data"), n, path)
		}
		c.accept(n.children[0], path.index(0))
		c.raise(noMethod("push", "an instance of "+referenceClass), n, path)
	}
	return c.registerEmpty(n, path)
}

func (c *constructor) acceptItems(n *ynode, path *lpath) []*tree.Node {
	items := make([]*tree.Node, 0, len(n.children))
	for i, ch := range n.children {
		items = append(items, c.accept(ch, path.index(i)))
	}
	return items
}

// registerEmpty is ToRuby#register_empty: an Array registered before its
// items are built.
func (c *constructor) registerEmpty(n *ynode, path *lpath) *tree.Node {
	p := &progress{kind: tree.KindSeq, meta: c.collMeta(n, "!!seq")}
	e := c.registerProgress(n, p)
	p.items = make([]*tree.Node, 0, len(n.children))
	for i, ch := range n.children {
		p.items = append(p.items, c.accept(ch, path.index(i)))
	}
	v := tree.NewSeq(p.items, p.meta)
	finish(e, v)
	return v
}

// visitOmapSequence builds a Psych::Omap from `!omap [...]`: each item's
// first and last child become a key and its value.
func (c *constructor) visitOmapSequence(n *ynode, path *lpath) *tree.Node {
	ms := newMapState(c, path)
	p := &progress{kind: tree.KindMap, ms: ms, meta: c.collMeta(n, shortTag(n.tag))}
	e := c.registerProgress(n, p)
	for _, it := range n.children {
		if it.isScalar() || it.isAlias() {
			c.raise(noMethod("first", "nil"), it, path)
		}
		if len(it.children) == 0 {
			c.raise(noMethod("visit_NilClass", "an instance of Psych::Visitors::ToRuby"), it, path)
		}
		kn, vn := it.children[0], it.children[len(it.children)-1]
		k := c.accept(kn, path)
		v := c.accept(vn, path.key(k))
		ms.assign(k, v, c.span(kn))
	}
	v := tree.NewMap(ms.freeze(), p.meta)
	finish(e, v)
	return v
}

// ---- mappings ----

// visitMapping is ToRuby#visit_Psych_Nodes_Mapping.
func (c *constructor) visitMapping(n *ynode, path *lpath) *tree.Node {
	tag := n.tag
	switch tag {
	case tagReference:
		return c.reviveReference(n, path)
	case tagTimeWithZone:
		c.raise(disallowed("ActiveSupport::TimeWithZone"), n, path)
	case "":
		return c.reviveNewHash(n, path)
	}
	if cls, ok, _ := submatch(reStructTag, tag); ok {
		if cls == "" {
			c.raise(disallowed("Struct"), n, path)
		}
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		default:
			c.raise(noMethod("members", "an instance of "+referenceClass), n, path)
		}
	}
	if name, ok, _ := submatch(reObjectTag, tag); ok {
		switch name {
		case "Complex", "Rational":
			c.raise(disallowed(name), n, path)
		case "Hash":
			return c.reviveNewHash(n, path)
		case "":
			c.raise(disallowed("Object"), n, path)
		}
		switch rc, err := resolveClass(name); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		}
		return c.reviveReference(n, path)
	}
	if tag == yamlTagPrefix+"str" || reStrTag.MatchString(tag) {
		cls, _, _ := submatch(reStrTag, tag)
		return c.visitStrMapping(n, path, cls)
	}
	if cls, ok, _ := submatch(reRubyArrayTag, tag); ok {
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcNone:
			c.raise(noMethod("allocate", "nil"), n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		}
		c.acceptItems(n, path)
		c.raise(noMethod("replace", "an instance of "+referenceClass), n, path)
	}
	if tag == "!ruby/range" {
		c.raise(disallowed("Range"), n, path)
	}
	if cls, ok, _ := submatch(reExceptionTag, tag); ok {
		c.acceptItems(n, path)
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcNone:
			c.raise(disallowed("Exception"), n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		default:
			c.raise(unsupported("yaml.tags", tag+" builds a Reference from an exception"), n, path)
		}
	}
	if tag == "!set" || tag == yamlTagPrefix+"set" {
		c.raise(disallowed("Psych::Set"), n, path)
	}
	if cls, ok, set := submatch(reHashIvarsTag, tag); ok {
		if !set {
			return c.visitHashWithIvars(n, path)
		}
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcNone:
			c.raise(noMethod("allocate", "nil"), n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		default:
			c.raise(unsupported("yaml.tags", tag+" builds a Reference with instance variables"), n, path)
		}
	}
	cls, ok, _ := submatch(reMapClassTag, tag)
	if !ok {
		cls, ok, _ = submatch(reHashClassTag, tag)
	}
	if ok {
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcNone:
			c.raise(noMethod("allocate", "nil"), n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		}
		if len(n.children) == 0 {
			c.raise(unsupported("yaml.tags", tag+" builds a Reference without data"), n, path)
		}
		k := c.accept(n.children[0], path)
		c.accept(n.children[1], path.key(k))
		c.raise(noMethod("[]=", "an instance of "+referenceClass), n, path)
	}
	if tag == "!omap" || tag == yamlTagPrefix+"omap" {
		c.raise(disallowed("Psych::Omap"), n, path)
	}
	if cls, ok, _ := submatch(reMarshalableTag, tag); ok {
		switch rc, err := resolveClass(cls); {
		case err != nil:
			c.raise(err, n, path)
		case rc == rcNone:
			c.raise(noMethod("allocate", "nil"), n, path)
		case rc == rcSymbol:
			c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
		}
		return c.reviveReference(n, path)
	}
	return c.reviveNewHash(n, path)
}

// reviveNewHash is `revive_hash(register(o, {}), o)`.
func (c *constructor) reviveNewHash(n *ynode, path *lpath) *tree.Node {
	ms := newMapState(c, path)
	p := &progress{kind: tree.KindMap, ms: ms, meta: c.collMeta(n, "!!map")}
	e := c.registerProgress(n, p)
	c.reviveHash(ms, n, path, p)
	v := tree.NewMap(ms.freeze(), p.meta)
	finish(e, v)
	return v
}

// reviveReference is `revive(Reference, o)`: the Reference is registered
// before its map is built, and init_with gets the map as coder.map.
func (c *constructor) reviveReference(n *ynode, path *lpath) *tree.Node {
	meta := c.collMeta(n, shortTag(n.tag))
	p := &progress{kind: tree.KindRef, meta: meta}
	e := c.registerProgress(n, p)
	ms := newMapState(c, path)
	c.reviveHash(ms, n, path, nil)
	v := c.refNode(n, tree.NewMap(ms.freeze(), c.collMeta(n, "!!map")))
	finish(e, v)
	return v
}

// visitStrMapping is the !!str / !str mapping case: the value of its "str"
// key, other keys being set as instance variables of that value.
func (c *constructor) visitStrMapping(n *ynode, path *lpath, cls string) *tree.Node {
	rc, err := resolveClass(cls)
	if err != nil {
		c.raise(err, n, path)
	}
	var str *tree.Node
	var members []*tree.Node
	for i := 0; i+1 < len(n.children); i += 2 {
		k := c.accept(n.children[i], path)
		v := c.accept(n.children[i+1], path.key(k))
		if isText(k, "str") {
			switch rc {
			case rcSymbol:
				c.raise(uncaught("TypeError", "allocator undefined for Symbol"), n, path)
			case rcReference:
				c.raise(noMethod("replace", "an instance of "+referenceClass), n, path)
			}
			str = v
			c.register(n, str)
		} else {
			members = append(members, k)
		}
	}
	for _, k := range members {
		if !ivarName(k) {
			c.raise(uncaught("NameError", "invalid instance variable name"), n, path)
		}
		// instance_variable_set on the value: refused on nil and on
		// immediates; on a String, Array or Hash the variable is invisible
		// to GitLab, so the value stays exact.
		if str == nil {
			c.raise(uncaught("FrozenError", "can't modify frozen NilClass: nil"), n, path)
		}
		if isFrozenValue(str) {
			c.raise(uncaught("FrozenError", "can't modify frozen "+frozenClassName(str)+": "+str.String()), n, path)
		}
	}
	if str == nil {
		sp := c.span(n)
		return tree.NewNull(tree.Meta{Span: sp, Tag: shortTag(n.tag), Style: n.style,
			Deriv: prov.Parse(sp, prov.ParseDetail{Style: n.style, Tag: shortTag(n.tag), Explicit: true})})
	}
	return str
}

// visitHashWithIvars is the !ruby/hash-with-ivars case without a class: the
// "elements" key's node is revived into the hash, "ivars" sets instance
// variables, other keys are ignored without being built.
func (c *constructor) visitHashWithIvars(n *ynode, path *lpath) *tree.Node {
	ms := newMapState(c, path)
	p := &progress{kind: tree.KindMap, ms: ms, meta: c.collMeta(n, shortTag(n.tag))}
	e := c.registerProgress(n, p)
	for i := 0; i+1 < len(n.children); i += 2 {
		kn, vn := n.children[i], n.children[i+1]
		if !kn.isScalar() {
			c.raise(noMethod("value", "a Psych node"), kn, path)
		}
		switch kn.value {
		case "elements":
			if vn.isScalar() || vn.isAlias() {
				c.raise(noMethod("each_slice", "nil"), vn, path)
			}
			c.reviveHash(ms, vn, path, p)
		case "ivars":
			c.raise(unsupported("yaml.tags", "!ruby/hash-with-ivars sets instance variables, which the tool does not represent"), kn, path)
		}
	}
	v := tree.NewMap(ms.freeze(), p.meta)
	finish(e, v)
	return v
}

// reviveHash is ToRuby#revive_hash: build each key then its value; a "<<"
// key not tagged !!str merges, any other key is assigned. self is the
// collection being revived (to recognise `<<: *self`), or nil.
func (c *constructor) reviveHash(ms *mapState, n *ynode, path *lpath, self *progress) {
	ch := n.children
	for i := 0; i < len(ch); i += 2 {
		kn := ch[i]
		key := c.accept(kn, path)
		if i+1 >= len(ch) {
			// each_slice(2) left a lone key (a sequence's odd item):
			// accept(nil) raises.
			c.raise(noMethod("visit_NilClass", "an instance of Psych::Visitors::ToRuby"), kn, path)
		}
		vn := ch[i+1]
		val := c.accept(vn, path.key(key))
		if isMergeKey(key) && kn.tag != yamlTagPrefix+"str" {
			c.mergeKey(ms, kn, vn, key, val, self, path)
			continue
		}
		ms.assign(key, val, c.span(kn))
	}
}

// isMergeKey reports whether Ruby's `key == '<<'` holds: a String (or an
// ASCII binary string) "<<".
func isMergeKey(k *tree.Node) bool { return isText(k, "<<") }

// isText reports whether k is a String or binary string equal to s (ASCII).
func isText(k *tree.Node, s string) bool {
	switch k.Kind() {
	case tree.KindStr:
		v, _ := k.Str()
		return v == s
	case tree.KindBytes:
		b, _ := k.Bytes()
		return string(b) == s
	}
	return false
}

// mergeKey applies a "<<" entry as revive_hash does: a mapping or alias
// value is merged in place (Hash#merge!), a sequence's maps are merged so
// that the first wins, and anything Hash#merge! refuses (TypeError) leaves a
// literal "<<" key.
func (c *constructor) mergeKey(ms *mapState, kn, vn *ynode, key, val *tree.Node, self *progress, path *lpath) {
	keySpan := c.span(kn)
	switch {
	case vn.isAlias() || vn.isMap():
		if val.Kind() != tree.KindMap {
			ms.assign(key, val, keySpan)
			return
		}
		if p, ok := c.placeholders[val]; ok && p == self {
			return // hash.merge!(hash) changes nothing
		}
		ms.merge(keySpan, []*tree.Node{val}, []prov.Span{c.span(vn)})
	case vn.isSeq():
		switch val.Kind() {
		case tree.KindSeq:
			items := val.ItemSlice()
			order := make([]prov.Span, len(items))
			for i, it := range items {
				if it.Kind() != tree.KindMap {
					ms.assign(key, val, keySpan)
					return
				}
				order[i] = it.Span()
			}
			ms.merge(keySpan, items, order)
		case tree.KindMap:
			// An Omap or OrderedHash: reverse_each yields pairs, which
			// merge! refuses, unless there are none.
			if val.Map().Len() > 0 {
				ms.assign(key, val, keySpan)
			}
		default:
			c.raise(noMethod("reverse_each", rubyClassOf(val)), vn, path)
		}
	default:
		ms.assign(key, val, keySpan)
	}
}

// omapDomain is the block active_support/ordered_hash registers for
// tag:yaml.org,2002:omap: ActiveSupport::OrderedHash[val.map { |v|
// v.to_a.first }].
func (c *constructor) omapDomain(v *tree.Node, n *ynode, path *lpath) *tree.Node {
	var pairs []*tree.Node // nil entries stand for Ruby nil
	switch v.Kind() {
	case tree.KindSeq:
		for _, it := range v.ItemSlice() {
			switch it.Kind() {
			case tree.KindSeq:
				if it.Len() > 0 {
					pairs = append(pairs, it.Item(0))
				} else {
					pairs = append(pairs, nil)
				}
			case tree.KindMap:
				if it.Map().Len() > 0 {
					e := it.Map().At(0)
					pairs = append(pairs, pairNode(e.Key, e.Value))
				} else {
					pairs = append(pairs, nil)
				}
			case tree.KindNull:
				pairs = append(pairs, nil)
			default:
				c.raise(noMethod("to_a", rubyClassOf(it)), n, path)
			}
		}
	case tree.KindMap:
		for k := range v.Map().Keys() {
			pairs = append(pairs, k)
		}
	default:
		c.raise(noMethod("map", rubyClassOf(v)), n, path)
	}
	ms := newMapState(c, path)
	for _, p := range pairs {
		if p == nil || p.Kind() != tree.KindSeq {
			c.raise(argumentError("wrong element type (expected array)"), n, path)
		}
		switch p.Len() {
		case 1:
			sp := p.Item(0).Span()
			ms.assign(p.Item(0), tree.NewNull(tree.Meta{Span: sp, Deriv: p.Derivation()}), sp)
		case 2:
			ms.assign(p.Item(0), p.Item(1), p.Item(0).Span())
		default:
			c.raise(argumentError(fmt.Sprintf("invalid number of elements (%d for 1..2)", p.Len())), n, path)
		}
	}
	return tree.NewMap(ms.freeze(), tree.Meta{Span: v.Span(), Tag: v.Tag(), Style: v.Style(), Deriv: v.Derivation()})
}

// pairNode is the Array [k, v] Hash#to_a yields for an entry.
func pairNode(k, v *tree.Node) *tree.Node {
	return tree.NewSeq([]*tree.Node{k, v}, tree.Meta{Span: k.Span(), Deriv: k.Derivation()})
}
