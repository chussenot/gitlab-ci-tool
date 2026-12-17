package explain

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// NotFoundError is the error Resolve, Explain and Trace return when a path or
// job does not exist. It says how far the path does exist and what is there.
type NotFoundError struct {
	// Input is the path or job name as the user wrote it.
	Input string
	// Prefix is the longest prefix of the path that exists (the root when
	// even the first segment is missing).
	Prefix prov.Path
	// Missing is the text of the first segment that was not found.
	Missing string
	// Container is the kind of the value at Prefix ("map", "seq", "str", …).
	Container string
	// Candidates are the keys of the map at Prefix (or the indexes of the
	// sequence, as "[N]"), closest to Missing first, at most five.
	Candidates []string
	// Nearest is the nearest existing path: Prefix followed by the first
	// candidate when that candidate is close to Missing, Prefix otherwise.
	Nearest prov.Path
	// Job reports that Input named a job (Trace) rather than a path.
	Job bool
}

func (e *NotFoundError) Error() string {
	if e.Job {
		msg := fmt.Sprintf("job %q does not exist", e.Input)
		switch {
		case !e.Nearest.IsRoot():
			msg += "; did you mean " + e.Nearest.Dotted() + "?"
		case len(e.Candidates) > 0:
			msg += "; top-level entries include " + strings.Join(e.Candidates, ", ")
		}
		return msg
	}
	near := e.Nearest.Dotted()
	if e.Nearest.IsRoot() {
		near = "(root)"
	}
	msg := fmt.Sprintf("path %q does not exist; nearest existing path: %s", e.Input, near)
	if len(e.Candidates) > 0 {
		msg += " (has " + strings.Join(e.Candidates, ", ") + ")"
	}
	return msg
}

// SyntaxError is the error Resolve returns for an input no path form can
// read.
type SyntaxError struct {
	Input  string
	Reason string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("invalid path %q: %s", e.Input, e.Reason)
}

// comp is one component of a user-written path.
type comp struct {
	text string
	// index is the index of a "[N]" component, -1 for a key-like one.
	index int
	// joins reports that the component may be joined to the previous one
	// with the form's separator to make one key (keys may contain "." or
	// ":").
	joins bool
}

// Resolve finds the value a user-written path names under root, and returns
// its canonical path. Three forms are accepted:
//
//   - a JSON Pointer, starting with "/": "/build/script/0";
//   - the dotted form of prov.ParsePath: build.script[0], ".x".image,
//     leniently: a numeric key selects a sequence item (build.script.0), and
//     an unquoted key may contain dots (.go-template.image);
//   - GitLab's form, keys joined by ":" ("jobs:build:script"), where a
//     leading "jobs" segment is skipped when the root has no jobs key, a
//     numeric segment selects a sequence item, and keys may contain ":".
//
// Keys are matched by their string form (tree.Lookup), the longest match
// first when a key could contain the separator. On failure the error is a
// *NotFoundError for the form that got furthest, or a *SyntaxError.
func Resolve(root *tree.Node, input string) (prov.Path, *tree.Node, error) {
	if root == nil {
		return prov.Path{}, nil, &SyntaxError{Input: input, Reason: "no configuration"}
	}
	if input == "" {
		return prov.Path{}, root, nil
	}
	var tries [][]comp
	var seps []string
	add := func(c []comp, sep string) {
		tries = append(tries, c)
		seps = append(seps, sep)
	}
	if strings.HasPrefix(input, "/") {
		add(pointerComps(input), "")
	} else {
		gitlabFirst := strings.Contains(input, ":") && !strings.ContainsAny(input, ".[")
		if gitlabFirst {
			add(gitlabComps(root, input), ":")
		}
		if p, err := prov.ParsePath(input); err == nil {
			add(pathComps(p), "")
		}
		if c, ok := dottedComps(input); ok {
			add(c, ".")
		}
		if !gitlabFirst && strings.Contains(input, ":") {
			add(gitlabComps(root, input), ":")
		}
	}
	if len(tries) == 0 {
		return prov.Path{}, nil, &SyntaxError{Input: input, Reason: "not a dotted path, a JSON Pointer or a GitLab path"}
	}
	var best *NotFoundError
	for i, c := range tries {
		p, n, nf := walk(root, c, seps[i])
		if nf == nil {
			return p, n, nil
		}
		if best == nil || nf.Prefix.Len() > best.Prefix.Len() {
			best = nf
		}
	}
	best.Input = input
	return prov.Path{}, nil, best
}

func pointerComps(s string) []comp {
	var out []comp
	for _, part := range strings.Split(s[1:], "/") {
		part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
		out = append(out, comp{text: part, index: -1})
	}
	return out
}

func pathComps(p prov.Path) []comp {
	var out []comp
	for _, s := range p.Segments() {
		if s.IsIndex() {
			out = append(out, comp{text: strconv.Itoa(s.Index()), index: s.Index()})
		} else {
			out = append(out, comp{text: s.Key(), index: -1})
		}
	}
	return out
}

func gitlabComps(root *tree.Node, s string) []comp {
	parts := strings.Split(s, ":")
	if len(parts) > 1 && parts[0] == "jobs" {
		if _, ok := tree.Lookup(root, prov.KeyPath("jobs")); !ok {
			parts = parts[1:]
		}
	}
	out := make([]comp, len(parts))
	for i, p := range parts {
		out[i] = comp{text: p, index: -1, joins: i > 0}
	}
	return out
}

// dottedComps splits s on "." into key components, with "[N]" suffixes as
// index components. It fails on malformed brackets.
func dottedComps(s string) ([]comp, bool) {
	var out []comp
	for i, part := range strings.Split(s, ".") {
		key, brackets := part, ""
		if j := strings.IndexByte(part, '['); j >= 0 {
			key, brackets = part[:j], part[j:]
		}
		if strings.ContainsRune(key, ']') {
			return nil, false
		}
		if key != "" || brackets == "" {
			out = append(out, comp{text: key, index: -1, joins: i > 0})
		}
		for brackets != "" {
			end := strings.IndexByte(brackets, ']')
			if brackets[0] != '[' || end < 0 {
				return nil, false
			}
			n, err := strconv.Atoi(brackets[1:end])
			if err != nil || n < 0 {
				return nil, false
			}
			out = append(out, comp{text: brackets[1:end], index: n})
			brackets = brackets[end+1:]
		}
	}
	return out, true
}

// walk resolves comps under root. sep joins components into keys ("" means
// components never join).
func walk(root *tree.Node, comps []comp, sep string) (prov.Path, *tree.Node, *NotFoundError) {
	var p prov.Path
	n := root
	for i := 0; i < len(comps); {
		c := comps[i]
		switch n.Kind() {
		case tree.KindSeq:
			idx := c.index
			if idx < 0 {
				if v, err := strconv.Atoi(c.text); err == nil && v >= 0 && strconv.Itoa(v) == c.text {
					idx = v
				}
			}
			if idx >= 0 && idx < n.Len() {
				p = p.Index(idx)
				n = n.Item(idx)
				i++
				continue
			}
		case tree.KindMap:
			if c.index < 0 {
				// The longest run of joinable key components first.
				k := 1
				for sep != "" && i+k < len(comps) && comps[i+k].index < 0 && comps[i+k].joins {
					k++
				}
				found := false
				for ; k >= 1; k-- {
					key := joinComps(comps[i:i+k], sep)
					if v, ok := tree.Lookup(n, prov.KeyPath(key)); ok {
						p = p.Key(key)
						n = v
						i += k
						found = true
						break
					}
				}
				if found {
					continue
				}
			}
		}
		return p, nil, notFound(p, n, comps[i:], sep)
	}
	return p, n, nil
}

func joinComps(cs []comp, sep string) string {
	parts := make([]string, len(cs))
	for i, c := range cs {
		parts[i] = c.text
	}
	return strings.Join(parts, sep)
}

// notFound builds the error for a walk that stopped at n (path p) on the
// components rest.
func notFound(p prov.Path, n *tree.Node, rest []comp, sep string) *NotFoundError {
	e := &NotFoundError{Prefix: p, Nearest: p, Container: n.Kind().String(), Candidates: []string{}}
	// The texts the missing segment could be: rest[0], or rest[0] joined with
	// the following joinable components.
	texts := []string{rest[0].text}
	for k := 2; sep != "" && k <= len(rest) && rest[k-1].index < 0 && rest[k-1].joins; k++ {
		texts = append(texts, joinComps(rest[:k], sep))
	}
	e.Missing = texts[0]
	if rest[0].index >= 0 {
		e.Missing = "[" + rest[0].text + "]"
	}
	switch n.Kind() {
	case tree.KindMap:
		type cand struct {
			key  string
			dist int
			text string
			used int // components the text joins
		}
		var cs []cand
		for k := range n.Map().Keys() {
			key := tree.KeyString(k)
			c := cand{key: key, dist: -1}
			for j, t := range texts {
				if d := distance(t, key); c.dist < 0 || d < c.dist {
					c.dist, c.text, c.used = d, t, j+1
				}
			}
			cs = append(cs, c)
		}
		sort.SliceStable(cs, func(a, b int) bool { return cs[a].dist < cs[b].dist })
		for i, c := range cs {
			if i == 5 {
				break
			}
			e.Candidates = append(e.Candidates, c.key)
		}
		if len(cs) > 0 && plausible(cs[0].text, cs[0].key, cs[0].dist) {
			e.Missing = cs[0].text
			// Follow the rest of the path under the correction as far as it
			// exists: build.imag.x → build.image when image is a scalar.
			np := p.Key(cs[0].key)
			v, _ := tree.Lookup(n, prov.KeyPath(cs[0].key))
			sub, _, nf := walk(v, rest[cs[0].used:], sep)
			if nf != nil {
				sub = nf.Prefix
			}
			e.Nearest = np.Join(sub)
		}
	case tree.KindSeq:
		for i := 0; i < n.Len() && i < 5; i++ {
			e.Candidates = append(e.Candidates, "["+strconv.Itoa(i)+"]")
		}
	}
	return e
}

// plausible reports whether key is a plausible correction of text, at edit
// distance d: a distance of at most a third of the longer string (and at
// least 1), or a case-insensitive match.
func plausible(text, key string, d int) bool {
	if strings.EqualFold(text, key) {
		return true
	}
	l := max(len([]rune(text)), len([]rune(key)))
	return d <= max(1, l/3)
}

// distance is the optimal string alignment distance between a and b, in
// code points: insertions, deletions, substitutions and transpositions of
// adjacent characters each cost 1.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	d := make([][]int, len(ra)+1)
	for i := range d {
		d[i] = make([]int, len(rb)+1)
		d[i][0] = i
	}
	for j := range d[0] {
		d[0][j] = j
	}
	for i := 1; i <= len(ra); i++ {
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j]+1, d[i][j-1]+1, d[i-1][j-1]+cost)
			if i > 1 && j > 1 && ra[i-1] == rb[j-2] && ra[i-2] == rb[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+1)
			}
		}
	}
	return d[len(ra)][len(rb)]
}
