package lock

import (
	"context"
	"errors"
	"testing"
)

func TestCharsetOf(t *testing.T) {
	for _, c := range []struct {
		contentType, body, want string
		recorded                bool
	}{
		{"", "a", "", false},
		{"text/plain", "a", "", false},
		{"text/plain", "é", "", true},
		{"text/plain; charset=utf-8", "a", "utf-8", true},
		{"text/plain;CHARSET = ISO-8859-1; x=y", "é", "ISO-8859-1", true},
		{`text/plain; charset="utf-8"`, "é", "utf-8", true},
		{`text/plain; charset="a\"b c"`, "é", `a"b c`, true},
		{`text/plain; charset=""`, "a", "", false},
		{"charset=utf-8", "a", "", false}, // no parameter without a semicolon
		{"text/plain; charset=a, text/html; charset=b", "a", "a", true},
	} {
		got := CharsetOf(c.contentType, []byte(c.body))
		if (got != nil) != c.recorded || got != nil && *got != c.want {
			t.Errorf("CharsetOf(%q, %q) = %v, want %q, recorded %v", c.contentType, c.body, got, c.want, c.recorded)
		}
	}
}

// TestCharsetField: the field is written on a remote entry, read back, optional,
// and refused on any other entry.
func TestCharsetField(t *testing.T) {
	const url = "https://example.com/a.yml"
	body := []byte("a: é\n")
	dir := t.TempDir()
	res := &fakeResolver{answers: map[string]*Resolution{"remote " + url: {Outcome: Found, Content: body,
		Resolved: map[string]string{"url": url}, Charset: CharsetOf("text/plain", body)}}}
	s := &Session{Dir: dir, Resolver: res}
	if _, _, err := s.Get(context.Background(), Remote(url)); err != nil {
		t.Fatal(err)
	}
	header := File{GitLab: GitLab{Version: "1", Edition: "ee", Commit: "0123456789012345678901234567890123456789"}, GeneratedAt: "1970-01-01T00:00:00Z"}
	f := s.File(header, false)
	if _, err := Write(dir, f, nil, s.Objects()); err != nil {
		t.Fatal(err)
	}
	f, err := Read(dir)
	if err != nil || f.Entries[0].Charset == nil || *f.Entries[0].Charset != "" {
		t.Fatalf("read back: %v, %v", f, err)
	}

	// An entry without the field: valid, not reused by lock, which asks again.
	f.Entries[0].Charset = nil
	if f, err = Parse(f.Marshal()); err != nil || !f.Entries[0].CharsetUnknown(body) || f.Entries[0].CharsetUnknown([]byte("a")) {
		t.Fatalf("without the field: %v, %v", f, err)
	}
	again := &Session{Dir: dir, Old: f, Keep: true, Resolver: res}
	if e, _, err := again.Get(context.Background(), Remote(url)); err != nil || e.Charset == nil {
		t.Errorf("not resolved again: %v, %v", e, err)
	}
	offline := &Session{Dir: dir, Old: f, Keep: true}
	if _, _, err := offline.Get(context.Background(), Remote(url)); !errors.Is(err, ErrNetworkDisabled) {
		t.Errorf("offline: %v", err)
	}

	utf8 := "utf-8"
	bad := *f
	bad.Entries = []*Entry{{Key: "remote " + url, Type: TypeRemote, Request: Remote(url), Outcome: EmptyResponse,
		Failure: &Failure{}, ResolvedAt: header.GeneratedAt, Charset: &utf8}}
	if _, err := Parse(bad.Marshal()); err == nil {
		t.Error("a charset on a failure entry is accepted")
	}
}
