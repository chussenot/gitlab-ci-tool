// Upstream: lib/gitlab/config/loader/yaml.rb

package yamlx

// Gitlab::Config::Loader::Yaml on one piece of text (a document chunk that
// MultiDocYaml split off): Yaml.new runs YAML.safe_load with
// permitted_classes [Symbol, Tags::Reference], permitted_symbols [] and
// aliases: true; load_raw! applies the size limits and requires a Hash;
// load! symbolises the keys.

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/gitlabversion"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
	"github.com/chussenot/gitlab-ci-tool/internal/yamlx/libyaml"
)

// GitLab's messages for the load stage (lib/gitlab/config/loader/yaml.rb).
const (
	msgRawTooBig     = "The provided YAML is too big"
	msgParsedTooBig  = "The parsed YAML is too big"
	msgInvalidFormat = "Invalid configuration format"
	msgInvalidSyntax = "Invalid YAML syntax"
)

// sizeMargin is the relative uncertainty of the memsize estimate: a parsed
// size within it of max_yaml_size_bytes is not decided with certainty.
const sizeMargin = 0.05

// Options says where a piece comes from and under which settings it loads.
type Options struct {
	// Doc is the document the piece belongs to; every span carries it.
	Doc prov.DocID
	// Offset, Line and Col are the position of the piece's first byte in
	// its document: a byte offset, a 1-based line and a 1-based column
	// (code points). Zero Line or Col mean 1.
	Offset, Line, Col int
	// MarkPos, when set, maps a libyaml mark of the piece (offsets relative
	// to the text parsed, after a stripped BOM) to its document position;
	// Offset, Line and Col are then ignored. A splitter that knows its line
	// table can use it.
	MarkPos func(libyaml.Mark) prov.Pos
	// Profile gives max_yaml_size_bytes and max_yaml_depth; the zero
	// Profile means gitlabversion.DefaultProfile().
	Profile gitlabversion.Profile
	// Filename is the file name GitLab passes to Psych (the CI loader passes
	// none, so syntax errors read "(<unknown>): ..."); "" for none.
	Filename string
	// Binary reports a text Ruby labels ASCII-8BIT (source.Document.Binary).
	Binary bool
}

// Document is a constructed piece: what Yaml.new holds in @config.
type Document struct {
	raw     *tree.Node
	profile gitlabversion.Profile
	sizer   *deepSizer
	l       *locator
	lints   []diag.Diagnostic

	loaded  bool
	value   *tree.Node
	diags   []diag.Diagnostic
	rawDone bool
	rawDiag []diag.Diagnostic
}

// Construct is Yaml.new on piece: the raw size limit, BOM stripping and
// YAML.safe_load. It returns the document, or nil and the fatal diagnostic
// GitLab raises. The diagnostics of a constructed document are lints
// (LINT001 for each duplicate key), which GitLab does not report.
func Construct(piece []byte, opts Options) (*Document, []diag.Diagnostic) {
	prof := opts.Profile
	if prof.MaxYAMLSizeBytes == 0 && prof.MaxYAMLDepth == 0 {
		prof = gitlabversion.DefaultProfile()
	}
	l := newLocator(piece, opts)
	if int64(len(piece)) > prof.MaxYAMLSizeBytes {
		end := len(piece)
		sp := prov.Span{Start: l.posOfPiece(0), End: l.posOfPiece(end)}
		return nil, []diag.Diagnostic{diag.New(diag.YAMLRawSize, prov.Path{}, &sp).
			WithMessagef("the text is %d bytes, more than max_yaml_size_bytes (%d)", len(piece), prof.MaxYAMLSizeBytes).
			WithGitLab(msgRawTooBig)}
	}
	root, perr := parseFirstDocument(l.body)
	if perr != nil {
		return nil, []diag.Diagnostic{syntaxDiag(piece, perr, l, opts)}
	}
	c := newConstructor(l, prof.RubyAtLeast("3.4"))
	v, f := c.run(root)
	if f != nil {
		return nil, []diag.Diagnostic{c.failureDiag(f)}
	}
	return &Document{
		raw: v, profile: prof, l: l,
		sizer: &deepSizer{
			maxSize: prof.MaxYAMLSizeBytes, maxDepth: prof.MaxYAMLDepth,
			placeholders: c.placeholders, bytesCap: c.bytesCap,
			memo: map[*tree.Node]subtotal{}, onStack: map[*tree.Node]bool{},
		},
	}, c.lints
}

// LoadDocument is Yaml.new(piece).load!: the symbolised Hash, or nil and
// the diagnostics, the last of which is the fatal one. Lints and warnings
// come first.
func LoadDocument(piece []byte, opts Options) (*tree.Node, []diag.Diagnostic) {
	d, diags := Construct(piece, opts)
	if d == nil {
		return nil, diags
	}
	v, more := d.Load()
	return v, append(diags, more...)
}

// Raw is @config: what safe_load returned (nil for an empty piece). It may
// be any value, and, when the text makes a collection contain itself, a
// value that exceeds the limits (LoadRaw then fails).
func (d *Document) Raw() *tree.Node { return d.raw }

// Blank is Yaml#blank?.
func (d *Document) Blank() bool { return Blank(d.raw) }

// LoadRaw is load_raw!: YAML004/YAML005 when the parsed value is too big
// or too deep, YAML002 when it is not a Hash, else the raw Hash. A
// TOOL001 warning comes with a value whose estimated size is too close to
// the limit to be sure, or which contains itself inside a !reference.
func (d *Document) LoadRaw() (*tree.Node, []diag.Diagnostic) {
	if !d.rawDone {
		d.rawDone = true
		d.rawDiag = d.checkRaw()
	}
	for _, x := range d.rawDiag {
		if x.IsError() {
			return nil, d.rawDiag
		}
	}
	return d.raw, d.rawDiag
}

// Load is load!: LoadRaw, then Symbolize.
func (d *Document) Load() (*tree.Node, []diag.Diagnostic) {
	if !d.loaded {
		d.loaded = true
		raw, diags := d.LoadRaw()
		d.diags = diags
		if raw != nil {
			v, lints := Symbolize(raw)
			d.value = v
			d.diags = append(append([]diag.Diagnostic(nil), diags...), lints...)
		}
	}
	return d.value, d.diags
}

func (d *Document) rootSpan() *prov.Span { return spanPtr(d.raw.Span()) }

func (d *Document) checkRaw() []diag.Diagnostic {
	s := d.sizer
	total := s.total(d.raw)
	limit := d.profile.MaxYAMLSizeBytes
	s.size = 0
	verdict := s.walk(d.raw, false, 0)
	var out []diag.Diagnostic
	switch verdict {
	case sizeTooBig:
		x := diag.New(diag.YAMLParsedSize, prov.Path{}, d.rootSpan()).
			WithGitLab(msgParsedTooBig)
		if total.size >= infSize {
			x = x.WithMessagef("the value contains itself (an alias to a collection inside that collection), which GitLab measures without end")
		} else {
			x = x.WithMessagef("the parsed value takes about %d bytes in Ruby, more than max_yaml_size_bytes (%d)", total.size, limit)
			x.Certain = float64(total.size) > float64(limit)*(1+sizeMargin)
		}
		return d.withSizeDoubt(out, x, limit, total.size)
	case sizeTooDeep:
		x := diag.New(diag.YAMLDepth, prov.Path{}, d.rootSpan()).
			WithGitLab(msgParsedTooBig)
		if total.depth >= infSize {
			x = x.WithMessagef("the value contains itself (an alias to a collection inside that collection), which GitLab measures without end")
		} else {
			x = x.WithMessagef("the parsed value nests %d levels deep, more than max_yaml_depth (%d)", total.depth, d.profile.MaxYAMLDepth)
		}
		// The verdict depends on the size estimate up to where the depth
		// limit was met.
		x.Certain = total.size <= int64(float64(limit)*(1-sizeMargin)) || total.size >= infSize
		return d.withSizeDoubt(out, x, limit, total.size)
	}
	if float64(total.size) >= float64(limit)*(1-sizeMargin) {
		out = append(out, diag.Unsupported("yaml.limits.parsed-size", prov.StageLoaded, prov.Path{}, d.rootSpan()).
			WithMessagef("the parsed value takes about %d bytes in Ruby, too close to max_yaml_size_bytes (%d) for the estimate to decide", total.size, limit))
	}
	if d.raw.Kind() != tree.KindMap {
		return append(out, diag.New(diag.YAMLInvalidFormat, prov.Path{}, d.rootSpan()).
			WithMessagef("the document is %s, not a mapping", kindPhrase(d.raw)).
			WithGitLab(msgInvalidFormat))
	}
	if len(s.placeholders) > 0 {
		// A YAML alias cycle (a collection containing itself, e.g. through a
		// merge key or inside a !reference, which DeepSize does not enter).
		out = append(out, diag.Unsupported("yaml.anchors", prov.StageLoaded, prov.Path{}, d.rootSpan()).
			WithMessage("a YAML alias cycle: a collection contains itself through an alias to an enclosing anchor; GitLab accepts it here, the tool cannot represent it"))
	}
	return out
}

// withSizeDoubt appends the size or depth error x and, before it when the
// estimate could not settle it (not Certain), the TOOL diagnostic that says what is undecided, so
// that `check` reports the analysis as incomplete (not_checked is never empty
// when the verdict is uncertain).
func (d *Document) withSizeDoubt(out []diag.Diagnostic, x diag.Diagnostic, limit int64, size int64) []diag.Diagnostic {
	if x.Certain {
		return append(out, x)
	}
	// The TOOL diagnostic comes first: the List then records x as uncertain
	// by its own rule, and x stays the last diagnostic.
	return append(out, diag.Unsupported("yaml.limits.parsed-size", prov.StageLoaded, prov.Path{}, d.rootSpan()).
		WithMessagef("the parsed value takes about %d bytes in Ruby, too close to max_yaml_size_bytes (%d) for the estimate to decide whether GitLab rejects it", size, limit), x)
}

func kindPhrase(n *tree.Node) string {
	switch n.Kind() {
	case tree.KindNull:
		return "empty"
	case tree.KindSeq:
		return "a sequence"
	case tree.KindRef:
		return "a !reference"
	}
	return "a scalar"
}

// ---- locating ----

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// newLocator strips the BOM as Yaml.new does (only from valid UTF-8 text) and
// returns the locator of the text left.
func newLocator(piece []byte, opts Options) *locator {
	l := &locator{doc: opts.Doc, body: piece, markPos: opts.MarkPos,
		baseOffset: opts.Offset, baseLine: max(opts.Line, 1), baseCol: max(opts.Col, 1)}
	if !opts.Binary && bytes.HasPrefix(piece, utf8BOM) && utf8.Valid(piece) {
		l.body = piece[3:]
		l.bomLen = 3
		if opts.Offset != 0 {
			l.bomCols = 1
		}
	}
	return l
}

// posOfPiece is the document position of byte off of the piece (before
// BOM stripping).
func (l *locator) posOfPiece(off int) prov.Pos {
	if off < l.bomLen {
		p := l.pos(libyaml.Mark{})
		p.Offset = int32(l.baseOffset + off)
		return p
	}
	return l.pos(l.offsetMark(off - l.bomLen))
}

// ---- diagnostics ----

// syntaxDiag is Yaml.new's rescue of Psych::SyntaxError: "Invalid
// configuration format" when the text looks like HTML, Psych's message
// otherwise.
func syntaxDiag(piece []byte, e *libyaml.Error, l *locator, opts Options) diag.Diagnostic {
	file := opts.Filename
	var m libyaml.Mark
	switch e.Kind {
	case libyaml.ReaderError:
		m = l.offsetMark(max(0, e.ProblemOffset-l.bomLen))
	default:
		m = e.ProblemMark
	}
	sp := prov.PointSpan(l.pos(m))
	if e.Kind == libyaml.Internal {
		return diag.Internal(prov.StageLoaded, e)
	}
	if strings.HasPrefix(e.Problem, "exceeded max depth of") {
		// The vendored libyaml stops at 10000 levels; GitLab's libyaml 0.2.5
		// parses on, and its DeepSize check then fails at max_yaml_depth.
		x := diag.New(diag.YAMLDepth, prov.Path{}, &sp).
			WithMessagef("the text nests more than 10000 levels deep (%s)", e.Problem).
			WithGitLab(msgParsedTooBig)
		x.Certain = false
		return x
	}
	html, err := looksLikeHTML(piece, opts.Binary)
	if err != nil {
		// String#downcase raises ArgumentError inside the rescue clause, so
		// no rescue of Yaml.new catches it.
		return diag.New(diag.YAMLInvalidUTF8, prov.Path{}, &sp).
			WithMessage("the text is not valid UTF-8: " + e.PsychMessage(file))
	}
	if html {
		msg := msgInvalidFormat
		if file != "" {
			msg = "(" + file + "): " + msg
		}
		return diag.New(diag.YAMLInvalidFormat, prov.Path{}, &sp).
			WithMessage("the text looks like HTML and is not valid YAML").WithGitLab(msg)
	}
	msg := e.PsychMessage(file)
	return diag.New(diag.YAMLSyntax, prov.Path{}, &sp).WithMessage(msg).WithGitLab(msg)
}

// looksLikeHTML is Yaml#html_content?: the first 512 characters, lower
// case, contain "<!doctype html" or "<html". It fails as String#downcase
// does when those characters are not valid UTF-8. A character of binary text
// is a byte.
func looksLikeHTML(piece []byte, binary bool) (bool, error) {
	n, i := 0, 0
	if binary {
		n, i = 512, min(512, len(piece))
	}
	for i < len(piece) && n < 512 {
		_, size := utf8.DecodeRune(piece[i:])
		i += size
		n++
	}
	prefix := piece[:i]
	if !binary && !utf8.Valid(prefix) {
		return false, fmt.Errorf("input string invalid")
	}
	// Only ASCII letters matter: no other character lower-cases to one of
	// "<!doctype html" (the Kelvin sign's "k" is not among them).
	low := bytes.ToLower(asciiOnlyLower(prefix))
	return bytes.Contains(low, []byte("<!doctype html")) || bytes.Contains(low, []byte("<html")), nil
}

func asciiOnlyLower(b []byte) []byte {
	out := make([]byte, len(b))
	for i, c := range b {
		if 'A' <= c && c <= 'Z' {
			c += 'a' - 'A'
		}
		out[i] = c
	}
	return out
}

// failureDiag maps the exception the constructor raised to what Yaml.new
// makes of it.
func (c *constructor) failureDiag(f *failure) diag.Diagnostic {
	var path prov.Path
	if f.path != nil {
		path = f.path.path()
	}
	var sp *prov.Span
	if f.node != nil {
		sp = spanPtr(c.span(f.node))
	}
	switch f.kind {
	case failDisallowed:
		return diag.New(diag.YAMLUnspecifiedClass, path, sp).WithGitLab(f.Error())
	case failUnknownAnchor:
		return diag.New(diag.YAMLUnknownAlias, path, sp).WithGitLab(f.Error())
	case failArgument:
		return diag.New(diag.YAMLInvalidSyntax, path, sp).
			WithMessage("Psych raised " + f.Error()).WithGitLab(msgInvalidSyntax)
	case failUnsupported:
		return diag.Unsupported(f.feature, prov.StageLoaded, path, sp).WithMessage(f.msg)
	}
	return diag.New(diag.TOOLInternal, path, sp).WithStage(prov.StageLoaded).
		WithMessage("GitLab's loader raises an exception it does not rescue (" + f.Error() + "); what GitLab shows is not established")
}
