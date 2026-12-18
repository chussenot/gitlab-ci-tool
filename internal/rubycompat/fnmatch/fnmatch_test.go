package fnmatch

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"
)

// recorded is one cases-<ruby>.json, written by the real Ruby through
// testdata/regen.rb: for each pattern, one result letter per path.
type recorded struct {
	Ruby  string   `json:"ruby"`
	Paths []string `json:"paths"` // hex
	Cases []struct {
		Pattern string `json:"pattern"` // hex
		Results string `json:"results"` // T, F or E per path
	} `json:"cases"`
}

func unhex(t *testing.T, s string) string {
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestRecorded compares Match with what Ruby 3.3.14 and 3.4.13 answered.
func TestRecorded(t *testing.T) {
	for _, ruby := range []string{"3.3.14", "3.4.13"} {
		t.Run(ruby, func(t *testing.T) {
			b, err := os.ReadFile("testdata/cases-" + ruby + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var r recorded
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
			if r.Ruby != ruby || len(r.Cases) < 3000 || len(r.Paths) < 50 {
				t.Fatalf("recording is for %s with %d patterns and %d paths", r.Ruby, len(r.Cases), len(r.Paths))
			}
			bad := 0
			for _, c := range r.Cases {
				pat := unhex(t, c.Pattern)
				if len(c.Results) != len(r.Paths) {
					t.Fatalf("pattern %q: %d results for %d paths", pat, len(c.Results), len(r.Paths))
				}
				for i, ph := range r.Paths {
					path := unhex(t, ph)
					got, err := Match(pat, path)
					var want byte
					switch {
					case err != nil:
						want = 'E'
					case got:
						want = 'T'
					default:
						want = 'F'
					}
					if want != c.Results[i] {
						if bad++; bad <= 30 {
							t.Errorf("Match(%q, %q) = %c (%v), Ruby says %c", pat, path, want, err, c.Results[i])
						}
					}
				}
			}
			if bad > 30 {
				t.Errorf("... %d disagreements in all", bad)
			}
		})
	}
}

// TestNotReproduced: what Ruby accepts or answers differently and the port
// refuses is an error, never a guess.
func TestNotReproduced(t *testing.T) {
	if _, err := Match("a\x00", "a"); !errors.Is(err, ErrNUL) {
		t.Errorf("NUL in pattern: %v", err)
	}
	if _, err := Match("a", "a\x00b"); !errors.Is(err, ErrNUL) {
		t.Errorf("NUL in path: %v", err)
	}
	if _, err := Match("a", "\xff"); !errors.Is(err, ErrEncoding) {
		t.Errorf("invalid UTF-8: %v", err)
	}
}
