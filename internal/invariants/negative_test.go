package invariants_test

import (
	"bytes"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/inject"
	"github.com/chussenot/gitlab-ci-tool/internal/invariants"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/simulate"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// sample runs every stage: an include, an extends and a merged override.
var sample = input{files: map[string]string{
	".gitlab-ci.yml": "include: inc.yml\njob:\n  extends: .base\n  image: golang\n  script: [make]\n",
	"inc.yml":        ".base:\n  image: alpine\n  tags: [docker]\n",
}}

// setAt returns root with the value at the dotted key path replaced by
// fn(value).
func setAt(t *testing.T, root *tree.Node, path string, fn func(*tree.Node) *tree.Node) *tree.Node {
	t.Helper()
	name, rest, nested := strings.Cut(path, ".")
	for k, v := range root.Map().All() {
		if tree.KeyString(k) != name {
			continue
		}
		var nv *tree.Node
		if nested {
			nv = setAt(t, v, rest, fn)
		} else {
			nv = fn(v)
		}
		b := root.Map().Builder()
		b.Set(k, nv)
		return root.WithMap(b.Freeze())
	}
	t.Fatalf("no %s in %s", name, root)
	return nil
}

// get returns the value at a dotted key path.
func get(t *testing.T, root *tree.Node, path string) *tree.Node {
	t.Helper()
	p, err := prov.ParsePath(path)
	if err != nil {
		t.Fatal(err)
	}
	n, ok := tree.Lookup(root, p)
	if !ok {
		t.Fatalf("no %s", path)
	}
	return n
}

// tamper runs sample and replaces the value at path in the snapshot of
// stage s (and only that one) by fn(value).
func tamper(t *testing.T, s prov.Stage, path string, fn func(*tree.Node) *tree.Node) *engine.Result {
	t.Helper()
	res := sample.run()
	for _, v := range invariants.Check(res) {
		t.Fatalf("the sample itself breaks an invariant: %v", v)
	}
	for i, sn := range res.Snapshots {
		if sn.Stage == s {
			res.Snapshots[i].Root = setAt(t, sn.Root, path, fn)
			return res
		}
	}
	t.Fatalf("no %s snapshot", s)
	return nil
}

// respec rebuilds d with changes.
func respec(d *prov.Derivation, change func(*prov.Spec)) *prov.Derivation {
	s := prov.Spec{Op: d.Op(), Stage: d.Stage(), Inputs: d.Inputs(), Shadowed: d.Shadowed(), Detail: d.Detail()}
	if sp, ok := d.Pos(); ok {
		s.Pos = &sp
	}
	change(&s)
	return prov.New(s)
}

func withDeriv(f func(*prov.Derivation) *prov.Derivation) func(*tree.Node) *tree.Node {
	return func(n *tree.Node) *tree.Node { return n.WithDerivation(f(n.Derivation())) }
}

// expect fails unless vs holds a violation of inv at path.
func expect(t *testing.T, vs []invariants.Violation, inv, path string) {
	t.Helper()
	for _, v := range vs {
		if v.Invariant == inv && v.Path == path {
			return
		}
	}
	t.Errorf("no %s violation at %q; got %v", inv, path, vs)
}

// TestCaught breaks one invariant at a time on a real run and checks that
// Check names it, at the value.
func TestCaught(t *testing.T) {
	parsed := func(t *testing.T) (*prov.Derivation, prov.Span) {
		res := sample.run()
		m, _ := res.Snapshot(prov.StageMerged)
		d := get(t, m, "job.image").Derivation().Inputs()[0] // override → winner parse
		sp, _ := d.Pos()
		return d, sp
	}
	cases := []struct {
		name, inv, path string
		stage           prov.Stage
		fn              func(*tree.Node) *tree.Node
	}{
		{"op illegal for its stage", invariants.InvDerivation, "job.script", prov.StageMerged,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) { s.Op, s.Detail, s.Inputs = prov.OpReference, nil, []*prov.Derivation{d} })
			})},
		{"derivation from a later stage", invariants.InvDerivation, "job.script", prov.StageIncluded,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return prov.New(prov.Spec{Op: prov.OpExtends, Inputs: []*prov.Derivation{d}})
			})},
		{"parse without its position", invariants.InvDerivation, "job.image", prov.StageLoaded,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) { s.Pos = nil })
			})},
		{"origin neither parse nor inject", invariants.InvOrigin, "job.image", prov.StageLoaded,
			withDeriv(func(*prov.Derivation) *prov.Derivation {
				return prov.New(prov.Spec{Op: prov.OpAlias, Inputs: []*prov.Derivation{prov.PolicyInject(prov.PolicyInjectDetail{Fixture: "x"})}})
			})},
		{"position past the document", invariants.InvPosition, "job.image", prov.StageLoaded,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) { s.Pos.End.Offset += 1000 })
			})},
		{"line and column disagree with the bytes", invariants.InvPosition, "job.image", prov.StageLoaded,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) { s.Pos.Start.Line++; s.Pos.End.Line++ })
			})},
		{"lexeme not at the span", invariants.InvLexeme, "job.image", prov.StageLoaded,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) {
					pd := s.Detail.(prov.ParseDetail)
					pd.Lexeme = "golang2"
					s.Detail = pd
				})
			})},
		{"value not read from its lexeme", invariants.InvLexeme, "job.image", prov.StageLoaded,
			func(n *tree.Node) *tree.Node {
				return tree.NewStr("python", tree.Meta{Span: n.Span(), Style: n.Style(), Deriv: n.Derivation()})
			}},
		{"override shadowing its own winner", invariants.InvOverride, "job.image", prov.StageMerged,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				w := d.Inputs()[0]
				return respec(d, func(s *prov.Spec) { s.Shadowed = []*prov.Derivation{w} })
			})},
		{"override shadowing a younger value", invariants.InvOverride, "job.image", prov.StageMerged,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				l := prov.New(prov.Spec{Op: prov.OpReference, Inputs: d.Shadowed()})
				return respec(d, func(s *prov.Spec) { s.Shadowed = []*prov.Derivation{l} })
			})},
		{"override whose loser was written where the winner was", invariants.InvOverrideSameSource, "job.image", prov.StageMerged,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				w, _ := parsed(t)
				twin := respec(w, func(*prov.Spec) {})
				return respec(d, func(s *prov.Spec) { s.Shadowed = []*prov.Derivation{twin} })
			})},
		{"override detail listing the wrong loser document", invariants.InvOverride, "job.image", prov.StageMerged,
			withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) {
					od := s.Detail.(prov.OverrideDetail)
					od.Losers = []prov.DocID{0}
					s.Detail = od
				})
			})},
		{"untouched value re-derived", invariants.InvMonotonic, "job.script", prov.StageExtended,
			withDeriv(func(d *prov.Derivation) *prov.Derivation { return respec(d, func(*prov.Spec) {}) })},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			res := tamper(t, c.stage, c.path, c.fn)
			expect(t, invariants.Check(res), c.inv, c.path)
		})
	}
}

// TestCaughtReference drops the tag's route from a resolved !reference that
// reached its job through extends.
func TestCaughtReference(t *testing.T) {
	in := input{files: map[string]string{".gitlab-ci.yml": ".x:\n  script: [x]\n.a:\n  script: !reference [.x, script]\nviaextends:\n  extends: .a\n"}}
	res := in.run()
	if vs := invariants.Check(res); len(vs) != 0 {
		t.Fatalf("the reference sample breaks invariants: %v", vs)
	}
	for i, sn := range res.Snapshots {
		if sn.Stage == prov.StageReferenced {
			res.Snapshots[i].Root = setAt(t, sn.Root, "viaextends.script", withDeriv(func(d *prov.Derivation) *prov.Derivation {
				return respec(d, func(s *prov.Spec) { s.Inputs = s.Inputs[:1] })
			}))
		}
	}
	expect(t, invariants.Check(res), invariants.InvReference, "viaextends.script")
}

// TestTwoRoutesClean: a value arriving by "<<" and by extends of the same
// template, and a reference to a reference inherited through extends, break no
// invariant (ADR-0010 rules 2 and 3).
func TestTwoRoutesClean(t *testing.T) {
	for _, src := range []string{
		".t: &t\n  image: alpine\njob:\n  <<: *t\n  extends: .t\n  script: [x]\n",
		".a:\n  script: [echo a]\n.b:\n  script: !reference [.a, script]\n.c:\n  extends: .b\njob:\n  script: !reference [.c, script]\n",
	} {
		in := input{files: map[string]string{".gitlab-ci.yml": src}}
		if vs := invariants.Check(in.run()); len(vs) != 0 {
			t.Errorf("%q breaks invariants: %v", src, vs)
		}
	}
}

// TestRefusedVariablesClean: the diagnostic the engine adds for a context whose
// variables GitLab refuses belongs to a stage the run reached, wherever it ended.
func TestRefusedVariablesClean(t *testing.T) {
	ectx, err := evalctx.Parse([]byte(`{"schema": "gitlab-ci-tool/context/v1", "pipeline": {"source": "push", "branch": "main"},
		"variables": [{"key": "MY-VAR", "value": "1", "origin": "pipeline"}]}`))
	if err != nil || ectx.VariablesError == "" {
		t.Fatal(ectx.VariablesError, err)
	}
	for _, src := range []string{"a: {script: x}", "a: {script: 1, stage: nope}", "a: {extends: b}", "a: [", ""} {
		in := input{files: map[string]string{".gitlab-ci.yml": src}, opts: engine.Options{Context: &ectx}}
		res := in.run()
		if vs := invariants.Check(res); len(vs) != 0 || !res.Diags.Incomplete() {
			t.Errorf("%q: %v\n%v", src, vs, res.Diags.All())
		}
		// GitLab does not read the configuration: its errors are not in the view.
		simulate.Run(res, simulate.Options{Context: ectx})
		view := res.Diags.GitLabView()
		if vs := invariants.Check(res); len(vs) != 0 || res.ExitCode != diag.ExitInvalid || len(view) != 1 || view[0].Code != diag.RULVariablesRefused || !view[0].Certain {
			t.Errorf("%q simulated: %v, exit %d\n%v", src, vs, res.ExitCode, res.Diags.All())
		}
	}
}

// TestInjectedClean: recorded injections that add, replace and lose to values,
// and change stages:, break no invariant, in either merge.
func TestInjectedClean(t *testing.T) {
	const src = "stages: [a]\nimage: alpine\n.t: {tags: [x]}\njob: {extends: .t, stage: a, script: [x]}\n"
	for _, merge := range []string{inject.Over, inject.Under} {
		inj, err := inject.Parse([]byte(`{"schema": "`+inject.Schema+`", "injections": [
			{"kind": "required_template", "source": "r", "merge": "`+merge+`", "content": "image: busybox\nstages: [b, a]\njob: {tags: [y], script: [z]}\n"},
			{"kind": "execution_policy", "source": "p", "merge": "`+merge+`", "content": "image: debian\nnew: {stage: a, script: [n]}\n"}]}`),
			gitlabversion.DefaultProfile())
		if err != nil {
			t.Fatal(err)
		}
		in := input{files: map[string]string{".gitlab-ci.yml": src}, opts: engine.Options{Injections: inj}}
		res := in.run()
		if vs := invariants.Check(res); len(vs) != 0 || res.ExitCode != diag.ExitValid {
			t.Errorf("%s: exit %d, %v\n%v", merge, res.ExitCode, vs, res.Diags.All())
		}
		invariants.Outputs(res)
	}
}

// TestOutputsShowProvenance: the bytes the determinism test compares carry
// the provenance, so a derivation that changed between runs would show.
func TestOutputsShowProvenance(t *testing.T) {
	res := tamper(t, prov.StageMerged, "job.script", withDeriv(func(d *prov.Derivation) *prov.Derivation {
		return respec(d, func(s *prov.Spec) { s.Pos.Start.Line++; s.Pos.End.Line++ })
	}))
	if bytes.Equal(invariants.Outputs(res), invariants.Outputs(sample.run())) {
		t.Fatal("Outputs does not show a moved position")
	}
}

// TestCaughtDiagnostics breaks the diagnostics' invariants.
func TestCaughtDiagnostics(t *testing.T) {
	t.Run("exit code", func(t *testing.T) {
		res := sample.run()
		res.ExitCode = diag.ExitInvalid
		expect(t, invariants.Check(res), invariants.InvDiag, "")
	})
	t.Run("recovered panic", func(t *testing.T) {
		res := sample.run()
		res.Diags.Add(diag.Internal(prov.StageMerged, nil))
		expect(t, invariants.Check(res), invariants.InvDiag, "")
	})
	t.Run("complete despite an unsupported include", func(t *testing.T) {
		in := input{files: map[string]string{".gitlab-ci.yml": "include:\n  remote: https://example.com/ci.yml\njob:\n  script: [make]\n"}}
		res := in.run()
		if res.Complete {
			t.Fatal("a remote include did not make the run incomplete")
		}
		if vs := invariants.Check(res); len(vs) != 0 {
			t.Fatalf("an incomplete run breaks invariants: %v", vs)
		}
		res.Complete = true
		res.ExitCode = res.Diags.ExitCode(true)
		expect(t, invariants.Check(res), invariants.InvDiag, "")
	})
	t.Run("failed run with a merged value", func(t *testing.T) {
		in := input{files: map[string]string{".gitlab-ci.yml": "job:\n  extends: .missing\n"}}
		res := in.run()
		if !res.Failed() {
			t.Fatal("the run did not fail")
		}
		if vs := invariants.Check(res); len(vs) != 0 {
			t.Fatalf("a failing run breaks invariants: %v", vs)
		}
		// List.Add demotes a second error out of the GitLab view, so what
		// is left to break is the stage bound of a stages 1-5 run.
		res.Diags.Add(diag.New(diag.YAMLSyntax, prov.Path{}, nil).WithStage(prov.StageInjected))
		expect(t, invariants.Check(res), invariants.InvDiag, "")
	})
	t.Run("nil result", func(t *testing.T) {
		expect(t, invariants.Check(nil), invariants.InvDiag, "")
	})
}

// TestCaughtStrip: Strip really erases, so the erasure test compares a tree
// without provenance.
func TestCaughtStrip(t *testing.T) {
	m := sample.run().Merged()
	s := invariants.Strip(m)
	if vs := invariants.Check(&engine.Result{Snapshots: []engine.Snapshot{{Stage: prov.StageMerged, Root: s}}, Registry: sample.run().Registry, Diags: &diag.List{}}); len(vs) == 0 {
		t.Fatal("a stripped tree passes the provenance invariants")
	}
}

// After the CI Lint's HTTP 500 the engine has still stopped (Diags.Fatal), with
// nothing in the GitLab view.
func TestLintHTTP500Clean(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"crash": {
			".gitlab-ci.yml": "include: [{local: b.yml}, {local: é.yml, inputs: {x: !!binary \"w6k=\"}}]\n",
			"é.yml":          "spec: {inputs: {x: {options: [a]}}}\n---\njob: {script: x}\n",
		},
		"answer not JSON, stopped": {".gitlab-ci.yml": "include: [{local: !!binary \"/y55bWw=\"}]\n"},
		"answer not JSON, warning": {".gitlab-ci.yml": "? !!binary \"/w==\"\n: {script: x, rules: [{when: always}]}\n"},
	} {
		t.Run(name, func(t *testing.T) {
			in := input{files: files, opts: engine.Options{Mode: include.ModeLint}}
			res := in.run()
			t.Log(res.Diags.All(), res.Diags.GitLabView())
			report(t, invariants.Check(res))
		})
	}
}
