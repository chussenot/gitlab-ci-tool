// Upstream: lib/gitlab/ci/build/rules/rule/clause/if.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/changes.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/exists.rb
// Upstream: lib/gitlab/ci/build/rules/rule/clause/regexp_matcher.rb

package rules

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/expr"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/fnmatch"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/onigmo"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

const (
	// maxComparisons is CHANGES_MAX_PATTERN_COMPARISONS and the exists clause's
	// MAX_PATTERN_COMPARISONS: past it, the clause holds without comparing.
	maxComparisons = 50_000
	overLimit      = "more than 50000 comparisons: GitLab does not compare, and the clause holds"
	// maxRegexp is REGEXP_MAX_LENGTH.
	maxRegexp = 255
)

// trace is one clause under way.
type trace struct {
	prov.ClauseTrace
	e *evaluation
}

// read records a variable or a context field read, once.
func (t *trace) read(r prov.VarRead) {
	if !hasRead(t.Vars, r.Name) {
		t.Vars = append(t.Vars, r)
	}
}

// variable is variables_hash[name], reporting unset variables.
func (e *evaluation) variable(name string) prov.VarRead {
	r := e.ctx.Variables.Read(name)
	if r.State == prov.VarUndefined {
		if e.ctx.Undetermined != nil && e.ctx.Undetermined(name) {
			r.State = prov.VarUnknown
		} else if e.ctx.Unset != nil {
			e.ctx.Unset(name)
		}
	}
	return r
}

// unknown is the *UndecidedError of a variable read as unknown.
func (e *evaluation) unknown(name string, at *tree.Node) error {
	err := &UndecidedError{Fact: name, At: at}
	if v, ok := e.ctx.Variables.Get(name); ok && v.Need != "variables" {
		err.Need = v.Need
	}
	return err
}

// expression is Statement#truthful?, for `if` and only:variables.
func (t *trace) expression(v *tree.Node) (bool, error) {
	if err := t.e.binary(v, "expr"); err != nil {
		return false, err
	}
	tr, err := expr.Truthful(textOf(v), expr.Env{Variables: t.e.variable})
	for _, r := range tr.Vars {
		t.read(r)
	}
	t.Comparisons = append(t.Comparisons, tr.Comparisons...)
	var u *expr.UnsupportedError
	if errors.As(err, &u) {
		return false, &UnsupportedError{Feature: t.e.feature("expr"), What: fmt.Sprintf("the expression construct %s (offset %d)", u.Construct, u.Offset), At: v}
	}
	if tr.Result == prov.ResultUndecided {
		return false, t.e.unknown(tr.Vars[len(tr.Vars)-1].Name, v)
	}
	t.Reason = tr.Reason
	return tr.Result == prov.ResultTrue, nil
}

// patterns is the source text of a changes or exists clause.
func patterns(v *tree.Node) string {
	if r := get(v, "regexp"); r != nil {
		return "regexp: " + textOf(r)
	}
	return strings.Join(stringsOf(get(v, "paths")), ", ")
}

// expand is expand_value_nested: ExpandVariables.expand_existing over
// variables_hash_expanded, the sorted collection with the references of each
// value expanded (the raw one when a reference is circular). It also returns
// the display of the result, with the masked values in their MaskSecret form.
func (t *trace) expand(s string, at *tree.Node) (out, shown string, err error) {
	_, refs := vars.ExpandExisting(s, nil)
	for _, r := range refs {
		if err := t.reach(r.Name, at, map[string]bool{}); err != nil {
			return "", "", err
		}
	}
	e := t.e
	if e.expanded == nil && len(refs) > 0 {
		// The variables that are not known were not reached.
		e.expanded, _ = e.ctx.Variables.SortAndExpand()
	}
	out, _ = vars.ExpandExisting(s, e.expanded)
	for _, r := range refs {
		read := e.ctx.Variables.Read(r.Name)
		if v, ok := e.expanded.Get(r.Name); ok {
			read.Value = v.Value
		}
		t.read(read)
	}
	shown, _ = vars.ExpandExisting(s, e.expanded.Shown())
	return out, vars.Mask(shown, e.ctx.Variables), nil
}

// reach reports the first variable that is not known among name and those its
// value refers to.
// shortcut: a value that is not known and not reached (a project description
// holding "$X") could close a circular reference, on which GitLab expands nothing at
// all; to be reported once the context can say which of them hold no reference.
func (t *trace) reach(name string, at *tree.Node, seen map[string]bool) error {
	if seen[name] {
		return nil
	}
	seen[name] = true
	r := t.e.variable(name)
	if r.State == prov.VarUnknown {
		t.read(r)
		return t.e.unknown(name, at)
	}
	v, _ := t.e.ctx.Variables.Get(name)
	for _, ref := range v.References() {
		if err := t.reach(ref, at, seen); err != nil {
			return err
		}
	}
	return nil
}

// changes is Clause::Changes.
func (t *trace) changes(v *tree.Node) (bool, error) {
	// find_compare_to_sha comes before the paths are looked at.
	facts := t.e.ctx.Facts
	changed, state := facts.ChangedPaths.Get()
	fact, diff := "changed_paths", "the diff"
	if to, ok := v.Get("compare_to"); ok {
		ref, shown, err := t.compareTo(to, v)
		if err != nil {
			return false, err
		}
		changed, state = facts.Diff(ref).Get()
		fact, diff = "diffs["+quoted(shown)+"]", "the diff against "+quoted(shown)
		if state == evalctx.Absent {
			return false, &ParseError{Message: "rules:changes:compare_to is not a valid ref", At: v}
		}
	}
	switch {
	case state == evalctx.Unknown:
		return false, &UndecidedError{Fact: fact, At: v}
	case state == evalctx.Absent:
		t.Reason = "GitLab has no diff for this pipeline: the clause holds"
		return true, nil
	case len(changed) == 0:
		t.Reason = diff + " is empty"
		return false, nil
	}
	if r, ok := v.Get("regexp"); ok {
		return t.regexp(r, "rules:changes", changed, v)
	}
	if err := t.e.binary(get(v, "paths"), "rules.changes"); err != nil {
		return false, err
	}
	globs, shown, err := t.globs(get(v, "paths"), v)
	if err != nil {
		return false, err
	}
	globs = uniq(globs)
	switch {
	case len(globs) == 0:
		t.Reason = "the clause has no pattern"
		return false, nil
	case len(changed)*len(globs) > maxComparisons:
		t.Reason = overLimit
		return true, nil
	}
	if err := t.glob(changed, globs, shown, v); err != nil {
		return false, err
	}
	if len(t.Files) == 0 {
		t.Reason = fmt.Sprintf("no path of %s matches (%d changed)", diff, len(changed))
	}
	return len(t.Files) > 0, nil
}

// compareTo is the ref compare_to names, expanded, and its display. A null one
// is the default branch: Repository#commit takes root_ref for a nil ref.
func (t *trace) compareTo(to, at *tree.Node) (ref, shown string, err error) {
	if to.Kind() == tree.KindNull {
		const field = "project.default_branch"
		branch, state := t.e.ctx.Facts.DefaultBranch.Get()
		t.fact(field, branch, state)
		if state != evalctx.Given {
			return "", "", &UndecidedError{Fact: field, At: at}
		}
		return branch, branch, nil
	}
	if err := t.e.binary(to, "rules.changes"); err != nil {
		return "", "", err
	}
	return t.expand(textOf(to), at)
}

// globs are the patterns of a clause, expanded, and the display of each.
func (t *trace) globs(paths, at *tree.Node) (globs []string, shown map[string]string, err error) {
	shown = map[string]string{}
	for _, g := range stringsOf(paths) {
		out, display, err := t.expand(g, at)
		if err != nil {
			return nil, nil, err
		}
		globs = append(globs, out)
		shown[out] = display
	}
	return globs, shown, nil
}

// glob adds the paths a glob matches to the clause's files, trying every glob
// on a path before the next path, as the two `any?` of the changes clauses do.
// They stop at the first match, so an error after it is not one of GitLab's.
func (t *trace) glob(paths, globs []string, shown map[string]string, at *tree.Node) error {
	for _, p := range paths {
		for _, g := range globs {
			ok, err := t.fnmatch(g, shown[g], p, at)
			if err != nil && len(t.Files) == 0 {
				return err
			}
			if ok {
				t.Files = append(t.Files, p)
				break
			}
		}
	}
	return nil
}

// fnmatch is File.fnmatch?. Its message names the glob by shown; Mask covers a
// masked value written literally in the glob or the path.
func (t *trace) fnmatch(glob, shown, path string, at *tree.Node) (bool, error) {
	ok, err := fnmatch.Match(glob, path)
	if err != nil {
		v := t.e.ctx.Variables
		feature := "rules." + string(t.Kind)
		if t.Kind == prov.ClauseOnly || t.Kind == prov.ClauseExcept {
			feature = "only-except"
		}
		return false, &UnsupportedError{Feature: t.e.feature(feature), What: fmt.Sprintf("File.fnmatch?(%q, %q): %v", vars.Mask(shown, v), vars.Mask(path, v), err), At: at}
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

// regexp is RegexpMatcher: the paths the Ruby regular expression r matches.
func (t *trace) regexp(r *tree.Node, scope string, paths []string, at *tree.Node) (bool, error) {
	const feature = "rules.regexp"
	if r.Kind() == tree.KindNull {
		return false, &UnsupportedError{Feature: feature, What: "a null " + scope + ":regexp (GitLab raises NoMethodError)", At: at}
	}
	if err := t.e.binary(r, feature); err != nil {
		return false, err
	}
	pattern, shown, err := t.expand(textOf(r), at)
	if err != nil {
		return false, err
	}
	if utf8.RuneCountInString(pattern) > maxRegexp {
		return false, &ParseError{Message: fmt.Sprintf("%s:regexp is too long (maximum is %d characters after variable expansion)", scope, maxRegexp), At: at}
	}
	if len(paths) > maxComparisons {
		t.Reason = overLimit
		return true, nil
	}
	re, err := onigmo.Compile(pattern)
	if err != nil {
		construct := err.Error()
		var invalid *onigmo.InvalidError
		switch {
		case shown != pattern: // it could quote a part of a masked value
			construct = "a construct outside the subset, in a pattern holding a masked value,"
		case errors.As(err, &invalid):
			return false, &ParseError{Message: scope + ":regexp is invalid: " + invalid.Message, At: at}
		}
		return false, &UnsupportedError{Feature: feature, What: scope + ":regexp with " + construct, At: at}
	}
	if _, since := at.Get("compare_to"); since && slices.ContainsFunc(paths, notASCII) {
		// modified_paths_since: DiffStatsCollection#paths are the bytes Gitaly
		// sends, where changed_paths and ls_files make them UTF-8.
		return false, &UnsupportedError{Feature: feature, What: scope + ":regexp with compare_to on a path that is not ASCII (GitLab matches its bytes)", At: at}
	}
	matched, ok := re.MatchAny(paths)
	if !ok {
		return false, &UnsupportedError{Feature: feature, What: scope + ":regexp on paths GitLab's time limit could stop it on, or that are not UTF-8 or end in a newline,", At: at}
	}
	for _, i := range matched {
		t.Files = append(t.Files, paths[i])
	}
	if len(matched) == 0 {
		t.Reason = fmt.Sprintf("no path matches (%d compared)", len(paths))
	}
	return len(matched) > 0, nil
}

func notASCII(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= utf8.RuneSelf })
}

// exists is Clause::Exists.
func (t *trace) exists(v *tree.Node) (bool, error) {
	r := get(v, "regexp")
	if r == nil && len(items(get(v, "paths"))) == 0 {
		t.Reason = "the clause has no pattern"
		return false, nil
	}
	if get(v, "project") != nil {
		return false, &UnsupportedError{Feature: t.e.feature("rules.exists"), What: "rules:exists:project (another project's tree)", At: v}
	}
	if r != nil {
		files, err := t.files(v)
		if err != nil {
			return false, err
		}
		return t.regexp(r, "rules:exists", files, v)
	}
	if err := t.e.binary(get(v, "paths"), "rules.exists"); err != nil {
		return false, err
	}
	globs, shown, err := t.globs(get(v, "paths"), v)
	if err != nil {
		return false, err
	}
	files, err := t.files(v)
	if err != nil {
		return false, err
	}
	if !slices.ContainsFunc(globs, func(g string) bool { return strings.Contains(g, "/") || strings.Contains(g, "**") }) {
		// top_level_worktree_paths: the blobs of the root tree.
		files = slices.DeleteFunc(slices.Clone(files), func(p string) bool { return strings.Contains(p, "/") })
	}
	var pattern []string
	for _, g := range globs {
		switch {
		case exactGlob(g):
			for _, p := range files {
				if p == g || strings.HasSuffix(g, "/") && strings.HasPrefix(p, g) {
					t.Files = append(t.Files, p)
				}
			}
		case extensionGlob(g):
			ext := strings.TrimPrefix(g, "**/*")
			for _, p := range files {
				if strings.HasSuffix(p, ext) {
					t.Files = append(t.Files, p)
				}
			}
		default:
			pattern = append(pattern, g)
		}
	}
	if len(files)*len(pattern) > maxComparisons {
		if len(t.Files) == 0 {
			t.Reason = overLimit
			return true, nil
		}
		pattern = nil // GitLab did not get to them
	}
	for _, g := range pattern { // a glob on every path, then the next
		if err := t.glob(files, []string{g}, shown, v); err != nil {
			return false, err
		}
	}
	slices.Sort(t.Files)
	t.Files = slices.Compact(t.Files)
	if len(t.Files) == 0 {
		t.Reason = fmt.Sprintf("no file of the repository matches (%d compared)", len(files))
	}
	return len(t.Files) > 0, nil
}

// files are the repository's, none without a project.
func (t *trace) files(at *tree.Node) ([]string, error) {
	if t.e.ctx.Files == nil {
		return nil, nil
	}
	files, err := t.e.ctx.Files()
	if err != nil {
		return nil, &UnsupportedError{Feature: t.e.feature("rules.exists"), What: "rules:exists: the repository's files could not be listed: " + err.Error(), At: at}
	}
	return files, nil
}

// exactGlob is exact_glob?: no fnmatch metacharacter.
func exactGlob(g string) bool { return !strings.ContainsAny(g, "*?[{") }

// extensionGlob is extension_glob?: `**/*.ext` or `.ext`.
func extensionGlob(g string) bool {
	w := strings.TrimPrefix(g, "**/*")
	return strings.HasPrefix(w, ".") && !strings.Contains(w, "/") && exactGlob(w)
}
