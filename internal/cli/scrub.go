package cli

import (
	"bytes"
	"io"
	"reflect"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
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
// vars.Scrub knows.
type secrets struct{ vars vars.Collection }

// add records the masked variables of ctx.
func (s *secrets) add(ctx evalctx.Context) {
	for _, v := range ctx.Variables {
		if v.Masked {
			s.vars = append(s.vars, vars.Variable{Key: v.Name, Value: v.Value, Masked: true})
		}
	}
}

func (s *secrets) scrub(text string) string { return vars.Scrub(text, s.vars) }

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
