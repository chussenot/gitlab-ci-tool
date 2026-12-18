package inspect

import (
	"encoding/hex"
	"encoding/json"
	"math"
	"math/big"
	"os"
	"strconv"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// recorded is one cases-<ruby>.json, written by the real Ruby through
// testdata/regen.rb: a value and what Ruby's #inspect and #to_s made of it.
type recorded struct {
	Ruby  string `json:"ruby"`
	Cases []struct {
		Value   enc    `json:"value"`
		Inspect string `json:"inspect"` // hex
		ToS     string `json:"to_s"`    // hex
	} `json:"cases"`
}

type enc struct {
	T       string   `json:"t"`
	V       any      `json:"v"`
	Bits    string   `json:"bits"`
	Hex     string   `json:"hex"`
	Items   []enc    `json:"items"`
	Entries [][2]enc `json:"entries"`
}

func (e enc) node(t *testing.T) *tree.Node {
	m := meta()
	unhex := func(s string) []byte {
		b, err := hex.DecodeString(s)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	switch e.T {
	case "nil":
		return tree.NewNull(m)
	case "bool":
		return tree.NewBool(e.V.(bool), m)
	case "int":
		b, _ := new(big.Int).SetString(e.V.(string), 10)
		if b.IsInt64() {
			return tree.NewInt(b.Int64(), m)
		}
		return tree.NewBigInt(b, m)
	case "float":
		u, err := strconv.ParseUint(e.Bits, 16, 64)
		if err != nil {
			t.Fatal(err)
		}
		return tree.NewFloat(math.Float64frombits(u), m)
	case "str":
		return tree.NewStr(string(unhex(e.Hex)), m)
	case "bin":
		return tree.NewBytes(unhex(e.Hex), m)
	case "sym":
		return tree.NewSym(string(unhex(e.Hex)), m)
	case "seq":
		var items []*tree.Node
		for _, it := range e.Items {
			items = append(items, it.node(t))
		}
		return tree.NewSeq(items, m)
	case "map":
		b := tree.NewMapBuilder(len(e.Entries))
		for _, kv := range e.Entries {
			b.Set(kv[0].node(t), kv[1].node(t))
		}
		return b.Node(m)
	}
	t.Fatalf("unknown type %q", e.T)
	return nil
}

// TestRecorded compares Value and ToS with what Ruby 3.3.14 and 3.4.13 printed.
func TestRecorded(t *testing.T) {
	for _, ruby := range []string{"3.3.14", "3.4.13"} {
		t.Run(ruby, func(t *testing.T) {
			b, err := os.ReadFile("testdata/cases-" + ruby + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var r recorded
			if err := json.Unmarshal(b, &r); err != nil {
				t.Fatal(err)
			}
			if r.Ruby != ruby || len(r.Cases) < 150 {
				t.Fatalf("recording is for %s with %d cases", r.Ruby, len(r.Cases))
			}
			ruby34 := ruby == "3.4.13"
			for i, c := range r.Cases {
				n := c.Value.node(t)
				wantI, _ := hex.DecodeString(c.Inspect)
				wantS, _ := hex.DecodeString(c.ToS)
				if got, ok := Value(n, ruby34); got != string(wantI) || !ok {
					t.Errorf("case %d Value = %q, %v, want %q", i, got, ok, wantI)
				}
				if got, ok := ToS(n, ruby34); got != string(wantS) || !ok {
					t.Errorf("case %d ToS = %q, %v, want %q", i, got, ok, wantS)
				}
			}
		})
	}
}
