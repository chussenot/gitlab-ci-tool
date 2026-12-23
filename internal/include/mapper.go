// Upstream: lib/gitlab/ci/config/external/mapper.rb:15-50
// Upstream: lib/gitlab/ci/config/external/mapper/normalizer.rb
// Upstream: lib/gitlab/ci/config/external/mapper/filter.rb
// Upstream: lib/gitlab/ci/config/external/mapper/location_expander.rb
// Upstream: lib/gitlab/ci/config/external/mapper/variables_expander.rb
// Upstream: lib/gitlab/ci/config/external/mapper/matcher.rb
// Upstream: lib/gitlab/ci/config/external/file/project.rb:14-27

package include

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/entry/keyword"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/rules"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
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
	// raw is a string entry as written, before the Normalizer expanded it;
	// orig are a hash entry's params before the VariablesExpander.
	raw  *string
	orig []param
	// refs are the variable references the expansions met, in order.
	refs []vars.Ref
	// undecided is the first variable the location reads whose value the
	// context does not determine, "" for none: the include is then neither
	// kept nor dropped.
	undecided string
}

// written is the location of a file of kind as written, before variable
// expansion, masked; "" when no variable was referenced.
func (l *location) written(kind source.Kind, lvl *level) string {
	if len(l.refs) == 0 {
		return ""
	}
	if l.raw != nil {
		return vars.Mask(*l.raw, lvl.vars)
	}
	key := kind.String()
	if kind == source.KindProject {
		key = "file"
	}
	for _, p := range l.orig {
		if p.sym && p.name == key {
			if s, ok := rubyString(p.value); ok {
				return vars.Mask(s, lvl.vars)
			}
		}
	}
	return ""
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
	// shown is value as displayed when a masked variable went into it: the
	// same expansion with each masked value replaced by its MaskSecret form
	// (vars.Collection.Shown). nil when value is its own display.
	shown *tree.Node
}

// view is l as displayed: each param's shown value in place of its value.
// Every string the tool prints about l is derived from it, with the same
// normalisations as the real location, never by masking the real one.
func (l *location) view() *location {
	out := *l
	out.params = make([]param, len(l.params))
	for i, p := range l.params {
		if p.shown != nil {
			p.value = p.shown
		}
		out.params[i] = p
	}
	return &out
}

// maskedVars names, once each in first-reference order, the masked variables
// of c the expansions of l referenced.
func (l *location) maskedVars(c vars.Collection) []string {
	var out []string
	for _, r := range l.refs {
		if v, ok := c.Get(r.Name); ok && v.Masked && !slices.Contains(out, r.Name) {
			out = append(out, r.Name)
		}
	}
	return out
}

// writtenForm is l as written, before variable expansion: a string entry, or
// the location keys of a hash entry. Safe to print by construction.
func (l *location) writtenForm(lvl *level) string { return vars.Mask(l.asWritten(), lvl.vars) }

// asWritten is writtenForm before masking: not safe to print.
func (l *location) asWritten() string {
	if l.raw != nil {
		return *l.raw
	}
	w := &location{}
	for _, p := range l.orig {
		if p.sym && slices.Contains([]string{"local", "project", "ref", "file", "remote", "template", "artifact", "component"}, p.name) {
			w.params = append(w.params, p)
		}
	}
	return w.json(false)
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

// with returns a copy of l with name set to value, displayed as shown (nil:
// as itself) (Hash#merge).
func (l *location) with(name string, value, shown *tree.Node) *location {
	out := *l
	out.refs = slices.Clip(l.refs) // the copies append their own references
	out.params = make([]param, 0, len(l.params))
	replaced := false
	for _, p := range l.params {
		if p.sym && p.name == name {
			p.value, p.shown = value, shown
			replaced = true
		}
		out.params = append(out.params, p)
	}
	if !replaced {
		out.params = append(out.params, param{name: name, sym: true, value: value, shown: shown})
	}
	return &out
}

// json is location.to_json, as the Matcher prints it, before escapeHTML.
func (l *location) json(ruby34 bool) string {
	var b strings.Builder
	b.WriteByte('{')
	for i, p := range l.params {
		if i > 0 {
			b.WriteByte(',')
		}
		writeJSONString(&b, p.name)
		b.WriteByte(':')
		writeJSON(&b, p.value, ruby34)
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
// with its path (under base, the address of the include: value) and span. inc is
// values[:include], nil for none.
func includeItems(inc *tree.Node, base prov.Path) []*location {
	if inc == nil || inc.Kind() == tree.KindNull {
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
// form is expanded for variables first, as the VariablesExpander will expand
// it again.
func (p *processor) normalize(items []*location, lvl *level) []*location {
	out := make([]*location, 0, len(items))
	for _, l := range items {
		if s, ok := rubyString(l.node); ok {
			l.raw = &s
			value, shown := p.expandString(l, l.node, nil, lvl)
			name := "local"
			if validURL(tree.TextOf(value, false)) {
				name = "remote"
			}
			l.params = []param{{name: name, sym: true, value: value, shown: shown}}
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
					pr.name = tree.KeyStringRuby(k, p.opts.Profile.RubyAtLeast("3.4"))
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

// expandString is ExpandVariables.expand of the String n with the level's
// variables: n itself when nothing changes, else a String at n's position.
// It records the references on l and the unset variables on the run. It
// also returns the display of the result: shown (n's display, nil when n is
// its own) expanded with the masked values in their MaskSecret form; nil
// when no masked variable went into either.
func (p *processor) expandString(l *location, n, shown *tree.Node, lvl *level) (*tree.Node, *tree.Node) {
	s, _ := rubyString(n)
	e, refs := vars.Expand(s, lvl.vars)
	// A second expansion of text a masked value went into reads pieces of the
	// value as names: recording them would print them. A name the display
	// reads too is no such piece.
	var display string
	var safe []vars.Ref
	if shown != nil {
		display, _ = rubyString(shown)
		display, safe = vars.Expand(display, lvl.vars.Shown())
	}
	masked := false
	for _, r := range refs {
		if !r.Set {
			if shown != nil && !slices.Contains(safe, r) {
				continue
			}
			if p.undetermined(lvl, r.Name) {
				if l.undecided == "" {
					l.undecided = r.Name
				}
			} else {
				p.noteUnset(r.Name)
			}
		}
		l.refs = append(l.refs, r)
		if v, ok := lvl.vars.Get(r.Name); ok && v.Masked {
			masked = true
		}
	}
	if masked && shown == nil {
		display, _ = vars.Expand(s, lvl.vars.Shown())
	}
	if masked || shown != nil {
		shown = tree.NewStr(display, tree.Meta{Span: n.Span(), Deriv: n.Derivation()})
	}
	if e == s {
		return n, shown
	}
	// shortcut: the expanded location keeps the written value's derivation
	// (prov has no variable-expansion op); it reaches only include metadata.
	text := tree.TextOf(n, false)
	if text.IsBinary() && !p.aborted {
		for _, r := range refs {
			v, _ := lvl.vars.Get(r.Name)
			if joinRaises(text, v) {
				p.crash(diag.YAMLBinaryJoin, l, lvl, "Encoding::CompatibilityError", "an include location joins a non-ASCII !!binary string and the non-ASCII value of a variable")
				break
			}
		}
	}
	return text.WithText(e).Str(tree.Meta{Span: n.Span(), Deriv: n.Derivation()}), shown
}

// joinRaises reports that Ruby raises on a String that holds text and the value
// of v: one is a non-ASCII !!binary string, the other non-ASCII text.
func joinRaises(text tree.RubyString, v vars.Variable) bool {
	_, ok := tree.Join([]tree.RubyString{text, tree.Text(v.Value)}, "")
	return v.Need == "" && !ok
}

// existsRaises reports that GitLab raises on the clause that ended d, the
// decision of the composed include:rules list: an `exists` one of whose paths
// is a non-ASCII !!binary string naming a variable with a non-ASCII value.
// GitLab expands them all before it compares one.
// shortcut: three crashes stay not checked. The same in a `regexp`: the entry
// stage does not say whether Ruby compiles a !!binary one. A value that is not
// ASCII only through a variable it names: one the context does not know could
// close a circular reference, on which GitLab expands nothing. And the
// comparison of a !!binary `**/*.<ext>` or `<dir>/` with a non-ASCII path:
// which of the paths come before that one is for internal/rules to say.
func existsRaises(list *tree.Node, d prov.Decision, c vars.Collection) bool {
	if len(d.Clauses) == 0 || d.Clauses[len(d.Clauses)-1].Kind != prov.ClauseExists {
		return false
	}
	clause, _ := list.ItemSlice()[d.Clauses[len(d.Clauses)-1].Rule].Get("exists")
	if project, ok := clause.Get("project"); ok && project.Kind() != tree.KindNull {
		return false // it is looked up first
	}
	paths, _ := clause.Get("paths")
	return slices.ContainsFunc(arrayWrap(paths), func(n *tree.Node) bool {
		text := tree.TextOf(n, false)
		_, refs := vars.ExpandExisting(text.String(), nil)
		return slices.ContainsFunc(refs, func(r vars.Ref) bool {
			v, _ := c.Get(r.Name)
			return joinRaises(text, v)
		})
	})
}

// undetermined reports whether GitLab would set name, which the context does
// not determine, in the context of lvl. A template or remote file's context
// has no variables at all, so none of them is unknown there.
func (p *processor) undetermined(lvl *level, name string) bool {
	if lvl.noProject && lvl.vars == nil {
		return false
	}
	_, state := p.opts.Facts.Variable(name).Get()
	return state == evalctx.Unknown
}

// noteUnset records a variable read but not set, once.
func (p *processor) noteUnset(name string) {
	if !p.opts.Facts.NullForCertain(name) && !slices.Contains(p.unset, name) {
		p.unset = append(p.unset, name)
	}
}

// filter is the Filter: each location's include:rules, validated as
// External::Rules does (Entry::Include::Rules) and evaluated in the level's
// context; a dropped location becomes a skipped edge. A rules error is
// GitLab's "include:<first error>"; a rule the tool cannot evaluate leaves
// the location neither kept nor dropped (TOOL001).
func (p *processor) filter(locs []*location, lvl *level) []*location {
	out := locs[:0:0]
	for _, l := range locs {
		r := l.get("rules")
		if r == nil {
			out = append(out, l)
			continue
		}
		res := entry.Run(keyword.IncludeRules, r, entry.Options{Profile: p.opts.Profile, Path: l.path.Key("rules")})
		if res.Crash != nil {
			p.aborted = true
			p.add(res.Crash.WithStage(prov.StageIncluded).WithRelated(chainRelated(lvl.chain)...))
			return nil
		}
		if len(res.Errors) > 0 {
			d := res.Errors[0]
			p.add(d.WithStage(prov.StageIncluded).WithGitLab("include:" + d.GitLab).
				WithMessage("include:" + d.GitLab).WithRelated(chainRelated(lvl.chain)...))
		}
		for _, d := range res.Tools {
			p.add(d.WithStage(prov.StageIncluded))
		}
		if len(res.Errors) > 0 || len(res.Tools) > 0 {
			continue
		}
		if slices.ContainsFunc(res.Value().ItemSlice(), rules.NullRule) {
			p.crash(diag.INCNullRule, l, lvl, "NoMethodError", "a null rule in the `rules` of an include")
			return nil
		}
		rctx := rules.Context{Facts: *p.opts.Facts, Variables: lvl.vars, Unset: p.noteUnset}
		rctx.Undetermined = func(name string) bool { return p.undetermined(lvl, name) }
		switch {
		case lvl.project != "":
			rctx.Files = func() ([]string, error) { return p.treeFiles(lvl) }
		case !lvl.noProject && p.opts.Facts.ExistingFiles != nil:
			rctx.Files = func() ([]string, error) { return slices.Sorted(slices.Values(p.opts.Facts.ExistingFiles)), nil }
		case !lvl.noProject:
			rctx.Files = p.listFiles
		}
		// CI Lint evaluates compare_to too, at the commit it reads.
		decided := rules.Include(l.path, res.Value(), rctx)
		var u *rules.UnsupportedError
		var undecided *rules.UndecidedError
		var invalid *rules.ParseError
		switch {
		case errors.As(decided.Err, &undecided):
			p.undecided(l, lvl, undecided.Fact, undecided.Need, spanPtr(undecided.At.Span()))
			continue
		case errors.As(decided.Err, &invalid):
			// External::Rules#evaluate: InvalidIncludeRulesError.
			p.add(diag.New(diag.INCRulesParse, l.path.Key("rules"), spanPtr(invalid.At.Span())).
				WithStage(prov.StageIncluded).WithGitLab("include:" + invalid.Message).
				WithMessage("include:" + invalid.Message).WithRelated(chainRelated(lvl.chain)...))
			continue
		case errors.As(decided.Err, &u) && existsRaises(res.Value(), decided.Decision, lvl.vars):
			p.crash(diag.YAMLBinaryJoin, l, lvl, "Encoding::CompatibilityError", "a path of include:rules:exists joins a non-ASCII !!binary string and the non-ASCII value of a variable")
			return nil
		case errors.As(decided.Err, &u):
			d := diag.Unsupported(u.Feature, prov.StageIncluded, l.path, spanPtr(u.At.Span())).
				WithMessage(u.What + " is not evaluated: the include is neither kept nor dropped")
			p.add(d)
			continue
		case decided.Decision.Outcome == prov.OutcomeIncluded:
			out = append(out, l)
		default:
			idx, _ := decided.Decision.MatchedRule()
			p.leftEdge(l, idx, lvl, EdgeSkipped)
		}
	}
	if len(out) == 0 && len(locs) > 0 {
		p.filtered = true
	}
	return out
}

// undecided reports an include left neither kept nor dropped because the
// context does not give fact: a diagnostic and an unsupported edge.
func (p *processor) undecided(l *location, lvl *level, fact, need string, span *prov.Span) {
	p.missingFact(l.path, span, lvl, fact, need, "this include reads: it is neither kept nor dropped")
	p.leftEdge(l, -1, lvl, EdgeUnsupported)
}

// missingFact reports what reads a fact the context does not give.
func (p *processor) missingFact(path prov.Path, span *prov.Span, lvl *level, fact, need, reader string) {
	if need == "" {
		_, need = p.opts.Facts.Derived(fact)
	}
	lack, give := evalctx.Missing(fact, need)
	p.add(diag.New(diag.RULMissingFact, path, span).WithStage(prov.StageIncluded).WithRelated(chainRelated(lvl.chain)...).
		WithMessagef("%s, which %s; %s", lack, reader, give))
}

// listFiles lists the repository's files, sorted, for rules:exists.
func (p *processor) listFiles() ([]string, error) {
	lister, ok := p.opts.Resolver.(source.Lister)
	if !ok {
		return nil, errors.New("this source cannot list its files")
	}
	files, err := lister.ListLocal(p.ctx)
	if err != nil {
		return nil, err
	}
	files = slices.Clone(files)
	slices.Sort(files)
	return files, nil
}

// leftEdge records a location include:rules dropped (EdgeSkipped: rules[idx]
// decided, or no rule matched, idx -1) or could not decide (EdgeUnsupported).
func (p *processor) leftEdge(l *location, idx int, lvl *level, status EdgeStatus) {
	ruby34 := p.opts.Profile.RubyAtLeast("3.4")
	kind := source.KindLocal
	for _, sk := range fileSubkeys {
		if matching(l, sk.kind, ruby34) {
			kind = sk.kind
			break
		}
	}
	e := Edge{Parent: lvl.doc, Entry: l.span, Path: l.path, Index: -1, Kind: kind,
		Location: vars.Mask(fileLocation(l.view(), kind, ruby34), lvl.vars), real: fileLocation(l, kind, ruby34),
		Variables: l.refs, Status: status}
	if l.undecided != "" { // its expansion holds a guess: show it as written
		e.Location = l.written(kind, lvl)
	}
	if idx >= 0 {
		e.Rule = fmt.Sprintf("rules[%d]", idx)
	}
	p.graph.Edges = append(p.graph.Edges, e)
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
		case l.undecided != "": // dropped by expandVariables, not expanded
			out = append(out, l)
		case truthy(l.get("project")):
			for _, f := range arrayWrap(l.get("file")) {
				out = append(out, l.with("file", f, nil))
			}
		case truthy(l.get("local")):
			s, ok := rubyString(l.get("local"))
			if !ok || !strings.Contains(s, "*") {
				out = append(out, l)
				continue
			}
			if tree.TextOf(l.get("local"), false).IsBinary() {
				p.unsupported("include.local.wildcard", l, "a wildcard in a non-ASCII !!binary string is not expanded")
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
	var files []string
	var err error
	if lvl.project != "" {
		// Another project's files: its locked tree at the context's SHA.
		files, err = p.treeFiles(lvl)
		var le *lock.Error
		if errors.As(err, &le) {
			p.add(p.lockDiag(err, l, lvl, removeLeadingSlashes(l.view().get("local"), p.opts.Profile.RubyAtLeast("3.4"))))
			return nil
		}
	} else {
		lister, ok := p.opts.Resolver.(source.Lister)
		if !ok {
			p.unsupported("include.local.wildcard", l, "this source cannot list its files, so wildcards in local include paths are not expanded")
			return nil
		}
		files, err = lister.ListLocal(p.ctx)
	}
	if err == nil {
		files, err = matchWildcard(pattern, files)
	}
	if err != nil {
		msg := "the wildcard could not be expanded"
		if len(l.maskedVars(lvl.vars)) == 0 {
			msg += ": " + err.Error()
		}
		p.unsupported("include.local.wildcard", l, msg)
		return nil
	}
	orig := l.get("local")
	// A pattern built from a masked variable shows as the pattern's display:
	// a matched path cannot be displayed without the value.
	var shown *tree.Node
	if len(l.maskedVars(lvl.vars)) > 0 {
		shown = l.view().get("local")
	}
	var out []*location
	for _, f := range files {
		if lvl.hasParent && lvl.parent == f {
			continue
		}
		out = append(out, l.with("local", tree.NewStr(f, tree.Meta{Span: orig.Span(), Deriv: orig.Derivation()}), shown))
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

// expandVariables is the VariablesExpander over hash locations
// (transform_values): top-level String values and the Strings of top-level
// Arrays are expanded; Hashes (inputs) and the Hashes of Arrays (rules) are
// not.
func (p *processor) expandVariables(locs []*location, lvl *level) []*location {
	out := locs[:0:0]
	for _, l := range locs {
		l.orig = l.params
		params := make([]param, len(l.params))
		for i, pr := range l.params {
			switch {
			case isRubyString(pr.value):
				pr.value, pr.shown = p.expandString(l, pr.value, pr.shown, lvl)
			case pr.value.Kind() == tree.KindSeq:
				// A sequence is never displayed in place of another (with sets
				// only Strings), so its items start as their own display.
				items := pr.value.ItemSlice()
				shown := make([]*tree.Node, len(items))
				changed, masked := false, false
				for j, it := range items {
					shown[j] = it
					if isRubyString(it) {
						e, d := p.expandString(l, it, nil, lvl)
						if e != it {
							items[j], changed = e, true
						}
						if d != nil {
							shown[j], masked = d, true
						}
					}
				}
				meta := tree.Meta{Span: pr.value.Span(), Deriv: pr.value.Derivation()}
				if masked {
					pr.shown = tree.NewSeq(shown, meta)
				}
				if changed {
					pr.value = tree.NewSeq(items, meta)
				}
			}
			params[i] = pr
		}
		l.params = params
		if l.undecided != "" {
			p.undecided(l, lvl, l.undecided, "", spanPtr(l.span))
			continue
		}
		out = append(out, l)
	}
	return out
}

func isRubyString(n *tree.Node) bool { _, ok := rubyString(n); return ok }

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

// rubyBlankString is String#blank? (fast_blank's, as GitLab loads it).
func rubyBlankString(s string) bool { return rstr.Blank(s) }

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
			f.location = fileLocation(l, f.kind, ruby34)
			f.shown = vars.Mask(fileLocation(l.view(), f.kind, ruby34), lvl.vars)
			files = append(files, f)
		case 0:
			if !utf8.ValidString(l.json(ruby34)) {
				p.crash(diag.YAMLBinaryJoin, l, lvl, "JSON::GeneratorError", "the error about an include entry with no location shows it as JSON, and it holds a !!binary string that is not valid UTF-8")
				return nil
			}
			loc := vars.Mask(l.view().json(ruby34), lvl.vars)
			p.add(p.entryDiag(diag.INCNoSubkey, l, lvl).
				// GitLab escapes first, then masks: a masked value with one of these
				// characters would show. The tool does not print it.
				WithGitLabf("`%s` does not have a valid subkey for %s. Valid subkeys are: %s", escapeHTML.Replace(loc), includeType, validSubkeys).
				WithMessagef("include entry %s names no location: use one of %s", loc, validSubkeys))
		default:
			p.add(p.entryDiag(diag.INCManySubkeys, l, lvl).
				WithGitLabf("Each include must use only one of: %s", validSubkeys).
				WithMessagef("include entry %s names several locations: use one of %s", vars.Mask(l.view().json(ruby34), lvl.vars), validSubkeys))
		}
	}
	return files
}

// fileLocation is the location of a file of class kind as GitLab names it
// (local: leading slashes removed), for metadata and messages.
func fileLocation(l *location, kind source.Kind, ruby34 bool) string {
	switch kind {
	case source.KindLocal:
		return removeLeadingSlashes(l.get("local"), ruby34)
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
