package keyword

import (
	"reflect"
	"strings"
	"testing"
)

// TestParseTags compares parseTags with Gitlab::Ci::Tags::Parser#parse, run
// in Ruby (lib/gitlab/ci/tags/parser.rb and tag_list.rb at the pin) on the
// same lists joined with ", ".
func TestParseTags(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want []string
	}{
		{[]string{"a", "b"}, []string{"a", "b"}},
		{[]string{"a, b", "c"}, []string{"a", "b", "c"}},
		{[]string{`"a, b"`, "c"}, []string{"a, b", "c"}},
		{[]string{`'x,y' , "z"`, "w"}, []string{"z", "x,y", "w"}},
		{[]string{"  ", "a", " a "}, []string{"a"}},
		{[]string{`"a" junk, b`}, []string{`"a" junk`, "b"}},
		{[]string{"\"a\nb\", c"}, []string{"\"a\nb\"", "c"}},
		{[]string{"a,,b,"}, []string{"a", "b"}},
		{[]string{`"a"  ,"b"`}, []string{"a", "b"}},
	} {
		if got := parseTags(strings.Join(c.in, ", ")); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q: got %q, Ruby %q", c.in, got, c.want)
		}
	}
}
