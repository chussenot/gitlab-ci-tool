package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/render"
	"github.com/chussenot/gitlab-ci-tool/internal/rubycompat/rstr"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// secrets is defence in depth for masked variables, not the mechanism that
// keeps them out: an include built from a masked variable, or that holds a
// masked value literally, is never sent to the lock (so the value reaches no
// request and no lockfile), and what the tool prints about a local one is
// derived from its masked expansion (include). Should a site still let a value through, everything Main writes
// to stdout and stderr, and the lockfile lock writes, passes through scrub,
// which replaces every masked value of the --context in every form
// vars.Scrub knows, and as the outputs quote it (quotedForms).
type secrets struct {
	vars   vars.Collection
	quoted []func(string) string // each replaces the quoted forms of one variable
}

// lineBreak is U+2028 or U+2029 in an output, after which YAML indents.
var lineBreak = regexp.MustCompile(`\x{2028}|\x{2029}|(?:\\\\)+u202[89]`)

// add records the masked variables of ctx.
func (s *secrets) add(ctx evalctx.Context) {
	for _, v := range ctx.Variables {
		if v.Masked {
			s.vars = append(s.vars, vars.Variable{Key: v.Name, Value: v.Value, Masked: true})
			// MaskSecret's mask of a value of 8 bytes or more, which every one is (evalctx).
			mask := vars.MaskedString + strings.Repeat("x", len(v.Value)-len(vars.MaskedString))
			var pairs, broken []string
			for _, form := range quotedForms(v.Value) {
				pairs = append(pairs, form, mask)
				if form = regexp.QuoteMeta(form); lineBreak.MatchString(form) {
					broken = append(broken, lineBreak.ReplaceAllString(form, "$0 *"))
				}
			}
			s.quoted = append(s.quoted, strings.NewReplacer(pairs...).Replace)
			if broken != nil {
				re := regexp.MustCompile(strings.Join(broken, "|"))
				s.quoted = append(s.quoted, func(text string) string { return replaceOnSeparatorLines(text, re, mask) })
			}
		}
	}
}

// replaceOnSeparatorLines is re.ReplaceAllLiteralString(text, mask) for a re
// whose every match holds a line separator (hasSeparator) and no "\n": a masked
// value holds no line break (evalctx) and no quoted form adds one. So re runs
// on the lines that hold a separator only, not on the whole text once per value.
func replaceOnSeparatorLines(text string, re *regexp.Regexp, mask string) string {
	if !hasSeparator(text) {
		return text
	}
	lines := strings.SplitAfter(text, "\n")
	for i, line := range lines {
		if hasSeparator(line) {
			lines[i] = re.ReplaceAllLiteralString(line, mask)
		}
	}
	return strings.Join(lines, "")
}

// hasSeparator reports whether s may hold what lineBreak matches in a form: U+2028
// or U+2029, written or escaped.
func hasSeparator(s string) bool {
	return strings.Contains(s, "\u2028") || strings.Contains(s, "\u2029") || strings.Contains(s, `\u202`)
}

// quotedForms are the texts value has in an output that quotes it, the most
// quoted first so that a replacement takes its escapes too: a raw variable may
// hold what JSON, YAML, HTML, Go's %q or Ruby's inspect escapes. Three levels:
// GitLab's message may inspect it, the tool quotes the message, JSON holds that.
func quotedForms(value string) []string {
	unquote := func(s string) string { return s[1 : len(s)-1] }
	quotes := []func(string) string{
		func(s string) string { b, _ := json.Marshal(s); return unquote(string(b)) },
		func(s string) string {
			var b strings.Builder
			enc := json.NewEncoder(&b)
			enc.SetEscapeHTML(false)
			_ = enc.Encode(s)
			return unquote(strings.TrimSpace(b.String()))
		},
		func(s string) string { return unquote(strconv.Quote(s)) },
		func(s string) string { return unquote(rstr.String(s)) },
		render.DoubleQuoted,
		strings.NewReplacer("'", "''").Replace,
		strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace,
	}
	forms := []string{value}
	for _, form := range []string{strings.ToLower(value), strings.ToUpper(value)} {
		if !slices.Contains(forms, form) {
			forms = append(forms, form)
		}
	}
	for level, from := 0, 0; level < 3; level++ {
		last := forms[from:]
		from = len(forms)
		for _, form := range last {
			for _, quote := range quotes {
				if q := quote(form); !slices.Contains(forms, q) {
					forms = append(forms, q)
				}
			}
		}
	}
	slices.Reverse(forms)
	return forms
}

func (s *secrets) scrub(text string) string {
	for _, replace := range s.quoted {
		text = replace(text)
	}
	return vars.Scrub(text, s.vars)
}

// holds reports whether e holds a masked value: scrubbing would change it, so
// no request could find it once written.
func (s *secrets) holds(e *lock.Entry) bool { return !reflect.DeepEqual(s.scrubEntry(e), e) }

// scrubLock returns f with every entry scrubbed. No entry holds a masked
// value (holds), so this changes nothing a later check looks up; were one
// to, it would be written scrubbed, and then not found (SRC007, incomplete)
// rather than leaked.
func (s *secrets) scrubLock(f *lock.File) *lock.File {
	c := *f
	c.Entries = nil
	for _, e := range f.Entries {
		c.Entries = append(c.Entries, s.scrubEntry(e))
	}
	return &c
}

// scrubEntry returns e scrubbed, but for the type its key starts with, which
// is no value of the configuration.
func (s *secrets) scrubEntry(e *lock.Entry) *lock.Entry {
	ec := *e
	r := e.Request
	ec.Key, ec.Request = string(e.Type)+" "+s.scrub(r.Location()), lock.Request{Type: r.Type, URL: s.scrub(r.URL), Project: s.scrub(r.Project),
		Ref: s.scrub(r.Ref), File: s.scrub(r.File), Address: s.scrub(r.Address), Name: s.scrub(r.Name)}
	if e.Failure != nil {
		ec.Failure = &lock.Failure{Status: e.Failure.Status, Message: s.scrub(e.Failure.Message)}
	}
	if e.Resolved != nil {
		ec.Resolved = map[string]string{}
		for k, v := range e.Resolved {
			ec.Resolved[k] = s.scrub(v)
		}
	}
	if e.Charset != nil {
		charset := s.scrub(*e.Charset)
		ec.Charset = &charset
	}
	return &ec
}

// scrubWriter writes complete lines through s.scrub; a masked value holds
// no line break (evalctx), so no value is split between two writes. Flush
// writes what is left.
type scrubWriter struct {
	w   io.Writer
	s   *secrets
	buf []byte
}

func (w *scrubWriter) Write(p []byte) (int, error) {
	w.buf = append(w.buf, p...)
	if i := bytes.LastIndexByte(w.buf, '\n'); i >= 0 {
		line := w.s.scrub(string(w.buf[:i+1]))
		w.buf = append(w.buf[:0], w.buf[i+1:]...)
		if _, err := io.WriteString(w.w, line); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (w *scrubWriter) Flush() {
	if len(w.buf) > 0 {
		_, _ = io.WriteString(w.w, w.s.scrub(string(w.buf)))
		w.buf = w.buf[:0]
	}
}
