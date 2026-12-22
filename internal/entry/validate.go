// Upstream: lib/gitlab/config/entry/validator.rb
// Upstream: lib/gitlab/config/entry/validatable.rb

package entry

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// message is one ActiveModel error of a node's validator, formatted when read
// (Validator#messages), so that the location is the one at that time.
type message struct {
	attr    string // "base" for errors.add(:base, ...)
	text    string
	code    diag.Code
	certain bool
	path    prov.Path
	span    *prov.Span
	binary  bool // with its location, it is a non-ASCII binary String
}

// warning is one add_warning, located when added.
type warning struct {
	text string
	path prov.Path
}

// pass is one validator check running in one validation pass.
type pass struct {
	n          *Node
	ctx        Context
	message    string // the check's message: option
	allowNil   bool
	allowBlank bool
	binary     bool // a text joined for the message is a non-ASCII binary String
	tainted    bool // a custom validation read a value the tool skipped
}

// ruby34 reports whether the profile's Ruby is 3.4 (ADR-0011).
func (p *pass) ruby34() bool { return p.n.Profile().RubyAtLeast("3.4") }

// toS is Ruby's to_s under the profile's Ruby.
func (p *pass) toS(v *tree.Node) string { return toSRuby(v, p.ruby34()) }

// msg returns the check's message: option, or def.
func (p *pass) msg(def string) string {
	if p.message != "" {
		return p.message
	}
	return def
}

// join is items.join(', ') for a message about the attribute's value v. Where
// Ruby raises (tree.Join) it returns false, and the check is not made.
func (p *pass) join(attr string, items []*tree.Node, v *tree.Node) (string, bool) {
	s, ok := join(items, ", ", p.ruby34())
	return p.writable(attr, s, ok, v)
}

// writable is the text s of a message on attr, ok unless GitLab raises when it
// writes s (already known when ok is false) after the location.
func (p *pass) writable(attr string, s tree.RubyString, ok bool, v *tree.Node) (string, bool) {
	if ok {
		_, ok = tree.Join(append(p.n.keyTexts(), s), "")
	}
	if !ok {
		p.n.crash(p, attr, v)
	}
	p.binary = p.binary || s.IsBinary()
	return s.String(), ok
}

// crash records that GitLab raises on the message about attr. After a check the
// tool skipped GitLab may not come here: that is only not checked.
func (n *Node) crash(p *pass, attr string, value *tree.Node) {
	c := Crash("an error message that joins a non-ASCII !!binary string and other non-ASCII text")
	c.crash = !p.tainted
	n.skip(p.ctx, attr, value, c)
}

// add is errors.add(attr, text) on the node being validated.
func (p *pass) add(code diag.Code, attr, text string, value *tree.Node) {
	n := p.n
	location, ok := tree.Join(n.keyTexts(), ":")
	if !ok {
		n.crash(p, attr, n.config)
		return
	}
	path := n.path
	if attr != "config" && attr != "base" && n.attrInConfig(attr) {
		path = path.Key(attr)
	}
	n.msgs = append(n.msgs, message{attr: attr, text: text, code: code, certain: true, path: path, span: spanOf(value, n.config), binary: p.binary || location.IsBinary()})
}

func (n *Node) attrInConfig(attr string) bool {
	_, computed := n.def.Attrs[attr]
	return !computed && n.Has(attr)
}

func spanOf(nodes ...*tree.Node) *prov.Span {
	for _, v := range nodes {
		if v != nil && v.Span().IsValid() {
			s := v.Span()
			return &s
		}
	}
	return nil
}

// validate is Validatable#validate(context), ActiveModel's valid?(context):
// the previous messages are cleared, then every validation without a context
// or with this one runs in declaration order, Configurable's `type: Hash`
// check first.
func (n *Node) validate(ctx Context) {
	n.msgs = nil
	if n.def.Kind == Configurable {
		v := Validates("config", Type(ClassHash))
		if n.def.SkipConfigHashValidation != nil {
			v = v.Unless(n.def.SkipConfigHashValidation)
		}
		n.runValidation(v, ctx)
	}
	for _, v := range n.def.Validations {
		n.runValidation(v, ctx)
	}
}

func (n *Node) runValidation(v Validation, ctx Context) {
	if (v.on != Always && v.on != ctx) || (v.cond != nil && !v.cond(n)) || (v.unless != nil && v.unless(n)) {
		return
	}
	if v.custom != nil {
		p := &pass{n: n, ctx: ctx}
		start := len(n.msgs)
		v.custom(&V{p: p})
		if p.tainted {
			for i := start; i < len(n.msgs); i++ {
				n.msgs[i].certain = false
			}
		}
		return
	}
	for _, c := range v.checks {
		for _, attr := range v.attrs {
			value := n.attr(attr)
			allowNil, allowBlank := v.allowNil || c.allowNil, v.allowBlank || c.allowBlank
			if (allowNil && isNil(value)) || (allowBlank && blank(value)) {
				continue
			}
			if c.skip != "" {
				n.skip(ctx, attr, value, c)
				continue
			}
			c.each(&pass{n: n, ctx: ctx, message: c.message, allowNil: allowNil, allowBlank: allowBlank}, attr, value)
		}
	}
}

// skip records a check the tool does not implement: one TOOL diagnostic per
// node, attribute and feature, and the taint design D5 propagates.
func (n *Node) skip(ctx Context, attr string, value *tree.Node, c Check) {
	if isNil(value) {
		return
	}
	if n.skipped == nil {
		n.skipped = map[string]bool{}
	}
	n.skipped[attr] = true
	if ctx == New {
		n.skippedNew = true
	}
	n.s.unsupported(n, c, attr)
}

// uncertain reports whether a check of the :new pass of an ancestor was
// skipped: GitLab may not have created n at all.
func (n *Node) uncertain() bool {
	for a := n.parent; a != nil; a = a.parent {
		if a.skippedNew {
			return true
		}
	}
	return false
}

// V is the receiver of a custom validation (`validate do ... end`): the Ruby
// block runs on the validator, which delegates to the entry. Read values
// through V, not the Node, so that reading a value the tool skipped makes the
// messages of the block uncertain (design D5).
type V struct{ p *pass }

// Node returns the entry being validated.
func (v *V) Node() *Node { return v.p.n }

// Context returns the pass: New or Composed.
func (v *V) Context() Context { return v.p.ctx }

// Config returns the entry's config.
func (v *V) Config() *tree.Node { return v.p.n.config }

// Attr reads an attribute (config, a computed attribute or config[name]).
func (v *V) Attr(name string) *tree.Node {
	v.read(name)
	return v.p.n.attr(name)
}

// Child returns entries[key].
func (v *V) Child(key string) *Node {
	v.read(key)
	return v.p.n.Child(key)
}

// Defined is key_defined?.
func (v *V) Defined(key string) bool {
	v.read(key)
	return v.p.n.Defined(key)
}

// ChildValue is key_value.
func (v *V) ChildValue(key string) *tree.Node {
	v.read(key)
	return v.p.n.ChildValue(key)
}

func (v *V) read(name string) {
	n := v.p.n
	if n.skipped[name] {
		v.p.tainted = true
	}
	if c := n.Child(name); c != nil && c.def.unsupported != "" && c.specified {
		v.p.tainted = true
	}
}

// Check runs check c on attribute attr now, as `validates_with
// SomeValidator, attributes: [attr]` inside a validate block does (a check
// whose options are read at validation time, such as opt(:allowed_keys)).
// Pass c.AllowNil() for `allow_nil: true`.
func (v *V) Check(attr string, c Check) {
	v.read(attr)
	v.p.n.runValidation(Validation{attrs: []string{attr}, checks: []Check{c}}, v.p.ctx)
}

// Join is items.join(', ') while validating attr. Where Ruby raises, it
// reports the check as not made and returns false.
func (v *V) Join(attr string, items []*tree.Node) (string, bool) {
	return v.p.join(attr, items, v.Config())
}

// Add is errors.add(attr, msg): attr "base" adds the message without an
// attribute, "config" prefixes it with "config".
func (v *V) Add(attr, msg string) {
	v.p.add(diag.KEYInvalid, attr, msg, v.p.n.attr(attr))
}

// implementRE is the rewrite Validator#messages applies to job names.
var implementRE = regexp.MustCompile(`jobs ([a-z\t\n\v\f\r ]+) config should implement`)

// format is Validator#messages for one error.
func (n *Node) format(m message) string {
	full := m.text
	if m.attr != "base" {
		full = humanize(m.attr) + " " + m.text
	}
	s := n.Location() + " " + full
	if m.binary {
		s = asciiDowncase(s)
	} else {
		s = downcase(s)
	}
	return implementRE.ReplaceAllStringFunc(s, func(x string) string {
		name := implementRE.FindStringSubmatch(x)[1]
		return "jobs " + strings.ReplaceAll(name, " ", "_") + " config should implement"
	})
}

// report is one error or warning, as GitLab writes it, with its diagnostic
// facts.
type report struct {
	text    string
	code    diag.Code
	certain bool
	path    prov.Path
	span    *prov.Span
	holders []*Node // nodes that hold it through inheritance, innermost last
}

// reports walks errors in GitLab's order.
func (n *Node) reports(holders []*Node, fn func(report)) {
	if n == nil || n.def.undefined {
		return
	}
	certain := !n.uncertain()
	if n.def.Errors != nil {
		for _, s := range n.def.Errors(n) {
			fn(report{text: s, code: diag.KEYUnknownShape, certain: certain, path: n.path, span: spanOf(n.config), holders: holders})
		}
		return
	}
	for _, m := range n.msgs {
		fn(report{text: n.format(m), code: m.code, certain: certain && m.certain, path: m.path, span: m.span, holders: holders})
	}
	for _, e := range n.entries {
		h := holders
		if e.inher {
			h = append(append([]*Node(nil), holders...), n)
		}
		e.node.reports(h, fn)
	}
}

// warningReports walks warnings in GitLab's order.
func (n *Node) warningReports(holders []*Node, fn func(report)) {
	if n == nil {
		return
	}
	certain := !n.uncertain()
	for _, w := range n.warnings {
		fn(report{text: w.text, code: diag.KEYWarning, certain: certain, path: w.path, holders: holders})
	}
	for _, e := range n.entries {
		h := holders
		if e.inher {
			h = append(append([]*Node(nil), holders...), n)
		}
		e.node.warningReports(h, fn)
	}
}

func (r report) diagnostic() diag.Diagnostic {
	d := diag.New(r.code, r.path, r.span).WithGitLab(r.text).WithMessage(r.text)
	d.Certain = r.certain
	for _, h := range r.holders {
		d = d.WithRelated(diag.Related{Label: fmt.Sprintf("inherited by %s", h.Location()), Span: h.spanOrZero(), Path: h.path})
	}
	return d
}

func (n *Node) spanOrZero() prov.Span {
	if s := spanOf(n.config); s != nil {
		return *s
	}
	return prov.Span{}
}
