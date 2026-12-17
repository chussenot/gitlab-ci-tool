// Upstream: lib/gitlab/config/loader/yaml.rb
// Upstream: lib/gitlab/ci/config/external/file/base.rb

package yamlx

import (
	"bytes"
	"errors"
	"fmt"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// Mark is a libyaml position (yaml_mark_t), relative to the text parsed
// (Piece.Body). All fields are 0-based; Column and Index count characters,
// Offset bytes, and lines break as libyaml breaks them (CRLF is one). Its
// fields match libyaml.Mark's, so one converts to the other.
type Mark struct {
	Line   int
	Column int
	Index  int
	Offset int
}

// SyntaxError is Psych::SyntaxError (psych 5.2.2 lib/psych/syntax_error.rb),
// as ext/psych/psych_parser.c make_exception builds it from a libyaml parser
// error: from a *libyaml.Error e, {Problem: e.Problem, Context: e.Context,
// ContextMark: Mark(e.ContextMark), ProblemMark: Mark(e.ProblemMark),
// Offset: e.ProblemOffset}. The empty string stands for Ruby's nil in File, Problem and Context:
// libyaml never sets an empty problem or context, and GitLab never passes an
// empty filename.
type SyntaxError struct {
	// File is safe_load's filename argument. The CI loader passes none, so
	// the message reads "(<unknown>): ..." (research §A1).
	File string
	// Problem and Context are libyaml's parser->problem and parser->context.
	Problem, Context string
	// ContextMark is parser->context_mark, the position the message reports.
	// libyaml sets it for scanner errors and for parser errors that have a
	// context; otherwise it is the zero Mark, and the message says line 1
	// column 1 wherever the error is.
	ContextMark Mark
	// ProblemMark is parser->problem_mark. Psych does not report it; it is
	// kept for the tool's own, more precise, position.
	ProblemMark Mark
	// Offset is parser->problem_offset (Psych's SyntaxError#offset), set by
	// reader errors.
	Offset int
}

// Line is the 1-based line Psych reports: ContextMark.Line + 1.
func (e *SyntaxError) Line() int { return e.ContextMark.Line + 1 }

// Column is the 1-based column Psych reports: ContextMark.Column + 1.
func (e *SyntaxError) Column() int { return e.ContextMark.Column + 1 }

// Error returns Psych's message:
// "(<file>): <problem> <context> at line <L> column <C>", where a missing
// file reads <unknown> and "<problem> <context>" is the non-nil ones joined
// by one space.
func (e *SyntaxError) Error() string {
	file := e.File
	if file == "" {
		file = "<unknown>"
	}
	msg := e.Problem
	switch {
	case msg == "":
		msg = e.Context
	case e.Context != "":
		msg += " " + e.Context
	}
	return fmt.Sprintf("(%s): %s at line %d column %d", file, msg, e.Line(), e.Column())
}

// Psych exception classes the constructor raises besides SyntaxError.
const (
	ClassDisallowedClass  = "Psych::DisallowedClass"
	ClassAnchorNotDefined = "Psych::AnchorNotDefined"
	ClassBadAlias         = "Psych::BadAlias"
)

// Exception is a Psych::Exception other than SyntaxError: Class is its Ruby
// class name and Message its complete message.
type Exception struct {
	Class, Message string
}

func (e *Exception) Error() string { return e.Message }

// DisallowedClass is the error safe_load raises for a class it does not
// permit (psych lib/psych/exception.rb, action "load").
func DisallowedClass(class string) *Exception {
	return &Exception{Class: ClassDisallowedClass, Message: "Tried to load unspecified class: " + class}
}

// AnchorNotDefined is the error for an alias whose anchor is not (yet)
// defined in the document.
func AnchorNotDefined(anchor string) *Exception {
	return &Exception{Class: ClassAnchorNotDefined, Message: "An alias referenced an unknown anchor: " + anchor}
}

// ArgumentError is a Ruby ArgumentError raised while Psych builds a value
// (`!!omap`, "Cannot deserialize ..."). GitLab replaces its message.
type ArgumentError struct {
	Message string
}

func (e *ArgumentError) Error() string { return "ArgumentError: " + e.Message }

// FormatError is Gitlab::Config::Loader::FormatError (or a subclass): the
// failure Ci::Config::Yaml::Loader turns into Yaml::Result#error. Message is
// the exact text GitLab reports for the file (before an include prefixes it,
// see IncludeMessage) and Code the diagnostic it maps to.
type FormatError struct {
	Code    diag.Code
	Message string
	// Cause is the Psych error GitLab rescued, or nil.
	Cause error
}

func (e *FormatError) Error() string { return e.Message }

// Unwrap returns Cause.
func (e *FormatError) Unwrap() error { return e.Cause }

// Diagnostic returns e as a diagnostic about path and span, with e.Message as
// its GitLab message.
func (e *FormatError) Diagnostic(path prov.Path, span *prov.Span) diag.Diagnostic {
	return diag.New(e.Code, path, span).WithGitLab(e.Message)
}

// NewFormatError returns the FormatError of a code whose GitLab message is
// fixed in the registry (YAMLInvalidFormat, YAMLRawSize, YAMLParsedSize,
// YAMLDepth, YAMLInvalidSyntax), caused by cause.
func NewFormatError(c diag.Code, cause error) *FormatError {
	return &FormatError{Code: c, Message: c.Info().GitLab, Cause: cause}
}

// Rescue is the rescue table of Loader::Yaml#initialize (yaml.rb:36-46),
// applied to an error raised while parsing raw, the piece as GitLab passed it
// (Piece.Text, byte order mark included):
//
//   - *SyntaxError: "Invalid configuration format" when raw looks like HTML
//     ("(<file>): Invalid configuration format" when the error names a
//     file), otherwise Psych's message;
//   - *Exception: its message;
//   - *ArgumentError: "Invalid YAML syntax";
//   - anything else is not rescued by GitLab and is returned unchanged.
func Rescue(err error, raw []byte) error {
	var se *SyntaxError
	var ex *Exception
	var ae *ArgumentError
	switch {
	case errors.As(err, &se):
		if htmlContent(raw) {
			fe := NewFormatError(diag.YAMLInvalidFormat, err)
			if se.File != "" {
				fe.Message = "(" + se.File + "): " + fe.Message
			}
			return fe
		}
		return &FormatError{Code: diag.YAMLSyntax, Message: se.Error(), Cause: err}
	case errors.As(err, &ex):
		c := diag.YAMLSyntax
		switch ex.Class {
		case ClassDisallowedClass:
			c = diag.YAMLUnspecifiedClass
		case ClassAnchorNotDefined, ClassBadAlias:
			c = diag.YAMLUnknownAlias
		}
		return &FormatError{Code: c, Message: ex.Message, Cause: err}
	case errors.As(err, &ae):
		return NewFormatError(diag.YAMLInvalidSyntax, err)
	}
	return err
}

// htmlContent is Loader::Yaml#html_content? (yaml.rb:78-81): the first 512
// characters, downcased, contain "<!doctype html" or "<html". Only ASCII
// letters can downcase into those needles, so ASCII folding is exact.
func htmlContent(raw []byte) bool {
	n, i := 0, 0
	for i < len(raw) && n < 512 {
		_, w := utf8.DecodeRune(raw[i:])
		i += w
		n++
	}
	prefix := make([]byte, i)
	for j, c := range raw[:i] {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		prefix[j] = c
	}
	return bytes.Contains(prefix, []byte("<!doctype html")) || bytes.Contains(prefix, []byte("<html"))
}

// IncludeMessage is the error an included file reports for a load failure:
// "`<masked location>`: <message>" (external/file/base.rb:110). The root
// file's message is not prefixed (config.rb:79).
func IncludeMessage(maskedLocation, message string) string {
	return "`" + maskedLocation + "`: " + message
}
