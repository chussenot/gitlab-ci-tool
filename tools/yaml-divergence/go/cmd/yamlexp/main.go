// yamlexp: load one YAML file with a chosen Go library and print a canonical value
// (same format as ruby/gitlab_shim.rb#canon) or a node/position dump.
//
//	yamlexp -lib v3|v4|goccy|goccy-ordered -file F [-sorted]
//	yamlexp -lib v3node|v4node|goccyast -file F
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"unicode/utf8"

	goccy "github.com/goccy/go-yaml"
	"github.com/goccy/go-yaml/ast"
	"github.com/goccy/go-yaml/parser"
	v4 "go.yaml.in/yaml/v4"
	v3 "gopkg.in/yaml.v3"
)

var sorted bool

const budget = 3000

func jsonStr(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	out := strings.TrimSuffix(b.String(), "\n")
	out = strings.ReplaceAll(out, `\u2028`, "\u2028")
	out = strings.ReplaceAll(out, `\u2029`, "\u2029")
	return out
}

func canonStr(s string) string {
	if !utf8.ValidString(s) {
		s = strings.ToValidUTF8(s, "?")
	}
	if len(s) > 60 {
		head := strings.ToValidUTF8(s[:24], "")
		sum := sha256.Sum256([]byte(s))
		return fmt.Sprintf("%s...(bytes=%d,sha=%s)", jsonStr(head), len(s), hex.EncodeToString(sum[:])[:8])
	}
	return jsonStr(s)
}

func canonFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "+Inf"
	case math.IsInf(f, -1):
		return "-Inf"
	}
	return fmt.Sprintf("%.17g", f)
}

type kv struct{ k, v string }

func joinMap(pairs []kv) string {
	if sorted {
		sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
	}
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = p.k + ": " + p.v
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

var nodes int

func canon(v any, depth int) string {
	nodes++
	if nodes > budget {
		panic("budget")
	}
	if depth > 40 {
		return "…"
	}
	switch x := v.(type) {
	case nil:
		return "null"
	case bool:
		return fmt.Sprintf("%v", x)
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return fmt.Sprintf("int:%d", x)
	case float64:
		return "float:" + canonFloat(x)
	case float32:
		return "float:" + canonFloat(float64(x))
	case string:
		return canonStr(x)
	case []byte:
		return "<bytes>" + canonStr(string(x))
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = canon(e, depth+1)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case map[string]any:
		pairs := make([]kv, 0, len(x))
		for k, e := range x {
			pairs = append(pairs, kv{canonStr(k), canon(e, depth+1)})
		}
		if !sorted { // Go maps are unordered: always sort to be deterministic
			sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
		}
		return joinMap(pairs)
	case map[any]any:
		pairs := make([]kv, 0, len(x))
		for k, e := range x {
			pairs = append(pairs, kv{canon(k, depth+1), canon(e, depth+1)})
		}
		if !sorted {
			sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
		}
		return joinMap(pairs)
	case goccy.MapSlice:
		pairs := make([]kv, 0, len(x))
		for _, it := range x {
			pairs = append(pairs, kv{canon(it.Key, depth+1), canon(it.Value, depth+1)})
		}
		return joinMap(pairs)
	default:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Map { // other map types
			pairs := []kv{}
			for _, k := range rv.MapKeys() {
				pairs = append(pairs, kv{canon(k.Interface(), depth+1), canon(rv.MapIndex(k).Interface(), depth+1)})
			}
			sort.Slice(pairs, func(i, j int) bool { return pairs[i].k < pairs[j].k })
			return joinMap(pairs)
		}
		s := fmt.Sprintf("%v", v)
		if len(s) > 40 {
			s = s[:40]
		}
		return fmt.Sprintf("<%T:%s>", v, s)
	}
}

func canonTop(v any) (out string) {
	defer func() {
		if r := recover(); r != nil {
			if r == "budget" {
				out = fmt.Sprintf("<expanded tree too large: >%d nodes>", budget)
				return
			}
			panic(r)
		}
	}()
	return canon(v, 0)
}

func oneLine(err error) string {
	return strings.ReplaceAll(err.Error(), "\n", " | ")
}

// ---------- node dumps (positions) ----------
func kindV3(k v3.Kind) string {
	return map[v3.Kind]string{v3.DocumentNode: "doc", v3.SequenceNode: "seq", v3.MappingNode: "map", v3.ScalarNode: "scalar", v3.AliasNode: "alias"}[k]
}

func dumpV3(n *v3.Node, ind string, sb *strings.Builder) {
	val := ""
	if n.Kind == v3.ScalarNode {
		val = " " + canonStr(n.Value)
	}
	extra := ""
	if n.Anchor != "" {
		extra += " &" + n.Anchor
	}
	if n.Kind == v3.AliasNode && n.Alias != nil {
		extra += fmt.Sprintf(" -> *%s@%d:%d", n.Value, n.Alias.Line, n.Alias.Column)
	}
	fmt.Fprintf(sb, "%s%s tag=%s style=%d @%d:%d%s%s\n", ind, kindV3(n.Kind), n.Tag, n.Style, n.Line, n.Column, extra, val)
	for _, c := range n.Content {
		dumpV3(c, ind+"  ", sb)
	}
}

func kindV4(k v4.Kind) string {
	return map[v4.Kind]string{v4.DocumentNode: "doc", v4.SequenceNode: "seq", v4.MappingNode: "map", v4.ScalarNode: "scalar", v4.AliasNode: "alias"}[k]
}

func dumpV4(n *v4.Node, ind string, sb *strings.Builder) {
	val := ""
	if n.Kind == v4.ScalarNode {
		val = " " + canonStr(n.Value)
	}
	extra := ""
	if n.Anchor != "" {
		extra += " &" + n.Anchor
	}
	if n.Kind == v4.AliasNode && n.Alias != nil {
		extra += fmt.Sprintf(" -> *%s@%d:%d", n.Value, n.Alias.Line, n.Alias.Column)
	}
	fmt.Fprintf(sb, "%s%s tag=%s @%d:%d%s%s\n", ind, kindV4(n.Kind), n.Tag, n.Line, n.Column, extra, val)
	for _, c := range n.Content {
		dumpV4(c, ind+"  ", sb)
	}
}

func dumpGoccy(n ast.Node, ind string, sb *strings.Builder) {
	if n == nil || reflect.ValueOf(n).IsNil() {
		fmt.Fprintf(sb, "%s<nil>\n", ind)
		return
	}
	tk := n.GetToken()
	pos := "?"
	if tk != nil && tk.Position != nil {
		pos = fmt.Sprintf("%d:%d(off=%d)", tk.Position.Line, tk.Position.Column, tk.Position.Offset)
	}
	label := fmt.Sprintf("%T", n)
	label = strings.TrimPrefix(label, "*ast.")
	val := ""
	switch x := n.(type) {
	case *ast.StringNode:
		val = " " + canonStr(x.Value)
	case *ast.IntegerNode:
		val = fmt.Sprintf(" %v", x.Value)
	case *ast.FloatNode:
		val = fmt.Sprintf(" %v", x.Value)
	case *ast.BoolNode:
		val = fmt.Sprintf(" %v", x.Value)
	case *ast.LiteralNode:
		val = " " + canonStr(x.Value.Value)
	}
	fmt.Fprintf(sb, "%s%s @%s%s\n", ind, label, pos, val)
	switch x := n.(type) {
	case *ast.DocumentNode:
		dumpGoccy(x.Body, ind+"  ", sb)
	case *ast.MappingNode:
		for _, mv := range x.Values {
			dumpGoccy(mv, ind+"  ", sb)
		}
	case *ast.MappingValueNode:
		dumpGoccy(x.Key, ind+"  key ", sb)
		dumpGoccy(x.Value, ind+"  val ", sb)
	case *ast.SequenceNode:
		for _, e := range x.Values {
			dumpGoccy(e, ind+"  ", sb)
		}
	case *ast.AnchorNode:
		dumpGoccy(x.Name, ind+"  name ", sb)
		dumpGoccy(x.Value, ind+"  ", sb)
	case *ast.AliasNode:
		dumpGoccy(x.Value, ind+"  ref ", sb)
	case *ast.TagNode:
		dumpGoccy(x.Value, ind+"  ", sb)
	case *ast.MappingKeyNode:
		dumpGoccy(x.Value, ind+"  ", sb)
	}
}

func main() {
	lib := flag.String("lib", "v3", "")
	file := flag.String("file", "", "")
	flag.BoolVar(&sorted, "sorted", false, "sort map keys in output")
	flag.Parse()
	data, err := os.ReadFile(*file)
	if err != nil {
		fmt.Println("IOERR", err)
		os.Exit(2)
	}
	switch *lib {
	case "v3":
		var v any
		if err := v3.Unmarshal(data, &v); err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		fmt.Println(canonTop(v))
	case "v4":
		var v any
		if err := v4.Unmarshal(data, &v); err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		fmt.Println(canonTop(v))
	case "goccy":
		var v any
		if err := goccy.Unmarshal(data, &v); err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		fmt.Println(canonTop(v))
	case "goccy-ordered":
		var v any
		if err := goccy.UnmarshalWithOptions(data, &v, goccy.UseOrderedMap()); err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		fmt.Println(canonTop(v))
	case "v3node":
		var n v3.Node
		if err := v3.Unmarshal(data, &n); err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		var sb strings.Builder
		dumpV3(&n, "", &sb)
		fmt.Print(sb.String())
	case "v4node":
		var n v4.Node
		if err := v4.Unmarshal(data, &n); err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		var sb strings.Builder
		dumpV4(&n, "", &sb)
		fmt.Print(sb.String())
	case "goccyast":
		f, err := parser.ParseBytes(data, 0)
		if err != nil {
			fmt.Println("ERR " + oneLine(err))
			return
		}
		var sb strings.Builder
		for _, d := range f.Docs {
			dumpGoccy(d, "", &sb)
		}
		fmt.Print(sb.String())
	default:
		fmt.Println("unknown lib")
		os.Exit(2)
	}
}
