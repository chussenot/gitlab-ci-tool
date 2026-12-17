package invariants_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// originTexts names the places d's value was written, robustly to a change of
// document IDs or line numbers: the display path and the source text of each
// origin, sorted.
func originTexts(res *engine.Result, d *prov.Derivation) []string {
	var out []string
	for _, o := range d.Origins() {
		sp, ok := o.Pos()
		if !ok {
			out = append(out, "inject:"+o.String())
			continue
		}
		doc, ok := res.Registry.Get(sp.Doc())
		if !ok {
			out = append(out, "?")
			continue
		}
		out = append(out, doc.Display+"\x00"+string(doc.Bytes[sp.Start.Offset:sp.End.Offset]))
	}
	slices.Sort(out)
	return out
}

// removeEntry deletes the line of a block-sequence include item from src,
// or reports false when the entry is not one.
func removeEntry(src []byte, e include.Edge) ([]byte, bool) {
	sp := e.Entry
	oneLine := sp.Start.Line == sp.End.Line || sp.End.Line == sp.Start.Line+1 && sp.End.Col == 1
	if !sp.IsValid() || !oneLine {
		return nil, false
	}
	start := strings.LastIndexByte(string(src[:sp.Start.Offset]), '\n') + 1
	end := strings.IndexByte(string(src[sp.Start.Offset:]), '\n')
	if end < 0 {
		end = len(src)
	} else {
		end += int(sp.Start.Offset) + 1
	}
	line := strings.TrimSpace(string(src[start:end]))
	if !strings.HasPrefix(line, "- ") {
		return nil, false
	}
	return append(append([]byte(nil), src[:start]...), src[end:]...), true
}

// TestOverrideRemoval is testing.md §4's override correctness on a sample:
// for an include-merge override whose winner comes from an included file
// that includes nothing itself, re-running the engine without that include
// makes the shadowed value win.
func TestOverrideRemoval(t *testing.T) {
	sampled := 0
	for _, in := range append(caseInputs(t), generated()...) {
		res := in.run()
		if res.Graph == nil || !res.Graph.HasRoot {
			continue
		}
		inc, ok := res.Snapshot(prov.StageIncluded)
		if !ok {
			continue
		}
		perInput := 0
		tree.Walk(inc, func(p prov.Path, n *tree.Node) bool {
			if perInput >= 3 {
				return false
			}
			d := n.Derivation()
			od, ok := d.Detail().(prov.OverrideDetail)
			if d.Op() != prov.OpOverride || !ok || od.Cause != prov.OpIncludeMerge || od.Edge < 0 || od.Edge >= len(res.Graph.Edges) {
				return true
			}
			e := res.Graph.Edges[od.Edge]
			if e.Child == nil || *e.Child != od.Winner || slices.Contains(od.Losers, od.Winner) {
				return true
			}
			for _, f := range res.Graph.Edges {
				if f.Parent == od.Winner || f.Child != nil && *f.Child == od.Winner && f.Index != e.Index {
					return true // the winner includes files, or is included twice
				}
			}
			siblings := 0
			for _, f := range res.Graph.Edges {
				if f.Parent == e.Parent {
					siblings++
				}
			}
			parent, _ := res.Registry.Get(e.Parent)
			name := parent.Location
			if e.Parent == res.Graph.Root {
				name = in.opts.Entry
			}
			src, ok := in.files[name]
			if !ok || siblings < 2 {
				return true
			}
			cut, ok := removeEntry([]byte(src), e)
			if !ok {
				return true
			}
			again := in
			again.files = cloneFiles(in.files)
			again.files[name] = string(cut)
			res2 := again.run()
			inc2, ok := res2.Snapshot(prov.StageIncluded)
			if !ok {
				t.Errorf("%s: %s: no included snapshot once %s is removed", in.name, p.Dotted(), e.Location)
				return true
			}
			n2, ok := tree.Lookup(inc2, p)
			if !ok {
				t.Errorf("%s: %s is gone once the include of %s is removed", in.name, p.Dotted(), e.Location)
				return true
			}
			want := originTexts(res, d.Shadowed()[len(d.Shadowed())-1])
			if got := originTexts(res2, n2.Derivation()); !slices.Equal(got, want) {
				t.Errorf("%s: %s: once the include of %s is removed, the value comes from %q, not from the shadowed %q",
					in.name, p.Dotted(), e.Location, got, want)
			}
			sampled++
			perInput++
			return true
		})
	}
	if sampled < 20 {
		t.Errorf("only %d overrides sampled", sampled)
	}
	t.Logf("%d overrides checked by removing the winning include", sampled)
}

func cloneFiles(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
