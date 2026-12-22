package expr

import (
	"bytes"
	"encoding/json"
	"errors"
	"math/big"
	"os"
	"strings"
	"testing"
)

// outcome is one recorded answer: ok (parse), v (a value), error (an
// ExpressionError message) or crash (another Ruby exception's class).
type outcome struct {
	OK    bool            `json:"ok"`
	V     json.RawMessage `json:"v"`
	Error string          `json:"error"`
	Crash string          `json:"crash"`
}

type recorded struct {
	Ruby      string            `json:"ruby"`
	Variables map[string]string `json:"variables"`
	Inputs    map[string]any    `json:"inputs"`
	Cases     []struct {
		Stmt     string  `json:"stmt"`
		Tool     bool    `json:"tool"`
		Parse    outcome `json:"parse"`
		Valid    outcome `json:"valid"`
		Value    outcome `json:"value"`
		Truthful outcome `json:"truthful"`
	} `json:"cases"`
}

// enc is the probe's encoding of a value.
func enc(v Value) string {
	var m map[string]any
	switch v.kind {
	case Nil:
		m = map[string]any{"t": "nil"}
	case String:
		m = map[string]any{"t": "string", "v": v.s}
	case Bool:
		m = map[string]any{"t": "bool", "v": v.b}
	case Number:
		m = map[string]any{"t": "number", "v": v.s}
	case Regexp:
		m = map[string]any{"t": "regexp", "v": v.re.Source()}
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func canon(raw json.RawMessage) string {
	var v any
	_ = json.Unmarshal(raw, &v)
	b, _ := json.Marshal(v)
	return string(b)
}

// TestRecorded replays testdata/recorded.json, what GitLab's own expression
// code answered (testdata/probe.rb): every answer must be Ruby's, except that
// where Ruby crashes, or the case is marked tool, the port must refuse with
// an *UnsupportedError.
func TestRecorded(t *testing.T) {
	raw, err := os.ReadFile("testdata/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec recorded
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber() // 3 and 3.0 are two Ruby values
	if err := dec.Decode(&rec); err != nil {
		t.Fatal(err)
	}
	env := Env{
		Variables: func(name string) (string, bool) { v, ok := rec.Variables[name]; return v, ok },
		Inputs: func(name string) (Value, bool) {
			switch v := rec.Inputs[name].(type) {
			case string:
				return StringValue(v), true
			case bool:
				return BoolValue(v), true
			case json.Number:
				n, _, err := big.ParseFloat(v.String(), 10, 64, big.ToNearestEven)
				if err != nil {
					t.Fatal(err)
				}
				return NumberValue(n, v.String()), true
			}
			return Value{}, false
		},
	}
	for _, c := range rec.Cases {
		// check compares one answer. An *UnsupportedError is allowed on a
		// case marked tool and required where Ruby crashes; Truthful, the
		// answer include rules use, must refuse every case marked tool.
		check := func(what string, o outcome, mustRefuse bool, err error, got func() string) {
			var u *UnsupportedError
			refused := errors.As(err, &u)
			switch {
			case o.Crash != "" || mustRefuse:
				if !refused {
					t.Errorf("%q: %s: Ruby gives %+v, want an *UnsupportedError, got %v", c.Stmt, what, o, err)
				}
			case refused:
				if !c.Tool {
					t.Errorf("%q: %s: unexpected %v", c.Stmt, what, err)
				}
			case err != nil:
				if err.Error() != o.Error {
					t.Errorf("%q: %s: %v, Ruby %+v", c.Stmt, what, err, o)
				}
			case o.Error != "":
				t.Errorf("%q: %s: no error, Ruby %q", c.Stmt, what, o.Error)
			case !c.Tool && got() != canon(o.V):
				t.Errorf("%q: %s = %s, Ruby %s", c.Stmt, what, got(), o.V)
			}
		}

		s, err := Parse(c.Stmt)
		check("Parse", c.Parse, false, err, func() string { return canon(c.Parse.V) })
		if c.Parse.OK != (err == nil) && !c.Tool {
			t.Errorf("%q: Parse: %v, Ruby %+v", c.Stmt, err, c.Parse)
		}

		valid, err := Valid(c.Stmt)
		check("Valid", c.Valid, false, err, func() string { return canon(mustJSON(valid)) })

		if s != nil {
			v, err := s.Evaluate(env)
			check("Evaluate", c.Value, false, err, func() string { return enc(v) })
		}

		truthful, err := Truthful(c.Stmt, env)
		check("Truthful", c.Truthful, c.Tool, err, func() string { return canon(mustJSON(truthful)) })
	}
	if len(rec.Cases) < 150 {
		t.Errorf("only %d recorded cases", len(rec.Cases))
	}
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// TestUnsupportedPosition checks that a TOOL answer names the construct and
// where it starts.
func TestUnsupportedPosition(t *testing.T) {
	for _, tc := range []struct {
		src     string
		offset  int
		mention string
	}{
		{`$A == "a" && /a/ == "a"`, 17, "compared with"},
		{`$A =~ /\C/`, 6, `/\C/`},
		{`$A =~ true`, 3, "boolean right operand"},
		{`/a/ =~ /b/`, 4, "left operand"},
		{"$A == \"\xff\"", 7, "UTF-8"},
	} {
		_, err := Truthful(tc.src, Env{Variables: func(string) (string, bool) { return "a", true }})
		var u *UnsupportedError
		if !errors.As(err, &u) || u.Offset != tc.offset || !strings.Contains(u.Construct, tc.mention) {
			t.Errorf("Truthful(%q) = %v; want an *UnsupportedError at %d mentioning %q", tc.src, err, tc.offset, tc.mention)
		}
	}
	// Broken UTF-8 in a value: present? and a regexp match raise ArgumentError.
	broken := Env{Variables: func(string) (string, bool) { return "\xff", true }}
	for _, src := range []string{`$A`, `$A =~ /a/`} {
		if _, err := Truthful(src, broken); err == nil {
			t.Errorf("Truthful(%q) on broken UTF-8: no error", src)
		}
	}
	// A substring test is bytewise and does not raise.
	if ok, err := Truthful(`$A =~ "x"`, broken); err != nil || ok {
		t.Errorf("substring on broken UTF-8 = %v, %v", ok, err)
	}
}
