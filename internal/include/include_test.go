package include_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

type runOpt func(*include.Options)

func lint(o *include.Options) { o.Mode = include.ModeLint }

func setting(name, value string) runOpt {
	return func(o *include.Options) {
		p, err := gitlabversion.DefaultProfile().WithSetting(name, value)
		if err != nil {
			panic(err)
		}
		o.Profile = p
	}
}

func run(t *testing.T, files map[string]string, opts ...runOpt) *include.Result {
	t.Helper()
	fs := source.MemFS{}
	for k, v := range files {
		fs[k] = []byte(v)
	}
	o := include.Options{Resolver: fs, Loader: fakeLoader{}}
	for _, f := range opts {
		f(&o)
	}
	return include.Process(context.Background(), o)
}

// erased renders the merged root compactly for comparisons.
func erased(n *tree.Node) string {
	if n == nil {
		return "<nil>"
	}
	return n.String()
}

func extended(l *diag.List) []diag.Diagnostic {
	var out []diag.Diagnostic
	for _, d := range l.All() {
		if !d.Reported {
			out = append(out, d)
		}
	}
	return out
}

func codes(ds []diag.Diagnostic) []diag.Code {
	out := make([]diag.Code, len(ds))
	for i, d := range ds {
		out[i] = d.Code
	}
	return out
}

// TestForms covers include forms and messages the recordings do not.
func TestForms(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		opts  []runOpt
		errs  []string
		root  string // erased merged root, when no error
	}{
		{
			name:  "null include is no include; pipeline drops the key",
			files: map[string]string{".gitlab-ci.yml": "include:\njob:\n  script: x\n"},
			root:  `{job: {script: "x"}}`,
		},
		{
			name:  "null include in lint mode keeps the key",
			files: map[string]string{".gitlab-ci.yml": "include:\njob:\n  script: x\n"},
			opts:  []runOpt{lint},
			root:  `{include: nil, job: {script: "x"}}`,
		},
		{
			name:  "empty list in lint mode keeps the key",
			files: map[string]string{".gitlab-ci.yml": "include: []\njob:\n  script: x\n"},
			opts:  []runOpt{lint},
			root:  `{include: [], job: {script: "x"}}`,
		},
		{
			name: "nested empty list is deleted by the includer",
			files: map[string]string{
				".gitlab-ci.yml": "include: a.yml\njob:\n  script: x\n",
				"a.yml":          "include: [~]\na:\n  script: a\n",
			},
			opts: []runOpt{lint},
			root: `{a: {script: "a"}, job: {script: "x"}}`,
		},
		{
			name:  "number in a list",
			files: map[string]string{".gitlab-ci.yml": "include: [a.yml, 1]\n", "a.yml": "a: {script: x}\n"},
			errs:  []string{"Each include must be a hash or a string"},
		},
		{
			name:  "empty local",
			files: map[string]string{".gitlab-ci.yml": "include:\n  - local: ''\n"},
			errs:  []string{"`{\"local\":\"\"}` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component`"},
		},
		{
			name:  "empty string entry",
			files: map[string]string{".gitlab-ci.yml": "include: ''\n"},
			errs:  []string{"`{\"local\":\"\"}` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component`"},
		},
		{
			name:  "null local",
			files: map[string]string{".gitlab-ci.yml": "include:\n  - local:\n    foo: 1\n"},
			errs:  []string{"`{\"local\":null,\"foo\":1}` does not have a valid subkey for include. Valid subkeys are: `local`, `project`, `remote`, `template`, `artifact`, `component`"},
		},
		{
			name:  "number local is to_s'd and fails the extension check",
			files: map[string]string{".gitlab-ci.yml": "include:\n  local: 5\n"},
			errs:  []string{"Included file `5` does not have YAML extension!"},
		},
		{
			name:  "list local is inspected",
			files: map[string]string{".gitlab-ci.yml": "include:\n  local: [a.yml]\n"},
			errs:  []string{"Included file `[\"a.yml\"]` does not have YAML extension!"},
		},
		{
			name:  "upper-case extension",
			files: map[string]string{".gitlab-ci.yml": "include: A.YAML\n", "A.YAML": "a: {script: x}\n"},
			root:  `{a: {script: "x"}}`,
		},
		{
			name:  "extension alone is not a name",
			files: map[string]string{".gitlab-ci.yml": "include: ci/.yml\n"},
			errs:  []string{"Included file `ci/.yml` does not have YAML extension!"},
		},
		{
			name:  "directory with a YAML name does not exist",
			files: map[string]string{".gitlab-ci.yml": "include: ci.yml\n", "ci.yml/a.yml": "a: 1\n"},
			errs:  []string{"Local file `ci.yml` does not exist!"},
		},
		{
			name:  "several leading slashes",
			files: map[string]string{".gitlab-ci.yml": "include: ///a.yml\n", "a.yml": "a: {script: x}\n"},
			root:  `{a: {script: "x"}}`,
		},
		{
			name:  "pipeline entry comments only",
			files: map[string]string{".gitlab-ci.yml": "# nothing\n"},
			errs:  []string{"Included file `.gitlab-ci.yml` contains no configuration!"},
		},
		{
			name:  "lint entry comments only is an empty configuration",
			files: map[string]string{".gitlab-ci.yml": "# nothing\n"},
			opts:  []runOpt{lint},
			root:  `{}`,
		},
		{
			name:  "lint entry empty",
			files: map[string]string{".gitlab-ci.yml": "  \n"},
			opts:  []runOpt{lint},
			errs:  []string{"Please provide content of .gitlab-ci.yml"},
		},
		{
			name:  "lint entry YAML error is unprefixed",
			files: map[string]string{".gitlab-ci.yml": "job:\n  script: [echo\n"},
			opts:  []runOpt{lint},
			errs:  []string{"(<unknown>): did not find expected ',' or ']' while parsing a flow sequence at line 2 column 11"},
		},
		{
			name:  "lint entry not a hash",
			files: map[string]string{".gitlab-ci.yml": "- a\n"},
			opts:  []runOpt{lint},
			errs:  []string{"Invalid configuration format"},
		},
		{
			name:  "pipeline entry not a hash",
			files: map[string]string{".gitlab-ci.yml": "- a\n"},
			errs:  []string{"`.gitlab-ci.yml`: Invalid configuration format"},
		},
		{
			name:  "pipeline entry missing",
			files: map[string]string{"other.yml": "a: 1\n"},
			errs:  []string{"Local file `.gitlab-ci.yml` does not exist!"},
		},
		{
			name:  "pipeline entry without YAML extension",
			files: map[string]string{"ci.txt": "a: 1\n"},
			opts:  []runOpt{func(o *include.Options) { o.Entry = "ci.txt" }},
			errs:  []string{"Included file `ci.txt` does not have YAML extension!"},
		},
		{
			name: "YAML error two levels down names only the failing file",
			files: map[string]string{
				".gitlab-ci.yml": "include: a.yml\n",
				"a.yml":          "include: b.yml\n",
				"b.yml":          "x: [\n",
			},
			errs: []string{"`b.yml`: (<unknown>): did not find expected node content while parsing a flow node at line 2 column 1"},
		},
		{
			name: "size limit applies per include list",
			files: map[string]string{
				".gitlab-ci.yml": "include: a.yml\n",
				"a.yml":          "include: b.yml\na: {script: x}\n",
				"b.yml":          "b: {script: x}\n",
			},
			// Each list holds one small file (an 80-byte slot); the tree
			// holds three.
			opts: []runOpt{setting("ci_max_total_yaml_size_bytes", "80")},
			root: `{b: {script: "x"}, a: {script: "x"}}`,
		},
		{
			name:  "N includes with a limit of N is valid",
			files: map[string]string{".gitlab-ci.yml": "include: [a.yml, a.yml]\n", "a.yml": "a: {script: x}\n"},
			opts:  []runOpt{setting("ci_max_includes", "2")},
			root:  `{a: {script: "x"}}`,
		},
		{
			name:  "N+1 includes with a limit of N",
			files: map[string]string{".gitlab-ci.yml": "include: [a.yml, a.yml, a.yml]\n", "a.yml": "a: {script: x}\n"},
			opts:  []runOpt{setting("ci_max_includes", "2")},
			errs:  []string{"Maximum of 2 nested includes are allowed!"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := run(t, tt.files, tt.opts...)
			got := gitlabErrors(res.Diags)
			if !slices.Equal(got, tt.errs) {
				t.Fatalf("errors\n got: %q\nwant: %q\n%s", got, tt.errs, dumpDiags(res.Diags))
			}
			if tt.errs == nil {
				if g := erased(res.Root); g != tt.root {
					t.Errorf("root\n got: %s\nwant: %s", g, tt.root)
				}
				if !res.Complete || res.Failed {
					t.Errorf("Complete %v Failed %v", res.Complete, res.Failed)
				}
			} else if !res.Failed {
				t.Error("Failed is false")
			}
		})
	}
}

// TestExtraKeys: an unknown key next to local: is accepted and lands in the
// metadata's extra.
func TestExtraKeys(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include:\n  - local: /a.yml\n    foo: 1\n",
		"a.yml":          "a: {script: x}\n",
	})
	if errs := gitlabErrors(res.Diags); errs != nil {
		t.Fatal(errs)
	}
	ins := res.Graph.Includes()
	if len(ins) != 1 || ins[0].Location != "a.yml" || ins[0].Extra == nil || ins[0].Extra.Len() != 1 {
		t.Fatalf("includes %+v", ins)
	}
	if v, _ := ins[0].Extra.Get("foo"); v == nil || v.String() != "1" {
		t.Errorf("extra %v", v)
	}
}

// TestTemplates: a template is read from the bundle, its metadata is GitLab's
// (no blob, a raw URL on gitlab.com, empty extra), and a local include inside
// it has no project.
func TestTemplates(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include:\n  - template: Bash.gitlab-ci.yml\n    ref: ignored\n",
	})
	if errs := gitlabErrors(res.Diags); errs != nil {
		t.Fatal(errs)
	}
	ins := res.Graph.Includes()
	if len(ins) != 1 || ins[0].Type != "template" || ins[0].Blob != "" || ins[0].Extra == nil || ins[0].Extra.Len() != 0 ||
		ins[0].Raw != "https://gitlab.com/gitlab-org/gitlab/-/raw/master/lib/gitlab/ci/templates/Bash.gitlab-ci.yml" {
		t.Fatalf("includes %+v", ins)
	}
	if _, ok := res.Root.Get("build1"); !ok {
		t.Error("the template's job build1 is not in the merged configuration")
	}
	for include, want := range map[string]string{
		"{template: Jobs/Build.yml}":                           "Template file `Jobs/Build.yml` is not a valid location!",
		"{template: Nope.gitlab-ci.yml}":                       "Included file `Nope.gitlab-ci.yml` is empty or does not exist!",
		"{template: 5}":                                        "Included file `5` needs to be a string",
		"{template: Bash}":                                     "Included file `Bash` does not have YAML extension!",
		"{template: Verify/Browser-Performance.gitlab-ci.yml}": "Included file `Verify/Browser-Performance.gitlab-ci.yml` is empty or does not exist!",
	} {
		r := run(t, map[string]string{".gitlab-ci.yml": "include: " + include + "\n"})
		if got := gitlabErrors(r.Diags); len(got) != 1 || got[0] != want {
			t.Errorf("%s: errors %q, want %q", include, got, want)
		}
	}
}

// TestUnsupported: every out-of-scope form yields its own TOOL001, and a fact
// the context does not give RUL007; the include is skipped and the result is
// incomplete.
func TestUnsupported(t *testing.T) {
	tests := []struct {
		include string
		feature string
	}{
		{"{local: a.yml, rules: [{changes: {paths: [a.yml], compare_to: main}}]}", ""},
		{"{local: a.yml, rules: [{exists: {paths: [a.yml], project: g/p}}]}", "include.rules"},
		{"{local: a.yml, inputs: {x: 1}}", "include.inputs"},
	}
	for _, tt := range tests {
		t.Run(tt.include, func(t *testing.T) {
			res := run(t, map[string]string{
				".gitlab-ci.yml": "include: " + tt.include + "\njob: {script: x}\n",
				"a.yml":          "a: {script: x}\n",
			})
			var tools []diag.Diagnostic
			for _, d := range res.Diags.All() {
				if d.Code.Info().Incomplete {
					tools = append(tools, d)
				}
			}
			if len(tools) != 1 || tools[0].Feature != tt.feature || (tt.feature == "") != (tools[0].Code == diag.RULMissingFact) {
				t.Fatalf("incomplete diagnostics %v, want one for %q\n%s", tools, tt.feature, dumpDiags(res.Diags))
			}
			if !tools[0].Path.Equal(prov.KeyPath("include")) || tools[0].Span == nil {
				t.Errorf("%s at %s %v", tools[0].Code, tools[0].Path, tools[0].Span)
			}
			if res.Complete {
				t.Error("result complete")
			}
			if got := erased(res.Root); got != `{job: {script: "x"}}` {
				t.Errorf("root %s: the include was not skipped", got)
			}
		})
	}
}

// TestTemplatePathRaises: a template name that fails the path check raises
// in pass 2, before any file of its list is loaded: pipeline creation fails
// with the catch-all error alone; the CI Lint has no result (TOOL001).
func TestTemplatePathRaises(t *testing.T) {
	files := map[string]string{
		".gitlab-ci.yml": "include: [missing.yml, {template: '%2e%2e/Bash.gitlab-ci.yml'}]\njob: {script: x}\n",
	}
	res := run(t, files)
	if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"Undefined error (00000000000000000000000000)"}) || res.Root != nil || !res.Complete {
		t.Errorf("pipeline: GitLab view %q, root %v, complete %v\n%s", got, res.Root, res.Complete, dumpDiags(res.Diags))
	}
	res = run(t, files, lint)
	if got := gitlabErrors(res.Diags); len(got) > 0 || res.Complete {
		t.Errorf("lint: GitLab view %q, complete %v\n%s", got, res.Complete, dumpDiags(res.Diags))
	}
}

// TestFirstErrorOfFirstFile: the GitLab view holds the first error of the
// first invalid file; the extended view holds every error found, with the
// include chain.
func TestFirstErrorOfFirstFile(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: [missing1.yml, missing2.yml]\n",
	})
	if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"Local file `missing1.yml` does not exist!"}) {
		t.Fatalf("GitLab view %q", got)
	}
	ext := extended(res.Diags)
	if len(ext) != 1 || ext[0].GitLab != "Local file `missing2.yml` does not exist!" {
		t.Fatalf("extended view %v", ext)
	}
	if !ext[0].Path.Equal(prov.KeyPath("include").Index(1)) || ext[0].Span == nil {
		t.Errorf("second error at %s", ext[0].Path)
	}
}

// TestNestedErrorRaisesFirst: a nested list raises while its includer's list
// is still being verified, before the errors collected on earlier siblings
// (research/includes.md §1.5, derived from verifier.rb's loop order).
func TestNestedErrorRaisesFirst(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: [missing.yml, a.yml]\n",
		"a.yml":          "include: gone.yml\na: {script: x}\n",
	})
	if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"Local file `gone.yml` does not exist!"}) {
		t.Fatalf("GitLab view %q\n%s", got, dumpDiags(res.Diags))
	}
	d := res.Diags.All()[0]
	if len(d.Related) != 1 || d.Related[0].Label != "included from .gitlab-ci.yml" || !d.Related[0].Path.Equal(prov.KeyPath("include").Index(1)) {
		t.Errorf("chain %+v", d.Related)
	}
	if !strings.Contains(d.Message, ".gitlab-ci.yml → a.yml → gone.yml") {
		t.Errorf("message %q lacks the chain", d.Message)
	}
	if ext := extended(res.Diags); len(ext) != 1 || ext[0].GitLab != "Local file `missing.yml` does not exist!" {
		t.Errorf("extended %v", ext)
	}
	// Recovery for the extended view: missing.yml is skipped, and a.yml is
	// merged without its missing nested file.
	if got := erased(res.Root); got != `{a: {script: "x"}}` {
		t.Errorf("recovered root %s", got)
	}
}

// TestCycleAndDuplicate: GitLab expands a cycle until the limit; the tool
// adds LINT006 and LINT007 to the extended view.
func TestCycleAndDuplicate(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: [a.yml, b.yml, b.yml]\n",
		"a.yml":          "include: a.yml\n",
		"b.yml":          "b: {script: x}\n",
	})
	if got := gitlabErrors(res.Diags); !slices.Equal(got, []string{"Maximum of 150 nested includes are allowed!"}) {
		t.Fatalf("GitLab view %q", got)
	}
	cs := codes(extended(res.Diags))
	if slices.Index(cs, diag.LINTIncludeCycle) < 0 || slices.Index(cs, diag.LINTDuplicateInclude) < 0 {
		t.Errorf("extended codes %v", cs)
	}
	n := 0
	for _, c := range cs {
		if c == diag.LINTIncludeCycle {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%d LINT006, want 1", n)
	}
	if len(res.Graph.Edges) != 151 {
		t.Errorf("%d edges, want 151 (the limit plus the one that broke it)", len(res.Graph.Edges))
	}
	if res.Root != nil {
		t.Error("root after the include limit")
	}
}

// TestGraph: edges follow GitLab's expandset order (direct includes first),
// carry the entry's span and point at the loaded documents; the pipeline
// wrapper is not an edge.
func TestGraph(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include:\n  - a.yml\n  - local: b.yml\n",
		"a.yml":          "include: c.yml\na: {script: a}\n",
		"b.yml":          "b: {script: b}\n",
		"c.yml":          "c: {script: c}\n",
	})
	g := res.Graph
	if !g.HasRoot || g.Docs[g.Root].Kind != source.KindRoot || g.Docs[g.Root].Location != ".gitlab-ci.yml" {
		t.Fatalf("root %v", g.Root)
	}
	var locs []string
	for _, e := range g.Edges {
		locs = append(locs, e.Location)
		if e.Status != include.EdgeLoaded || e.Child == nil {
			t.Errorf("edge %s: %s", e.Location, e.Status)
			continue
		}
		child := g.Docs[*e.Child]
		if child.Location != e.Location || child.Kind != source.KindLocal {
			t.Errorf("edge %s -> doc %s", e.Location, child.Location)
		}
		if !e.Entry.IsValid() || e.Entry.Doc() != e.Parent {
			t.Errorf("edge %s: entry span %s, parent %s", e.Location, e.Entry, e.Parent)
		}
		parent := g.Docs[e.Parent]
		text := string(parent.Bytes[e.Entry.Start.Offset:e.Entry.End.Offset])
		if !strings.Contains(text, strings.TrimSuffix(e.Location, ".yml")) {
			t.Errorf("edge %s: entry text %q", e.Location, text)
		}
	}
	if want := []string{"a.yml", "b.yml", "c.yml"}; !slices.Equal(locs, want) {
		t.Errorf("edges %v, want %v", locs, want)
	}
	if g.Edges[2].Parent != *g.Edges[0].Child {
		t.Error("c.yml's parent is not a.yml")
	}
	if g.Edges[1].Index != 1 || !g.Edges[1].Path.Equal(prov.KeyPath("include").Index(1)) {
		t.Errorf("b.yml index %d path %s", g.Edges[1].Index, g.Edges[1].Path)
	}
	// Documents load depth-first: root, a, c, b.
	var docs []string
	for _, d := range g.Docs {
		docs = append(docs, d.Location)
	}
	if want := []string{".gitlab-ci.yml", "a.yml", "c.yml", "b.yml"}; !slices.Equal(docs, want) {
		t.Errorf("docs %v, want %v", docs, want)
	}
	if chain := g.Chain(*g.Edges[2].Child); len(chain) != 2 || chain[0].Location != "a.yml" {
		t.Errorf("chain of c.yml %v", chain)
	}
}

// TestLintGraph: in lint mode the entry is the root document too, and the
// include count is the same.
func TestLintGraph(t *testing.T) {
	res := run(t, map[string]string{".gitlab-ci.yml": "include: a.yml\n", "a.yml": "a: {script: a}\n"}, lint)
	g := res.Graph
	if !g.HasRoot || g.Docs[g.Root].Kind != source.KindRoot || len(g.Edges) != 1 || g.Edges[0].Parent != g.Root {
		t.Fatalf("graph %+v", g)
	}
}

// TestProvenance: overrides name the include that supplied the winner and
// the documents involved; merged maps and the root are include-merges.
func TestProvenance(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: [a.yml, b.yml]\njob:\n  image: root\n",
		"a.yml":          "job:\n  image: a\n  tags: [a]\n  script: a\n",
		"b.yml":          "job:\n  script: b\n",
	})
	if errs := gitlabErrors(res.Diags); errs != nil {
		t.Fatal(errs)
	}
	g := res.Graph
	docOf := func(loc string) prov.DocID {
		for _, d := range g.Docs {
			if d.Location == loc {
				return d.ID
			}
		}
		t.Fatalf("no document %s", loc)
		return 0
	}
	root, a, b := docOf(".gitlab-ci.yml"), docOf("a.yml"), docOf("b.yml")

	// The root: include-merge of a, b and the entry, with their edges.
	d := res.Root.Derivation()
	if err := d.Check(); err != nil {
		t.Fatal(err)
	}
	det, ok := d.Detail().(prov.IncludeMergeDetail)
	if d.Op() != prov.OpIncludeMerge || !ok {
		t.Fatalf("root derivation %s", d)
	}
	if !slices.Equal(det.Docs, []prov.DocID{a, b, root}) || !slices.Equal(det.Edges, []int{0, 1, -1}) {
		t.Errorf("root detail %+v", det)
	}

	job, _ := res.Root.Get("job")
	if job.Derivation().Op() != prov.OpIncludeMerge {
		t.Errorf("job derivation %s", job.Derivation())
	}
	// image: the entry overrode a.yml.
	img, _ := job.Get("image")
	od, ok := img.Derivation().Detail().(prov.OverrideDetail)
	if img.Derivation().Op() != prov.OpOverride || !ok || od.Winner != root || !slices.Equal(od.Losers, []prov.DocID{a}) || od.Edge != -1 || od.Cause != prov.OpIncludeMerge {
		t.Errorf("image derivation %s", img.Derivation())
	}
	// script: b.yml (edge 1) overrode a.yml.
	sc, _ := job.Get("script")
	od, ok = sc.Derivation().Detail().(prov.OverrideDetail)
	if !ok || od.Winner != b || od.Edge != 1 || !slices.Equal(od.Losers, []prov.DocID{a}) {
		t.Errorf("script derivation %s", sc.Derivation())
	}
	if s, _ := sc.Str(); s != "b" {
		t.Errorf("script %q", s)
	}
	// tags: only in a.yml, shared untouched.
	tags, _ := job.Get("tags")
	if tags.Derivation().Op() != prov.OpParse || tags.Span().Doc() != a {
		t.Errorf("tags derivation %s", tags.Derivation())
	}
	// Key order: first definition wins the position.
	var keys []string
	for k := range job.Map().Keys() {
		keys = append(keys, tree.KeyString(k))
	}
	if want := []string{"image", "tags", "script"}; !slices.Equal(keys, want) {
		t.Errorf("job keys %v, want %v", keys, want)
	}
}

// TestDuplicateDocuments: a file included twice is registered twice, and the
// later copy wins.
func TestDuplicateDocuments(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: [a.yml, b.yml, a.yml]\n",
		"a.yml":          "x: a\n",
		"b.yml":          "x: b\n",
	})
	g := res.Graph
	if len(g.Docs) != 4 || *g.Edges[0].Child == *g.Edges[2].Child {
		t.Fatalf("docs %d, edges %+v", len(g.Docs), g.Edges)
	}
	x, _ := res.Root.Get("x")
	od := x.Derivation().Detail().(prov.OverrideDetail)
	if od.Winner != *g.Edges[2].Child || od.Edge != 2 {
		t.Errorf("x derivation %s", x.Derivation())
	}
}

// TestDiagnosticsAreRegistered: every diagnostic the stage records has a
// valid stage and code (List.Add panics otherwise), and fatal ones carry the
// include stage or the load stage.
func TestDiagnosticsAreRegistered(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: [1, {}, {local: a, remote: b}, a.txt, gone.yml, empty.yml, bad.yml, list.yml]\n",
		"empty.yml":      "\n",
		"bad.yml":        "a: [\n",
		"list.yml":       "- a\n",
	})
	var got []string
	for _, d := range res.Diags.All() {
		got = append(got, fmt.Sprintf("%s@%s", d.Code, d.Stage))
		if d.Stage != prov.StageIncluded && d.Stage != prov.StageLoaded {
			t.Errorf("%s at stage %s", d.Code, d.Stage)
		}
	}
	want := []string{
		"INC001@included", "INC002@included", "INC003@included",
		"INC007@included", "SRC001@included", "SRC005@included", "YAML001@loaded", "YAML002@loaded",
	}
	if !slices.Equal(got, want) {
		t.Errorf("diagnostics\n got: %v\nwant: %v", got, want)
	}
	if n := len(gitlabErrors(res.Diags)); n != 1 {
		t.Errorf("%d GitLab-view errors, want 1", n)
	}
}

// fetchOnly hides the listing capability of the resolver it wraps.
type fetchOnly struct{ r source.Resolver }

func (f fetchOnly) Fetch(ctx context.Context, req source.Request) (*source.Fetched, error) {
	return f.r.Fetch(ctx, req)
}

// TestWildcardWithoutLister: a resolver that cannot list leaves a wildcard
// unsupported (TOOL001) and skips it.
func TestWildcardWithoutLister(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: 'ci/*.yml'\njob: {script: x}\n",
		"ci/a.yml":       "a: {script: x}\n",
	}, func(o *include.Options) { o.Resolver = fetchOnly{o.Resolver} })
	var feats []string
	for _, d := range res.Diags.All() {
		if d.Code == diag.TOOLUnsupported {
			feats = append(feats, d.Feature)
		}
	}
	if len(feats) != 1 || feats[0] != "include.local.wildcard" || res.Complete {
		t.Fatalf("features %v, complete %v", feats, res.Complete)
	}
}

// TestWildcardProvenance: an expanded wildcard's files are separate edges,
// in byte order, whose entry is the wildcard as written.
func TestWildcardProvenance(t *testing.T) {
	res := run(t, map[string]string{
		".gitlab-ci.yml": "include: '/ci/**/*.yml'\njob: {script: x}\n",
		"ci/b.yml":       "b: {script: x}\n",
		"ci/a/x.yml":     "x: {script: x}\n",
		"ci/B.yml":       "B: {script: x}\n",
	})
	var locs []string
	for _, e := range res.Graph.Edges {
		locs = append(locs, e.Location)
	}
	if got := strings.Join(locs, " "); got != "ci/B.yml ci/a/x.yml ci/b.yml" {
		t.Fatalf("edges %q\n%s", got, dumpDiags(res.Diags))
	}
}

// In lint mode a blank entry document becomes the empty Hash
// (`@config.first || {}`; pipeline mode rejects it as an empty include): an
// empty map is kept as loaded, with its provenance; nil or false becomes a
// new empty map whose span is its parse position, 1:1 of the entry.
func TestBlankEntryRoot(t *testing.T) {
	for _, mode := range []include.Mode{include.ModeLint} {
		for _, loaded := range []string{"{}", "false"} {
			var node *tree.Node
			loader := include.LoaderFunc(func(doc *source.Document) (*tree.Node, []diag.Diagnostic) {
				sp := prov.SpanOf(prov.Pos{Doc: doc.ID, Line: 1, Col: 1}, prov.Pos{Doc: doc.ID, Line: 1, Col: 1 + int32(len(loaded)), Offset: int32(len(loaded))})
				m := tree.Meta{Span: sp, Deriv: prov.Parse(sp, prov.ParseDetail{Lexeme: loaded, Tag: "!!bool"})}
				if loaded == "false" {
					node = tree.NewBool(false, m)
				} else {
					m.Deriv = prov.Parse(sp, prov.ParseDetail{Tag: "!!map", Style: prov.StyleFlow})
					node = tree.NewMap(nil, m)
				}
				return node, nil
			})
			res := include.Process(context.Background(), include.Options{
				Resolver: source.MemFS{".gitlab-ci.yml": []byte(loaded + "\n")}, Loader: loader, Mode: mode,
			})
			if res.Root == nil || res.Root.Kind() != tree.KindMap || res.Root.Len() != 0 {
				t.Fatalf("%v %s: root %v %v", mode, loaded, res.Root, res.Diags)
			}
			if loaded == "{}" && res.Root != node {
				t.Errorf("%v: the loaded empty map was replaced", mode)
			}
			sp, _ := res.Root.Derivation().Pos()
			if res.Root.Span() != sp || !sp.IsValid() {
				t.Errorf("%v %s: root span %v, parse position %v", mode, loaded, res.Root.Span(), sp)
			}
		}
	}
}

func withVars(c vars.Collection) runOpt { return func(o *include.Options) { o.Variables = c } }

// TestRulesAndVariables: include locations expand the context's variables,
// include:rules decide which includes load, skipped includes are edges with
// the deciding rule, and unset variables are listed in one info diagnostic.
func TestRulesAndVariables(t *testing.T) {
	files := map[string]string{
		".gitlab-ci.yml": `include:
  - $DIR/a.yml
  - {local: b.yml, rules: [{if: $NOPE}]}
  - {local: c.yml, rules: [{if: '$DIR == "ci"', when: never}]}
  - {local: d.yml, rules: [{exists: [ci/*.yml]}]}
job: {script: x}
`,
		"ci/a.yml": "a: {script: a}\n",
		"b.yml":    "b: {script: b}\n",
		"c.yml":    "c: {script: c}\n",
		"d.yml":    "d: {script: d}\n",
	}
	res := run(t, files, withVars(vars.Collection{{Key: "DIR", Value: "ci"}}))
	if !res.Complete {
		t.Fatalf("incomplete\n%s", dumpDiags(res.Diags))
	}
	if got := erased(res.Root); got != `{a: {script: "a"}, d: {script: "d"}, job: {script: "x"}}` {
		t.Errorf("root %s", got)
	}
	var got []string
	for _, e := range res.Graph.Edges {
		got = append(got, fmt.Sprintf("%s %s %s %q", e.Location, e.Status, e.Rule, e.Written))
	}
	want := []string{
		`b.yml skipped  ""`,
		`c.yml skipped rules[0] ""`,
		`ci/a.yml loaded  "$DIR/a.yml"`,
		`d.yml loaded  ""`,
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("edges\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var unset []string
	for _, d := range res.Diags.All() {
		if d.Code == diag.LINTUnsetVariables {
			unset = append(unset, d.Message)
		}
	}
	if len(unset) != 1 || !strings.HasSuffix(unset[0], ": NOPE") {
		t.Errorf("unset diagnostics %q", unset)
	}
}

// TestMaskedLocation: a masked variable's value never reaches a message.
func TestMaskedLocation(t *testing.T) {
	res := run(t, map[string]string{".gitlab-ci.yml": "include: $SECRET.yml\n"},
		withVars(vars.Collection{{Key: "SECRET", Value: "hunter2", Masked: true}}))
	msgs := gitlabErrors(res.Diags)
	if len(msgs) != 1 || strings.Contains(msgs[0], "hunter2") || msgs[0] != "Local file `xxxxxxx.yml` does not exist!" {
		t.Errorf("messages %q", msgs)
	}
}
