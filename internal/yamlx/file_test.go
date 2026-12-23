package yamlx

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/source"
)

func loadFile(text string) (string, []diag.Diagnostic) {
	var reg source.Registry
	doc := reg.Register(source.NewDocument(source.KindRoot, &source.Fetched{Location: "a.yml", Bytes: []byte(text)}))
	_, n, ds := LoadUninterpolated(doc, gitlabversion.Profile{})
	if n == nil {
		return "", ds
	}
	return n.String(), ds
}

func TestLoadUninterpolated(t *testing.T) {
	if got, ds := loadFile("a: 1\na: 2\n"); got != "{a: 2}" || len(ds) != 1 || ds[0].Code != diag.LINTDuplicateKey {
		t.Errorf("duplicate keys: %s %v", got, ds)
	}
	if got, ds := loadFile("# nothing\n"); got != "{}" || len(ds) != 0 {
		t.Errorf("no document: %s %v", got, ds)
	}
	if got, ds := loadFile("---\na: 1\n---\nb: 2\n"); got != "{a: 1}" || len(ds) != 0 {
		t.Errorf("two documents: %s %v", got, ds)
	}

	// A syntax error in the second piece: GitLab's line is piece-relative,
	// the span is in the document.
	_, ds := loadFile("a: 1\n---\nb: [\n")
	if len(ds) != 1 || ds[0].Code != diag.YAMLSyntax || ds[0].Span == nil {
		t.Fatalf("syntax error: %v", ds)
	}
	if want := "(<unknown>): did not find expected node content while parsing a flow node at line 2 column 1"; ds[0].GitLab != want {
		t.Errorf("GitLab message %q, want %q", ds[0].GitLab, want)
	}
	if ds[0].Span.Start.Line != 4 {
		t.Errorf("span %v, want line 4 of the document", ds[0].Span)
	}

	var reg source.Registry
	doc := reg.Register(source.NewDocument(source.KindRoot, &source.Fetched{Location: "a.yml", Bytes: []byte("spec:\n  inputs: {}\n---\njob: {script: x}\n")}))
	h, n, ds := LoadUninterpolated(doc, gitlabversion.Profile{})
	if h.String() != "{spec: {inputs: {}}}" || n.String() != `{job: {script: "x"}}` || len(ds) != 0 {
		t.Errorf("header: %v %v %v", h, n, ds)
	}

	_, ds = loadFile("[1]\n")
	if len(ds) != 1 || ds[0].GitLab != "Invalid configuration format" {
		t.Errorf("not a hash: %v", ds)
	}
	// A U+FFFD written in the file is valid; the offset counts bytes, the BOM included.
	_, ds = loadFile("\ufeffa: \ufffd\nb: é\xff\n")
	if len(ds) != 1 || ds[0].Code != diag.YAMLInvalidUTF8 || ds[0].Span == nil || ds[0].Span.Start.Offset != 15 ||
		ds[0].Span.Start.Line != 2 || ds[0].Span.Start.Col != 5 {
		t.Errorf("invalid UTF-8: %v", ds)
	}
}

// A file without a document loads as an empty map whose span is its parse
// position, the file's first byte.
func TestEmptyFileSpan(t *testing.T) {
	var reg source.Registry
	doc := reg.Register(source.NewDocument(source.KindRoot, &source.Fetched{Location: "a.yml", Bytes: []byte("# nothing\n")}))
	_, n, _ := LoadUninterpolated(doc, gitlabversion.Profile{})
	sp, ok := n.Derivation().Pos()
	if !ok || n.Span() != sp || sp.Start.Line != 1 || sp.Start.Col != 1 {
		t.Errorf("span %v, parse position %v", n.Span(), sp)
	}
}
