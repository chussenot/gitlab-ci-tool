package rstr

import "testing"

// The right column is what `require "fast_blank"; p left.blank?` prints with
// fast_blank 1.0.1, the version GitLab 19.7 locks.
func TestBlank(t *testing.T) {
	cases := map[string]bool{
		"": true, "\x00": true, "\x00 \t\x00": true, "\v\f": true, "\r\n": true,
		"a\x00": false, "\u00a0": false, "\u0085": false, "\u2028": false, "\u180e": false, "\ufeff": false, "\x1c": false,
	}
	for s, want := range cases {
		if got := Blank(s); got != want {
			t.Errorf("Blank(%q) = %v, want %v", s, got, want)
		}
	}
}
