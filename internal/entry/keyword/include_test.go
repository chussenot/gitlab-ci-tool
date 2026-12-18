package keyword

import "testing"

func TestStrictBase64(t *testing.T) {
	for s, want := range map[string]bool{
		"": true, "QQ==": true, "QUJD": true, "QR==": false, "QUJ": false, "QU\nJD": false, "QU!D": false,
	} {
		if got := strictBase64(s); got != want {
			t.Errorf("strictBase64(%q) = %v, want %v", s, got, want)
		}
	}
}
