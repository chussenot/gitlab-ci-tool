// Upstream: lib/gitlab/ci/config/entry/tags.rb
// Upstream: lib/gitlab/ci/tags/parser.rb
// Upstream: lib/gitlab/ci/tags/tag_list.rb

package keyword

import (
	"strings"
	"unicode"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// tagsLimit is Entry::Tags::TAGS_LIMIT.
const tagsLimit = 50

// Tags is Entry::Tags, a job's `tags:`: an array of strings that
// Gitlab::Ci::Tags::Parser reads as fewer than 50 tags. Its value is the
// config.
var Tags = &entry.Def{
	Name:     "Tags",
	Upstream: "lib/gitlab/ci/config/entry/tags.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfStrings()),
		entry.Validate(func(v *entry.V) {
			c := v.Config()
			if !isKind(c, tree.KindSeq) {
				return
			}
			if len(parseTags(joinTags(c))) >= tagsLimit {
				v.Add("config", "must be less than the limit of 50 tags")
			}
		}),
	},
}

// joinTags is Array#join(', '): nested arrays joined too, items by to_s.
func joinTags(seq *tree.Node) string {
	parts := make([]string, 0, seq.Len())
	for _, it := range seq.Items() {
		if isKind(it, tree.KindSeq) {
			parts = append(parts, joinTags(it))
		} else {
			parts = append(parts, toS(it))
		}
	}
	return strings.Join(parts, ", ")
}

// parseTags is Parser#parse on a string: quoted tags first (double, then
// single quotes), then the rest split on commas, each kept as TagList#clean!
// does (blanks dropped, stripped, de-duplicated).
func parseTags(s string) []string {
	var list []string
	add := func(names ...string) {
		for _, name := range names {
			if strings.TrimFunc(name, unicode.IsSpace) == "" {
				continue
			}
			name = strings.Trim(name, "\x00\t\n\v\f\r ")
			found := false
			for _, t := range list {
				found = found || t == name
			}
			if !found {
				list = append(list, name)
			}
		}
	}
	s = gsubQuoted(s, '"', add)
	s = gsubQuoted(s, '\'', add)
	parts := strings.Split(s, ",")
	for len(parts) > 0 && parts[len(parts)-1] == "" { // String#split drops trailing empties
		parts = parts[:len(parts)-1]
	}
	add(parts...)
	return list
}

// gsubQuoted is string.gsub!(/(\A|,)\s*Q(.*?)Q\s*(?=,\s*|\z)/) { add($2); ” }
// for the quote Q, written out because RE2 has no lookahead.
func gsubQuoted(s string, q byte, add func(...string)) string {
	var out strings.Builder
	for p := 0; p <= len(s); {
		end, tag, ok := quotedAt(s, p, q)
		if !ok {
			if p < len(s) {
				out.WriteByte(s[p])
			}
			p++
			continue
		}
		add(tag)
		p = end
	}
	return out.String()
}

func quotedAt(s string, p int, q byte) (end int, tag string, ok bool) {
	try := func(i int) (int, string, bool) {
		for i < len(s) && isRubySpace(s[i]) {
			i++
		}
		if i >= len(s) || s[i] != q {
			return 0, "", false
		}
		start := i + 1
		for j := start; j < len(s) && s[j] != '\n'; j++ { // (.*?) is lazy; . stops at \n
			if s[j] != q {
				continue
			}
			k := j + 1
			for k < len(s) && isRubySpace(s[k]) {
				k++
			}
			if k == len(s) || s[k] == ',' {
				return k, s[start:j], true
			}
		}
		return 0, "", false
	}
	if p == 0 {
		if e, t, ok := try(0); ok {
			return e, t, true
		}
	}
	if p < len(s) && s[p] == ',' {
		return try(p + 1)
	}
	return 0, "", false
}

func isRubySpace(b byte) bool { return strings.IndexByte(" \t\r\n\f\v", b) >= 0 }
