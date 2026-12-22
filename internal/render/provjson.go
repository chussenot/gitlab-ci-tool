package render

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// ProvenanceJSON renders root with the provenance of every value, as the
// `data` of `dump --provenance --format json` (wrap it with JSONEnvelope).
// It is a JSON object with two members, in this order:
//
//	{
//	  "tree": <node>,
//	  "$prov": {
//	    "documents": [ <document>, … ],
//	    "derivations": { "1": <derivation>, "2": <derivation>, … }
//	  }
//	}
//
// # Nodes
//
// Every value of the tree, map keys included, is an object whose first member
// is "$prov", the id (a positive integer) of the value's derivation, then one
// member that holds the value and says what kind it is:
//
//	{"$prov": 3, "value": <scalar>}            Null, Bool, Int, Float, Str, Sym, Bytes
//	{"$prov": 3, "items": [<node>, …]}         Seq
//	{"$prov": 3, "entries": [{"key": <node>, "value": <node>}, …]}   Map
//	{"$prov": 3, "ref": <node>}                an unresolved !reference (its payload)
//	{"$prov": 3, "template": "<source text>"}  a string with $[[ ]] blocks
//
// A scalar's <scalar> is MergedJSON's encoding: JSON null, true, a number or
// a string, and the tagged objects {"$sym": "x"}, {"$float": "inf"|"-inf"|"nan"},
// {"$bytes": "<base64>"} and {"$bigint": "<digits>"}. Map keys are NOT
// stringified (a key keeps its type, so {"$sym": "image"} and "image" differ)
// and entries stay in map order. A non-ASCII !!binary key is {"$bytes":
// "<base64>"}, its Symbol {"$sym": "$bytes:<base64>"}: the UTF-8 text would
// be another key's. An alias is followed: the node is the value
// it points to, and its "$prov" is the alias's own derivation, whose inputs
// lead to the anchored value.
//
// # Derivations
//
// Each distinct derivation reachable from the tree appears once, under its id
// as a decimal string, in the order the ids were assigned (ascending).
// Ids are assigned by one pre-order traversal: the tree in document order (a
// map entry's key before its value), and, the first time a derivation is met,
// the derivations it was built from, inputs before shadowed, depth first.
// A derivation object has these members in this order:
//
//	{"stage": "merged", "op": "override", "span": <span>|null,
//	 "detail": "<summary>"|null, "inputs": [2, 5], "shadowed": [7]}
//
// "stage" and "op" are prov.Stage and prov.Op names; "span" is where the
// operation happened (null for a value the tool or GitLab synthesises);
// "detail" is the one-line summary of prov.Detail, the wording of
// `explain` output (document ids there are written docN); "inputs" are the ids
// of the derivations of the values that contributed, "shadowed" those of the
// values this one replaced, both [] when none.
//
// A span is {"doc": <document id>, "start": {"line": L, "col": C, "offset": O},
// "end": {...}} with 1-based lines and columns (columns count code points) and
// 0-based byte offsets. "doc" is an integer id into "documents" (diagnostics,
// which stand alone, name the document instead).
//
// # Documents
//
// "documents" lists every document of docs ordered by id:
//
//	{"id": 0, "kind": "root", "display": "a.yml", "sha256": "<64 hex digits>",
//	 "included_by": null | {"doc": 0, "span": <span>, "index": 1}}
//
// "included_by" is the include edge that pulled the document in: the including
// document, the include: item in it, and the item's index in its include list.
//
// The output is indented by two spaces, depends only on its arguments, and has
// a trailing newline. Its size is linear in the number of values and
// derivations. The errors are MergedJSON's (ErrUnrepresentable).
func ProvenanceJSON(root *tree.Node, docs DocTable) ([]byte, error) {
	if root == nil {
		return nil, ErrUnrepresentable
	}
	w := &provWriter{ids: map[*prov.Derivation]int{}}
	w.sb.WriteString("{\n  \"tree\": ")
	if err := w.node(root, 1); err != nil {
		return nil, err
	}
	w.sb.WriteString(",\n  \"$prov\": {\n    \"documents\": ")
	w.documents(sortedDocs(docs))
	w.sb.WriteString(",\n    \"derivations\": ")
	w.derivations()
	w.sb.WriteString("\n  }\n}\n")
	return []byte(w.sb.String()), nil
}

type provWriter struct {
	sb    strings.Builder
	ids   map[*prov.Derivation]int // lookup only; never ranged over
	order []*prov.Derivation
}

// id returns the id of d, assigning ids to d and to what it was built from the
// first time.
func (w *provWriter) id(d *prov.Derivation) int {
	if id, ok := w.ids[d]; ok {
		return id
	}
	w.order = append(w.order, d)
	id := len(w.order)
	w.ids[d] = id
	for _, c := range d.Inputs() {
		w.id(c)
	}
	for _, c := range d.Shadowed() {
		w.id(c)
	}
	return id
}

func (w *provWriter) node(orig *tree.Node, depth int) error {
	n := orig.Resolve()
	id := w.id(orig.Derivation())
	head := `{"$prov": ` + strconv.Itoa(id) + `, `
	switch n.Kind() {
	case tree.KindSeq:
		if n.Len() == 0 {
			w.sb.WriteString(head + `"items": []}`)
			return nil
		}
		w.sb.WriteString(head)
		w.sb.WriteString(`"items": [`)
		for i, it := range n.Items() {
			if i > 0 {
				w.sb.WriteByte(',')
			}
			indentTo(&w.sb, depth+1)
			if err := w.node(it, depth+1); err != nil {
				return err
			}
		}
		indentTo(&w.sb, depth)
		w.sb.WriteString("]}")
	case tree.KindMap:
		if n.Map().Len() == 0 {
			w.sb.WriteString(head + `"entries": []}`)
			return nil
		}
		w.sb.WriteString(head)
		w.sb.WriteString(`"entries": [`)
		first := true
		for k, v := range n.Map().All() {
			if !first {
				w.sb.WriteByte(',')
			}
			first = false
			indentTo(&w.sb, depth+1)
			w.sb.WriteString(`{"key": `)
			if err := w.key(k, depth+2); err != nil {
				return err
			}
			w.sb.WriteString(`, "value": `)
			if err := w.node(v, depth+2); err != nil {
				return err
			}
			w.sb.WriteByte('}')
		}
		indentTo(&w.sb, depth)
		w.sb.WriteString("]}")
	case tree.KindRef:
		p, _ := n.RefPayload()
		w.sb.WriteString(head + `"ref": `)
		if p == nil {
			w.sb.WriteString("null")
		} else if err := w.node(p, depth); err != nil {
			return err
		}
		w.sb.WriteByte('}')
	case tree.KindTmpl:
		s, _ := n.Tmpl()
		if !utf8.ValidString(s) {
			return fmt.Errorf("%w: a string that is not valid UTF-8", errUnrepresentable)
		}
		w.sb.WriteString(head + `"template": `)
		jsonString(&w.sb, s)
		w.sb.WriteByte('}')
	default:
		w.sb.WriteString(head + `"value": `)
		if err := writeJSON(&w.sb, n, depth, false); err != nil {
			return err
		}
		w.sb.WriteByte('}')
	}
	return nil
}

// key is node, but writes a non-ASCII binary key in base64: it is another key
// than the text with the same bytes.
func (w *provWriter) key(k *tree.Node, depth int) error {
	text := tree.TextOf(k, false)
	if !text.IsBinary() {
		return w.node(k, depth)
	}
	b64 := base64.StdEncoding.EncodeToString([]byte(text.String()))
	value := `{"$bytes": "` + b64 + `"}`
	if k.Kind() == tree.KindSym {
		value = `{"$sym": "$bytes:` + b64 + `"}`
	}
	w.sb.WriteString(`{"$prov": ` + strconv.Itoa(w.id(k.Derivation())) + `, "value": ` + value + `}`)
	return nil
}

func (w *provWriter) documents(docs []DocInfo) {
	if len(docs) == 0 {
		w.sb.WriteString("[]")
		return
	}
	w.sb.WriteByte('[')
	for i, d := range docs {
		if i > 0 {
			w.sb.WriteByte(',')
		}
		w.sb.WriteString("\n      ")
		fmt.Fprintf(&w.sb, `{"id": %d, "kind": `, uint32(d.ID))
		jsonText(&w.sb, d.Kind)
		w.sb.WriteString(`, "display": `)
		jsonText(&w.sb, d.Display)
		w.sb.WriteString(`, "sha256": "` + hex.EncodeToString(d.Digest[:]) + `", "included_by": `)
		if d.IncludedBy == nil {
			w.sb.WriteString("null")
		} else {
			fmt.Fprintf(&w.sb, `{"doc": %d, "span": `, uint32(d.IncludedBy.Parent))
			idSpan(&w.sb, d.IncludedBy.Entry)
			fmt.Fprintf(&w.sb, `, "index": %d}`, d.IncludedBy.Index)
		}
		w.sb.WriteByte('}')
	}
	w.sb.WriteString("\n    ]")
}

// derivations writes the table; ids were all assigned while the tree was
// written, so w.order is complete and in id order.
func (w *provWriter) derivations() {
	if len(w.order) == 0 {
		w.sb.WriteString("{}")
		return
	}
	w.sb.WriteByte('{')
	for i, d := range w.order {
		if i > 0 {
			w.sb.WriteByte(',')
		}
		w.sb.WriteString("\n      \"" + strconv.Itoa(i+1) + `": {"stage": "` + d.Stage().String() + `", "op": "` + d.Op().String() + `", "span": `)
		if sp, ok := d.Pos(); ok && sp.IsValid() {
			idSpan(&w.sb, sp)
		} else {
			w.sb.WriteString("null")
		}
		w.sb.WriteString(`, "detail": `)
		if det := d.Detail(); det != nil {
			jsonText(&w.sb, det.String())
		} else {
			w.sb.WriteString("null")
		}
		w.sb.WriteString(`, "inputs": `)
		w.idList(d.Inputs())
		w.sb.WriteString(`, "shadowed": `)
		w.idList(d.Shadowed())
		w.sb.WriteByte('}')
	}
	w.sb.WriteString("\n    }")
}

func (w *provWriter) idList(ds []*prov.Derivation) {
	w.sb.WriteByte('[')
	for i, d := range ds {
		if i > 0 {
			w.sb.WriteString(", ")
		}
		w.sb.WriteString(strconv.Itoa(w.ids[d]))
	}
	w.sb.WriteByte(']')
}

// idSpan writes a span with the document as its integer id.
func idSpan(sb *strings.Builder, s prov.Span) {
	fmt.Fprintf(sb, `{"doc": %d, "start": `, uint32(s.Start.Doc))
	jsonPos(sb, s.Start)
	sb.WriteString(`, "end": `)
	jsonPos(sb, s.End)
	sb.WriteByte('}')
}

func jsonPos(sb *strings.Builder, p prov.Pos) {
	fmt.Fprintf(sb, `{"line": %d, "col": %d, "offset": %d}`, p.Line, p.Col, p.Offset)
}

// jsonText writes s as a JSON string after replacing invalid UTF-8 with U+FFFD,
// so that text that comes from files or the user can never make the output
// invalid JSON.
func jsonText(sb *strings.Builder, s string) {
	jsonString(sb, strings.ToValidUTF8(s, "\uFFFD"))
}
