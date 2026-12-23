package simulate

import "strings"

// latin1 is what the sanitizer's parser reads in a binary message: it has no
// encoding to go by, so each byte is a character, and é becomes Ã©
// (yaml/binary-include-masked-ascii-value).
func latin1(message string) string {
	var b strings.Builder
	for _, c := range []byte(message) {
		b.WriteRune(rune(c))
	}
	return b.String()
}
