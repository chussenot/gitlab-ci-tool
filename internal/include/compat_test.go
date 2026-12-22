package include_test

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/include"
	"github.com/chussenot/gitlab-ci-tool/internal/interp"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const moduleRoot = "../.."

// runCase runs the include stage on a recorded compatibility case.
func runCase(t *testing.T, c *compat.Case) *include.Result {
	t.Helper()
	fs := source.MemFS{}
	for _, f := range c.Files {
		fs[f.Name] = []byte(f.Data)
	}
	prof := gitlabversion.DefaultProfile()
	keys := make([]string, 0, len(c.Settings))
	for k := range c.Settings {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		var err error
		if prof, err = prof.WithSetting(k, c.Settings[k]); err != nil {
			t.Fatal(err)
		}
	}
	mode, err := include.ParseMode(c.Mode)
	if err != nil {
		t.Fatal(err)
	}
	return include.Process(context.Background(), include.Options{
		Entry:    c.Entry,
		Mode:     mode,
		Resolver: fs,
		// The real loader: fakeLoader does not symbolise `:include:`-style keys.
		Loader: include.ArgsLoaderFunc(func(d *source.Document, args interp.Args) (*tree.Node, []diag.Diagnostic) {
			return interp.Load(d, args, prof)
		}),
		Profile: prof,
	})
}

// gitlabErrors is the GitLab view's error messages, in order.
func gitlabErrors(l *diag.List) []string {
	var out []string
	for _, d := range l.All() {
		if d.Reported && d.IsError() {
			out = append(out, d.GitLab)
		}
	}
	return out
}

// TestRecordedCases replays every case of testdata/compat/include through the
// include stage with the test loader, and compares what this stage produces
// with GitLab's recording: the errors, validity, the merged configuration
// (before edge stages) and the include metadata. It also checks the
// provenance of every merged value.
func TestRecordedCases(t *testing.T) {
	pinText, err := os.ReadFile(filepath.Join(moduleRoot, "gitlab-pin.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	pin, err := compat.ParsePin(string(pinText))
	if err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(moduleRoot, "testdata", "compat")
	names, err := filepath.Glob(filepath.Join(root, "include", "*.txtar"))
	if err != nil {
		t.Fatal(err)
	}
	if len(names) < 43 {
		t.Fatalf("found %d include cases, want at least 43", len(names))
	}
	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			c, err := compat.LoadCase(root, name, pin)
			if err != nil {
				t.Fatal(err)
			}
			if c.Expected == nil {
				t.Skip("not recorded")
			}
			res := runCase(t, c)
			exp := c.Expected

			if !res.Complete {
				t.Errorf("result incomplete:\n%s", dumpDiags(res.Diags))
			}
			got := gitlabErrors(res.Diags)
			if fmt.Sprint(got) != fmt.Sprint(exp.Errors) || len(got) != len(exp.Errors) {
				t.Errorf("errors\n got: %q\nwant: %q\n%s", got, exp.Errors, dumpDiags(res.Diags))
			}
			if valid := len(got) == 0; valid != exp.Valid {
				t.Errorf("valid = %v, want %v", valid, exp.Valid)
			}
			if res.Failed != !exp.Valid {
				t.Errorf("Failed = %v, want %v", res.Failed, !exp.Valid)
			}

			if exp.Merged.Kind != compat.Null {
				if res.Root == nil {
					t.Fatalf("no merged root; want %v", exp.Merged)
				}
				want := withoutEdgeStages(exp.Merged, res.Root)
				gotV := toValue(tree.Erase(res.Root))
				if !gotV.Equal(want) {
					t.Errorf("merged differs:\n%s", compat.Diff(want, gotV))
				}
				checkProvenance(t, res)
			}
			if exp.Includes.Kind != compat.Null {
				gotI := includesValue(res.Graph.Includes())
				if !gotI.Equal(exp.Includes) {
					t.Errorf("includes differ:\n%s", compat.Diff(exp.Includes, gotI))
				}
			}
		})
	}
}

// withoutEdgeStages undoes what later stages add to GitLab's recording: the
// .pre and .post stages injected around a stages: list this stage has not
// touched.
func withoutEdgeStages(v compat.Value, root *tree.Node) compat.Value {
	st, ok := root.Get("stages")
	if !ok {
		return v
	}
	out := v
	out.Members = nil
	for _, m := range v.Members {
		if m.Key == "stages" {
			m.Value = toValue(tree.Erase(st))
		}
		out.Members = append(out.Members, m)
	}
	return out
}

// toValue converts an erased tree to the oracle's JSON model.
func toValue(v any) compat.Value {
	switch x := v.(type) {
	case nil:
		return compat.Value{}
	case bool:
		return compat.NewBool(x)
	case int64:
		return compat.NewNumber(strconv.FormatInt(x, 10))
	case *big.Int:
		return compat.NewNumber(x.String())
	case float64:
		return compat.NewNumber(strconv.FormatFloat(x, 'g', -1, 64))
	case string:
		return compat.NewString(x)
	case tree.Symbol:
		return compat.NewSym(string(x))
	case []any:
		items := make([]compat.Value, len(x))
		for i, it := range x {
			items[i] = toValue(it)
		}
		return compat.NewArray(items...)
	case tree.ErasedMap:
		ms := make([]compat.Member, len(x))
		for i, e := range x {
			ms[i] = compat.Member{Key: keyString(e.Key), Value: toValue(e.Value)}
		}
		return compat.NewObject(ms...)
	}
	return compat.NewString(fmt.Sprint(v))
}

func keyString(k any) string {
	switch x := k.(type) {
	case tree.Symbol:
		return string(x)
	case string:
		return x
	}
	return fmt.Sprint(k)
}

// includesValue renders include metadata as the oracle records it.
func includesValue(ins []include.Include) compat.Value {
	items := make([]compat.Value, len(ins))
	str := func(s string) compat.Value {
		if s == "" {
			return compat.Value{}
		}
		return compat.NewString(s)
	}
	for i, in := range ins {
		extra := compat.NewObject()
		if in.Extra != nil {
			root := tree.NewMap(in.Extra, tree.Meta{Deriv: prov.Parse(prov.PointSpan(prov.Pos{Line: 1, Col: 1}), prov.ParseDetail{})})
			b, err := render.MergedJSON(root, gitlabversion.DefaultProfile())
			if err == nil {
				extra, err = compat.ParseValue(b)
			}
			if err != nil {
				extra = compat.NewString(err.Error())
			}
		}
		items[i] = compat.NewObject(
			compat.Member{Key: "type", Value: compat.NewSym(in.Type)},
			compat.Member{Key: "context_project", Value: str(in.ContextProject)},
			compat.Member{Key: "context_sha", Value: str(in.ContextSHA)},
			compat.Member{Key: "location", Value: compat.NewString(in.Location)},
			compat.Member{Key: "blob", Value: str(in.Blob)},
			compat.Member{Key: "raw", Value: str(in.Raw)},
			compat.Member{Key: "extra", Value: extra},
		)
	}
	return compat.NewArray(items...)
}

func dumpDiags(l *diag.List) string {
	s := ""
	for _, d := range l.All() {
		s += "  " + d.String() + "\n"
	}
	return s
}

// checkProvenance asserts that every value of the merged tree has a valid
// derivation, and that every scalar's winning origin points at the text it
// was read from, in the right document.
func checkProvenance(t *testing.T, res *include.Result) {
	t.Helper()
	tree.Walk(res.Root, func(p prov.Path, n *tree.Node) bool {
		if err := n.Derivation().Check(); err != nil {
			t.Errorf("%s: %v", p, err)
			return true
		}
		if n.Kind() == tree.KindStr && n.Style() == prov.StylePlain {
			s, _ := n.Str()
			checkOrigin(t, res, p, n, s)
		}
		return true
	})
	// Content that included no file is returned untouched: nothing was merged.
	if d := res.Root.Derivation(); d.Op() != prov.OpIncludeMerge && (d.Op() != prov.OpParse || len(res.Graph.Includes()) > 0) {
		t.Errorf("root derivation is %s, want include-merge", d.Op())
	}
}

// checkOrigin checks that n's value was written at its parse origin.
func checkOrigin(t *testing.T, res *include.Result, p prov.Path, n *tree.Node, text string) {
	t.Helper()
	d := n.Derivation()
	for d.Op() == prov.OpOverride {
		d = d.Inputs()[0]
	}
	if d.Op() != prov.OpParse {
		t.Errorf("%s: winning derivation %s is not a parse", p, d)
		return
	}
	sp, _ := d.Pos()
	doc := res.Graph.Docs[sp.Doc()]
	if got := string(doc.Bytes[sp.Start.Offset:sp.End.Offset]); got != text {
		t.Errorf("%s: origin %s in %s reads %q, want %q", p, sp, doc.Location, got, text)
	}
}
