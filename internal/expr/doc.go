// Package expr is GitLab's CI expression language (`rules:if`,
// `include:rules:if`, input `rules:if`): Gitlab::Ci::Pipeline::Expression's
// lexer, shunting-yard parser and evaluator, ported literally, with Ruby
// truthiness, ActiveSupport's present? and RE2 regular expressions
// (rubycompat/untrusted).
//
// What it reproduces is checked against the real Ruby
// (testdata/recorded.json, written by testdata/probe.rb). What it does not
// reproduce is an *UnsupportedError, never a guess: a regular expression
// whose RE2 behaviour the tool cannot decide, an operation Ruby answers with
// a NoMethodError or ArgumentError (a regexp compared with a non-regexp,
// `=~ true`, a regexp on the left of `=~`, broken UTF-8), and input values
// other than nil, strings, booleans and numbers, which Env cannot express.
//
// Use:
//
//	ok, err := expr.Valid(src)                // ExpressionValidator
//	keep, err := expr.Truthful(src, expr.Env{ // Clause::If
//		Variables: collection.Lookup,
//	})
//
// It is layer L1.
package expr
