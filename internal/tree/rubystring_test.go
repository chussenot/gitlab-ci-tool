package tree

import (
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

func TestRubyString(t *testing.T) {
	m := Meta{Deriv: prov.Inject(prov.StageLoaded, prov.InjectDetail{Reason: "test"})}
	bin, text := TextOf(NewBytes([]byte("é"), m), false), TextOf(NewStr("é", m), false)
	if bin == text || !bin.IsBinary() || bin.Len() != 2 || text.Len() != 1 {
		t.Errorf("binary and UTF-8 é: %+v, %+v", bin, text)
	}
	if TextOf(NewBytes([]byte("a"), m), false) != Text("a") {
		t.Error("an ASCII binary String is not its text form")
	}
	if bin.Inspect() != `"\xC3\xA9"` || text.Inspect() != `"é"` {
		t.Errorf("inspect: %s, %s", bin.Inspect(), text.Inspect())
	}
	if !bin.Str(m).IsBinary() || !bin.Sym(m).IsBinary() || text.Sym(m).IsBinary() || KeyOf(bin.Sym(m)) == KeyOf(text.Sym(m)) {
		t.Error("the nodes lose the encoding")
	}
	for _, tc := range []struct {
		parts []RubyString
		sep   string
		want  RubyString
		ok    bool
	}{
		{[]RubyString{Text("a"), bin}, ", ", RubyString{"a, é", true}, true},
		{[]RubyString{Text("a"), text}, ", ", Text("a, é"), true},
		{[]RubyString{text, bin}, "", RubyString{"éé", true}, false},
		{nil, ", ", Text(""), true},
	} {
		if got, ok := Join(tc.parts, tc.sep); got != tc.want || ok != tc.ok {
			t.Errorf("Join(%v): %+v, %v", tc.parts, got, ok)
		}
	}
}
