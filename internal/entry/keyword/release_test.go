package keyword

import (
	"strings"
	"testing"
)

func TestIso8601(t *testing.T) {
	for s, want := range map[string]int{
		"2019-03-15T08:00:00Z": isoValid, "2020-02-29": isoValid, "2020-01-01 10:00": isoInvalid, "2020-01-01t10:00": isoValid,
		"2019-02-29": isoInvalid, "2019-13-01": isoInvalid, "2019-01-01T25:00:00Z": isoInvalid,
		"ABC123": isoInvalid, "": isoInvalid, "2019W101": isoUnknown, "2019-01-01T23:59:60Z": isoUnknown,
		"2020-01-01" + strings.Repeat(" ", 118): isoValid, "2020-01-01" + strings.Repeat(" ", 119): isoInvalid, // the limit is 128 bytes
	} {
		if got := iso8601(s); got != want {
			t.Errorf("iso8601(%q) = %d, want %d", s, got, want)
		}
	}
}

func TestValidGitRef(t *testing.T) {
	for s, want := range map[string]bool{
		"main": true, "feature/x-1": true, "": false, "HEAD": false, "refs/heads/x": false,
		"-x": false, "a..b": false, "a b": false, "a/.b": false, "a.lock": false, "a/": false, "a@{b": false,
	} {
		if got := validGitRef(s); got != want {
			t.Errorf("validGitRef(%q) = %v, want %v", s, got, want)
		}
	}
}
