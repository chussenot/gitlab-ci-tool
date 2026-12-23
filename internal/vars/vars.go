// Upstream: lib/expand_variables.rb
// Upstream: lib/gitlab/ci/variables/collection.rb
// Upstream: lib/gitlab/ci/mask_secret.rb

// Package vars is GitLab's CI variables: the collections a pipeline's rules
// read (Builder: Variables::Builder), Collection#[] with the definitions it
// shadows (Read), sort_and_expand_all (SortAndExpand), ExpandVariables.expand
// and expand_existing, and MaskSecret, with Scrub, the tool's stricter masking
// of every output. What include locations and include:rules read is
// evalctx's IncludeVariables.
//
// It is layer L1: it imports prov, tree and evalctx (L0), never rules.
package vars

import (
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// Variable is one CI variable. A file variable's Value is the file's content.
type Variable struct {
	Key    string
	Value  string
	Masked bool
	File   bool
	// Raw: references in the value are not expanded (`expand: false`, or a
	// variable GitLab appends as a LazyItem).
	Raw bool
	// Source and Origin say where it comes from, as prov.VarRead does.
	Source string
	Origin *prov.Derivation
	// Shadowed are the configuration definitions merged away under this one
	// (Merge), highest precedence first.
	Shadowed []prov.VarDef
	// Need: the context does not say whether GitLab has this variable, or what
	// its value is; Need is what to give ("variables", or a context field).
	// Value is then meaningless, but for NeedBinary, where it is the bytes, and
	// for CI_CONFIG_REF_URI, where it is its end (Builder.refPath): read
	// through Collection.Read.
	Need string
	// any: it stands for a variable of every name (Builder.Job, NeedScoped).
	any bool
}

// The values of Need that are not "variables" or the context field that
// determines a predefined variable.
const (
	// NeedRefProtected: whether a protected variable exists.
	NeedRefProtected = "pipeline.ref_protected"
	// NeedEnvironment: whether a variable of an environment scope applies.
	NeedEnvironment = "the environment name"
	// NeedScoped: whether a variable of an environment scope sets the name.
	NeedScoped = evalctx.NotKnownScoped
	// NeedHidden: whether the project has a variable named like one of a job.
	NeedHidden = evalctx.NotKnownHidden
	// NeedBinary: GitLab compares the value with UTF-8 text, or raises.
	NeedBinary = "the text of a non-ASCII !!binary string"
)

// MayExist reports whether v's value is known, but not whether GitLab has it.
func (v Variable) MayExist() bool {
	return v.Need == NeedEnvironment || v.Need == NeedRefProtected && v.Source != "predefined"
}

// Collection is an ordered variable list, lowest precedence first.
type Collection []Variable

// MayBeScoped reports whether variables of an environment scope that are not
// known can be in c.
func (c Collection) MayBeScoped() bool {
	return slices.ContainsFunc(c, func(v Variable) bool { return v.any })
}

// Get is Collection#[]: the last variable of key.
func (c Collection) Get(key string) (Variable, bool) {
	for i := len(c) - 1; i >= 0; i-- {
		if v := c[i]; v.Key == key || v.any {
			v.Key = key
			return v, true
		}
	}
	return Variable{}, false
}

// Read is what a rule reads for name, with the definitions it shadows,
// highest precedence first.
func (c Collection) Read(name string) prov.VarRead {
	r := prov.VarRead{Name: name, State: prov.VarUndefined}
	found := false
	for i := len(c) - 1; i >= 0; i-- {
		v := c[i]
		if v.Key != name && !v.any {
			continue
		}
		switch {
		case !found:
			found, r.Source, r.Origin = true, v.Source, v.Origin
			r.State, r.Value = prov.VarDefined, v.Value
			if v.Need != "" {
				r.State, r.Value = prov.VarUnknown, ""
			}
		case v.Need == "": // an unknown one may not exist: it hides nothing
			r.Shadowed = append(r.Shadowed, prov.VarDef{Source: v.Source, Origin: v.Origin})
		}
		r.Shadowed = append(r.Shadowed, v.Shadowed...)
	}
	return r
}

// Lookup is LazyHash#fetch(key, nil): the raw value of key, unexpanded. It
// fits expr.Env.Variables.
func (c Collection) Lookup(key string) (string, bool) {
	v, ok := c.Get(key)
	return v.Value, ok
}

// Ref is one variable reference met by an expansion, in order.
type Ref struct {
	Name string
	Set  bool // false: the collection has no such variable
}

// MaxExpandedSize is Collection::MAX_EXPANDED_SIZE (10 megabytes).
const MaxExpandedSize = 10 * 1024 * 1024

// Expand is ExpandVariables.expand(s, c): `$VAR`, `${VAR}` and `%VAR%`
// replaced by their raw values in one pass (a file variable by its content),
// an unknown variable by "". It also returns the references it met.
func Expand(s string, c Collection) (string, []Ref) { return expand(s, c, false) }

// ExpandExisting is ExpandVariables.expand_existing: as Expand, but an
// unknown variable is kept as written.
func ExpandExisting(s string, c Collection) (string, []Ref) { return expand(s, c, true) }

func expand(s string, c Collection, keep bool) (string, []Ref) {
	var b strings.Builder
	var refs []Ref
	size := 0
	for i := 0; i < len(s); {
		name, n := reference(s[i:])
		if n == 0 {
			b.WriteByte(s[i])
			i++
			continue
		}
		v, ok := c.Get(name)
		refs = append(refs, Ref{Name: name, Set: ok})
		switch {
		case ok:
			b.WriteString(v.Value)
			size += len(v.Value)
		case keep:
			b.WriteString(s[i : i+n])
			size += n
		}
		if size > MaxExpandedSize {
			return s, refs // the expansion is abandoned and the value kept
		}
		i += n
	}
	return b.String(), refs
}

// reference matches ExpandVariables::VARIABLES_REGEXP at the start of s,
// `\$([a-zA-Z_][a-zA-Z0-9_]*+)|\${\g<1>}|%\g<1>%`, and returns the name and
// the length of the match (0: none).
func reference(s string) (name string, n int) {
	if s == "" || (s[0] != '$' && s[0] != '%') {
		return "", 0
	}
	if s[0] == '$' {
		if k := nameLen(s[1:]); k > 0 {
			return s[1 : 1+k], 1 + k
		}
		if len(s) > 1 && s[1] == '{' {
			if k := nameLen(s[2:]); k > 0 && len(s) > 2+k && s[2+k] == '}' {
				return s[2 : 2+k], 3 + k
			}
		}
		return "", 0
	}
	if k := nameLen(s[1:]); k > 0 && len(s) > 1+k && s[1+k] == '%' {
		return s[1 : 1+k], 2 + k
	}
	return "", 0
}

// nameLen is the length of the [a-zA-Z_][a-zA-Z0-9_]*+ that starts s.
func nameLen(s string) int {
	i := 0
	for i < len(s) {
		c := s[i]
		if c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || i > 0 && c >= '0' && c <= '9' {
			i++
			continue
		}
		break
	}
	return i
}

// MaskedString is MaskSecret::MASKED_STRING, which starts the masked form of
// every value of its length or more, so of every value GitLab masks.
const MaskedString = "[MASKED]"

// Mask is External::Context#mask_variables_from(s): the value of each masked
// variable, in collection order, replaced as MaskSecret.mask! does.
func Mask(s string, c Collection) string {
	for _, v := range c {
		if !v.Masked || blank(s) || blank(v.Value) {
			continue
		}
		mask := strings.Repeat("x", len(v.Value))
		if len(v.Value) >= len(MaskedString) {
			mask = MaskedString + mask[len(MaskedString):]
		}
		s = strings.ReplaceAll(s, v.Value, mask)
	}
	return s
}

// Shown is c with the value of each masked variable replaced by its
// MaskSecret form: expanding with it gives the display of a location
// expanded with c, derived without ever holding the values.
func (c Collection) Shown() Collection {
	out := make(Collection, len(c))
	for i, v := range c {
		if v.Masked {
			v.Value = Mask(v.Value, Collection{v})
		}
		out[i] = v
	}
	return out
}

// Scrub is Mask, then the same mask over the forms a value takes once
// transformed on its way to an output: lowercased (a project path),
// uppercased, and percent-encoded as a URL path segment, a URL path or a
// query (a transport error's URL). It is defence in depth only: what the
// tool prints about a location is derived from the location's masked
// expansion (Shown), never masked after the fact. The forms an output's quoting
// gives a value are the cli's to know (quotedForms).
func Scrub(s string, c Collection) string {
	s = Mask(s, c)
	for _, v := range c {
		if !v.Masked || blank(s) || blank(v.Value) {
			continue
		}
		mask := Mask(v.Value, Collection{v})
		for _, f := range []func(string) string{strings.ToLower, strings.ToUpper, func(s string) string { return s }} {
			x := f(v.Value)
			// url.PathEscape, url.QueryEscape and URL.EscapedPath.
			for _, form := range []string{x, escape(x, "$&+:=@", false), escape(x, "", true), escape(x, "$&+,/:;=@", false)} {
				s = strings.ReplaceAll(s, form, mask)
			}
		}
	}
	return s
}

// escape is net/url's percent-encoding (vars does no I/O, so it does not
// import net/url): a byte other than an ASCII letter or digit, -_.~ and
// keep is %XX, a space + when plus.
func escape(s, keep string, plus bool) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.~"+keep, c) >= 0:
			b.WriteByte(c)
		case c == ' ' && plus:
			b.WriteByte('+')
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// blank is String#blank? for the masking guard (present?).
func blank(s string) bool {
	return strings.TrimFunc(s, unicode.IsSpace) == ""
}
