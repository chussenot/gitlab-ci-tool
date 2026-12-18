package cli

import (
	"bytes"
	"io"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
	"github.com/chussenot/gitlab-ci-tool/internal/source/lock"
	"github.com/chussenot/gitlab-ci-tool/internal/vars"
)

// secrets is the last line of defence for masked variables. Each site that
// prints a location masks it as GitLab does (MaskSecret), but a value that
// was transformed before the site saw it (lowercased, percent-encoded in a
// transport error) escaped that mask more than once. Everything Main writes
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

// scrubLock returns f with every entry scrubbed. The include processor keys
// entries by the masked request already, so this changes nothing a later
// check looks up; an entry a site failed to mask is written masked, and is
// then not found (SRC007, incomplete) rather than leaked.
func (s *secrets) scrubLock(f *lock.File) *lock.File {
	c := *f
	c.Entries = nil
	for _, e := range f.Entries {
		ec := *e
		ec.Key, ec.Request = s.scrub(e.Key), e.Request.Masked(s.scrub)
		if e.Failure != nil {
			ec.Failure = &lock.Failure{Status: e.Failure.Status, Message: s.scrub(e.Failure.Message)}
		}
		if e.Resolved != nil {
			ec.Resolved = map[string]string{}
			for k, v := range e.Resolved {
				ec.Resolved[k] = s.scrub(v)
			}
		}
		c.Entries = append(c.Entries, &ec)
	}
	return &c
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
