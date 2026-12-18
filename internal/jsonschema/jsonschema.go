// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/schema.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/result.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/location.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/draft202012/vocab.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/draft202012/vocab/core.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/draft202012/vocab/applicator.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/draft202012/vocab/validation.rb
// Upstream: gem:json_schemer-2.4.0/lib/json_schemer/draft7/vocab.rb

// Package jsonschema is a port of the part of the json_schemer 2.4.0 gem that
// GitLab's pinned CI schemas use (ADR-0012): draft-07 and 2020-12 schemas
// with type, properties, patternProperties, additionalProperties, required,
// minLength, maxLength, pattern, items, oneOf, not and local $ref. It keeps
// json_schemer's keyword evaluation order, its `classic` output (the
// depth-first flattening of failing results, duplicates included) and its
// English message templates, so the errors are byte-exact. Loading a schema
// that uses any other keyword is an error: nothing is approximated.
//
// json_schemer is Copyright (c) 2018 David Harsha, under the MIT licence:
//
//	Permission is hereby granted, free of charge, to any person obtaining a copy
//	of this software and associated documentation files (the "Software"), to deal
//	in the Software without restriction, including without limitation the rights
//	to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
//	copies of the Software, and to permit persons to whom the Software is
//	furnished to do so, subject to the following conditions:
//
//	The above copyright notice and this permission notice shall be included in
//	all copies or substantial portions of the Software.
//
//	THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
//	IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
//	FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
//	AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
//	LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
//	OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN
//	THE SOFTWARE.
package jsonschema

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// The instance and schema values are JSON values as Ruby's JSON.parse
// returns them: nil, bool, string, Integer, float64, []any and *Object.

// Integer is a JSON integer (a Ruby Integer of any size), by its decimal text.
type Integer string

// Object is a JSON object, its keys in insertion order (a Ruby Hash).
type Object struct {
	Keys   []string
	Values []any
}

// Set is Hash#[]=: a new key is appended, an existing one keeps its place.
func (o *Object) Set(k string, v any) {
	if i := slices.Index(o.Keys, k); i >= 0 {
		o.Values[i] = v
		return
	}
	o.Keys = append(o.Keys, k)
	o.Values = append(o.Values, v)
}

// Get is Hash#fetch.
func (o *Object) Get(k string) (any, bool) {
	if i := slices.Index(o.Keys, k); i >= 0 {
		return o.Values[i], true
	}
	return nil, false
}

// Error is one entry of json_schemer's classic output.
type Error struct {
	// Keyword is the keyword whose result failed ("" for a false schema):
	// JsonSchemaValidator rewrites the message of a "oneOf" error.
	Keyword string
	// Pointer is the instance location (data_pointer).
	Pointer string
	// Message is the classic `error` text.
	Message string
}

// Schema is a loaded schema (JSONSchemer.schema).
type Schema struct {
	doc   any
	byPtr map[string]*node
	refs  []string
	root  *node
}

// The keywords the port evaluates, in json_schemer's keyword order: the order
// of the draft's vocabularies (core, applicator, validation), shared by
// draft-07 and 2020-12 for these keywords. Schema#parse sorts a schema's
// keywords by this order, unknown ones last.
var order = []string{"$ref", "oneOf", "not", "items", "properties", "patternProperties",
	"additionalProperties", "type", "maxLength", "minLength", "pattern", "required"}

// noop are keywords that produce no result or only an annotation.
var noop = []string{"$schema", "$id", "$comment", "definitions", "description", "title", "examples"}

const (
	draft7    = "http://json-schema.org/draft-07/schema#"
	draft2020 = "https://json-schema.org/draft/2020-12/schema"
)

type node struct {
	boolean        *bool
	underAdditonal bool // a false schema's parent is additionalProperties
	kws            []keyword
}

type keyword struct {
	name     string
	sub      *node
	subs     []*node
	props    []prop
	types    []string
	typeList bool
	n        int
	re       *regexp.Regexp
	text     string // pattern source, or $ref pointer
	required []string
}

type prop struct {
	name string
	re   *regexp.Regexp
	sub  *node
}

// Load parses a schema document. It fails on a keyword, a $schema, a type
// name or a pattern the port does not implement.
func Load(data []byte) (*Schema, error) {
	doc, err := decode(data)
	if err != nil {
		return nil, err
	}
	obj, ok := doc.(*Object)
	if !ok {
		return nil, errors.New("jsonschema: the root is not an object")
	}
	allowRef := true
	if ms, ok := obj.Get("$schema"); ok {
		switch ms {
		case draft2020:
		case draft7:
			allowRef = false // draft-07's $ref ignores its siblings: not ported
		default:
			return nil, fmt.Errorf("jsonschema: unsupported $schema %v", ms)
		}
	}
	s := &Schema{doc: doc, byPtr: map[string]*node{}}
	if s.root, err = s.compile(doc, "", allowRef, false); err != nil {
		return nil, err
	}
	for len(s.refs) > 0 { // resolve every $ref at load
		ptr := s.refs[0]
		s.refs = s.refs[1:]
		if _, err := s.resolve(ptr, allowRef); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (s *Schema) compile(v any, ptr string, allowRef, underAdditional bool) (*node, error) {
	if n, ok := s.byPtr[ptr]; ok {
		return n, nil
	}
	n := &node{underAdditonal: underAdditional}
	s.byPtr[ptr] = n
	if b, ok := v.(bool); ok {
		n.boolean = &b
		return n, nil
	}
	obj, ok := v.(*Object)
	if !ok {
		return nil, fmt.Errorf("jsonschema: %s: a schema must be an object or a boolean", ptr)
	}
	sub := func(name string, v any, underAdditional bool) (*node, error) {
		return s.compile(v, ptr+"/"+escape(name), allowRef, underAdditional)
	}
	for i, k := range obj.Keys {
		val := obj.Values[i]
		if slices.Contains(noop, k) {
			if (k == "$schema" || k == "$id") && ptr != "" {
				return nil, fmt.Errorf("jsonschema: %s: %s below the root is not ported", ptr, k)
			}
			if k == "definitions" {
				defs, ok := val.(*Object)
				if !ok {
					return nil, fmt.Errorf("jsonschema: %s: definitions is not an object", ptr)
				}
				for j, name := range defs.Keys {
					if _, err := s.compile(defs.Values[j], ptr+"/definitions/"+escape(name), allowRef, false); err != nil {
						return nil, err
					}
				}
			}
			continue
		}
		if !slices.Contains(order, k) || (k == "$ref" && !allowRef) {
			return nil, fmt.Errorf("jsonschema: %s: keyword %q is not ported", ptr, k)
		}
		kw := keyword{name: k}
		var err error
		switch k {
		case "$ref":
			ref, ok := val.(string)
			// A local JSON pointer; URI.decode_www_form_component is not ported.
			if !ok || !strings.HasPrefix(ref, "#") || strings.ContainsAny(ref, "%+") {
				return nil, fmt.Errorf("jsonschema: %s: only a local, unencoded $ref is ported, got %v", ptr, val)
			}
			kw.text = ref[1:]
			s.refs = append(s.refs, kw.text)
		case "oneOf":
			list, ok := val.([]any)
			if !ok {
				return nil, fmt.Errorf("jsonschema: %s: oneOf is not an array", ptr)
			}
			for j, it := range list {
				c, err := s.compile(it, ptr+"/oneOf/"+strconv.Itoa(j), allowRef, false)
				if err != nil {
					return nil, err
				}
				kw.subs = append(kw.subs, c)
			}
		case "not", "items", "additionalProperties":
			if k == "items" {
				if _, isList := val.([]any); isList {
					return nil, fmt.Errorf("jsonschema: %s: items as an array is not ported", ptr)
				}
			}
			kw.sub, err = sub(k, val, k == "additionalProperties")
		case "properties", "patternProperties":
			m, ok := val.(*Object)
			if !ok {
				return nil, fmt.Errorf("jsonschema: %s: %s is not an object", ptr, k)
			}
			for j, name := range m.Keys {
				p := prop{name: name}
				if k == "patternProperties" {
					if p.re, err = rubyRegexp(name); err != nil {
						return nil, err
					}
				}
				if p.sub, err = s.compile(m.Values[j], ptr+"/"+k+"/"+escape(name), allowRef, false); err != nil {
					return nil, err
				}
				kw.props = append(kw.props, p)
			}
		case "type":
			err = kw.setTypes(val)
		case "maxLength", "minLength":
			i, ok := val.(Integer)
			if kw.n, err = strconv.Atoi(string(i)); !ok || err != nil || kw.n < 0 {
				return nil, fmt.Errorf("jsonschema: %s: %s must be a non-negative integer", ptr, k)
			}
		case "pattern":
			kw.text, _ = val.(string)
			kw.re, err = rubyRegexp(kw.text)
		case "required":
			list, _ := val.([]any)
			for _, it := range list {
				name, ok := it.(string)
				if !ok {
					return nil, fmt.Errorf("jsonschema: %s: required holds a non-string", ptr)
				}
				kw.required = append(kw.required, name)
			}
		}
		if err != nil {
			return nil, err
		}
		n.kws = append(n.kws, kw)
	}
	slices.SortStableFunc(n.kws, func(a, b keyword) int {
		return slices.Index(order, a.name) - slices.Index(order, b.name)
	})
	return n, nil
}

func (kw *keyword) setTypes(v any) error {
	switch t := v.(type) {
	case string:
		kw.types = []string{t}
	case []any:
		kw.typeList = true
		for _, it := range t {
			s, _ := it.(string)
			kw.types = append(kw.types, s)
		}
	default:
		return fmt.Errorf("jsonschema: type must be a string or an array, got %v", v)
	}
	for _, t := range kw.types {
		if !slices.Contains([]string{"null", "boolean", "number", "integer", "string", "array", "object"}, t) {
			return fmt.Errorf("jsonschema: unknown type %q", t)
		}
	}
	return nil
}

// patternRE is the regexp syntax the port accepts: anchors, ASCII literals,
// bracket classes and the * + ? quantifiers, where Ruby's Regexp (json_schemer's
// default "ruby" resolver) and Go's agree once ^ and $ are made line anchors.
var patternRE = regexp.MustCompile(`^[\^$\[\]a-zA-Z0-9_\-*+?]*$`)

func rubyRegexp(p string) (*regexp.Regexp, error) {
	if !patternRE.MatchString(p) {
		return nil, fmt.Errorf("jsonschema: pattern %q uses syntax that is not ported", p)
	}
	return regexp.Compile("(?m)" + p)
}

// resolve is Schema#resolve_ref for a local JSON pointer.
func (s *Schema) resolve(ptr string, allowRef bool) (*node, error) {
	if n, ok := s.byPtr[ptr]; ok {
		return n, nil
	}
	v := s.doc
	for _, tok := range strings.Split(ptr, "/")[1:] {
		tok = strings.NewReplacer("~1", "/", "~0", "~").Replace(tok)
		switch c := v.(type) {
		case *Object:
			var ok bool
			if v, ok = c.Get(tok); !ok {
				return nil, fmt.Errorf("jsonschema: $ref %q does not resolve", ptr)
			}
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(c) {
				return nil, fmt.Errorf("jsonschema: $ref %q does not resolve", ptr)
			}
			v = c[i]
		default:
			return nil, fmt.Errorf("jsonschema: $ref %q does not resolve", ptr)
		}
	}
	return s.compile(v, ptr, allowRef, false)
}

// result is JSONSchemer::Result, with the error template of its source.
type result struct {
	valid        bool
	nested       []*result
	ignoreNested bool
	keyword      string
	loc          string
	msg          string // template; its first %s is the formatted instance location
}

// Validate is Schema#validate(instance, output_format: 'classic'): the
// errors in json_schemer's order, none when the instance is valid.
func (s *Schema) Validate(instance any) []Error {
	root := s.eval(s.root, instance, "")
	if root.valid {
		return nil
	}
	var out []Error
	stack := []*result{root}
	for len(stack) > 0 {
		r := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if r.ignoreNested || len(r.nested) == 0 {
			out = append(out, r.output())
			continue
		}
		before := len(stack)
		for i := len(r.nested) - 1; i >= 0; i-- {
			if !r.nested[i].valid {
				stack = append(stack, r.nested[i])
			}
		}
		if len(stack) == before {
			out = append(out, r.output())
		}
	}
	return out
}

func (r *result) output() Error {
	where := "root"
	if r.loc != "" {
		where = "`" + r.loc + "`"
	}
	return Error{Keyword: r.keyword, Pointer: r.loc, Message: strings.Replace(r.msg, "%s", where, 1)}
}

// eval is Schema#validate_instance.
func (s *Schema) eval(n *node, instance any, loc string) *result {
	if n.boolean != nil {
		r := &result{valid: *n.boolean, loc: loc, msg: "value at %s does not match schema"}
		if n.underAdditonal {
			r.msg = "object property at %s is a disallowed additional property"
		}
		return r
	}
	r := &result{valid: true, loc: loc, msg: "value at %s does not match schema"}
	evaluated := map[string]bool{} // properties and patternProperties annotations
	for i := range n.kws {
		kr := s.evalKeyword(&n.kws[i], instance, loc, evaluated)
		r.valid = r.valid && kr.valid
		r.nested = append(r.nested, kr)
	}
	return r
}

func (s *Schema) evalKeyword(kw *keyword, instance any, loc string, evaluated map[string]bool) *result {
	r := &result{valid: true, keyword: kw.name, loc: loc}
	obj, isObj := instance.(*Object)
	switch kw.name {
	case "$ref":
		return s.eval(s.byPtr[kw.text], instance, loc)
	case "oneOf":
		count := 0
		for _, sub := range kw.subs {
			sr := s.eval(sub, instance, loc)
			if sr.valid {
				count++
			}
			r.nested = append(r.nested, sr)
		}
		r.valid, r.ignoreNested = count == 1, count > 1
		r.msg = "value at %s does not match exactly one `oneOf` schema"
	case "not":
		sr := s.eval(kw.sub, instance, loc)
		r.valid, r.nested = !sr.valid, sr.nested
		r.msg = "value at %s matches `not` schema"
	case "items":
		list, ok := instance.([]any)
		if !ok {
			return r
		}
		for i, it := range list {
			sr := s.eval(kw.sub, it, loc+"/"+strconv.Itoa(i))
			r.valid = r.valid && sr.valid
			r.nested = append(r.nested, sr)
		}
		r.msg = "array items at %s do not match `items` schema"
	case "properties", "patternProperties":
		if !isObj {
			return r
		}
		for _, p := range kw.props {
			for i, k := range obj.Keys {
				if (p.re == nil && k != p.name) || (p.re != nil && !p.re.MatchString(k)) {
					continue
				}
				evaluated[k] = true
				sr := s.eval(p.sub, obj.Values[i], loc+"/"+escape(k))
				r.valid = r.valid && sr.valid
				r.nested = append(r.nested, sr)
			}
		}
		r.msg = "object properties at %s do not match corresponding `" + kw.name + "` schemas"
	case "additionalProperties":
		if !isObj {
			return r
		}
		for i, k := range obj.Keys {
			if !evaluated[k] {
				sr := s.eval(kw.sub, obj.Values[i], loc+"/"+escape(k))
				r.valid = r.valid && sr.valid
				r.nested = append(r.nested, sr)
			}
		}
		r.msg = "object properties at %s do not match `additionalProperties` schema"
	case "type":
		r.valid = slices.ContainsFunc(kw.types, func(t string) bool { return validType(t, instance) })
		if kw.typeList {
			quoted := make([]string, len(kw.types))
			for i, t := range kw.types {
				quoted[i] = strconv.Quote(t) // Array#inspect of plain names
			}
			r.msg = "value at %s is not one of the types: [" + strings.Join(quoted, ", ") + "]"
		} else {
			r.msg = map[string]string{"null": "value at %s is not null", "boolean": "value at %s is not a boolean",
				"number": "value at %s is not a number", "integer": "value at %s is not an integer",
				"string": "value at %s is not a string", "array": "value at %s is not an array",
				"object": "value at %s is not an object"}[kw.types[0]]
		}
	case "maxLength", "minLength":
		str, ok := instance.(string)
		if !ok {
			return r
		}
		size := utf8.RuneCountInString(str) // String#size counts characters
		if kw.name == "maxLength" {
			r.valid, r.msg = size <= kw.n, "string length at %s is greater than: "+strconv.Itoa(kw.n)
		} else {
			r.valid, r.msg = size >= kw.n, "string length at %s is less than: "+strconv.Itoa(kw.n)
		}
	case "pattern":
		if str, ok := instance.(string); ok {
			r.valid = kw.re.MatchString(str)
		}
		r.msg = "string at %s does not match pattern: " + kw.text
	case "required":
		if !isObj {
			return r
		}
		var missing []string
		for _, k := range kw.required {
			if !slices.Contains(obj.Keys, k) {
				missing = append(missing, k)
			}
		}
		r.valid = len(missing) == 0
		r.msg = "object at %s is missing required properties: " + strings.Join(missing, ", ")
	}
	return r
}

// validType is Type#valid_type.
func validType(t string, v any) bool {
	switch t {
	case "null":
		return v == nil
	case "boolean":
		_, ok := v.(bool)
		return ok
	case "number":
		_, isInt := v.(Integer)
		_, isFloat := v.(float64)
		return isInt || isFloat
	case "integer":
		if _, ok := v.(Integer); ok {
			return true
		}
		f, ok := v.(float64)
		return ok && math.Floor(f) == f
	case "string":
		_, ok := v.(string)
		return ok
	case "array":
		_, ok := v.([]any)
		return ok
	case "object":
		_, ok := v.(*Object)
		return ok
	}
	return false
}

// escape is Location.escape_json_pointer_token.
func escape(tok string) string {
	return strings.NewReplacer("~", "~0", "/", "~1").Replace(tok)
}

// decode parses JSON into the value model, keeping key order; a repeated
// key keeps its first place and its last value, as Ruby's JSON.parse does.
func decode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("jsonschema: trailing data after the document")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		if t == '[' {
			list := []any{}
			for dec.More() {
				v, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				list = append(list, v)
			}
			_, err := dec.Token()
			return list, err
		}
		obj := &Object{}
		for dec.More() {
			k, err := dec.Token()
			if err != nil {
				return nil, err
			}
			v, err := decodeValue(dec)
			if err != nil {
				return nil, err
			}
			obj.Set(k.(string), v)
		}
		_, err := dec.Token()
		return obj, err
	case json.Number:
		if strings.ContainsAny(string(t), ".eE") {
			return t.Float64()
		}
		return Integer(t), nil
	}
	return tok, nil
}
