package expr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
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
	Cases     []stmtCase        `json:"cases"`
	// NoInputs has no inputs, as a CI/CD rule; InputsVariable has a variable
	// named `inputs` too.
	NoInputs       []stmtCase `json:"no_inputs"`
	InputsVariable []stmtCase `json:"inputs_variable"`
}

type stmtCase struct {
	Stmt     string  `json:"stmt"`
	Tool     bool    `json:"tool"`
	Parse    outcome `json:"parse"`
	Valid    outcome `json:"valid"`
	Value    outcome `json:"value"`
	Truthful outcome `json:"truthful"`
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
		Variables: defined(rec.Variables),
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
	replay(t, rec.Cases, env)
	if len(rec.Cases) < 370 {
		t.Errorf("only %d recorded cases", len(rec.Cases))
	}
	replay(t, rec.NoInputs, Env{Variables: env.Variables})
	rec.Variables["inputs"] = "x"
	replay(t, rec.InputsVariable, Env{Variables: env.Variables})
}

// defined reads a context where a variable vars does not hold does not exist.
func defined(vars map[string]string) func(string) prov.VarRead {
	return func(name string) prov.VarRead {
		if v, ok := vars[name]; ok {
			return prov.VarRead{Value: v, State: prov.VarDefined, Source: "test"}
		}
		return prov.VarRead{State: prov.VarUndefined}
	}
}

func replay(t *testing.T, cases []stmtCase, env Env) {
	t.Helper()
	if len(cases) == 0 {
		t.Error("no recorded cases")
	}
	for _, c := range cases {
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
			v, err := (&evaluation{env: env}).eval(s.root)
			check("Evaluate", c.Value, false, err, func() string { return enc(v) })
		}

		trace, err := Truthful(c.Stmt, env)
		check("Truthful", c.Truthful, c.Tool, err, func() string { return trace.Result.String() })
		if (err != nil) != (trace.Result == prov.ResultUndecided) {
			t.Errorf("%q: Truthful is %v with error %v", c.Stmt, trace.Result, err)
		}
	}
}

// TestTrace: the result, the variables read in order of first read, and each
// comparison evaluated. U is not known, N does not exist.
func TestTrace(t *testing.T) {
	vars := defined(map[string]string{
		"A": "x", "B": "z", "E": "", "BRANCH": "main", "TAG": "v1", "P": `/^v\d/`, "LIST": "main,dev",
	})
	read := map[string]int{}
	env := Env{Variables: func(name string) prov.VarRead {
		read[name]++
		if name == "U" {
			return prov.VarRead{}
		}
		return vars(name)
	}}
	for _, tc := range []struct{ src, want string }{
		{`$A == "x" && $B == "y"`, `false; A="x" B="z"; 3 "x"[A] == "x" true; 16 "z"[B] == "y" false`},
		{`$A == "y" && $B == "y"`, `false; A="x"; 3 "x"[A] == "y" false`},
		{`$A == "x" || $U`, `true; A="x"; 3 "x"[A] == "x" true`},
		{`$BRANCH || $U`, `true; BRANCH="main"`},
		{`$N && $U`, `false; N undefined`},
		{`$B == $A || $A != "y"`, `true; B="z" A="x"; 3 "z"[B] == "x"[A] false; 15 "x"[A] != "y" true`},
		{`$A == "x" == true`, `true; A="x"; 3 "x"[A] == "x" true; 10 true == true true`},
		{`$A`, `true; A="x"`},
		// where a pattern came from, through || too
		{`$TAG =~ /^v/`, `true; TAG="v1"; 5 "v1"[TAG] =~ /^v/ true`},
		{`$TAG =~ $P`, `true; TAG="v1" P="/^v\\d/"; 5 "v1"[TAG] =~ "/^v\\d/"[P] true`},
		{`$TAG !~ ($N || $P)`, `false; TAG="v1" N undefined P="/^v\\d/"; 5 "v1"[TAG] !~ "/^v\\d/"[P] false`},
		{`$BRANCH =~ $LIST`, `true; BRANCH="main" LIST="main,dev"; 8 "main"[BRANCH] =~ "main,dev"[LIST] as text true`},
		{`$BRANCH !~ "x"`, `true; BRANCH="main"; 8 "main"[BRANCH] !~ "x" as text true`},
		{`$A !~ $N`, `true; A="x" N undefined; 3 "x"[A] !~ nil[N] true`},
		// a variable that is not known ends the evaluation: no later operand
		// decides instead, and none is read
		{`$U`, `undecided ($U is not given); U unknown`},
		{`$A == "x" && $U == "y" && $B`, `undecided ($U is not given); A="x" U unknown; 3 "x"[A] == "x" true`},
		{`$U && false`, `undecided ($U is not given); U unknown`},
		{`$U == $B || $A`, `undecided ($U is not given); U unknown`},
		{`!$U`, `undecided ($U is not given); U unknown`},
		{`$A =~ $U`, `undecided ($U is not given); A="x" U unknown`},
		// GitLab's syntax errors are false
		{`$A ==`, `false (Invalid left operand)`},
		{strings.Repeat("!", 99) + `$A`, `false (Too many tokens!)`},
		{strings.Repeat("!", 98) + `$A`, `true; A="x"`},
		// a rule has no inputs: GitLab looks for a variable of that name
		{`$[[ inputs.a ]] == null`, `true; inputs undefined; 16 nil == nil true`},
		// what is not reproduced keeps what was read before it
		{`$A == "x" && $B =~ true`, `undecided (expression construct not supported at offset 16: =~ or !~ with a boolean right operand); A="x" B="z"; 3 "x"[A] == "x" true`},
		{`$A =~ /\C/`, `undecided (expression construct not supported at offset 6: a regular expression RE2 may treat differently: /\C/)`},
	} {
		clear(read)
		trace, err := Truthful(tc.src, env)
		if got := show(trace); got != tc.want {
			t.Errorf("%s\n got %s\nwant %s", tc.src, got, tc.want)
		}
		if unsupported := strings.Contains(tc.want, "not supported"); (err != nil) != unsupported {
			t.Errorf("%s: error %v", tc.src, err)
		}
		for name, n := range read {
			if n != 1 {
				t.Errorf("%s: %s looked up %d times", tc.src, name, n)
			}
		}
	}

	// A read keeps what the environment says of the variable.
	want := prov.VarRead{Name: "A", Value: "1", State: prov.VarDefined, Source: "job variables",
		Origin: &prov.Derivation{}, Shadowed: []prov.VarDef{{Source: "global variables"}}}
	trace, err := Truthful("$A", Env{Variables: func(string) prov.VarRead { r := want; r.Name = ""; return r }})
	if err != nil || len(trace.Vars) != 1 || !reflect.DeepEqual(trace.Vars[0], want) {
		t.Errorf("Vars = %+v, %v; want %+v", trace.Vars, err, want)
	}
}

// show writes a trace on one line: the result, the variables, the comparisons.
func show(tr Trace) string {
	out := tr.Result.String()
	if tr.Reason != "" {
		out += " (" + tr.Reason + ")"
	}
	var vars []string
	for _, v := range tr.Vars {
		if v.State == prov.VarDefined {
			vars = append(vars, v.Name+"="+strconv.Quote(v.Value))
		} else {
			vars = append(vars, v.Name+" "+v.State.String())
		}
	}
	if vars != nil {
		out += "; " + strings.Join(vars, " ")
	}
	operand := func(o prov.Operand) string {
		if o.Variable != "" {
			return o.String() + "[" + o.Variable + "]"
		}
		return o.String()
	}
	for _, c := range tr.Comparisons {
		out += fmt.Sprintf("; %d %s %s %s", c.Offset, operand(c.Left), c.Op, operand(c.Right))
		if c.AsText {
			out += " as text"
		}
		out += " " + strconv.FormatBool(c.Result)
	}
	return out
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
		_, err := Truthful(tc.src, Env{Variables: defined(map[string]string{"A": "a"})})
		var u *UnsupportedError
		if !errors.As(err, &u) || u.Offset != tc.offset || !strings.Contains(u.Construct, tc.mention) {
			t.Errorf("Truthful(%q) = %v; want an *UnsupportedError at %d mentioning %q", tc.src, err, tc.offset, tc.mention)
		}
	}
	// Broken UTF-8 in a value: present? and a regexp match raise ArgumentError.
	broken := Env{Variables: defined(map[string]string{"A": "\xff"})}
	for _, src := range []string{`$A`, `$A =~ /a/`} {
		if _, err := Truthful(src, broken); err == nil {
			t.Errorf("Truthful(%q) on broken UTF-8: no error", src)
		}
	}
	// A substring test is bytewise and does not raise.
	if trace, err := Truthful(`$A =~ "x"`, broken); err != nil || trace.Result != prov.ResultFalse {
		t.Errorf("substring on broken UTF-8 = %v, %v", trace.Result, err)
	}
}
