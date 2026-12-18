package yamlx

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math"
	"testing"
)

// TestRubyPrimitivesGolden checks the ports of Float(), String#to_f,
// String#to_i and String#unpack1('m') against Ruby 3.4.13
// (testdata/golden/rubynum.jsonl), and Float() against Ruby 3.3.14
// (rubynum-ruby-3.3.14.jsonl).
func TestRubyPrimitivesGolden(t *testing.T) {
	t.Run("ruby-3.4.13", func(t *testing.T) { rubyPrimitivesGolden(t, "rubynum.jsonl", true) })
	t.Run("ruby-3.3.14", func(t *testing.T) { rubyPrimitivesGolden(t, "rubynum-ruby-3.3.14.jsonl", false) })
}

func rubyPrimitivesGolden(t *testing.T, file string, ruby34 bool) {
	type rec struct {
		In      string  `json:"in"`
		Float   *string `json:"Float"`
		ToF     string  `json:"to_f"`
		ToI     string  `json:"to_i"`
		UnpackM string  `json:"unpack_m"`
	}
	n, bad := 0, 0
	for _, m := range cgReadGolden(t, file) {
		r := cgDecode[rec](t, json.RawMessage(mustJSON(m)))
		n++
		fail := func(format string, args ...any) {
			bad++
			if bad <= 30 {
				t.Errorf("%q: "+format, append([]any{r.In}, args...)...)
			}
		}
		f, ok := rubyFloat(r.In, ruby34)
		switch {
		case r.Float == nil && ok:
			fail("Float() = %v, Ruby raises ArgumentError", f)
		case r.Float != nil && !ok:
			fail("Float() fails, Ruby gives %s", *r.Float)
		case r.Float != nil && fmt.Sprintf("%016x", math.Float64bits(f)) != *r.Float:
			fail("Float() = %016x, Ruby %s", math.Float64bits(f), *r.Float)
		}
		if !ruby34 {
			continue // only Float() is ported for 3.3.14 (see rubynum.go)
		}
		if got := fmt.Sprintf("%016x", math.Float64bits(rubyStrToF(r.In))); got != r.ToF {
			fail("to_f = %s, Ruby %s", got, r.ToF)
		}
		if got := rubyStrToI(r.In).String(); got != r.ToI {
			fail("to_i = %s, Ruby %s", got, r.ToI)
		}
		b, _ := unpackBase64(r.In)
		if got := base64.StdEncoding.EncodeToString(b); got != r.UnpackM {
			fail("unpack1('m') = %s, Ruby %s", got, r.UnpackM)
		}
	}
	t.Logf("%d strings, %d mismatches", n, bad)
}

// TestFloatRuby33 pins Ruby 3.3.14 Float() answers probed outside the golden.
func TestFloatRuby33(t *testing.T) {
	for in, want := range map[string]float64{"0x1.8p1": 3, "0x1_2": 18, "0x0_1": 1, ".5": 0.5, "-0x1_0": -16} {
		if got, ok := rubyFloat(in, false); !ok || got != want {
			t.Errorf("Float(%q) = %v, %v; Ruby 3.3.14 gives %v", in, got, ok, want)
		}
	}
	for _, in := range []string{"0x1.8", "0x.8", "0x1.", "0xA_B", "0x1_F", "0x8.p1", "1.", "1.e5", "0x_1"} {
		if got, ok := rubyFloat(in, false); ok {
			t.Errorf("Float(%q) = %v; Ruby 3.3.14 raises", in, got)
		}
	}
}
