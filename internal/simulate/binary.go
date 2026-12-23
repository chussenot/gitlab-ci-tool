// Upstream: app/models/ci/job_definition.rb
// Upstream: lib/gitlab/ci/build/cache.rb
// Upstream: lib/gitlab/ci/pipeline/seed/build.rb
// Upstream: lib/gitlab/ci/pipeline/seed/build/cache.rb

package simulate

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// keywords are the build attributes and options that have not the name of
// their keyword.
var keywords = map[string]string{
	"tag_list": "tags", "execution_config": "run", "cross_dependencies": "needs", "bridge_needs": "needs",
	"resource_group_key": "resource_group", "job_timeout": "timeout",
}

// crashes is JobDefinition.generate_checksum on a job of the pipeline: GitLab
// writes its definition as JSON once no job has an error, and nothing rescues
// what a string that is not UTF-8 raises. The dry run of GitLab 19.7.0-ee
// answers HTTP 500 for each attribute read here, and accepts the others.
// shortcut: it accepts some invalid strings too (an overlong form, a surrogate,
// a code point above U+10FFFF), not simulated either; tell them apart once a
// saved pipeline, not only a dry run, shows what GitLab does with them.
// The dry run accepts any text in `name`, `stage` and `needs_attributes`, which
// GitLab saves in columns of their own: see notSaved.
// shortcut: with jobs in .pre and .post only, GitLab stops before it saves them;
// say so if a real configuration has such a name there.
func (s *simulation) crashes(j *job) bool {
	attrs := j.result.Attributes
	if j.failed() {
		attrs = j.build
	}
	crash := func(attribute string, pos prov.Span) bool {
		if name := keywords[attribute]; name != "" {
			attribute = name
		}
		s.tool("simulate", "the `"+attribute+"` of the job "+j.Name+" holds a string that is not valid UTF-8, on which GitLab can crash (HTTP 500) while it creates the job: the pipeline is not simulated",
			prov.KeyPath(j.Name, attribute), pos)
		return true
	}
	if s.filesCommits(j, get(attrs, "cache")) {
		return true
	}
	for k, v := range attrs.Map().All() {
		var at *tree.Node
		key := tree.KeyString(k)
		switch key {
		case "name", "stage", "needs_attributes":
			at := notUTF8(v)
			if at == nil {
				continue
			}
			path := prov.KeyPath(j.Name)
			switch key {
			case "name":
				s.notSaved("the name of the job "+j.Name, path, j.Pos)
			case "stage":
				s.notSaved("the stage name of the job "+j.Name, path.Key("stage"), at.Span())
			default: // Seed::Build#resource_attributes: a record for every need, dropped or not
				s.notSaved("the name of a job that the job "+j.Name+" needs", path.Key("needs"), at.Span())
			}
			return true
		case "only", "except", "rules", "job_variables", "root_variables_inheritance": // not attributes of the build
			continue
		case "options":
			for option, value := range v.Map().All() {
				if at := notUTF8(value); at != nil {
					return crash(tree.KeyString(option), at.Span())
				}
			}
		case "tag_list":
			for _, tag := range items(v) {
				if text, _ := vars.ExpandExisting(textOf(tag), j.vars); !utf8.ValidString(text) {
					at = tag
				}
			}
		case "cache":
			at = cacheNotUTF8(v)
		default:
			at = notUTF8(v)
		}
		if at != nil {
			return crash(key, at.Span())
		}
	}
	if v := binaryVariable(vars.Merge(j.yaml, j.result.Variables)); v != nil {
		return crash("variables", originPos(*v))
	}
	return false
}

// notSaved reports a text that GitLab saves in a column of its own. Its database
// (UTF8) refuses one that is not valid UTF-8, and Chain::Create does not rescue
// that. A dry run stops before it.
func (s *simulation) notSaved(what string, path prov.Path, pos prov.Span) {
	s.tool("simulate", what+" is not valid UTF-8: GitLab's dry run accepts it, but its database refuses it when the pipeline is saved: the pipeline is not simulated", path, pos)
}

// binaryVariable is the first variable whose name or value is not valid UTF-8.
func binaryVariable(variables []vars.Variable) *vars.Variable {
	i := slices.IndexFunc(variables, func(v vars.Variable) bool { return !utf8.ValidString(v.Key) || !utf8.ValidString(v.Value) })
	if i < 0 {
		return nil
	}
	return &variables[i]
}

func originPos(v vars.Variable) prov.Span {
	if v.Origin == nil {
		return prov.Span{}
	}
	pos, _ := v.Origin.Pos()
	return pos
}

// markBinary gives NeedBinary to the predefined variables that hold a !!binary
// text of the job: its name, its stage or its environment's URL.
func markBinary(j *job) {
	url := get(get(get(j.build, "options"), "environment"), "url")
	if !slices.ContainsFunc([]*tree.Node{get(j.build, "name"), get(j.build, "stage"), url}, func(n *tree.Node) bool { return tree.TextOf(n, false).IsBinary() }) {
		return
	}
	for i, v := range j.vars {
		own := strings.HasPrefix(v.Key, "CI_JOB_") || strings.HasPrefix(v.Key, "CI_ENVIRONMENT_")
		if own && v.Need == "" && tree.Text(v.Value).Len() != len(v.Value) {
			j.vars[i].Need = vars.NeedBinary
		}
	}
}

// caches are the caches of a job: `cache` is a Hash or an Array of them.
func caches(n *tree.Node) []*tree.Node {
	return slices.DeleteFunc(slices.Concat(items(n), []*tree.Node{n}), func(c *tree.Node) bool { return c == nil || c.Kind() != tree.KindMap })
}

// cacheNotUTF8 is notUTF8 on what the definition holds of `cache`. The files of
// a key are not in it but for the prefix GitLab makes of them.
func cacheNotUTF8(n *tree.Node) *tree.Node {
	for _, c := range caches(n) {
		for k, v := range c.Map().All() {
			if tree.KeyString(k) == "key" && v.Kind() == tree.KindMap {
				files := get(v, "files")
				if v = get(v, "prefix"); v == nil {
					if prefix, _ := filesPrefix(files); !utf8.ValidString(prefix.String()) {
						return files
					}
				}
			}
			if at := notUTF8(v); at != nil {
				return at
			}
		}
	}
	return nil
}

// filesPrefix is Cache#cache_prefix without the index; ok is false where Ruby
// raises.
func filesPrefix(files *tree.Node) (prefix tree.RubyString, ok bool) {
	var parts []tree.RubyString
	for _, f := range items(files) {
		first, _, _ := strings.Cut(textOf(f), ".")
		parts = append(parts, tree.TextOf(f, false).WithText(first))
	}
	return tree.Join(parts, "_")
}

// cacheFiles is Cache#initialize, which GitLab runs for every job, whatever its
// rules decide.
func (s *simulation) cacheFiles(j *job) {
	for _, c := range caches(get(j.build, "cache")) {
		files := get(get(c, "key"), "files")
		if _, ok := filesPrefix(files); !ok {
			s.raises = true
			s.tool("simulate", "the cache:key:files of the job "+j.Name+" mix non-ASCII !!binary and UTF-8 text, on which GitLab crashes (HTTP 500): the pipeline is not simulated",
				prov.KeyPath(j.Name, "cache"), files.Span())
		}
	}
}

// filesCommits is Cache#hash_of_the_latest_changes on a file with a null byte:
// GitLab asks Gitaly for its last commit, and nothing rescues what that raises.
// shortcut: a name of null bytes alone is accepted, not simulated either; tell
// it apart if a real configuration has one.
func (s *simulation) filesCommits(j *job, cache *tree.Node) bool {
	for _, c := range caches(cache) {
		if at := nullByte(get(get(c, "key"), "files_commits")); at != nil {
			s.tool("simulate", "a cache:key:files_commits of the job "+j.Name+" holds a null byte, on which GitLab can crash (HTTP 500) while it computes the key: the pipeline is not simulated",
				prov.KeyPath(j.Name, "cache"), at.Span())
			return true
		}
	}
	return false
}

// tags is Seed::Build#evaluate_runner_tags: whether Ruby can raise.
func (s *simulation) tags(j *job) bool {
	for i, tag := range items(get(j.result.Attributes, "tag_list")) {
		_, refs := vars.ExpandExisting(textOf(tag), j.vars)
		parts := []tree.RubyString{tree.TextOf(tag, false)}
		for _, r := range refs {
			switch v, _ := j.vars.Get(r.Name); v.Need {
			case "":
				parts = append(parts, tree.Text(v.Value))
			case vars.NeedBinary:
				parts = append(parts, tree.TextOf(tree.NewBytes([]byte(v.Value), tree.Meta{Deriv: tag.Derivation()}), false))
			default:
				parts = append(parts, tree.Text("\u00e9")) // unknown: it may be non-ASCII
			}
		}
		if _, ok := tree.Join(parts, ""); !ok {
			s.raises = true
			s.tool("simulate", "a tag of the job "+j.Name+" joins non-ASCII !!binary and UTF-8 text, on which GitLab can crash (HTTP 500) while it creates the job: the pipeline is not simulated",
				prov.KeyPath(j.Name, "tags").Index(i), tag.Span())
			return true
		}
	}
	return false
}
