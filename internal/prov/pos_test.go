package prov

import "testing"

func TestPosOf(t *testing.T) {
	// "é" is 2 bytes, "€" 3, "😀" 4: columns count code points, offsets bytes.
	src := []byte("a: é€😀x\nb:\tc\r\nd\re\u2028f")
	tests := []struct {
		offset    int
		line, col int32
	}{
		{0, 1, 1},
		{3, 1, 4},   // é
		{4, 1, 4},   // inside é: same character
		{5, 1, 5},   // €
		{8, 1, 6},   // 😀
		{12, 1, 7},  // x
		{13, 1, 8},  // \n, end of line 1
		{14, 2, 1},  // b
		{16, 2, 3},  // tab counts one column
		{17, 2, 4},  // c
		{18, 2, 5},  // \r of CRLF
		{19, 2, 6},  // \n of CRLF
		{20, 3, 1},  // d
		{22, 4, 1},  // e, after lone CR
		{23, 4, 2},  // LS
		{26, 5, 1},  // f, after LS
		{27, 5, 2},  // end of document
		{999, 5, 2}, // clamped
		{-5, 1, 1},  // clamped
	}
	for _, tt := range tests {
		p := PosOf(7, src, tt.offset)
		wantOff := int32(min(max(tt.offset, 0), len(src)))
		if p.Doc != 7 || p.Line != tt.line || p.Col != tt.col || p.Offset != wantOff {
			t.Errorf("PosOf(%d) = %+v, want line %d col %d offset %d", tt.offset, p, tt.line, tt.col, wantOff)
		}
	}
}

func TestPosOfBOM(t *testing.T) {
	src := []byte("\xEF\xBB\xBFab")
	if p := PosOf(0, src, 3); p.Line != 1 || p.Col != 1 {
		t.Errorf("after BOM: %+v, want 1:1", p)
	}
	if p := PosOf(0, src, 4); p.Col != 2 {
		t.Errorf("b: %+v, want col 2", p)
	}
}

func TestPosAndSpan(t *testing.T) {
	a := Pos{Doc: 1, Line: 2, Col: 3, Offset: 10}
	b := Pos{Doc: 1, Line: 2, Col: 8, Offset: 15}
	if (Pos{}).IsValid() || !a.IsValid() {
		t.Fatal("IsValid")
	}
	if got := a.String(); got != "doc1:2:3" {
		t.Errorf("Pos.String = %q", got)
	}
	if got := (Pos{}).String(); got != "-" {
		t.Errorf("zero Pos.String = %q", got)
	}
	a2 := a
	if a.Compare(b) != -1 || b.Compare(a) != 1 || a.Compare(a2) != 0 {
		t.Error("Compare")
	}
	if (Pos{Doc: 0, Offset: 99, Line: 1, Col: 1}).Compare(a) != -1 {
		t.Error("Compare must order by document first")
	}
	s := SpanOf(a, b)
	if !s.IsValid() || s.Len() != 5 || s.IsEmpty() || s.Doc() != 1 {
		t.Errorf("span %+v", s)
	}
	if got := s.String(); got != "doc1:2:3-2:8" {
		t.Errorf("Span.String = %q", got)
	}
	if !s.Contains(a) || s.Contains(b) || s.Contains(Pos{Doc: 2, Line: 2, Col: 4, Offset: 11}) {
		t.Error("Contains")
	}
	pt := PointSpan(a)
	if !pt.IsValid() || !pt.IsEmpty() || !pt.Contains(a) || pt.String() != "doc1:2:3" {
		t.Errorf("PointSpan %+v", pt)
	}
	for _, bad := range []Span{{}, SpanOf(b, a), SpanOf(a, Pos{Doc: 2, Line: 3, Col: 1, Offset: 20})} {
		if bad.IsValid() || bad.String() != "-" {
			t.Errorf("span %+v must be invalid", bad)
		}
	}
	if got := DocID(3).String(); got != "doc3" {
		t.Errorf("DocID.String = %q", got)
	}
}
