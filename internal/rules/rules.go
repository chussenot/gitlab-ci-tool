// Upstream: lib/gitlab/ci/config/external/rules.rb
// Upstream: lib/gitlab/ci/build/rules/rule.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/if.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/changes.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/exists.rb

// Package rules evaluates `include:rules` as External::Rules does: the first
// rule whose clauses (`if`, `changes`, `exists`) all hold decides, through its
// `when`, whether an include is kept. It takes the rules as composed by the
// entry Entry::Include::Rules (internal/entry/keyword), already validated.
//
// A clause that reads a fact the context does not give is an *UndecidedError,
// and a compare_to that names no commit GitLab's *ParseError. What it does not
// reproduce is an *UnsupportedError, never a guess: an expression construct
// internal/expr does not port,
// `regexp:` (Onigmo patterns), `exists:project`, a glob that reads a variable
// whose value refers to other variables (GitLab sorts and expands those
// first), a repository it cannot list, and a NUL byte or invalid UTF-8 in a
// glob or a path.
//
// It is layer L1.
package rules

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/expr"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/fnmatch"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// maxComparisons is CHANGES_MAX_PATTERN_COMPARISONS and the exists clause's
// MAX_PATTERN_COMPARISONS: past it, the clause holds without comparing.
const maxComparisons = 50_000

// Context is what include rules read: External::Context's variables, project
// files and its pipeline's changed paths.
type Context struct {
	// Variables are the raw variables (variables_hash).
	Variables vars.Collection
	// Files lists the files of the context's project at its SHA
	// (ls_files); nil when the context has no project.
	Files func() ([]string, error)
	// ChangedPaths are the pipeline's changed paths; Absent when GitLab has
	// no diff information. The zero value is Unknown.
	ChangedPaths evalctx.Fact[[]string]
	// Diff is the changes against a compare_to ref, Absent when the ref does
	// not resolve; nil when compare_to is not evaluated.
	Diff func(ref string) evalctx.Fact[[]string]
	// Undetermined, when set, reports a variable not in Variables whose value
	// is unknown rather than null.
	Undetermined func(name string) bool
	// Unset, when set, is called for each variable read but not set.
	Unset func(name string)
}

// UnsupportedError is a clause the tool does not evaluate.
type UnsupportedError struct {
	// Feature is the feature id of the TOOL diagnostic.
	Feature string
	// What names the construct.
	What string
	// At is the value the construct was met in.
	At *tree.Node
}

func (e *UnsupportedError) Error() string { return e.What + " is not evaluated" }

// UndecidedError is a clause reading a fact the context does not give: the
// decision is neither a match nor a miss.
type UndecidedError struct {
	// Fact names it: a variable, changed_paths or diffs["ref"].
	Fact string
	At   *tree.Node
}

func (e *UndecidedError) Error() string { return e.Fact + " is not given" }

// ParseError is Clause::ParseError: GitLab's error for the rule.
type ParseError struct {
	Message string
	At      *tree.Node
}

func (e *ParseError) Error() string { return e.Message }

// Match is External::Rules#evaluate on the composed rules: the index of the
// first rule whose clauses all hold and that rule's `when` ("" when it has
// none), or -1 when no rule matches. The rules are the entry's value, so
// changes and exists are already maps with paths.
func Match(rules []*tree.Node, ctx Context) (int, string, error) {
	for i, r := range rules {
		ok, err := matches(r, ctx)
		if err != nil {
			return 0, "", err
		}
		if ok {
			var when string
			if w := get(r, "when"); w != nil {
				when, _ = w.Text()
			}
			return i, when, nil
		}
	}
	return -1, "", nil
}

// Pass is Rules::Result#pass? for Match's answer.
func Pass(index int, when string) bool { return index >= 0 && when != "never" }

// matches is Rule#matches?: every clause holds, in the rule's key order.
func matches(rule *tree.Node, ctx Context) (bool, error) {
	if rule.Kind() != tree.KindMap {
		return false, nil
	}
	for k, v := range rule.Map().All() {
		var ok bool
		var err error
		switch tree.KeyString(k) {
		case "if":
			ok, err = ifClause(v, ctx)
		case "changes":
			ok, err = changesClause(v, ctx)
		case "exists":
			ok, err = existsClause(v, ctx)
		default: // when: an attribute
			continue
		}
		if err != nil || !ok {
			return false, err
		}
	}
	return true, nil
}

// read is variables_hash for an expression, reporting unset variables.
func (ctx Context) read(name string) prov.VarRead {
	if v, ok := ctx.Variables.Lookup(name); ok {
		return prov.VarRead{Value: v, State: prov.VarDefined}
	}
	if ctx.Undetermined != nil && ctx.Undetermined(name) {
		return prov.VarRead{State: prov.VarUnknown}
	}
	if ctx.Unset != nil {
		ctx.Unset(name)
	}
	return prov.VarRead{State: prov.VarUndefined}
}

// ifClause is Clause::If.
func ifClause(v *tree.Node, ctx Context) (bool, error) {
	if err := binary(v); err != nil {
		return false, err
	}
	src, _ := v.Text()
	t, err := expr.Truthful(src, expr.Env{Variables: ctx.read})
	var u *expr.UnsupportedError
	if errors.As(err, &u) {
		return false, &UnsupportedError{Feature: "include.rules", What: fmt.Sprintf("the expression construct %s (offset %d)", u.Construct, u.Offset), At: v}
	}
	if t.Result == prov.ResultUndecided {
		return false, &UndecidedError{Fact: t.Vars[len(t.Vars)-1].Name, At: v}
	}
	return t.Result == prov.ResultTrue, nil
}

// binary is an *UnsupportedError for a value that is, or holds, a non-ASCII
// !!binary String: GitLab compares it with UTF-8 text, never equal to it, and
// raises on some of the comparisons.
func binary(v *tree.Node) error {
	items := []*tree.Node{v}
	if v != nil && v.Kind() == tree.KindSeq {
		items = v.ItemSlice()
	}
	for _, it := range items {
		if tree.TextOf(it, false).IsBinary() {
			return &UnsupportedError{Feature: "include.rules", What: "a clause holding a non-ASCII !!binary string", At: it}
		}
	}
	return nil
}

// stringsOf returns the String items of an Array (Kernel#Array of a String is
// itself).
func stringsOf(n *tree.Node) []string {
	if n == nil {
		return nil
	}
	var out []string
	items := []*tree.Node{n}
	if n.Kind() == tree.KindSeq {
		items = n.ItemSlice()
	}
	for _, it := range items {
		if s, ok := it.Text(); ok && it.Kind() != tree.KindNull {
			out = append(out, s)
		}
	}
	return out
}

func get(n *tree.Node, key string) *tree.Node {
	v, ok := n.Get(key)
	if !ok || v.Kind() == tree.KindNull {
		return nil
	}
	return v
}

// expandGlob is expand_value_nested: ExpandVariables.expand_existing over
// variables_hash_expanded. Without a variable whose value refers to others,
// the sorted and expanded collection holds the raw values.
// It also returns the display of the result, expanded with the masked values
// in their MaskSecret form.
func (ctx Context) expandGlob(glob string, at *tree.Node) (out, shown string, err error) {
	out, refs := vars.ExpandExisting(glob, ctx.Variables)
	shown, _ = vars.ExpandExisting(glob, ctx.Variables.Shown())
	for _, r := range refs {
		if !r.Set {
			if ctx.Undetermined != nil && ctx.Undetermined(r.Name) {
				return "", "", &UndecidedError{Fact: r.Name, At: at}
			}
			if ctx.Unset != nil {
				ctx.Unset(r.Name)
			}
			continue
		}
		v, _ := ctx.Variables.Get(r.Name)
		if _, nested := vars.ExpandExisting(v.Value, nil); len(nested) > 0 {
			return "", "", &UnsupportedError{Feature: "include.rules", What: "a glob reading $" + r.Name + ", whose value refers to other variables", At: at}
		}
	}
	return out, shown, nil
}

// changesClause is Clause::Changes.
func changesClause(v *tree.Node, ctx Context) (bool, error) {
	// find_compare_to_sha comes before the paths are looked at.
	changed, state := ctx.ChangedPaths.Get()
	fact := "changed_paths"
	if to := get(v, "compare_to"); to != nil {
		if ctx.Diff == nil {
			return false, &UnsupportedError{Feature: "rules.changes", What: "rules:changes:compare_to", At: v}
		}
		if err := binary(to); err != nil {
			return false, err
		}
		src, _ := to.Text()
		ref, shown, err := ctx.expandGlob(src, v)
		if err != nil {
			return false, err
		}
		changed, state = ctx.Diff(ref).Get()
		fact = fmt.Sprintf("diffs[%q]", shown)
		if state == evalctx.Absent {
			return false, &ParseError{Message: "rules:changes:compare_to is not a valid ref", At: v}
		}
	}
	switch {
	case state == evalctx.Unknown:
		return false, &UndecidedError{Fact: fact, At: v}
	case state == evalctx.Absent:
		return true, nil
	case len(changed) == 0:
		return false, nil
	}
	if _, ok := v.Get("regexp"); ok {
		return false, &UnsupportedError{Feature: "rules.changes", What: "rules:changes:regexp", At: v}
	}
	if err := binary(get(v, "paths")); err != nil {
		return false, err
	}
	var globs []string
	shown := map[string]string{}
	for _, g := range uniq(stringsOf(get(v, "paths"))) {
		e, display, err := ctx.expandGlob(g, v)
		if err != nil {
			return false, err
		}
		globs = append(globs, e)
		shown[e] = display
	}
	globs = uniq(globs)
	if len(globs) == 0 {
		return false, nil
	}
	if len(changed)*len(globs) > maxComparisons {
		return true, nil
	}
	for _, p := range changed {
		for _, g := range globs {
			if ok, err := ctx.match(g, shown[g], p, v); ok || err != nil {
				return ok, err
			}
		}
	}
	return false, nil
}

// match is File.fnmatch?. Its message names the glob by shown; Mask covers a
// masked value written literally in the glob or the path.
func (ctx Context) match(glob, shown, path string, at *tree.Node) (bool, error) {
	ok, err := fnmatch.Match(glob, path)
	if err != nil {
		return false, &UnsupportedError{Feature: "include.rules", What: fmt.Sprintf("File.fnmatch?(%q, %q): %v", vars.Mask(shown, ctx.Variables), vars.Mask(path, ctx.Variables), err), At: at}
	}
	return ok, nil
}

func uniq(s []string) []string {
	var out []string
	for _, x := range s {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}

// existsClause is Clause::Exists.
func existsClause(v *tree.Node, ctx Context) (bool, error) {
	if _, ok := v.Get("regexp"); ok {
		return false, &UnsupportedError{Feature: "include.rules", What: "rules:exists:regexp", At: v}
	}
	if err := binary(get(v, "paths")); err != nil {
		return false, err
	}
	globs := stringsOf(get(v, "paths"))
	if len(globs) == 0 {
		return false, nil
	}
	if get(v, "project") != nil {
		return false, &UnsupportedError{Feature: "include.rules", What: "rules:exists:project (another project's tree)", At: v}
	}
	shown := map[string]string{}
	topLevelOnly := true
	for i, g := range globs {
		e, display, err := ctx.expandGlob(g, v)
		if err != nil {
			return false, err
		}
		globs[i] = e
		shown[e] = display
		topLevelOnly = topLevelOnly && !strings.Contains(e, "/") && !strings.Contains(e, "**")
	}
	var paths []string
	if ctx.Files != nil {
		all, err := ctx.Files()
		if err != nil {
			return false, &UnsupportedError{Feature: "include.rules", What: "rules:exists: the repository's files could not be listed: " + err.Error(), At: v}
		}
		for _, p := range all {
			// top_level_worktree_paths: the blobs of the root tree.
			if !topLevelOnly || !strings.Contains(p, "/") {
				paths = append(paths, p)
			}
		}
	}
	var pattern []string
	for _, g := range globs {
		switch {
		case exactGlob(g):
			for _, p := range paths {
				if p == g || strings.HasSuffix(g, "/") && strings.HasPrefix(p, g) {
					return true, nil
				}
			}
		case extensionGlob(g):
			ext := strings.TrimPrefix(g, "**/*")
			for _, p := range paths {
				if strings.HasSuffix(p, ext) {
					return true, nil
				}
			}
		default:
			pattern = append(pattern, g)
		}
	}
	if len(paths) == 0 || len(pattern) == 0 {
		return false, nil
	}
	if len(paths)*len(pattern) > maxComparisons {
		return true, nil
	}
	for _, g := range pattern {
		for _, p := range paths {
			if ok, err := ctx.match(g, shown[g], p, v); ok || err != nil {
				return ok, err
			}
		}
	}
	return false, nil
}

// exactGlob is exact_glob?: no fnmatch metacharacter.
func exactGlob(g string) bool { return !strings.ContainsAny(g, "*?[{") }

// extensionGlob is extension_glob?: `**/*.ext` or `.ext`.
func extensionGlob(g string) bool {
	w := strings.TrimPrefix(g, "**/*")
	return strings.HasPrefix(w, ".") && !strings.Contains(w, "/") && exactGlob(w)
}
