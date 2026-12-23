package rstr

import "testing"

// What `require "fast_blank"; p s.blank?` prints with fast_blank 1.0.1, the
// version GitLab 19.7 locks.
func TestBlank(t *testing.T) {
	for _, s := range []string{"", "\x00", " \x00\t", "\v\f", "\r\n"} {
		if !Blank(s) {
			t.Errorf("Blank(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"a\x00", "\u00a0", "\u0085", "\u2028", "\u180e", "\ufeff", "\x1c"} {
		if Blank(s) {
			t.Errorf("Blank(%q) = true, want false", s)
		}
	}
}
