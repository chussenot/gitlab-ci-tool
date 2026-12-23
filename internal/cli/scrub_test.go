package cli

import (
	"fmt"
	"strings"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/evalctx"
)

var separators = [2]string{"\u2028", "\u2029"}

// separated returns n masked values holding one of seps, each with its own
// words on both sides of the separator, and the scrubber that masks them.
func separated(n int, seps [2]string) ([]string, *secrets) {
	var values []string
	var ctx evalctx.Context
	for i := range n {
		v := fmt.Sprintf("é\"q<&\\k%02dzq%svx%02d", i, seps[i%2], i)
		values = append(values, v)
		ctx.Variables = append(ctx.Variables, evalctx.Variable{Name: fmt.Sprint("S", i), Value: v, Masked: true, Raw: true})
	}
	s := &secrets{}
	s.add(ctx)
	return values, s
}

// TestScrubSeparatorValues: no quoted form of a value holding a line separator
// is shown, as written or indented after the break, among lines that hold a
// separator and lines that do not, with 1, 5 and 50 such values.
func TestScrubSeparatorValues(t *testing.T) {
	for _, n := range []int{1, 5, 50} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			values, s := separated(n, separators)
			var text strings.Builder
			for _, v := range values {
				for _, form := range quotedForms(v) {
					indented := lineBreak.ReplaceAllString(form, "$0    ")
					fmt.Fprintf(&text, "plain line\na: %s\nb: \"%s\" c: %s\nunrelated \u2028 %s", form, indented, form, indented)
				}
			}
			got := strings.ToLower(s.scrub(text.String())) // no newline at the end
			for i := range values {
				for _, part := range []string{fmt.Sprintf("k%02dzq", i), fmt.Sprintf("vx%02d", i)} {
					if j := strings.Index(got, part); j >= 0 {
						t.Fatalf("value %d is shown: %q", i, got[max(0, j-40):min(len(got), j+40)])
					}
				}
			}
		})
	}
}

// BenchmarkScrubSeparatorValues scrubs about 3.5 MB with one line that holds a
// separator: n values holding one cost about what n values without one do.
func BenchmarkScrubSeparatorValues(b *testing.B) {
	text := strings.Repeat("  \"script\": \"echo building component with a reasonably long command line\",\n", 45000) + "\"a\u2028b\"\n"
	for _, n := range []int{1, 5, 50} {
		for name, seps := range map[string][2]string{"separator": separators, "plain": {"-", "+"}} {
			b.Run(fmt.Sprintf("%s/%d", name, n), func(b *testing.B) {
				_, s := separated(n, seps)
				b.SetBytes(int64(len(text)))
				for b.Loop() {
					s.scrub(text)
				}
			})
		}
	}
}
