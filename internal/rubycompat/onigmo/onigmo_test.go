package onigmo

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

type answer struct {
	Pattern string `json:"pattern"`
	Results string `json:"results"` // T or F per path
	Error   string `json:"error"`
	Linear  bool   `json:"linear"`
}

// recorded is one recorded-<ruby>.json, written by testdata/probe.rb.
type recorded struct {
	Ruby    string   `json:"ruby"`
	Paths   []string `json:"paths"`
	Subset  []answer `json:"subset"`
	Outside []answer `json:"outside"`
	Slow    []struct {
		Pattern  string `json:"pattern"`
		Path     string `json:"path"`
		TimedOut bool   `json:"timed_out"`
	} `json:"slow"`
}

// TestRecorded: on the subset the tool gives the answer of both Rubies for
// every path but those that end in a newline, which MatchAny does not answer.
// What is outside it is refused, with GitLab's message when GitLab refuses the
// text of the pattern, and so is a match Ruby stops at GitLab's 50 ms.
func TestRecorded(t *testing.T) {
	for _, ruby := range []string{"3.3.14", "3.4.13"} {
		t.Run(ruby, func(t *testing.T) {
			b, err := os.ReadFile("testdata/recorded-" + ruby + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var r recorded
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
			if r.Ruby != ruby || len(r.Subset) < 1500 || len(r.Outside) < 100 || len(r.Paths) < 100 {
				t.Fatalf("recording is for %s with %d, %d patterns and %d paths", r.Ruby, len(r.Subset), len(r.Outside), len(r.Paths))
			}
			for _, a := range r.Subset {
				re, err := Compile(a.Pattern)
				if err != nil || a.Error != "" || !a.Linear {
					t.Errorf("%q: %v; Ruby: error %q, linear %v", a.Pattern, err, a.Error, a.Linear)
					continue
				}
				// re.re: the bound on time is not what is compared here.
				for i, p := range r.Paths {
					if want := a.Results[i] == 'T'; !strings.HasSuffix(p, "\n") && re.re.MatchString(p) != want {
						t.Errorf("%q on %q: %v, Ruby says %v", a.Pattern, p, !want, want)
					}
				}
			}
			refused := 0
			for _, a := range r.Outside {
				var u *UnsupportedError
				var invalid *InvalidError
				_, err := Compile(a.Pattern)
				if strings.Contains(a.Error, "over the 1000 limit") || strings.Contains(a.Error, "subroutine call") {
					refused++
					if !errors.As(err, &invalid) || invalid.Message != a.Error {
						t.Errorf("%q: %v, want %s", a.Pattern, err, a.Error)
					}
				} else if !errors.As(err, &u) {
					t.Errorf("%q: %v, want outside", a.Pattern, err)
				}
			}
			if refused < 20 {
				t.Errorf("%d patterns refused on their text", refused)
			}
			for _, s := range r.Slow {
				re, err := Compile(s.Pattern)
				if err != nil || !s.TimedOut {
					t.Errorf("%q: %v, timed out %v", s.Pattern, err, s.TimedOut)
					continue
				}
				if _, ok := re.MatchAny([]string{s.Path}); ok {
					t.Errorf("%q: answered where Ruby times out", s.Pattern)
				}
			}
		})
	}
}

// TestOutside: each construct left out is named, with its offset.
func TestOutside(t *testing.T) {
	for _, tt := range []struct {
		pattern, construct string
		offset             int
	}{
		{`a(?=b)`, "a look-ahead `(?=`", 1},
		{`(?!b)`, "a look-ahead `(?!`", 0},
		{`(?<=a)b`, "a look-behind `(?<=`", 0},
		{`(?<!a)b`, "a look-behind `(?<!`", 0},
		{`(?<n>a)`, "a named group `(?<`", 0},
		{`(?'n'a)`, "a named group `(?'`", 0},
		{`(?>a)`, "an atomic group `(?>`", 0},
		{`(?#a)`, "a comment `(?#`", 0},
		{`(?~a)`, "an absence operator `(?~`", 0},
		{`(a)?(?(1)b)`, "a conditional `(?(`", 4},
		{`(?i)a`, "inline flags `(?i`", 0},
		{`(?-m:a)`, "inline flags `(?-`", 0},
		{`(a)\1`, "a back-reference `\\1`", 3},
		{`(a)\k<1>`, "a back-reference `\\k`", 3},
		{`\p{Alpha}`, "a character property `\\p`", 0},
		{`a\h`, "the escape `\\h`", 1},
		{`\s`, "the escape `\\s`", 0},
		{`\b`, "the escape `\\b`", 0},
		{`\é`, "the escape `\\é`", 0},
		{`a++`, "a possessive or stacked quantifier", 2},
		{`a+*`, "a stacked quantifier", 2},
		{`a+?{2}`, "a stacked quantifier", 3},
		{`a{2}?`, "a `?` after `{n}`", 4},
		{`(a+)*`, "a quantifier on a group that holds one", 4},
		{`((a+)b)?`, "a quantifier on a group that holds one", 7},
		{`a{101}`, "the repeat `{101}`", 1},
		{`a{1,1000}`, "the repeat `{1,1000}`", 1},
		{`a{,2}`, "the repeat `{,2}`", 1},
		{`a{01}`, "the repeat `{01}`", 1},
		{`a{0,01}`, "the repeat `{0,01}`", 1},
		{`a{2,1}`, "the repeat `{2,1}`", 1},
		{`a{2`, "a `{` that is not a repeat", 1},
		{`{2}`, "a `{` that is not a repeat", 0},
		{`^*`, "a quantifier on the anchor `^`", 1},
		{`a|*`, "a quantifier `*` with nothing to repeat", 2},
		{`[[:alpha:]]`, "a class in a character class", 1},
		{`[a&&b]`, "a class intersection `&&`", 2},
		{`[\s]`, "the escape `\\s`", 1},
		{`[\W]`, "the escape `\\W`", 1},
		{`[a-\d]`, "the escape `\\d`", 3},
		{`[\w-.]`, "a `-` in the middle of a character class", 3},
		{`[\w&&a]`, "a class intersection `&&`", 3},
		{`[]a]`, "a `]` first in a character class", 1},
		{`[a-c-e]`, "a `-` in the middle of a character class", 4},
		{`[a--]`, "a range without an end", 3},
		{`[z-a]`, "a range whose end is before its start", 3},
		{`a[b`, "an unclosed `[`", 1},
		{`a(b`, "an unclosed `(`", 1},
		{`a)`, "an unmatched `)`", 1},
		{`a\`, "a trailing `\\`", 1},
		{"a\n", "a control character", 1},
		{"\\\n", "an escaped control character", 0},
		{"\xff", "invalid UTF-8", 0},
	} {
		var u *UnsupportedError
		if _, err := Compile(tt.pattern); !errors.As(err, &u) || u.Construct != tt.construct || u.Offset != tt.offset {
			t.Errorf("%q: %v, want %s (offset %d)", tt.pattern, err, tt.construct, tt.offset)
		}
	}
}

// TestNotAnswered: a path Go and Ruby could read differently, and work GitLab
// could stop, have no answer.
func TestNotAnswered(t *testing.T) {
	re, err := Compile(`^src/[a-z]{2,}/.*\.rb$`)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := re.MatchAny([]string{"x", "src/lib/" + strings.Repeat("a", 60) + ".rb"}); !ok || len(got) != 1 || got[0] != 1 {
		t.Errorf("%v %v, want [1]", got, ok)
	}
	for _, p := range []string{"src/lib/\xff.rb", "src/lib/a.rb\n", "src/lib/" + strings.Repeat("a", 4000) + ".rb"} {
		if _, ok := re.MatchAny([]string{p}); ok {
			t.Errorf("%.20q is answered", p)
		}
	}
	if re, err = Compile(`.*a.*b`); err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 50_000)
	for i := range paths {
		paths[i] = strings.Repeat("a", 100)
	}
	if _, ok := re.MatchAny(paths); ok {
		t.Error("the time of the whole clause is not bounded")
	}
}
