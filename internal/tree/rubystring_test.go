package tree

import (
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

func TestRubyString(t *testing.T) {
	m := Meta{Deriv: prov.Inject(prov.StageLoaded, prov.InjectDetail{Reason: "test"})}
	bin, text := TextOf(NewBytes([]byte("é"), m), false), TextOf(NewStr("é", m), false)
	if bin == text || !bin.IsBinary() || bin.Len() != 2 || text.Len() != 1 {
		t.Errorf("binary and UTF-8 é: %+v, %+v", bin, text)
	}
	if TextOf(NewBytes([]byte("a"), m), false) != Text("a") {
		t.Error("an ASCII binary String is not its text form")
	}
	if bin.Inspect() != `"\xC3\xA9"` || text.Inspect() != `"é"` {
		t.Errorf("inspect: %s, %s", bin.Inspect(), text.Inspect())
	}
	if !bin.Str(m).IsBinary() || !bin.Sym(m).IsBinary() || text.Sym(m).IsBinary() || KeyOf(bin.Sym(m)) == KeyOf(text.Sym(m)) {
		t.Error("the nodes lose the encoding")
	}
	for _, tc := range []struct {
		parts []RubyString
		sep   string
		want  RubyString
		ok    bool
	}{
		{[]RubyString{Text("a"), bin}, ", ", RubyString{"a, é", true}, true},
		{[]RubyString{Text("a"), text}, ", ", Text("a, é"), true},
		{[]RubyString{text, bin}, "", RubyString{"éé", true}, false},
		{nil, ", ", Text(""), true},
	} {
		if got, ok := Join(tc.parts, tc.sep); got != tc.want || ok != tc.ok {
			t.Errorf("Join(%v): %+v, %v", tc.parts, got, ok)
		}
	}
}

type recordedJoins struct {
	Ruby  string
	Parts map[string][]string // encoding and hex; nil for nil
	Rows  [][4]string         // parts, separator, join, interpolation
}

func readJoins(t *testing.T, ruby string) (r recordedJoins) {
	b, err := os.ReadFile("testdata/recorded-" + ruby + ".json")
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	if err != nil {
		t.Fatal(err)
	}
	// 6+36+216+1296 sequences, three separators.
	if r.Ruby != ruby || len(r.Parts) != 6 || len(r.Rows) != 4662 {
		t.Fatalf("recording is for %s with %d parts and %d rows", r.Ruby, len(r.Parts), len(r.Rows))
	}
	return r
}

// The Rubies differ only in the encoding they give an interpolation with
// nothing between ASCII-only Strings (no "u" and no "n"): the same bytes, which
// a RubyString holds as the same value.
func TestRecordedRubiesDiffer(t *testing.T) {
	a, b := readJoins(t, "3.3.14"), readJoins(t, "3.4.13")
	differ := 0
	for i, x := range a.Rows {
		y := b.Rows[i]
		if x == y {
			continue
		}
		differ++
		_, xh, _ := strings.Cut(x[3], ":")
		_, yh, _ := strings.Cut(y[3], ":")
		if [3]string(x[:3]) != [3]string(y[:3]) || x[1] != "" || strings.ContainsAny(x[0], "un") || xh != yh {
			t.Errorf("3.3 %q, 3.4 %q", x, y)
		}
	}
	if differ != 114 {
		t.Errorf("%d rows differ", differ)
	}
}

// TestRecordedJoins: Join raises where both Rubies do, and otherwise gives
// their bytes and encoding, for Array#join and for interpolation. The package
// has no function for the latter: callers pass Join the parts with "", leaving
// out the ASCII literals between them, so that must raise in the same rows.
func TestRecordedJoins(t *testing.T) {
	m := Meta{Deriv: prov.Inject(prov.StageLoaded, prov.InjectDetail{Reason: "test"})}
	for _, ruby := range []string{"3.3.14", "3.4.13"} {
		t.Run(ruby, func(t *testing.T) {
			r := readJoins(t, ruby)
			parts := map[rune]RubyString{}
			for k, v := range r.Parts {
				var n *Node // nil
				if v != nil {
					raw, err := hex.DecodeString(v[1])
					if err != nil {
						t.Fatal(err)
					}
					if n = NewStr(string(raw), m); v[0] == "ASCII-8BIT" {
						n = NewBytes(raw, m)
					}
				}
				parts[rune(k[0])] = TextOf(n, false)
			}
			failed := 0
			for _, row := range r.Rows {
				var in []RubyString
				for _, k := range row[0] {
					in = append(in, parts[k])
				}
				got, ok := Join(in, row[1])
				_, bare := Join(in, "")
				for i, want := range row[2:] {
					enc, h, found := strings.Cut(want, ":")
					same := want == "!Encoding::CompatibilityError" && !ok
					if found && !strings.HasPrefix(want, "!") {
						raw, err := hex.DecodeString(h)
						if err != nil {
							t.Fatal(err)
						}
						same = ok && got.String() == string(raw) && got.IsBinary() == (enc == "ASCII-8BIT" && !isASCII(string(raw)))
					}
					if i == 1 {
						same = same && bare == ok
					}
					if !same {
						if failed++; failed <= 20 {
							t.Errorf("%s of %q with %q: %q binary %v ok %v, Ruby says %s",
								[]string{"join", "interpolation"}[i], row[0], row[1], got.String(), got.IsBinary(), ok, want)
						}
					}
				}
			}
			if failed > 0 {
				t.Errorf("%d answers differ", failed)
			}
		})
	}
}
