// Upstream: lib/gitlab/ci/variables/collection.rb
// Upstream: lib/gitlab/ci/variables/collection/sort.rb
// Upstream: lib/gitlab/ci/variables/collection/item.rb

package vars

import (
	"fmt"
	"slices"
	"strings"
)

// SortAndExpand is Collection#sort_and_expand_all: each variable after those it
// refers to, its references replaced by their expanded values (none for an
// unset name; `$$` and `%%` kept; a raw variable neither expanded nor
// re-expanded). A value built from an unknown one is unknown (Need). The result is
// not in the order of precedence between names, so the variables that one of an
// environment scope may hide (NeedScoped) are marked, and it comes first.
//
// On a circular reference, or when the expansions exceed 10 MiB, it returns c
// unchanged and GitLab's message, which a caller prefixes with "<job>: ".
func (c Collection) SortAndExpand() (Collection, string) {
	components := c.components()
	var cycles []string
	for _, comp := range components {
		if len(comp) == 1 {
			continue
		}
		keys := make([]string, len(comp))
		for i, v := range comp {
			keys[i] = fmt.Sprintf("%q", c[v].Key) // identifiers: as Ruby's inspect
		}
		cycles = append(cycles, "["+strings.Join(keys, ", ")+"]")
	}
	if cycles != nil {
		return c, "circular variable reference detected: " + strings.Join(cycles, ", ")
	}
	out := make(Collection, 0, len(c))
	last := map[string]int{} // out's Collection#[]
	size := 0
	scoped := slices.IndexFunc(c, func(v Variable) bool { return v.any })
	if scoped >= 0 {
		out = append(out, c[scoped])
	}
	for _, comp := range components {
		v := c[comp[0]]
		if v.any {
			continue
		}
		if comp[0] < scoped && v.Need == "" {
			v.Need = NeedScoped
		}
		if expandable(v) {
			var b strings.Builder
			s := v.Value
			for i := 0; i < len(s); {
				name, n := token(s[i:])
				if n == 0 {
					b.WriteByte(s[i])
					i++
					continue
				}
				replacement := s[i : i+n] // $$, %% and ${}
				if name != "" {
					replacement = ""
					if j, ok := last[name]; ok {
						replacement = out[j].Value
						if out[j].Need != "" {
							v.Need = out[j].Need
						}
					} else if scoped >= 0 {
						v.Need = NeedScoped
					}
				}
				if size += len(replacement); size > MaxExpandedSize {
					return c, fmt.Sprintf("expanded variables exceed the limit of 10 MiB at variable `%s`", v.Key)
				}
				b.WriteString(replacement)
				i += n
			}
			v.Value = b.String()
		}
		last[v.Key] = len(out)
		out = append(out, v)
	}
	return out, ""
}

// Exceeds is the key of the variable at which SortAndExpand passes its limit when
// the text of each variable has longest bytes more than Value; "" when it does
// not. A variable that may not exist counts where it makes the result longer. c
// has no circle. It counts lengths: no text is built.
func (c Collection) Exceeds(longest func(Variable) int) string {
	at, _, _ := c.Lengths(longest)
	return at
}

// Lengths is what Exceeds counts: the variable it stops at, the bytes of all the
// replacements up to there, and the length of the value a reference to each name
// gives.
func (c Collection) Lengths(longest func(Variable) int) (at string, size int, lengths map[string]int) {
	lengths = map[string]int{}
	for _, comp := range c.components() {
		v := c[comp[0]]
		length := len(v.Value) + longest(v)
		if expandable(v) {
			for i := 0; i < len(v.Value); {
				name, n := token(v.Value[i:])
				if n > 0 {
					replacement := n // $$, %% and ${}
					if name != "" {
						replacement = lengths[name]
					}
					if size += replacement; size > MaxExpandedSize {
						return v.Key, size, lengths
					}
					length += replacement - n
				}
				i += max(n, 1)
			}
		}
		if v.MayExist() {
			length = max(length, lengths[v.Key])
		}
		lengths[v.Key] = length
	}
	return "", size, lengths
}

// From are the first n variables and all that they lead to, in c's order: what
// SortAndExpand is done with before it takes the next one.
func (c Collection) From(n int) Collection {
	reached := make([]bool, len(c))
	var visit func(int)
	visit = func(i int) {
		if reached[i] {
			return
		}
		reached[i] = true
		for _, name := range c[i].References() {
			for k, v := range c {
				if v.Key == name {
					visit(k)
				}
			}
		}
	}
	for i := range n {
		visit(i)
	}
	var out Collection
	for i, v := range c {
		if reached[i] {
			out = append(out, v)
		}
	}
	return out
}

// expandable is Item#depends_on not nil.
func expandable(v Variable) bool { return !v.Raw && strings.ContainsAny(v.Value, "$%") }

// References are the names SortAndExpand looks up in v's value, in order (Item's
// depends_on, with its repetitions).
func (v Variable) References() []string {
	if !expandable(v) {
		return nil
	}
	var out []string
	for i := 0; i < len(v.Value); {
		name, n := token(v.Value[i:])
		if name != "" {
			out = append(out, name)
		}
		i += max(n, 1)
	}
	return out
}

// token matches Item::VARIABLES_REGEXP at the start of s,
// `\$\$|%%|\$(?<key>...)|\${\g<key>?}|%\g<key>%`: the length of the match
// (0: none) and its key, empty for `$$`, `%%` and `${}`.
func token(s string) (name string, n int) {
	if strings.HasPrefix(s, "$$") || strings.HasPrefix(s, "%%") {
		return "", 2
	}
	if strings.HasPrefix(s, "${}") {
		return "", 3
	}
	return reference(s)
}

// components is TSort#each_strongly_connected_component over c, a variable's
// children being every variable of each key it refers to: indices into c,
// dependencies first.
func (c Collection) components() [][]int {
	byKey := map[string][]int{}
	for i, v := range c {
		byKey[v.Key] = append(byKey[v.Key], i)
	}
	var out [][]int
	var stack []int
	ids := make([]int, len(c)) // 0: not visited; done: in a component
	const done = -1
	next := 0
	var visit func(int) int
	visit = func(node int) int {
		next++
		id := next
		minimum, depth := id, len(stack)
		ids[node] = id
		stack = append(stack, node)
		for _, name := range c[node].References() {
			for _, child := range byKey[name] {
				switch {
				case ids[child] == 0:
					minimum = min(minimum, visit(child))
				case ids[child] != done:
					minimum = min(minimum, ids[child])
				}
			}
		}
		if id == minimum {
			comp := append([]int(nil), stack[depth:]...)
			stack = stack[:depth]
			for _, n := range comp {
				ids[n] = done
			}
			out = append(out, comp)
		}
		return minimum
	}
	for i := range c {
		if ids[i] == 0 {
			visit(i)
		}
	}
	return out
}
