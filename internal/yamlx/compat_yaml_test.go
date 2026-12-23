package yamlx

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// TestCompatYAMLFixtures loads the .gitlab-ci.yml of each
// testdata/compat/yaml case (a single document, no include) and compares
// the symbolised value with the oracle's `merged`, or the fatal diagnostic
// with its first error.
func TestCompatYAMLFixtures(t *testing.T) {
	files, err := filepath.Glob(filepath.Join("..", "..", "testdata", "compat", "yaml", "*.txtar"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	section := regexp.MustCompile(`(?m)^-- (.+) --$`)
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			b, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			parts := map[string]string{}
			idx := section.FindAllStringSubmatchIndex(string(b), -1)
			for i, m := range idx {
				end := len(b)
				if i+1 < len(idx) {
					end = idx[i+1][0]
				}
				parts[string(b[m[2]:m[3]])] = string(b[m[1]+1 : end])
			}
			src, ok := parts[".gitlab-ci.yml"]
			if !ok {
				t.Skip("no .gitlab-ci.yml")
			}
			// Only a single document whose loaded value is `merged`: no
			// header or second document, no include, extends or !reference.
			for _, marker := range []string{"include:", "extends:", "!reference", "spec:", "$[["} {
				if strings.Contains(src, marker) {
					t.Skipf("needs later stages (%q)", marker)
				}
			}
			for name := range parts {
				if name != ".gitlab-ci.yml" && name != "case.yaml" && !strings.HasPrefix(name, "expected/") {
					t.Skipf("has other files (%s)", name)
				}
			}
			if reason, ok := compatKnown[filepath.Base(f)]; ok {
				t.Skip(reason)
			}
			if strings.TrimSpace(src) == "" {
				t.Skip("blank content is refused before the YAML loader")
			}
			// Each recording under its Ruby (ADR-0011): the default one, and
			// expected/...+ruby-<version>.json where GitLab's answer differs.
			for name, rec := range parts {
				if !strings.HasPrefix(name, "expected/") {
					continue
				}
				ruby := gitlabversion.Current.Rubies[0]
				if _, v, ok := strings.Cut(strings.TrimSuffix(name, ".json"), "+ruby-"); ok {
					ruby = v
				}
				t.Run("ruby-"+ruby, func(t *testing.T) { checkCompatYAML(t, src, rec, ruby) })
			}
		})
	}
}

func checkCompatYAML(t *testing.T, src, rec, ruby string) {
	var exp struct {
		Errors []string        `json:"errors"`
		Merged json.RawMessage `json:"merged"`
		Stamp  struct {
			Settings map[string]int64 `json:"settings"`
		} `json:"stamp"`
	}
	if err := json.Unmarshal([]byte(rec), &exp); err != nil {
		t.Fatal(err)
	}
	prof, err := gitlabversion.DefaultProfile().WithSetting(gitlabversion.SettingRuby, ruby)
	if err != nil {
		t.Fatal(err)
	}
	if n, ok := exp.Stamp.Settings[gitlabversion.SettingMaxYAMLSizeBytes]; ok {
		prof.MaxYAMLSizeBytes = n
	}
	if n, ok := exp.Stamp.Settings[gitlabversion.SettingMaxYAMLDepth]; ok {
		prof.MaxYAMLDepth = int(n)
	}
	v, diags := compatLoad([]byte(src), prof)
	if string(exp.Merged) == "null" || len(exp.Merged) == 0 {
		if v != nil || len(diags) == 0 {
			t.Fatalf("GitLab fails (%v); the tool loads it", exp.Errors)
		}
		if got := diags[len(diags)-1].GitLab; len(exp.Errors) == 0 || got != exp.Errors[0] {
			t.Errorf("GitLab says %v; the tool %q", exp.Errors, got)
		}
		return
	}
	if v == nil {
		t.Fatalf("GitLab loads it; the tool says %v", diags)
	}
	var want, got any
	_ = json.Unmarshal(exp.Merged, &want)
	gb, _ := json.Marshal(compatJSON(v, prof.RubyAtLeast("3.4")))
	_ = json.Unmarshal(gb, &got)
	wb, _ := json.Marshal(want)
	gb, _ = json.Marshal(got)
	if string(gb) != string(wb) {
		t.Errorf("merged\n got %s\nwant %s", gb, wb)
	}
}

// compatLoad runs MultiDocYaml with the constructor and loads the content
// document ({} when there is none), as Ci::Config::Yaml::Loader does for a
// file without a header.
func compatLoad(data []byte, prof gitlabversion.Profile) (*tree.Node, []diag.Diagnostic) {
	loaded, err := Load(data, prof.MaxYAMLSizeBytes, false, ParsePiece(NewLocator(1, data), Options{Doc: 1, Profile: prof}))
	var fe *FormatError
	var ce *ConstructError
	switch {
	case errors.As(err, &fe):
		return nil, []diag.Diagnostic{fe.Diagnostic(prov.Path{}, nil)}
	case errors.As(err, &ce):
		return nil, ce.Diagnostics
	case err != nil:
		return nil, []diag.Diagnostic{diag.Internal(prov.StageLoaded, err)}
	}
	if loaded.Content < 0 {
		return tree.NewMap(nil, tree.Meta{Deriv: prov.Parse(prov.PointSpan(prov.Pos{Doc: 1, Line: 1, Col: 1}), prov.ParseDetail{Tag: "!!map"})}), nil
	}
	return loaded.Docs[loaded.Content].Load()
}

// compatKnown lists the applicable cases the YAML layer does not match,
// with the reason. It is empty: keep it for the next one.
var compatKnown = map[string]string{}

// compatJSON renders a loaded value as the oracle writes `merged`
// (Config#to_hash with keys stringified; tagged forms for what JSON cannot
// carry).
func compatJSON(n *tree.Node, ruby34 bool) any {
	switch n.Kind() {
	case tree.KindNull:
		return nil
	case tree.KindBool:
		b, _ := n.Bool()
		return b
	case tree.KindInt:
		if i, ok := n.Int(); ok {
			return json.Number(strconv.FormatInt(i, 10))
		}
		b, _ := n.BigInt()
		return map[string]any{"$bigint": b.String()}
	case tree.KindFloat:
		f, _ := n.Float()
		switch {
		case math.IsNaN(f):
			return map[string]any{"$float": "nan"}
		case math.IsInf(f, 1):
			return map[string]any{"$float": "inf"}
		case math.IsInf(f, -1):
			return map[string]any{"$float": "-inf"}
		}
		return f
	case tree.KindStr:
		s, _ := n.Str()
		return s
	case tree.KindSym:
		s, _ := n.Sym()
		if n.IsBinary() {
			s = "$bytes:" + base64.StdEncoding.EncodeToString([]byte(s))
		}
		return map[string]any{"$sym": s}
	case tree.KindBytes:
		b, _ := n.Bytes()
		if !tree.TextOf(n, ruby34).IsBinary() {
			return string(b)
		}
		return map[string]any{"$bytes": base64.StdEncoding.EncodeToString(b)}
	case tree.KindSeq:
		out := []any{}
		for _, it := range n.ItemSlice() {
			out = append(out, compatJSON(it, ruby34))
		}
		return out
	case tree.KindMap:
		out := map[string]any{}
		for k, v := range n.Map().All() {
			key := tree.KeyStringRuby(k, ruby34)
			if k.Kind() == tree.KindSym && k.IsBinary() {
				key = "$bytes:" + base64.StdEncoding.EncodeToString([]byte(key))
			}
			out[key] = compatJSON(v, ruby34)
		}
		return out
	}
	return map[string]any{"unsupported": n.String()}
}

// Psych 5.1.2 (Ruby 3.3, the default profile) needs no digit after a 0b, 0x
// or 0 prefix: Integer() then raises on "0x" and "0b", and "0_" is 0. Psych
// 5.2.2 leaves all three strings. Checked with Ruby 3.3.14 and 3.4.13.
func TestTokenizeRuby33(t *testing.T) {
	for _, c := range []struct {
		in      string
		kind33  tree.Kind
		fails33 bool
		kind34  tree.Kind
	}{
		{"0x_", 0, true, tree.KindStr},
		{"-0b_,", 0, true, tree.KindStr},
		{"0_", tree.KindInt, false, tree.KindStr},
		{"0x_1", tree.KindInt, false, tree.KindInt},
		{"07", tree.KindInt, false, tree.KindInt},
	} {
		tok, err := tokenize(c.in, false)
		if (err != nil) != c.fails33 || err == nil && tok.kind != c.kind33 {
			t.Errorf("Ruby 3.3 %q: %v %v", c.in, tok.kind, err)
		}
		if tok, err := tokenize(c.in, true); err != nil || tok.kind != c.kind34 {
			t.Errorf("Ruby 3.4 %q: %v %v", c.in, tok.kind, err)
		}
	}
}
