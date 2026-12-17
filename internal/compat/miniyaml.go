package compat

import (
	"fmt"
	"strings"
)

// The fixture files use a deliberately tiny YAML subset, parsed here so the
// repository needs no YAML library for its test harness:
//
//	key: scalar              bare, 'single' or "double" quoted
//	key: [a, b, "c d"]       flow list of scalars
//	key: {a: b, c: d}        flow map of scalars (also {})
//	key:                     block map, one level, scalar values
//	  a: b
//
// Comments start with "#" at the start of a line or after a space. Anything
// else (anchors, multi-line scalars, nested lists, tabs) is an error: a typo
// in a fixture must fail loudly, never be read some other way.

type nodeKind int

const (
	nodeScalar nodeKind = iota
	nodeList
	nodeMap
)

type node struct {
	kind    nodeKind
	scalar  string
	list    []string
	mapping map[string]string
	order   []string // map keys in source order
}

type kv struct {
	key string
	val node
}

// stripComment removes a trailing comment outside quotes.
func stripComment(s string) string {
	var q byte
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			// A quote opens a quoted scalar only at the start of a token.
			if i == 0 || strings.ContainsRune(" [{,:", rune(s[i-1])) {
				q = c
			}
		case c == '#' && (i == 0 || s[i-1] == ' '):
			return strings.TrimRight(s[:i], " ")
		}
	}
	return strings.TrimRight(s, " ")
}

func parseScalar(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", nil
	}
	switch s[0] {
	case '"':
		if len(s) < 2 || s[len(s)-1] != '"' {
			return "", fmt.Errorf("unterminated double-quoted scalar %s", s)
		}
		var b strings.Builder
		in := s[1 : len(s)-1]
		for i := 0; i < len(in); i++ {
			if in[i] != '\\' {
				b.WriteByte(in[i])
				continue
			}
			i++
			if i >= len(in) {
				return "", fmt.Errorf("dangling backslash in %s", s)
			}
			switch in[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			case '"', '\\':
				b.WriteByte(in[i])
			default:
				return "", fmt.Errorf("unsupported escape \\%c in %s", in[i], s)
			}
		}
		return b.String(), nil
	case '\'':
		if len(s) < 2 || s[len(s)-1] != '\'' {
			return "", fmt.Errorf("unterminated single-quoted scalar %s", s)
		}
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'"), nil
	case '&', '*', '!', '|', '>', '%', '@', '`':
		return "", fmt.Errorf("unsupported YAML syntax at the start of %q", s)
	}
	return s, nil
}

// splitFlow splits the inside of a flow collection on commas outside quotes.
func splitFlow(inner string) ([]string, error) {
	inner = strings.TrimSpace(inner)
	if inner == "" {
		return nil, nil
	}
	var parts []string
	var q byte
	start := 0
	for i := 0; i < len(inner); i++ {
		c := inner[i]
		switch {
		case q != 0:
			if c == '\\' && q == '"' {
				i++
			} else if c == q {
				q = 0
			}
		case (c == '"' || c == '\'') && (i == start || inner[i-1] == ' ' || inner[i-1] == ':'):
			q = c
		case c == '[' || c == '{':
			return nil, fmt.Errorf("nested flow collection in %q", inner)
		case c == ',':
			parts = append(parts, strings.TrimSpace(inner[start:i]))
			start = i + 1
		}
	}
	if q != 0 {
		return nil, fmt.Errorf("unterminated quote in %q", inner)
	}
	parts = append(parts, strings.TrimSpace(inner[start:]))
	for _, p := range parts {
		if p == "" {
			return nil, fmt.Errorf("empty element in %q", inner)
		}
	}
	return parts, nil
}

// splitKey splits "key: rest" (rest may be empty) at the first colon that is
// followed by a space or ends the string, outside a quoted key.
func splitKey(s string) (key, rest string, err error) {
	if s == "" {
		return "", "", fmt.Errorf("empty line")
	}
	if s[0] == '"' || s[0] == '\'' {
		q := s[0]
		end := -1
		for i := 1; i < len(s); i++ {
			if s[i] == '\\' && q == '"' {
				i++
			} else if s[i] == q {
				end = i
				break
			}
		}
		if end < 0 || end+1 >= len(s) || s[end+1] != ':' {
			return "", "", fmt.Errorf("expected \"key: value\", got %q", s)
		}
		k, err := parseScalar(s[:end+1])
		return k, strings.TrimSpace(s[end+2:]), err
	}
	for i := 0; i < len(s); i++ {
		if s[i] == ':' && (i+1 == len(s) || s[i+1] == ' ') {
			if i == 0 {
				return "", "", fmt.Errorf("empty key in %q", s)
			}
			return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:]), nil
		}
	}
	return "", "", fmt.Errorf("expected \"key: value\", got %q", s)
}

// parseNode parses the right-hand side of a "key: value" (non-empty).
func parseNode(text string) (node, error) {
	switch text[0] {
	case '[':
		if text[len(text)-1] != ']' {
			return node{}, fmt.Errorf("unterminated flow list %q", text)
		}
		parts, err := splitFlow(text[1 : len(text)-1])
		if err != nil {
			return node{}, err
		}
		n := node{kind: nodeList}
		for _, p := range parts {
			s, err := parseScalar(p)
			if err != nil {
				return node{}, err
			}
			n.list = append(n.list, s)
		}
		return n, nil
	case '{':
		if text[len(text)-1] != '}' {
			return node{}, fmt.Errorf("unterminated flow map %q", text)
		}
		parts, err := splitFlow(text[1 : len(text)-1])
		if err != nil {
			return node{}, err
		}
		n := node{kind: nodeMap, mapping: map[string]string{}}
		for _, p := range parts {
			k, v, err := splitKey(p)
			if err != nil {
				return node{}, err
			}
			if err := n.put(k, v); err != nil {
				return node{}, err
			}
		}
		return n, nil
	}
	s, err := parseScalar(text)
	return node{kind: nodeScalar, scalar: s}, err
}

func (n *node) put(k, rawVal string) error {
	if _, dup := n.mapping[k]; dup {
		return fmt.Errorf("duplicate key %q", k)
	}
	if rawVal != "" && (rawVal[0] == '[' || rawVal[0] == '{') {
		return fmt.Errorf("key %q: nested collections are not supported", k)
	}
	v, err := parseScalar(rawVal)
	if err != nil {
		return fmt.Errorf("key %q: %w", k, err)
	}
	n.mapping[k] = v
	n.order = append(n.order, k)
	return nil
}

// parseDoc parses a document: a top-level mapping in the subset above.
func parseDoc(text string) ([]kv, error) {
	var out []kv
	seen := map[string]bool{}
	var open *node // a block map being filled
	for i, raw := range strings.Split(text, "\n") {
		line := strings.TrimRight(raw, "\r")
		errf := func(format string, a ...any) error {
			return fmt.Errorf("line %d: %s", i+1, fmt.Sprintf(format, a...))
		}
		body := strings.TrimLeft(line, " ")
		if strings.HasPrefix(body, "\t") || strings.Contains(line[:len(line)-len(body)], "\t") {
			return nil, errf("tab indentation")
		}
		body = stripComment(body)
		if body == "" {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		k, rest, err := splitKey(body)
		if err != nil {
			return nil, errf("%v", err)
		}
		if indent > 0 {
			if open == nil {
				return nil, errf("unexpected indentation")
			}
			if err := open.put(k, rest); err != nil {
				return nil, errf("%v", err)
			}
			continue
		}
		if seen[k] {
			return nil, errf("duplicate key %q", k)
		}
		seen[k] = true
		open = nil
		var n node
		if rest == "" {
			n = node{kind: nodeMap, mapping: map[string]string{}}
		} else if n, err = parseNode(rest); err != nil {
			return nil, errf("key %q: %v", k, err)
		}
		out = append(out, kv{k, n})
		if rest == "" {
			open = &out[len(out)-1].val
		}
	}
	return out, nil
}
