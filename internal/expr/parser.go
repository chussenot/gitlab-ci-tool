// Upstream: lib/gitlab/ci/pipeline/expression/parser.rb
// Upstream: lib/gitlab/ci/pipeline/expression/statement.rb

package expr

import (
	"errors"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/untrusted"
)

// node is one built lexeme of the parse tree.
type node struct {
	tok                  token
	lit                  Value // a string, null, boolean or pattern literal
	left, right, operand *node
}

// Statement is a parsed expression (Expression::Statement#parse_tree).
type Statement struct {
	src  string
	root *node
}

// Parse lexes and parses src as Statement#parse_tree does. A *SyntaxError is
// an expression GitLab rejects; an *UnsupportedError is one the tool cannot
// judge.
func Parse(src string) (*Statement, error) {
	toks, err := tokenize(src)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 {
		return nil, &SyntaxError{Msg: "Gitlab::Ci::Pipeline::Expression::Statement::StatementError"}
	}
	rpn, err := toRPN(toks)
	if err != nil {
		return nil, err
	}
	root, err := build(rpn)
	if err != nil {
		return nil, err
	}
	return &Statement{src: src, root: root}, nil
}

// toRPN is Parser#tokens_rpn, the shunting-yard pass. It checks only the
// stack discipline, so `$A "a" ==` and `== $A "a"` are accepted, as in GitLab.
func toRPN(toks []token) ([]token, error) {
	var out []token
	var ops []*token
	top := func() *token {
		if len(ops) == 0 {
			return nil
		}
		return ops[len(ops)-1]
	}
	pop := func() { out = append(out, *top()); ops = ops[:len(ops)-1] }
	for i := range toks {
		t := &toks[i]
		switch t.lx.class {
		case classValue:
			out = append(out, *t)
		case classLogical:
			for t.lx.consume(top()) {
				pop()
			}
			ops = append(ops, t)
		case classOpen, classUnary:
			ops = append(ops, t)
		case classClose:
			for t.lx.consume(top()) {
				pop()
			}
			if top() == nil {
				return nil, &SyntaxError{Msg: "Unmatched parenthesis"}
			}
			ops = ops[:len(ops)-1] // the parenthesis_open
		}
	}
	for len(ops) > 0 {
		pop()
	}
	return out, nil
}

// build is Parser#tree: it builds each token in RPN order, so errors come in
// the order GitLab raises them.
func build(rpn []token) (*node, error) {
	var res []*node
	pop := func() *node {
		if len(res) == 0 {
			return nil
		}
		n := res[len(res)-1]
		res = res[:len(res)-1]
		return n
	}
	for _, t := range rpn {
		switch t.lx.class {
		case classValue:
			n, err := buildValue(t)
			if err != nil {
				return nil, err
			}
			res = append(res, n)
		case classUnary:
			operand := pop()
			if operand == nil {
				return nil, &SyntaxError{Msg: "Invalid operand"}
			}
			res = append(res, &node{tok: t, operand: operand})
		case classLogical:
			right, left := pop(), pop()
			if left == nil {
				return nil, &SyntaxError{Msg: "Invalid left operand"}
			}
			if right == nil {
				return nil, &SyntaxError{Msg: "Invalid right operand"}
			}
			res = append(res, &node{tok: t, left: left, right: right})
		default:
			return nil, &SyntaxError{Msg: "Unprocessable token found in parse tree: " + t.lx.name}
		}
	}
	switch {
	case len(res) > 1:
		return nil, &SyntaxError{Msg: "Unreachable nodes in parse tree"}
	case len(res) < 1:
		return nil, &SyntaxError{Msg: "Empty parse tree"}
	}
	return res[0], nil
}

// buildValue is Lexeme::<Value>.build.
func buildValue(t token) (*node, error) {
	n := &node{tok: t}
	switch t.lx.name {
	case "string":
		n.lit = StringValue(t.group)
	case "boolean":
		n.lit = BoolValue(t.text == "true")
	case "pattern":
		re, err := pattern(t.text)
		switch {
		case errors.Is(err, untrusted.ErrInvalid):
			return nil, &SyntaxError{Msg: "Invalid regular expression!"}
		case err != nil:
			return nil, &UnsupportedError{Construct: "a regular expression RE2 may treat differently: " + t.text, Offset: t.off}
		}
		n.lit = Value{kind: Regexp, re: re}
	}
	return n, nil
}

// pattern is Lexeme::Pattern.new(s).evaluate: `\/` unescaped, then
// RubySyntax.fabricate!.
func pattern(s string) (*untrusted.Regexp, error) {
	return untrusted.FromRubySyntax(strings.ReplaceAll(s, `\/`, `/`))
}
