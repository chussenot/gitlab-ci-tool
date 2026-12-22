package render

import (
	"encoding/base64"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// StageYAML renders the tree of a stage before reference resolution
// (loaded, included, extended) as YAML, for `dump --stage`. It uses the same
// Psych-exact scalar and layout rules as MergedYAML, but keeps what the later
// stages remove, and never fails: every tree the loader can produce has a
// rendering.
//
// What differs from MergedYAML, all of it deliberate and lossless (the text
// can be told apart, node by node, from the text of any different tree):
//
//   - A !reference node is written back as the tag and its payload, a
//     sequence in flow style as a user writes it: `script: !reference [.setup, script]`.
//     A payload that is not a sequence is written in its own style after the
//     tag (`!reference` then a block mapping, or `!reference scalar`).
//   - A $[[ ]] template is written as its source text, a string.
//   - Map keys are not stringified and never collapse. A Symbol key (every
//     key of a loaded tree whose source was a string) is written bare, as the
//     String scalar a user would write, quoted exactly when Psych quotes that
//     string ('1', 'on', 'null'); an Integer, Float or Boolean key is written
//     as its plain scalar (1, 1.5, true), a nil key as `null`; a String key
//     (present only in a tree that was not symbolised) is tagged `!!str`;
//     a binary key is `!!binary` and base64. Hence Symbol "1" ('1') and
//     Integer 1 (1) differ. A Sequence or Mapping key is written with the
//     explicit `? key` / `: value` form.
//   - A Symbol value keeps Psych's own form, `:name`, which differs from the
//     String ":name" (quoted).
//   - Aliases are expanded: the value at the alias is written, not `*name`.
//     Anchors, comments and explicit tags other than !reference are not
//     written.
//   - A string that is not valid UTF-8 is written as a `!binary` scalar
//     rather than rejected.
//
// Output is "---" followed by the document, ending with a newline.
func StageYAML(root *tree.Node) string {
	out, _ := emitDocumentMarks(lowerStage(root, false, false))
	return out
}

// StageYAMLProvenance is StageYAML with the annotation of ProvenanceYAML: an
// end-of-line comment per leaf. The text before the comments is StageYAML's,
// byte for byte. A !reference node is one leaf, annotated on the line where it
// ends (flow) or starts (block payload).
func StageYAMLProvenance(root *tree.Node, names DocName) string {
	out, marks := emitDocumentMarks(lowerStage(root, false, true))
	return annotate(out, marks, names)
}

// ProvenanceYAML renders root as MergedYAML does and appends to the end of the
// line of every leaf (scalar, empty collection) a comment `# <document>:<line>`
// naming where its value was written: the first origin (prov.Derivation.Origins)
// that has a position. A value without a position (synthesised by the tool or
// by GitLab) gets `# (synthesised)`. Removing the comments gives MergedYAML's
// text exactly. A block scalar's comment is on its header line (`key: | # a.yml:3`),
// since a comment on its last line would be part of the string; any other
// scalar's is on its last line. Map keys are not annotated. A leaf whose text
// contains a line break other than "\n" (U+0085, U+2028, U+2029 in a literal
// block) is left without a comment, as its lines cannot be told apart.
//
// names gives the text of a document ID; nil or "" falls back to prov.DocID's
// "doc0" form. The errors are MergedYAML's.
func ProvenanceYAML(root *tree.Node, names DocName) (string, error) {
	if root == nil {
		return "", ErrUnrepresentable
	}
	n, err := lower(root, false)
	if err != nil {
		return "", err
	}
	out, marks := emitDocumentMarks(n)
	return annotate(out, marks, names), nil
}

// annotate inserts the comment of each mark at the end of its line.
func annotate(out string, marks []mark, names DocName) string {
	var sb strings.Builder
	last := 0
	taken := -1 // insertion offset of the previous comment: one comment a line
	for _, m := range marks {
		off := m.end
		if m.block {
			off = m.start
		}
		at := len(out)
		if i := strings.IndexByte(out[off:], '\n'); i >= 0 {
			at = off + i
		}
		if at == taken || at < last || hasOtherBreak(out[m.start:min(m.end, at)]) {
			continue
		}
		sb.WriteString(out[last:at])
		sb.WriteString(" # " + originLabel(m.src, names))
		last, taken = at, at
	}
	sb.WriteString(out[last:])
	return sb.String()
}

// hasOtherBreak reports whether s holds a line break libyaml writes raw that
// is not "\n".
func hasOtherBreak(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] != '\n' && isBreakAt(s, i) {
			return true
		}
	}
	return false
}

// originLabel is `doc:line` of the first origin of n with a position.
func originLabel(n *tree.Node, names DocName) string {
	for _, o := range n.Derivation().Origins() {
		if sp, ok := o.Pos(); ok && sp.IsValid() {
			return docText(names, sp.Start.Doc) + ":" + strconv.Itoa(int(sp.Start.Line))
		}
	}
	return "(synthesised)"
}

func docText(names DocName, id prov.DocID) string {
	if names != nil {
		if s := names(id); s != "" {
			return s
		}
	}
	return id.String()
}

// lowerStage converts a stage tree to the emitter's model (see StageYAML).
// inFlow is true inside a !reference payload written in flow style, where an
// empty scalar would be read back as a string; track sets src on leaves.
func lowerStage(n *tree.Node, inFlow, track bool) *node {
	if n == nil {
		return plainScalar("null")
	}
	orig := n
	n = n.Resolve()
	var out *node
	switch n.Kind() {
	case tree.KindNull:
		if inFlow {
			out = plainScalar("null")
		} else {
			out, _ = lowerValue(n, false)
		}
	case tree.KindBool, tree.KindInt, tree.KindFloat:
		out, _ = lowerValue(n, false)
	case tree.KindSym:
		s, _ := n.Sym()
		if utf8.ValidString(s) {
			out, _ = lowerValue(n, false)
		} else {
			out, _ = stringScalar(s, true, false)
		}
	case tree.KindStr:
		s, _ := n.Str()
		out = stageString(s, false)
	case tree.KindBytes:
		b, _ := n.Bytes()
		out = stageString(string(b), true)
	case tree.KindTmpl:
		s, _ := n.Tmpl()
		out = stageString(s, false)
	case tree.KindRef:
		p, _ := n.RefPayload()
		out = lowerRef(p)
		if track {
			out.src = orig
		}
		return out
	case tree.KindSeq:
		out = &node{kind: nodeSeq}
		for _, it := range n.Items() {
			out.items = append(out.items, lowerStage(it, inFlow, track))
		}
	case tree.KindMap:
		out = &node{kind: nodeMap}
		for k, v := range n.Map().All() {
			out.entries = append(out.entries, entry{lowerStageKey(k), lowerStage(v, inFlow, track)})
		}
	default:
		out = plainScalar("null")
	}
	if track && isLeaf(out) {
		out.src = orig
	}
	return out
}

// lowerRef lowers the payload of a !reference and tags it.
func lowerRef(p *tree.Node) *node {
	var pl *node
	if p != nil && p.Resolve().Kind() == tree.KindSeq {
		pl = lowerStage(p, true, false)
		pl.flow = true
	} else {
		pl = lowerStage(p, false, false)
	}
	switch pl.kind {
	case nodeScalar:
		pl.scalar.tag = "!reference"
		pl.scalar.plain, pl.scalar.quoted = false, false
		if pl.scalar.style == styleAny {
			pl.scalar.style = stylePlain
		}
	default:
		pl.tag = "!reference"
	}
	return pl
}

// stageString is a String scalar that never fails: a string that is not valid
// UTF-8 becomes a !binary scalar.
func stageString(s string, binary bool) *node {
	if nd, err := stringScalar(s, binary, false); err == nil {
		return nd
	}
	nd, _ := stringScalar(s, true, false)
	return nd
}

// lowerStageKey lowers a map key (see StageYAML for the rules).
func lowerStageKey(k *tree.Node) *node {
	k = k.Resolve()
	switch k.Kind() {
	case tree.KindSym:
		s, _ := k.Sym()
		return stageString(s, k.IsBinary())
	case tree.KindStr:
		s, _ := k.Str()
		nd := stageString(s, false)
		if nd.scalar.tag == "" {
			nd.scalar.tag = "tag:yaml.org,2002:str"
			nd.scalar.plain, nd.scalar.quoted = false, false
			if nd.scalar.style == styleSingle {
				nd.scalar.style = stylePlain
			}
		}
		return nd
	case tree.KindBytes:
		b, _ := k.Bytes()
		return &node{scalar: scalarEvent{
			value: base64.StdEncoding.EncodeToString(b), tag: "tag:yaml.org,2002:binary", style: stylePlain,
		}}
	case tree.KindNull:
		return plainScalar("null")
	case tree.KindSeq, tree.KindMap, tree.KindRef:
		return lowerStage(k, true, false)
	}
	return lowerStage(k, false, false)
}
