// Upstream: app/validators/json_schema_validator.rb

package entry

import (
	"math"
	"strconv"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/jsonschema"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// JSONSchema is `json_schema: {filename:, detail_errors: true,
// hash_conversion: true, size_limit:}` (JsonSchemaValidator): the value,
// converted as a JSON round trip, is checked against the vendored schema
// GitLab loads for filename, and each json_schemer error is added on the
// attribute (ADR-0012). sizeLimit, in bytes, is 0 for none. A value the
// conversion cannot reproduce reports a TOOL diagnostic for feature.
func JSONSchema(feature, filename string, sizeLimit int) Check {
	schema := jsonschema.Get(filename)
	if sizeLimit%1024 != 0 || sizeLimit >= 1000*1024 {
		panic("entry: JSONSchema size limit not in whole KB below 1000 KB") // number_to_human_size is ported for that range only
	}
	skip := Skip(feature, "the "+filename+" JSON schema on a value JSON cannot hold, or with a rewritten oneOf error")
	return each(func(p *pass, attr string, v *tree.Node) {
		instance, ok := jsonValue(v, p.ruby34())
		if !ok {
			p.n.skip(p.ctx, attr, v, skip)
			return
		}
		if sizeLimit > 0 && jsonSize(v, p.ruby34()) > sizeLimit {
			p.add(diag.KEYLength, attr, "is too large. Maximum size allowed is "+strconv.Itoa(sizeLimit/1024)+" KiB", v)
			return
		}
		errs := schema.Validate(instance)
		for _, e := range errs {
			// format_one_of_error: reached only when two oneOf branches match,
			// which no pinned schema allows (ADR-0012); not ported.
			if e.Keyword == "oneOf" {
				p.n.skip(p.ctx, attr, v, skip)
				return
			}
		}
		for _, e := range errs {
			p.add(diag.KEYInvalid, attr, e.Message, v)
		}
	})
}

// jsonValue is Gitlab::Json.parse(Gitlab::Json.dump(value)) (Oj in rails
// mode): keys become their to_s, Symbols Strings. ok is false for a value the
// tool does not convert as Oj does: a non-finite Float, a binary String.
func jsonValue(n *tree.Node, ruby34 bool) (any, bool) {
	if isNil(n) {
		return nil, true
	}
	switch n.Kind() {
	case tree.KindBool:
		b, _ := n.Bool()
		return b, true
	case tree.KindInt:
		return jsonschema.Integer(tree.KeyStringRuby(n, ruby34)), true
	case tree.KindFloat:
		f, _ := n.Float()
		return f, !math.IsInf(f, 0) && !math.IsNaN(f)
	case tree.KindStr, tree.KindSym:
		s, _ := n.Text()
		return s, utf8.ValidString(s)
	case tree.KindSeq:
		list := []any{}
		for _, it := range n.ItemSlice() {
			v, ok := jsonValue(it, ruby34)
			if !ok {
				return nil, false
			}
			list = append(list, v)
		}
		return list, true
	case tree.KindMap:
		obj := &jsonschema.Object{}
		for k, val := range n.Map().All() {
			v, ok := jsonValue(val, ruby34)
			if !ok || k.Kind() == tree.KindBytes {
				return nil, false
			}
			obj.Set(toSRuby(k, ruby34), v)
		}
		return obj, true
	}
	return nil, false
}

// jsonSize is json_size: the bytesize of Gitlab::Json.dump(value).
// shortcut: strings are escaped as ActiveSupport's encoder does (", \, control
// characters, <, >, &, U+2028, U+2029) and floats written as Float#to_s; only
// a value within a few bytes of the limit could be judged differently from Oj.
func jsonSize(n *tree.Node, ruby34 bool) int {
	if isNil(n) {
		return 4
	}
	switch n.Kind() {
	case tree.KindStr, tree.KindSym:
		s, _ := n.Text()
		return jsonStringSize(s)
	case tree.KindSeq:
		size := 2
		for i, it := range n.ItemSlice() {
			if i > 0 {
				size++
			}
			size += jsonSize(it, ruby34)
		}
		return size
	case tree.KindMap:
		size, i := 2, 0
		for k, val := range n.Map().All() {
			if i > 0 {
				size++
			}
			i++
			size += jsonStringSize(toSRuby(k, ruby34)) + 1 + jsonSize(val, ruby34)
		}
		return size
	}
	return len(tree.KeyStringRuby(n, ruby34)) // true, false, Integer, Float#to_s
}

func jsonStringSize(s string) int {
	size := 2
	for _, r := range s {
		switch {
		case r == '"' || r == '\\' || r == '\b' || r == '\f' || r == '\n' || r == '\r' || r == '\t':
			size += 2
		case r < 0x20 || r == '<' || r == '>' || r == '&' || r == '\u2028' || r == '\u2029':
			size += 6
		default:
			size += utf8.RuneLen(r)
		}
	}
	return size
}
