// Upstream: lib/gitlab/ci/project_config/source.rb:59-73

package engine

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx"
)

// contextDoc is the context file's ID: the root document is 0, and the
// inputs are read before either is registered.
const contextDoc prov.DocID = 1

// pipelineInputs is the `inputs:` of the synthetic wrapper include built
// from the context's pipeline inputs. GitLab YAML.dumps include_inputs with
// String keys and loads the wrapper back, so each JSON value keeps its type
// (an integer literal an Integer, any other number a Float) and every hash
// key becomes a Symbol; compact_blank drops an empty object (nil here).
// Each value is a parse of the context file, the document returned: it must
// be registered second, after the root (contextDoc).
func pipelineInputs(c *evalctx.Context) (*tree.Node, *source.Document, error) {
	if len(c.Inputs) == 0 {
		return nil, nil, nil
	}
	r := &jsonReader{dec: json.NewDecoder(bytes.NewReader(c.Inputs)), src: c.Inputs, base: c.InputsAt,
		loc: yamlx.NewLocator(contextDoc, c.File)}
	r.dec.UseNumber()
	n, err := r.node()
	if err != nil {
		return nil, nil, fmt.Errorf("context inputs: %w", err)
	}
	if n.Kind() != tree.KindMap || n.Len() == 0 {
		return nil, nil, nil
	}
	return n, &source.Document{Kind: source.KindInline, Location: "--context", Display: c.Path, Bytes: c.File}, nil
}

// jsonReader reads the JSON text src, which starts at offset base of the
// document loc locates, into tree nodes.
type jsonReader struct {
	dec  *json.Decoder
	src  []byte
	base int
	loc  *yamlx.Locator
}

// token returns the next token, its text and the offset in src it starts at.
func (r *jsonReader) token() (json.Token, string, int, error) {
	from := r.dec.InputOffset()
	tok, err := r.dec.Token()
	end := int(r.dec.InputOffset())
	text := strings.TrimLeft(string(r.src[from:end]), " \t\r\n,:")
	return tok, text, end - len(text), err
}

// meta is the meta of a value written from start to the current offset.
func (r *jsonReader) meta(start int, d prov.ParseDetail) tree.Meta {
	sp := prov.SpanOf(r.loc.Pos(r.base+start), r.loc.Pos(r.base+int(r.dec.InputOffset())))
	return tree.Meta{Span: sp, Style: d.Style, Deriv: prov.Parse(sp, d)}
}

// str is the meta of the string s written as text. A text with escapes is not
// recorded: a masked value written with them would pass the output's scrubber.
func (r *jsonReader) str(s, text string, start int) tree.Meta {
	d := prov.ParseDetail{Tag: "!!str"}
	if text == `"`+s+`"` {
		d.Lexeme, d.Style = s, prov.StyleDoubleQuoted
	}
	return r.meta(start, d)
}

// node reads the next JSON value.
func (r *jsonReader) node() (*tree.Node, error) {
	tok, text, start, err := r.token()
	if err != nil {
		return nil, err
	}
	plain := func(tag string) tree.Meta {
		return r.meta(start, prov.ParseDetail{Lexeme: text, Style: prov.StylePlain, Tag: tag})
	}
	switch t := tok.(type) {
	case nil:
		return tree.NewNull(plain("!!null")), nil
	case bool:
		return tree.NewBool(t, plain("!!bool")), nil
	case string:
		return tree.NewStr(t, r.str(t, text, start)), nil
	case json.Number:
		s := t.String()
		if !strings.ContainsAny(s, ".eE") {
			if i, err := strconv.ParseInt(s, 10, 64); err == nil {
				return tree.NewInt(i, plain("!!int")), nil
			}
			b, _ := new(big.Int).SetString(s, 10)
			return tree.NewBigInt(b, plain("!!int")), nil
		}
		f, err := strconv.ParseFloat(s, 64) // out of range: ±Inf, as Ruby's Float
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return nil, err
		}
		return tree.NewFloat(f, plain("!!float")), nil
	case json.Delim:
		if t == '[' {
			var items []*tree.Node
			for r.dec.More() {
				it, err := r.node()
				if err != nil {
					return nil, err
				}
				items = append(items, it)
			}
			_, err := r.dec.Token()
			return tree.NewSeq(items, r.meta(start, prov.ParseDetail{Style: prov.StyleFlow, Tag: "!!seq"})), err
		}
		b := tree.NewMapBuilder(0)
		for r.dec.More() {
			k, text, at, err := r.token()
			if err != nil {
				return nil, err
			}
			key := tree.NewSym(k.(string), r.str(k.(string), text, at))
			v, err := r.node()
			if err != nil {
				return nil, err
			}
			b.Set(key, v) // a later duplicate key wins, as in Ruby
		}
		_, err := r.dec.Token()
		return tree.NewMap(b.Freeze(), r.meta(start, prov.ParseDetail{Style: prov.StyleFlow, Tag: "!!map"})), err
	}
	return nil, fmt.Errorf("unexpected %v", tok)
}
