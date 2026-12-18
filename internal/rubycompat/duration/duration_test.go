package duration

import (
	"encoding/json"
	"errors"
	"os"
	"testing"
)

type parseCase struct {
	Input  string `json:"input"`
	Result *struct {
		Nil   bool   `json:"nil"`
		Int   string `json:"int"`
		Float string `json:"float"`
	} `json:"result"`
	Error *struct{ Class, Message string } `json:"error"`
}

type cases struct {
	Parse  []parseCase `json:"parse"`
	Output []struct {
		Seconds int64   `json:"seconds"`
		Text    *string `json:"text"`
	} `json:"output"`
}

func load(t *testing.T) cases {
	t.Helper()
	b, err := os.ReadFile("testdata/cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var c cases
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// The table is what the real gem answered (testdata/regen.rb).
func TestParseMatchesGem(t *testing.T) {
	c := load(t)
	if len(c.Parse) < 100 {
		t.Fatalf("only %d recorded cases", len(c.Parse))
	}
	for _, tc := range c.Parse {
		v, ok, err := Parse(tc.Input)
		switch {
		case tc.Error != nil:
			var e *Error
			if !errors.As(err, &e) || e.Class != tc.Error.Class || e.Message != tc.Error.Message {
				t.Errorf("Parse(%q) = %v, %v, %v; gem raised %s: %s", tc.Input, v, ok, err, tc.Error.Class, tc.Error.Message)
			}
		case err != nil:
			t.Errorf("Parse(%q) error %v; gem returned %+v", tc.Input, err, tc.Result)
		case tc.Result.Nil:
			if ok {
				t.Errorf("Parse(%q) = %s; gem returned nil", tc.Input, v)
			}
		default:
			want := tc.Result.Int
			if tc.Result.Float != "" {
				want = tc.Result.Float
			}
			if !ok || v.String() != want || v.IsFloat != (tc.Result.Float != "") {
				t.Errorf("Parse(%q) = %s (float %v, ok %v); gem returned %s", tc.Input, v, v.IsFloat, ok, want)
			}
		}
	}
}

func TestOutputMatchesGem(t *testing.T) {
	for _, tc := range load(t).Output {
		got, ok := Output(tc.Seconds)
		if tc.Text == nil {
			if ok {
				t.Errorf("Output(%d) = %q; gem returned nil", tc.Seconds, got)
			}
		} else if !ok || got != *tc.Text {
			t.Errorf("Output(%d) = %q; gem returned %q", tc.Seconds, got, *tc.Text)
		}
	}
}
