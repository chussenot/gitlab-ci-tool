// Upstream: lib/gitlab/template/finders/global_template_finder.rb
// Upstream: lib/gitlab/template/gitlab_ci_yml_template.rb:4-62
// Upstream: lib/gitlab/template/base_template.rb:22-24
// Upstream: lib/gitlab/path_traversal.rb:12-34
// Upstream: gems/gitlab-utils/lib/gitlab/utils.rb:20-27

package source

import (
	"embed"
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// The bundle under templates/ holds verbatim copies of GitLab's CI templates
// (lib/gitlab/ci/templates/*.gitlab-ci.yml, subdirectories included) at the
// commit of gitlab-pin.yaml, under GitLab's MIT licence (templates/LICENSE is
// the repository's LICENSE; none of the files comes from ee/ or doc/). Each
// file is listed in docs/upstream-map.yaml, whose check compares its bytes
// with the pinned checkout; TestTemplateBundleCommit ties the commit below to
// the pin.
//
//go:embed templates
var templateFS embed.FS

// TemplateBundleCommit is the GitLab commit the bundle was copied at. It must
// equal gitlab-pin.yaml's commit; after a re-pin, refresh the bundle and this
// constant together.
const TemplateBundleCommit = "e550935b1397d0dc9aac49ed0f18e585e5732e27"

// TemplateSuffix is File::Template::SUFFIX.
const TemplateSuffix = ".gitlab-ci.yml"

// templateDescription is GitlabCiYmlTemplate#description: BaseTemplate#content
// puts it, and a newline, before the file's bytes.
const templateDescription = "# This file is a template, and might need editing before it works on your project."

// ErrTemplatePathTraversal reports that Gitlab::PathTraversal.check_path_traversal!
// raises on the template name: decoded, it climbs out of the template
// directory or holds a newline (PathTraversalAttackError), it was encoded
// twice (Gitlab::Utils::DoubleEncodingError), or it is not valid UTF-8 (the
// pattern match raises ArgumentError). Config rescues none of them.
var ErrTemplatePathTraversal = errors.New("the template name fails GitLab's path check")

// The categories of GitlabCiYmlTemplate.categories, in lookup order, as
// directories of the bundle; "SAST" adds "Security" for its own file name
// (include_categories_for_file). The EE edition changes the categories and
// the exclusions in code outside this tool's reach; its lookup is only known
// from recordings.
var templateCategories = []string{"", "Pages", "Verify", "autodeploy"}

// Excluded patterns: BASE_EXCLUDED_PATTERNS plus the CE additional ones,
// matched against the key (the name without the suffix).
var templateExcluded = []*regexp.Regexp{
	regexp.MustCompile(`\.latest\.`),
	regexp.MustCompile(`Verify/Browser-Performance`),
}

// path traversal: PATH_TRAVERSAL_REGEX_WITH_NEWLINE.
var pathTraversal = regexp.MustCompile(`(?s)^(\.{1,2})$|^\.\.[/\\]|[/\\]\.\.$|[/\\]\.\.[/\\]|\n`)

// FindTemplate is GitlabCiYmlTemplate.find(name).content: it returns the
// content of the bundled template called name (the location without
// TemplateSuffix), with GitLab's description line before it, or ok=false when
// no template has that name. A name that matches the path traversal pattern
// fails with ErrTemplatePathTraversal.
func FindTemplate(name string) (content []byte, ok bool, err error) {
	_, content, ok, err = LookupTemplate(name)
	return content, ok, err
}

// LookupTemplate is FindTemplate that also returns the path of the file in
// the bundle ("templates/Jobs/Build.gitlab-ci.yml"), which the lockfile
// records.
func LookupTemplate(name string) (path string, content []byte, ok bool, err error) {
	for _, re := range templateExcluded {
		if re.MatchString(name) {
			return "", nil, false, nil
		}
	}
	file := name + TemplateSuffix
	// Gitlab::Utils.decode_path, then the pattern; the lookup uses the name
	// as written.
	decoded := cgiUnescape(file)
	if decoded != cgiUnescape(decoded) || !utf8.ValidString(decoded) || pathTraversal.MatchString(decoded) {
		return "", nil, false, ErrTemplatePathTraversal
	}
	categories := templateCategories
	if file == "SAST"+TemplateSuffix {
		categories = append(append([]string(nil), categories...), "Security")
	}
	for _, c := range categories {
		p := "templates/" + file
		if c != "" {
			p = "templates/" + c + "/" + file
		}
		if strings.ContainsRune(p, 0) {
			continue
		}
		b, rerr := templateFS.ReadFile(p)
		if rerr != nil {
			continue
		}
		return p, append([]byte(templateDescription+"\n"), b...), true, nil
	}
	return "", nil, false, nil
}

// cgiUnescape is CGI.unescape: "+" is a space, "%" and two hex digits the
// byte they spell; anything else, a malformed escape included, is kept.
func cgiUnescape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '+':
			b.WriteByte(' ')
		case c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]):
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c <= 'F':
		return c - 'A' + 10
	}
	return c - 'a' + 10
}
