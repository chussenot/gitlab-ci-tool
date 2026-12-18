// Upstream: lib/gitlab/ci/config/external/mapper.rb:15-50
// Upstream: lib/gitlab/ci/config/external/mapper/normalizer.rb
// Upstream: lib/gitlab/ci/config/external/mapper/filter.rb
// Upstream: lib/gitlab/ci/config/external/mapper/location_expander.rb
// Upstream: lib/gitlab/ci/config/external/mapper/variables_expander.rb
// Upstream: lib/gitlab/ci/config/external/mapper/matcher.rb
// Upstream: lib/gitlab/ci/config/external/file/project.rb:14-27

package include

import (
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// location is one include entry after the Normalizer: GitLab's location hash.
type location struct {
	// path and span address the entry as written in the including document.
	path prov.Path
	span prov.Span
	// node is the entry as written (a string or a hash), nil for the
	// pipeline wrapper's synthetic entry.
	node *tree.Node
	// params are the hash's entries in order; a string entry becomes a single
	// synthetic local: or remote: entry.
	params []param
}

// param is one key of a location hash.
type param struct {
	// name is the key's Symbol name, or its string form for a key GitLab
	// cannot symbolise (an Integer).
	name string
	// sym is true for a Symbol key: only those are found by name, as GitLab
	// looks keys up by Symbol.
	sym bool
	// key is the key node, nil for the synthetic key of a string entry.
	key   *tree.Node
	value *tree.Node
}

// get returns the value under the Symbol key name, or nil (Ruby's nil for a
// missing key: callers do not distinguish it from an explicit null).
func (l *location) get(name string) *tree.Node {
	for _, p := range l.params {
		if p.sym && p.name == name {
			if p.value.Kind() == tree.KindNull {
				return nil
			}
			return p.value
		}
	}
	return nil
}

// with returns a copy of l with name set to value (Hash#merge).
func (l *location) with(name string, value *tree.Node) *location {
	out := *l
	out.params = make([]param, 0, len(l.params))
	replaced := false
	for _, p := range l.params {
		if p.sym && p.name == name {
			p.value = value
			replaced = true
		}
		out.params = append(out.params, p)
	}
	if !replaced {
		out.params = append(out.params, param{name: name, sym: true, value: value})
	}
	return &out
}

// json is location.to_json, as the Matcher prints it.
func (l *location) json() string {
	var b strings.Builder
	b.WriteByte('{')
	for i, p := range l.params {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJSONString(&b, p.name)
		b.WriteByte(':')
		writeJSON(&b, p.value)
	}
	b.WriteByte('}')
	return b.String()
}

// extra is params.except(:local) as a map, nil when empty (GitLab's
// metadata `extra` of a local include).
func (l *location) extra() *tree.Map {
	var b *tree.MapBuilder
	for _, p := range l.params {
		if p.sym && p.name == "local" {
			continue
		}
		if p.key == nil {
			continue
		}
		if b == nil {
			b = tree.NewMapBuilder(len(l.params))
		}
		b.Set(p.key, p.value)
	}
	if b == nil {
		return nil
	}
	return b.Freeze()
}

// truthy is Ruby truthiness: anything but nil and false.
func truthy(n *tree.Node) bool {
	if n == nil || n.Kind() == tree.KindNull {
		return false
	}
	if v, ok := n.Bool(); ok && !v {
		return false
	}
	return true
}

// includeItems is `Array.wrap(values.fetch(:include, [])).compact`, each item
// with its path (under base, the address of the include: value) and span.
func includeItems(values *tree.Node, base prov.Path) []*location {
	inc, ok := values.Get("include")
	if !ok || inc.Kind() == tree.KindNull {
		return nil
	}
	if inc.Kind() != tree.KindSeq {
		return []*location{{path: base, span: inc.Span(), node: inc}}
	}
	var out []*location
	for i, it := range inc.Items() {
		if it.Kind() == tree.KindNull {
			continue
		}
		out = append(out, &location{path: base.Index(i), span: it.Span(), node: it})
	}
	return out
}

// normalize is the Normalizer: a string becomes {remote:} when it is a URL
// and {local:} otherwise, a hash is kept, anything else raises. The string
// form is expanded for variables first; variables are not supported, so such
// an entry is skipped.
func (p *processor) normalize(items []*location, lvl *level) []*location {
	out := make([]*location, 0, len(items))
	for _, l := range items {
		if s, ok := rubyString(l.node); ok {
			if hasVariables(s) {
				p.unsupported("include.variables", l, "variables in an include location are not expanded yet")
				continue
			}
			name := "local"
			if validURL(s) {
				name = "remote"
			}
			l.params = []param{{name: name, sym: true, value: l.node}}
			out = append(out, l)
			continue
		}
		if l.node.Kind() == tree.KindMap {
			for k, v := range l.node.Map().All() {
				pr := param{key: k, value: v}
				switch k.Kind() {
				case tree.KindSym:
					pr.name, _ = k.Sym()
					pr.sym = true
				case tree.KindStr:
					// deep_symbolize_keys, for a loader that left a String key.
					pr.name, _ = k.Str()
					pr.sym = true
				default:
					pr.name = tree.KeyString(k)
				}
				l.params = append(l.params, pr)
			}
			out = append(out, l)
			continue
		}
		p.add(p.entryDiag(diag.INCInvalidEntry, l, lvl).
			WithGitLab("Each include must be a hash or a string").
			WithMessagef("include entry %s is neither a hash nor a string", rubyInspect(l.node, p.opts.Profile.RubyAtLeast("3.4"))))
	}
	return out
}

// filter is the Filter: include:rules. Rules are not evaluated yet, so an
// entry with rules is skipped.
func (p *processor) filter(locs []*location) []*location {
	out := locs[:0:0]
	for _, l := range locs {
		if l.get("rules") != nil {
			p.unsupported("include.rules", l, "include:rules is not evaluated yet")
			continue
		}
		out = append(out, l)
	}
	return out
}

// expandLocations is the LocationExpander: one location per file: of a
// project include (none when file: is missing), and one per file a local
// path containing "*" matches, in byte order, without the file whose include:
// this is (a wildcard never includes its own file). Zero matches is valid
// and includes nothing. A Resolver that cannot list its files
// (source.Lister) leaves wildcards unsupported.
func (p *processor) expandLocations(locs []*location, lvl *level) []*location {
	var out []*location
	for _, l := range locs {
		switch {
		case truthy(l.get("project")):
			for _, f := range arrayWrap(l.get("file")) {
				out = append(out, l.with("file", f))
			}
		case truthy(l.get("local")):
			s, ok := rubyString(l.get("local"))
			if !ok || !strings.Contains(s, "*") {
				out = append(out, l)
				continue
			}
			out = append(out, p.expandWildcard(l, removeLeadingSlashesString(s), lvl)...)
		default:
			out = append(out, l)
		}
	}
	return out
}

// expandWildcard is LocationExpander#expand_wildcard_paths for one location.
func (p *processor) expandWildcard(l *location, pattern string, lvl *level) []*location {
	lister, ok := p.opts.Resolver.(source.Lister)
	if !ok {
		p.unsupported("include.local.wildcard", l, "this source cannot list its files, so wildcards in local include paths are not expanded")
		return nil
	}
	files, err := lister.ListLocal(p.ctx)
	if err == nil {
		files, err = matchWildcard(pattern, files)
	}
	if err != nil {
		p.unsupported("include.local.wildcard", l, "the wildcard could not be expanded: "+err.Error())
		return nil
	}
	orig := l.get("local")
	var out []*location
	for _, f := range files {
		if lvl.hasParent && lvl.parent == f {
			continue
		}
		out = append(out, l.with("local", tree.NewStr(f, tree.Meta{Span: orig.Span(), Deriv: orig.Derivation()})))
	}
	return out
}

// arrayWrap is Array.wrap: nil is [], an Array is itself, anything else is
// [it].
func arrayWrap(n *tree.Node) []*tree.Node {
	if n == nil || n.Kind() == tree.KindNull {
		return nil
	}
	if n.Kind() == tree.KindSeq {
		return n.ItemSlice()
	}
	return []*tree.Node{n}
}

// expandVariables is the VariablesExpander over hash locations: top-level
// String values and Strings of top-level Arrays are expanded. Variables are
// not supported, so an entry that would change is skipped.
func (p *processor) expandVariables(locs []*location) []*location {
	out := locs[:0:0]
outer:
	for _, l := range locs {
		for _, pr := range l.params {
			for _, v := range arrayWrapStrings(pr.value) {
				if hasVariables(v) {
					p.unsupported("include.variables", l, "variables in an include location are not expanded yet")
					continue outer
				}
			}
		}
		out = append(out, l)
	}
	return out
}

func arrayWrapStrings(n *tree.Node) []string {
	if s, ok := rubyString(n); ok {
		return []string{s}
	}
	if n != nil && n.Kind() == tree.KindSeq {
		var out []string
		for _, it := range n.Items() {
			if s, ok := rubyString(it); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// subkey is one file class of a Matcher.
type subkey struct {
	name string
	kind source.Kind
}

// fileSubkeys are the Matcher's file classes, in its order.
var fileSubkeys = []subkey{
	{"local", source.KindLocal},
	{"project", source.KindProject},
	{"remote", source.KindRemote},
	{"template", source.KindTemplate},
	{"artifact", source.KindArtifact},
	{"component", source.KindComponent},
}

// matching is File::<Type>#matching? for each file class.
func matching(l *location, kind source.Kind, ruby34 bool) bool {
	switch kind {
	case source.KindLocal:
		return !rubyBlankString(removeLeadingSlashes(l.get("local"), ruby34))
	case source.KindProject:
		if rubyBlankString(removeLeadingSlashes(l.get("file"), ruby34)) {
			return false
		}
		name := l.get("project")
		if name != nil && name.Kind() == tree.KindSeq {
			// get_project_name: the first element of an Array.
			if name.Len() == 0 {
				name = nil
			} else {
				name = name.Item(0)
			}
		}
		return !rubyBlankString(strings.ToLower(rubyToS(name, ruby34)))
	case source.KindRemote:
		return rubyPresent(l.get("remote"))
	case source.KindTemplate:
		return rubyPresent(l.get("template"))
	case source.KindArtifact:
		return rubyPresent(l.get("artifact"))
	case source.KindComponent:
		return rubyPresent(l.get("component"))
	}
	return false
}

// rubyBlankString is String#blank?: empty or only white space.
func rubyBlankString(s string) bool { return strings.TrimFunc(s, unicode.IsSpace) == "" }

// match is the Matcher: exactly one file class must match each location.
func (p *processor) match(locs []*location, lvl *level) []*file {
	return p.matchClasses(locs, lvl, fileSubkeys, "include")
}

// matchClasses is a Matcher with file classes classes, named includeType in
// its message.
func (p *processor) matchClasses(locs []*location, lvl *level, classes []subkey, includeType string) []*file {
	files := make([]*file, 0, len(locs))
	ruby34 := p.opts.Profile.RubyAtLeast("3.4")
	names := make([]string, len(classes))
	for i, sk := range classes {
		names[i] = sk.name
	}
	validSubkeys := "`" + strings.Join(names, "`, `") + "`"
	for _, l := range locs {
		var kinds []source.Kind
		for _, sk := range classes {
			if matching(l, sk.kind, ruby34) {
				kinds = append(kinds, sk.kind)
			}
		}
		switch len(kinds) {
		case 1:
			f := &file{loc: l, kind: kinds[0], index: len(files), edge: -1}
			if f.kind == source.KindLocal {
				f.location = removeLeadingSlashes(l.get("local"), ruby34)
			} else {
				f.location = otherLocation(l, f.kind, ruby34)
			}
			files = append(files, f)
		case 0:
			p.add(p.entryDiag(diag.INCNoSubkey, l, lvl).
				WithGitLabf("`%s` does not have a valid subkey for %s. Valid subkeys are: %s", l.json(), includeType, validSubkeys).
				WithMessagef("include entry %s names no location: use one of %s", l.json(), validSubkeys))
		default:
			p.add(p.entryDiag(diag.INCManySubkeys, l, lvl).
				WithGitLabf("Each include must use only one of: %s", validSubkeys).
				WithMessagef("include entry %s names several locations: use one of %s", l.json(), validSubkeys))
		}
	}
	return files
}

// otherLocation is the location of a file class the tool does not resolve,
// for metadata and messages.
func otherLocation(l *location, kind source.Kind, ruby34 bool) string {
	switch kind {
	case source.KindProject:
		return removeLeadingSlashes(l.get("file"), ruby34)
	case source.KindRemote:
		return rubyToS(l.get("remote"), ruby34)
	case source.KindTemplate:
		return rubyToS(l.get("template"), ruby34)
	case source.KindArtifact:
		return rubyToS(l.get("artifact"), ruby34)
	case source.KindComponent:
		return rubyToS(l.get("component"), ruby34)
	}
	return ""
}
