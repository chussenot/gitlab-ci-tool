package yamlx

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// errorsGolden is testdata/psych_errors_golden.json: Psych::SyntaxError's
// fields and message for each input, and the message GitLab's Loader::Yaml
// reports for the same text (gen_goldens.rb).
type errorsGolden struct {
	Cases []struct {
		Synthetic bool    `json:"synthetic"`
		Input     *string `json:"input"`
		InputB64  string  `json:"input_b64"`
		File      *string `json:"file"`
		Line      int     `json:"line"`
		Column    int     `json:"column"`
		Offset    int     `json:"offset"`
		Problem   *string `json:"problem"`
		Context   *string `json:"context"`
		Message   *string `json:"message"`
		GitLab    *string `json:"gitlab"`
	} `json:"cases"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func TestSyntaxErrorGolden(t *testing.T) {
	b, err := os.ReadFile("testdata/psych_errors_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var g errorsGolden
	if err := json.Unmarshal(b, &g); err != nil {
		t.Fatal(err)
	}
	checked, rescued := 0, 0
	for _, c := range g.Cases {
		if c.Message == nil {
			continue // Psych parsed the first document without error
		}
		se := &SyntaxError{
			File: str(c.File), Problem: str(c.Problem), Context: str(c.Context),
			ContextMark: Mark{Line: c.Line - 1, Column: c.Column - 1}, Offset: c.Offset,
		}
		if got := se.Error(); got != *c.Message {
			t.Errorf("message\n got %q\nwant %q", got, *c.Message)
		}
		if se.Line() != c.Line || se.Column() != c.Column {
			t.Errorf("%q: line %d column %d", *c.Message, se.Line(), se.Column())
		}
		checked++
		if c.Synthetic {
			continue
		}
		raw := goldenInput(t, c.Input, c.InputB64)
		got := Rescue(se, raw)
		var fe *FormatError
		if !errors.As(got, &fe) {
			t.Fatalf("Rescue(%q) = %T", *c.Message, got)
		}
		if fe.Message != str(c.GitLab) {
			t.Errorf("GitLab message\n got %q\nwant %q", fe.Message, str(c.GitLab))
		}
		wantCode := diag.YAMLSyntax
		if strings.HasSuffix(str(c.GitLab), "Invalid configuration format") {
			wantCode = diag.YAMLInvalidFormat
		}
		if fe.Code != wantCode || !errors.Is(got, se) {
			t.Errorf("%q: code %s, cause %v", fe.Message, fe.Code, fe.Cause)
		}
		rescued++
	}
	if checked < 30 || rescued < 25 {
		t.Fatalf("only %d messages and %d rescues checked", checked, rescued)
	}
}

func TestRescueTable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code diag.Code
		msg  string
	}{
		{"disallowed class", DisallowedClass("Date"), diag.YAMLUnspecifiedClass, "Tried to load unspecified class: Date"},
		{"set tag", DisallowedClass("Psych::Set"), diag.YAMLUnspecifiedClass, "Tried to load unspecified class: Psych::Set"},
		{"unknown anchor", AnchorNotDefined("later"), diag.YAMLUnknownAlias, "An alias referenced an unknown anchor: later"},
		{"argument error", &ArgumentError{Message: "Cannot deserialize !!omap"}, diag.YAMLInvalidSyntax, "Invalid YAML syntax"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var fe *FormatError
			if err := Rescue(tt.err, []byte("<html>")); !errors.As(err, &fe) || fe.Code != tt.code || fe.Message != tt.msg {
				t.Fatalf("Rescue = %#v", err)
			}
			if !errors.Is(fe, tt.err) {
				t.Fatal("cause lost")
			}
			d := fe.Diagnostic(prov.Path{}, nil)
			if d.Code != tt.code || d.GitLab != tt.msg || !d.Reported {
				t.Fatalf("diagnostic %+v", d)
			}
		})
	}
	other := errors.New("undefined method 'resolve' for an instance of Hash")
	if err := Rescue(other, nil); err != other { //nolint:errorlint // identity is the point
		t.Fatalf("an exception GitLab does not rescue must pass through, got %v", err)
	}
}

func TestHTMLContent(t *testing.T) {
	// Checked against Loader::Yaml#html_content? on Ruby 3.4.13: the prefix is
	// 512 characters, not bytes.
	tests := []struct {
		in   string
		want bool
	}{
		{strings.Repeat("é", 507) + "<html", true},
		{strings.Repeat("é", 508) + "<html", false},
		{strings.Repeat("x", 507) + "<HtMl", true},
		{"\uFEFF<!DocType HTML", true},
		{"<!doctype  html", false},
		{"", false},
	}
	for _, tt := range tests {
		if got := htmlContent([]byte(tt.in)); got != tt.want {
			t.Errorf("htmlContent(%.20q…) = %v", tt.in, got)
		}
	}
}

func TestIncludeMessage(t *testing.T) {
	got := IncludeMessage("ci/a.yml", "(<unknown>): did not find expected node content while parsing a flow node at line 2 column 1")
	want := "`ci/a.yml`: (<unknown>): did not find expected node content while parsing a flow node at line 2 column 1"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestNewFormatErrorMessages(t *testing.T) {
	for c, want := range map[diag.Code]string{
		diag.YAMLRawSize:       "The provided YAML is too big",
		diag.YAMLParsedSize:    "The parsed YAML is too big",
		diag.YAMLDepth:         "The parsed YAML is too big",
		diag.YAMLInvalidFormat: "Invalid configuration format",
		diag.YAMLInvalidSyntax: "Invalid YAML syntax",
	} {
		if got := NewFormatError(c, nil).Error(); got != want {
			t.Errorf("%s: %q, want %q", c, got, want)
		}
	}
}
