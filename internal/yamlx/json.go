package yamlx

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// JSON reads the first value of the JSON text src, which starts at offset base
// of the document loc locates. Each value is a parse of the place it is written
// at; the keys of an object are Symbols.
func JSON(src []byte, base int, loc *Locator) (*tree.Node, error) {
	r := &jsonReader{dec: json.NewDecoder(bytes.NewReader(src)), src: src, base: base, loc: loc}
	r.dec.UseNumber()
	return r.node()
}

// jsonReader reads the JSON text src, which starts at offset base of the
// document loc locates, into tree nodes.
type jsonReader struct {
	dec  *json.Decoder
	src  []byte
	base int
	loc  *Locator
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
