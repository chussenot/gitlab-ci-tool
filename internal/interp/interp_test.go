package interp

import (
	"fmt"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

func load(t *testing.T, text string) (*tree.Node, []diag.Diagnostic) {
	t.Helper()
	var reg source.Registry
	doc := reg.Register(source.NewDocument(source.KindRoot, &source.Fetched{Location: "a.yml", Bytes: []byte(text)}))
	return LoadFile(doc, gitlabversion.Profile{})
}

const hdr = "spec:\n  inputs:\n    e:\n      default: ''\n    v:\n      default: \"a b'c\"\n    n:\n      type: number\n      default: 3\n---\n"

// TestInterpolated: values keep their type when a block is the whole node,
// functions apply in order, and every value carries a valid derivation that
// records the interpolation or the default it came from.
func TestInterpolated(t *testing.T) {
	for in, want := range map[string]string{
		"job:\n  script: echo $[[ inputs.v ]]\n":                           `{job: {script: "echo a b'c"}}`,
		"job:\n  parallel: $[[ inputs.n ]]\n  script: x\n":                 `{job: {parallel: 3, script: "x"}}`,
		"job:\n  script: $[[ inputs.v | posix_escape ]]\n":                 `{job: {script: "a\\ b\\'c"}}`,
		"job:\n  script: $[[ inputs.v | truncate(1,3) | posix_escape ]]\n": `{job: {script: "\\ b\\'"}}`,
		"job:\n  script: $[[ inputs.v | split(' ') ]]\n":                   `{job: {script: ["a", "b'c"]}}`,
		"job:\n  script:\n    - x\n    - $[[ inputs.v | split(' ') ]]\n":   `{job: {script: ["x", "a", "b'c"]}}`,
		"job:\n  script: $[[ inputs.e | default('d') ]]\n":                 `{job: {script: "d"}}`,
		"job:\n  script: $[[ matrix.X ]]\n":                                `{job: {script: "$[[ matrix.X ]]"}}`,
	} {
		n, ds := load(t, hdr+in)
		if n == nil || n.String() != want || len(ds) != 0 {
			t.Errorf("%q: got %v %v, want %s", in, n, ds, want)
			continue
		}
		ops := map[prov.Op]bool{}
		tree.Walk(n, func(p prov.Path, x *tree.Node) bool {
			d := x.Derivation()
			if err := d.Check(); err != nil {
				t.Errorf("%q: %s: %v", in, p, err)
			}
			d.Walk(prov.InputEdges, func(y *prov.Derivation) bool { ops[y.Op()] = true; return true })
			return true
		})
		if in != "job:\n  script: $[[ matrix.X ]]\n" && !ops[prov.OpInterpolate] {
			t.Errorf("%q: no interpolate derivation", in)
		}
		if (in == "job:\n  script: echo $[[ inputs.v ]]\n" || in == "job:\n  parallel: $[[ inputs.n ]]\n  script: x\n") && !ops[prov.OpInputDefault] {
			t.Errorf("%q: no input-default derivation", in)
		}
	}
}

// TestErrors: GitLab's message is the first three errors joined by ", " on
// the first diagnostic; the file is not loaded.
func TestErrors(t *testing.T) {
	n, ds := load(t, "spec:\n  inputs:\n    a:\n    b:\n    c:\n    d:\n---\njob:\n  script: x\n")
	want := "`a` input: required value has not been provided, `b` input: required value has not been provided, `c` input: required value has not been provided"
	if n != nil || len(ds) != 4 || ds[0].Code != diag.INPInputRequired || ds[0].GitLab != want || ds[1].GitLab != "" {
		t.Errorf("got %v %v", n, ds)
	}
}

// TestNotChecked: what the tool cannot decide makes the file not checked.
func TestNotChecked(t *testing.T) {
	for in, feature := range map[string]string{
		"spec:\n  include: [a.yml]\n---\njob:\n  script: x\n":                                                                                                       "spec.include",
		"spec:\n  include: ''\n---\njob:\n  script: x\n":                                                                                                            "spec.include",
		"spec:\n  inputs:\n    v:\n      type: number\n      default: 0.12345678901234567\n---\nj: $[[ inputs.v ]]\n":                                               "inputs.types",
		"spec:\n  inputs:\n    n: {type: array, default: [3]}\n    v:\n      rules: [{if: '$[[ inputs.n ]]', default: a}, {default: b}]\n---\nj: $[[ inputs.v ]]\n": "expr",
		"spec:\n  inputs:\n    v:\n      rules: [{if: $inputs, default: a}, {default: b}]\n---\nj: $[[ inputs.v ]]\n":                                               "expr",
	} {
		n, ds := load(t, in)
		if n != nil || len(ds) == 0 || ds[len(ds)-1].Feature != feature || ds[len(ds)-1].Severity != diag.SeverityError {
			t.Errorf("%q: got %v %v, want TOOL %s", in, n, ds, feature)
		}
	}
}

// TestExpandVars: expand_vars reads the context's variables: a set one is
// replaced (a file variable by its content), an unset one kept and noted, a
// masked one an error.
func TestExpandVars(t *testing.T) {
	vs := vars.Collection{{Key: "A", Value: "1"}, {Key: "F", Value: "c", File: true}, {Key: "M", Value: "secret", Masked: true}}
	for def, want := range map[string]string{
		"$A ${A}x %A% $F $NOPE": `{j: "1 1x 1 c $NOPE"}`,
		"$M":                    "error in `expand_vars` function: variable expansion error: masked variables cannot be expanded",
	} {
		var reg source.Registry
		text := "spec:\n  inputs:\n    v:\n      default: '" + def + "'\n---\nj: $[[ inputs.v | expand_vars ]]\n"
		doc := reg.Register(source.NewDocument(source.KindRoot, &source.Fetched{Location: "a.yml", Bytes: []byte(text)}))
		var unset []string
		n, ds := Load(doc, Args{Variables: vs, Unset: func(name string) { unset = append(unset, name) }}, gitlabversion.Profile{})
		got := ""
		switch {
		case n != nil:
			got = n.String()
		case len(ds) > 0:
			got = ds[0].GitLab
		}
		if got != want {
			t.Errorf("%q: got %s %v, want %s", def, got, ds, want)
		}
		if n != nil && fmt.Sprint(unset) != "[NOPE]" {
			t.Errorf("%q: unset %v", def, unset)
		}
	}
}

// TestNoHeader: a file without a header is not interpolated; a block in it
// (other than a matrix one) is a LINT002 warning.
func TestNoHeader(t *testing.T) {
	n, ds := load(t, "job:\n  script: echo $[[ inputs.v ]]\n")
	if n.String() != `{job: {script: "echo $[[ inputs.v ]]"}}` || len(ds) != 1 || ds[0].Code != diag.LINTInterpolationWithoutHeader || ds[0].Path.String() != "job.script" {
		t.Errorf("got %v %v", n, ds)
	}
	if _, ds := load(t, "job:\n  script: echo $[[ matrix.X ]]\n"); len(ds) != 0 {
		t.Errorf("matrix block: %v", ds)
	}
}
