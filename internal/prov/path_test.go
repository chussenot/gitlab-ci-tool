package prov

import (
	"errors"
	"math/rand/v2"
	"strings"
	"testing"
)

func TestPathRenderings(t *testing.T) {
	tests := []struct {
		name                    string
		path                    Path
		gitlab, pointer, dotted string
	}{
		{"root", Path{}, "", "", ""},
		{"key", KeyPath("build"), "build", "/build", "build"},
		{"nested", KeyPath("build").Key("rules").Index(0).Key("if"), "build:rules:if", "/build/rules/0/if", "build.rules[0].if"},
		{"script index", KeyPath("build", "script").Index(0), "build:script", "/build/script/0", "build.script[0]"},
		{"leading index", NewPath(IndexSegment(2), KeySegment("local")), "local", "/2/local", "[2].local"},
		{"consecutive indexes", KeyPath("m").Index(1).Index(10), "m", "/m/1/10", "m[1][10]"},
		{"dot in key", KeyPath("a.b", "c"), "a.b:c", "/a.b/c", `"a.b".c`},
		{"space in key", KeyPath("my job", "image"), "my job:image", "/my job/image", `"my job".image`},
		{"empty key", KeyPath("x", "", "y"), "x::y", "/x//y", `x."".y`},
		{"brackets", KeyPath("a[0]", "b]"), "a[0]:b]", "/a[0]/b]", `"a[0]"."b]"`},
		{"quote and backslash", KeyPath(`say "hi"`, `c:\x`), `say "hi":c:\x`, `/say "hi"/c:\x`, `"say \"hi\""."c:\\x"`},
		{"json pointer escapes", KeyPath("a/b", "m~n", "~1"), "a/b:m~n:~1", "/a~1b/m~0n/~01", "a/b.m~n.~1"},
		{"numeric key", KeyPath("0", "1"), "0:1", "/0/1", "0.1"},
		{"hidden job and colon", KeyPath(".base", "a:b"), ".base:a:b", "/.base/a:b", `".base".a:b`},
		{"unicode", KeyPath("café", "日本"), "café:日本", "/café/日本", "café.日本"},
		{"control and tab", KeyPath("a\tb", "c\nd"), "a\tb:c\nd", "/a\tb/c\nd", `"a\tb"."c\nd"`},
		{"non-breaking space", KeyPath("a\u00a0b"), "a\u00a0b", "/a\u00a0b", `"a\u00a0b"`},
		{"invalid utf8", KeyPath("a\xffb"), "a\xffb", "/a\xffb", `"a\xffb"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.path.GitLab(); got != tt.gitlab {
				t.Errorf("GitLab() = %q, want %q", got, tt.gitlab)
			}
			if got := tt.path.JSONPointer(); got != tt.pointer {
				t.Errorf("JSONPointer() = %q, want %q", got, tt.pointer)
			}
			if got := tt.path.Dotted(); got != tt.dotted {
				t.Errorf("Dotted() = %q, want %q", got, tt.dotted)
			}
			back, err := ParsePath(tt.dotted)
			if err != nil {
				t.Fatalf("ParsePath(%q): %v", tt.dotted, err)
			}
			if !back.Equal(tt.path) {
				t.Errorf("ParsePath(%q) = %v, want %v", tt.dotted, back.Segments(), tt.path.Segments())
			}
		})
	}
}

// Hidden jobs (".base") contain a dot, so the dotted form always quotes them:
// `.base.script` would be ambiguous. Pinned because it is visible in the CLI.
func TestHiddenJobIsQuoted(t *testing.T) {
	if got := KeyPath(".base").Dotted(); got != `".base"` {
		t.Errorf("Dotted = %q", got)
	}
}

func TestParsePathErrors(t *testing.T) {
	tests := []struct {
		in     string
		offset int
	}{
		{".a", 0},
		{"a.", 2},
		{"a..b", 2},
		{"a[", 1},
		{"a[]", 2},
		{"a[01]", 2},
		{"a[-1]", 2},
		{"a[+1]", 2},
		{"a[x]", 2},
		{"a[99999999999999999999999]", 2},
		{"a]", 1},
		{"a b", 1},
		{`a"b"`, 1},
		{`"unterminated`, 0},
		{`"bad \q escape"`, 0},
		{`"a"b`, 3},
		{"[0]a", 3},
		{"a\\b", 1},
		{"a\xffb", 1},
		{"a\tb", 1},
	}
	for _, tt := range tests {
		_, err := ParsePath(tt.in)
		var pe *PathError
		if !errors.As(err, &pe) {
			t.Errorf("ParsePath(%q) = %v, want a *PathError", tt.in, err)
			continue
		}
		if pe.Offset != tt.offset || pe.Input != tt.in {
			t.Errorf("ParsePath(%q): offset %d, want %d (%v)", tt.in, pe.Offset, tt.offset, err)
		}
	}
}

func TestPathBuilders(t *testing.T) {
	base := KeyPath("build")
	a := base.Key("script")
	b := base.Key("image")
	if a.Dotted() != "build.script" || b.Dotted() != "build.image" || base.Dotted() != "build" {
		t.Error("builders must not share storage")
	}
	// Siblings built from a parent with spare capacity must not overwrite each other.
	p := KeyPath("a", "b", "c").Parent()
	x, y := p.Key("x"), p.Key("y")
	if x.Dotted() != "a.b.x" || y.Dotted() != "a.b.y" {
		t.Errorf("siblings from Parent: %s %s", x, y)
	}
	if !(Path{}).Parent().IsRoot() || !(Path{}).IsRoot() || a.IsRoot() {
		t.Error("root")
	}
	if last, ok := a.Index(3).Last(); !ok || !last.IsIndex() || last.Index() != 3 || last.Key() != "" || last.String() != "3" {
		t.Errorf("Last = %+v", last)
	}
	if last, ok := a.Last(); !ok || last.IsIndex() || last.Key() != "script" || last.Index() != -1 {
		t.Errorf("Last = %+v", last)
	}
	if _, ok := (Path{}).Last(); ok {
		t.Error("root has no last segment")
	}
	if !a.HasPrefix(base) || !a.HasPrefix(Path{}) || !a.HasPrefix(a) || base.HasPrefix(a) || a.HasPrefix(b) {
		t.Error("HasPrefix")
	}
	if !base.Join(KeyPath("script")).Equal(a) || a.Equal(b) || a.Equal(base) {
		t.Error("Join / Equal")
	}
	if a.Len() != 2 || a.At(1).Key() != "script" || a.String() != a.Dotted() {
		t.Error("Len / At / String")
	}
	segs := a.Segments()
	segs[0] = KeySegment("mutated")
	if a.At(0).Key() != "build" {
		t.Error("Segments must return a copy")
	}
	if !KeyPath().Equal(Path{}) || !NewPath().IsRoot() {
		t.Error("empty constructors are the root")
	}
	defer func() {
		if recover() == nil {
			t.Error("negative index must panic")
		}
	}()
	_ = base.Index(-1)
}

// TestPathRoundTripProperty checks ParsePath(p.Dotted()) == p, and that the
// JSON Pointer and GitLab forms are consistent, over generated paths drawn
// from an alphabet rich in characters that need quoting or escaping.
func TestPathRoundTripProperty(t *testing.T) {
	alphabet := []string{"a", "Z", "0", "9", "_", "-", ".", "[", "]", " ", `"`, `\`, "/", "~", ":", "\t", "\n", "é", "日", "\u00a0", "\x00", "\xff", "$", "*"}
	rng := rand.New(rand.NewPCG(1, 2))
	for i := range 20000 {
		var p Path
		for range rng.IntN(6) {
			if rng.IntN(4) == 0 {
				p = p.Index(rng.IntN(1000))
				continue
			}
			var k strings.Builder
			for range rng.IntN(5) {
				k.WriteString(alphabet[rng.IntN(len(alphabet))])
			}
			p = p.Key(k.String())
		}
		s := p.Dotted()
		back, err := ParsePath(s)
		if err != nil {
			t.Fatalf("case %d: ParsePath(%q): %v", i, s, err)
		}
		if !back.Equal(p) {
			t.Fatalf("case %d: ParsePath(%q) = %v, want %v", i, s, back.Segments(), p.Segments())
		}
		if back.Dotted() != s {
			t.Fatalf("case %d: Dotted not canonical: %q vs %q", i, back.Dotted(), s)
		}
		if strings.Count(p.JSONPointer(), "/") != p.Len() {
			t.Fatalf("case %d: JSON pointer %q has wrong segment count", i, p.JSONPointer())
		}
	}
}
