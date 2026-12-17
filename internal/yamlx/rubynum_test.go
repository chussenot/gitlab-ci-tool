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
// (testdata/golden/rubynum.jsonl).
func TestRubyPrimitivesGolden(t *testing.T) {
	type rec struct {
		In      string  `json:"in"`
		Float   *string `json:"Float"`
		ToF     string  `json:"to_f"`
		ToI     string  `json:"to_i"`
		UnpackM string  `json:"unpack_m"`
	}
	n, bad := 0, 0
	for _, m := range cgReadGolden(t, "rubynum.jsonl") {
		r := cgDecode[rec](t, json.RawMessage(mustJSON(m)))
		n++
		fail := func(format string, args ...any) {
			bad++
			if bad <= 30 {
				t.Errorf("%q: "+format, append([]any{r.In}, args...)...)
			}
		}
		f, ok := rubyFloat(r.In)
		switch {
		case r.Float == nil && ok:
			fail("Float() = %v, Ruby raises ArgumentError", f)
		case r.Float != nil && !ok:
			fail("Float() fails, Ruby gives %s", *r.Float)
		case r.Float != nil && fmt.Sprintf("%016x", math.Float64bits(f)) != *r.Float:
			fail("Float() = %016x, Ruby %s", math.Float64bits(f), *r.Float)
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
