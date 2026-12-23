package main

import (
	"bytes"
	"math/rand/v2"
	"slices"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// seedCase is a committed case, ready to be mutated: its members without the
// recordings.
type seedCase struct {
	name    string // its path under the cases directory
	comment string
	files   []compat.File
	targets []int // the members a mutation may change: the entry file and the other YAML files
}

func newSeed(name, archive string, pin compat.Pin) (seedCase, error) {
	c, err := compat.ParseCase(archive, pin)
	if err != nil {
		return seedCase{}, err
	}
	comment, files, err := compat.ParseArchive(archive)
	if err != nil {
		return seedCase{}, err
	}
	s := seedCase{name: name, comment: comment}
	for _, f := range files {
		if strings.HasPrefix(f.Name, "expected/") {
			continue
		}
		if _, repo := c.File(f.Name); repo && (f.Name == c.Entry || strings.HasSuffix(f.Name, ".yml") || strings.HasSuffix(f.Name, ".yaml")) {
			s.targets = append(s.targets, len(s.files))
		}
		s.files = append(s.files, f)
	}
	return s, nil
}

// makeInput is input n of a seed number: one file of one case, mutated one to
// three times. It depends on nothing else. ok is false for the rare mutation
// that an archive cannot hold (a line that reads as a member marker).
func makeInput(seeds []seedCase, seed, n uint64) (from, archive string, ok bool) {
	r := rand.New(rand.NewPCG(seed, n))
	s := seeds[r.IntN(len(seeds))]
	files := slices.Clone(s.files)
	i := s.targets[r.IntN(len(s.targets))]
	text := files[i].Data
	for range 1 + r.IntN(3) {
		text = string(mutators[r.IntN(len(mutators))](r, []byte(text)))
	}
	files[i].Data = text
	archive = format(s.comment, files)
	_, back, err := compat.ParseArchive(archive)
	return s.name, archive, err == nil && len(back) == len(files)
}

// format writes an archive. Only the last member can lack a final newline, so
// one that does goes last, and a second one gets a newline.
func format(comment string, files []compat.File) string {
	open := func(f compat.File) bool { return f.Data != "" && !strings.HasSuffix(f.Data, "\n") }
	last := -1
	for i, f := range files {
		if open(f) {
			last = i
		}
	}
	var b strings.Builder
	b.WriteString(comment)
	write := func(f compat.File) { b.WriteString("-- " + f.Name + " --\n" + f.Data) }
	for i, f := range files {
		if i == last {
			continue
		}
		write(f)
		if open(f) {
			b.WriteByte('\n')
		}
	}
	if last >= 0 {
		write(files[last])
	}
	return b.String()
}

type mutator func(*rand.Rand, []byte) []byte

var mutators = []mutator{
	indent, quotes, anchors, tabs, flow, markers, duplicateLine, scalars, comments, lineEdits, byteEdits,
}

func pick(r *rand.Rand, from ...string) string { return from[r.IntN(len(from))] }

func insert(b []byte, at int, s string) []byte {
	return slices.Concat(b[:at], []byte(s), b[at:])
}

// insertAnywhere puts s at a random offset.
func insertAnywhere(r *rand.Rand, b []byte, s string) []byte { return insert(b, r.IntN(len(b)+1), s) }

// atValue is the offset of a random value: after a ": " or a "- ", or the start
// of a line when there is none.
func atValue(r *rand.Rand, b []byte) int {
	var at []int
	for i := 1; i < len(b); i++ {
		if b[i] == ' ' && (b[i-1] == ':' || b[i-1] == '-') {
			at = append(at, i+1)
		}
	}
	if len(at) == 0 {
		return 0
	}
	return at[r.IntN(len(at))]
}

// editLines applies f to the lines of b, each with its newline, and a random
// line number.
func editLines(r *rand.Rand, b []byte, f func(lines [][]byte, i int) [][]byte) []byte {
	lines := bytes.SplitAfter(b, []byte("\n"))
	return bytes.Join(f(lines, r.IntN(len(lines))), nil)
}

func indent(r *rand.Rand, b []byte) []byte {
	return editLines(r, b, func(lines [][]byte, i int) [][]byte {
		l := lines[i]
		if trimmed := bytes.TrimPrefix(l, []byte(" ")); len(trimmed) < len(l) && r.IntN(2) == 0 {
			lines[i] = trimmed
		} else {
			lines[i] = insert(l, 0, strings.Repeat(" ", 1+r.IntN(3)))
		}
		return lines
	})
}

func quotes(r *rand.Rand, b []byte) []byte {
	if i := bytes.IndexAny(b, `"'`); i >= 0 && r.IntN(3) == 0 {
		i += r.IntN(len(b) - i)
		if j := bytes.IndexAny(b[i:], `"'`); j >= 0 {
			return slices.Concat(b[:i+j], b[i+j+1:])
		}
	}
	if r.IntN(2) == 0 {
		return insert(b, atValue(r, b), pick(r, `"`, `'`, `"\`))
	}
	return insertAnywhere(r, b, pick(r, `"`, `'`, `''`, `\`))
}

func anchors(r *rand.Rand, b []byte) []byte {
	if r.IntN(4) == 0 {
		return editLines(r, b, func(lines [][]byte, i int) [][]byte {
			l := lines[i]
			margin := l[:len(l)-len(bytes.TrimLeft(l, " "))]
			return slices.Insert(lines, i, slices.Concat(margin, []byte(pick(r, "<<: *a\n", "<<: [*a, *b]\n", "<<: {x: 1}\n", "&a\n", "*a : 1\n"))))
		})
	}
	return insert(b, atValue(r, b), pick(r, "&a ", "&b ", "*a", "*b ", "*a ", "&", "*", "&a &b ", "&a *a ", "&a-b_1 "))
}

func tabs(r *rand.Rand, b []byte) []byte {
	if n := bytes.Count(b, []byte(" ")); n > 0 && r.IntN(3) > 0 {
		at, i := 0, r.IntN(n)
		for ; ; at++ {
			if b[at] == ' ' {
				if i == 0 {
					break
				}
				i--
			}
		}
		return slices.Concat(b[:at], []byte("\t"), b[at+1:])
	}
	return insertAnywhere(r, b, "\t")
}

func flow(r *rand.Rand, b []byte) []byte {
	s := pick(r, "[", "]", "{", "}", ",", "[a, b]", "{a: b}", "[a, b", "{a: b", "{a, b: }", "[a: b, c]", "[? a : b]", "{? a}", "[,]", "{a: [b, {c: d}]}", "{\"a\":b}", "[a]:")
	if r.IntN(3) > 0 {
		return insert(b, atValue(r, b), s)
	}
	return insertAnywhere(r, b, s)
}

func markers(r *rand.Rand, b []byte) []byte {
	return editLines(r, b, func(lines [][]byte, i int) [][]byte {
		s := pick(r, "---\n", "--- \n", "...\n", "--- a\n", "---\t\n", "--- |\n", "--- {}\n", "%YAML 1.1\n", "%YAML 1.2\n---\n", "%YAML 2.0\n---\n",
			"%TAG ! tag:x,2000:\n---\n", "%TAG !e!\n", "%FOO bar\n---\n", "...\n---\n", "spec:\n---\n", " ---\n", "---a\n", "%\n", "... x\n")
		return slices.Insert(lines, i, []byte(s))
	})
}

func duplicateLine(r *rand.Rand, b []byte) []byte {
	return editLines(r, b, func(lines [][]byte, i int) [][]byte {
		return slices.Insert(lines, r.IntN(len(lines)+1), lines[i])
	})
}

func scalars(r *rand.Rand, b []byte) []byte {
	s := pick(r, "~", "yes", "No", "on", "0o7", "017", "0x1F", "0b11", "1_000", "1,000", "1:20", "1e3", "1.5e3", "-.inf", ".nan", "+1", "1.", "2001-01-01",
		"2001-01-01 00:00:00", ":a", ":\"a b\"", "=", "<<", "|", ">", "|-", ">+", "|2", "|0", "|+3-", "> x", "|10", "@x", "`x", "%x", "? a", "? ", "- ", "- - a", ": ", "a: b", "a: b: c",
		"!", "! a", "!<x> a", "!<", "!!str ", "!!int ", "!!float ", "!!set {a}", "!!binary aGk=", "!!null ", "!reference [a, b]", "!reference ", "!foo ", "!a!b c", "!!", "!ruby/object:A ", "!%zz ", "!!str,a",
		`"\x4"`, `"\x41"`, `"\u00e9"`, `"\ud800"`, `"\U00110000"`, `"\q"`, `"\/"`, `"a\`, `"\0"`, `"\u00a0"`, `'a''b'`, `"a" b`, `'a' 'b'`, `"a": b`, `"a"b: c`)
	at := atValue(r, b)
	if end := bytes.IndexByte(b[at:], '\n'); end >= 0 && r.IntN(2) == 0 {
		return slices.Concat(b[:at], []byte(s), b[at+end:]) // in place of the value
	}
	return insert(b, at, s)
}

func comments(r *rand.Rand, b []byte) []byte {
	return insertAnywhere(r, b, pick(r, "#", " # x", "# x\n", " #", "\n#\n", "#: "))
}

func lineEdits(r *rand.Rand, b []byte) []byte {
	return editLines(r, b, func(lines [][]byte, i int) [][]byte {
		switch r.IntN(5) {
		case 0: // drop a line
			return slices.Delete(lines, i, i+1)
		case 1: // swap two
			j := r.IntN(len(lines))
			lines[i], lines[j] = lines[j], lines[i]
		case 2: // stop there
			return lines[:i+1]
		case 3: // stop inside the line
			lines[i] = lines[i][:r.IntN(len(lines[i])+1)]
			return lines[:i+1]
		default: // join it with the next one
			lines[i] = bytes.TrimSuffix(lines[i], []byte("\n"))
		}
		return lines
	})
}

func byteEdits(r *rand.Rand, b []byte) []byte {
	s := pick(r, ":", ": ", "?", "? ", "-", "- ", "!", "|", ">", "\\", "@", "`", "%", "&", "*", "~", "=", "\r", "\r\n", "\n", "\n\n", " ", "\x00", "\x01", "\x07", "\x7f", "\x1b",
		"\u0080", "\u0085", "\u00a0", "\u2028", "\u2029", "\ufeff", "\ufffe", "\ufffd", "é", "日", "😀", "\xff", "\xc3", "\xc0\x80", "\xed\xa0\x80", "\xf4\x90\x80\x80", "\xe2\x82")
	switch at := r.IntN(len(b) + 1); {
	case at < len(b) && r.IntN(4) == 0: // drop a byte
		return slices.Concat(b[:at], b[at+1:])
	case at < len(b) && r.IntN(3) == 0: // replace a byte
		return slices.Concat(b[:at], []byte(s), b[at+1:])
	case r.IntN(8) == 0: // at the very start
		return insert(b, 0, s)
	default:
		return insert(b, at, s)
	}
}
