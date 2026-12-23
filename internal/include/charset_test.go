package include

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
)

// TestReadCharset: what the recordings (testdata/compat/include-forms/remote-charset-*)
// do not cover, the charsets the tool does not read first.
func TestReadCharset(t *testing.T) {
	const none = "(not recorded)"
	for _, c := range []struct {
		charset, body, text        string
		binary, crashes, unchecked bool
	}{
		{charset: none, body: "a", text: "a"},
		{charset: none, body: "é", unchecked: true},
		{charset: "", body: "é", text: "é", binary: true},
		{charset: "ASCII-8BIT", body: "\xe9", text: "\xe9", binary: true},
		{charset: "latin1", body: "\xe9", text: "\xe9", binary: true}, // no encoding of Ruby
		{charset: "Big5 GBK", body: "é", text: "é", binary: true},
		{charset: "cp65001", body: "é", text: "é"},
		{charset: "646", body: "é", crashes: true},
		{charset: "ISO8859-1", body: "\xe9\x85", text: "é\u0085"},
		{charset: "iso-8859-1", body: "ééé", unchecked: true}, // 12 bytes converted, more than the limit
		{charset: "Windows-1252", body: "é", unchecked: true},
		{charset: "windows-1252", body: "a", text: "a"},
		{charset: "Shift_JIS", body: "é", unchecked: true},
		{charset: "locale", body: "é", unchecked: true},
		{charset: "utf-16", body: "a", unchecked: true},
		{charset: "UTF-16LE", body: "a\x00", unchecked: true},
		{charset: "utf-7", body: "a", unchecked: true},
	} {
		e := &lock.Entry{Type: lock.TypeRemote, Outcome: lock.Found}
		if c.charset != none {
			e.Charset = &c.charset
		}
		f, crash, unchecked := readCharset(e, []byte(c.body), 10)
		if (crash != "") != c.crashes || (unchecked != "") != c.unchecked || (f != nil) == (c.crashes || c.unchecked) {
			t.Errorf("%s, %q: %+v, crash %q, unchecked %q", c.charset, c.body, f, crash, unchecked)
			continue
		}
		if f != nil && (string(f.Bytes) != c.text || f.Binary != c.binary || (f.Raw != nil) != (c.text != c.body)) {
			t.Errorf("%s, %q: %+v, want %q, binary %v", c.charset, c.body, f, c.text, c.binary)
		}
	}
}
