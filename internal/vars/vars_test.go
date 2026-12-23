package vars

import (
	"encoding/json"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"
)

// recorded is testdata/recorded.json, what GitLab's own ExpandVariables and
// MaskSecret answered (testdata/probe.rb).
type recorded struct {
	Variables []struct {
		Key    string `json:"key"`
		Value  string `json:"value"`
		Masked bool   `json:"masked"`
		File   bool   `json:"file"`
	} `json:"variables"`
	Expand []struct {
		In, Expand string
		Existing   string `json:"expand_existing"`
	} `json:"expand"`
	Mask []struct{ In, Out string } `json:"mask"`
}

func TestRecorded(t *testing.T) {
	raw, err := os.ReadFile("testdata/recorded.json")
	if err != nil {
		t.Fatal(err)
	}
	var rec recorded
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	var c Collection
	for _, v := range rec.Variables {
		c = append(c, Variable{Key: v.Key, Value: v.Value, Masked: v.Masked, File: v.File})
	}
	for _, tc := range rec.Expand {
		if got, _ := Expand(tc.In, c); got != tc.Expand {
			t.Errorf("Expand(%q) = %q, Ruby %q", tc.In, got, tc.Expand)
		}
		if got, _ := ExpandExisting(tc.In, c); got != tc.Existing {
			t.Errorf("ExpandExisting(%q) = %q, Ruby %q", tc.In, got, tc.Existing)
		}
	}
	for _, tc := range rec.Mask {
		if got := Mask(tc.In, c); got != tc.Out {
			t.Errorf("Mask(%q) = %q, Ruby %q", tc.In, got, tc.Out)
		}
	}
	if len(rec.Expand) < 30 || len(rec.Mask) < 5 {
		t.Errorf("only %d expansions and %d masks recorded", len(rec.Expand), len(rec.Mask))
	}
}

func TestRefs(t *testing.T) {
	c := Collection{{Key: "DIR", Value: "ci"}}
	got, refs := Expand("$DIR/${NOPE}/%DIR%/$$", c)
	want := []Ref{{"DIR", true}, {"NOPE", false}, {"DIR", true}}
	if got != "ci//ci/$$" || !reflect.DeepEqual(refs, want) {
		t.Errorf("Expand = %q, %v; want %v", got, refs, want)
	}
	if v, ok := c.Lookup("NOPE"); ok || v != "" {
		t.Errorf("Lookup(NOPE) = %q, %v", v, ok)
	}
}

func TestSizeLimit(t *testing.T) {
	// Collection::MAX_EXPANDED_SIZE: past 10 MiB the value is kept unexpanded.
	c := Collection{{Key: "BIG", Value: strings.Repeat("x", maxExpandedSize/2+1)}}
	if got, _ := Expand("$BIG$BIG", c); got != "$BIG$BIG" {
		t.Errorf("Expand over the limit changed the value (%d bytes)", len(got))
	}
	if got, _ := Expand("$BIG", c); len(got) != maxExpandedSize/2+1 {
		t.Errorf("Expand under the limit gave %d bytes", len(got))
	}
}

// TestScrub: no form of a masked value survives Scrub, for values of every
// shape (the context refuses some of them, Scrub does not rely on it), and
// escape is net/url's.
func TestScrub(t *testing.T) {
	for _, secret := range []string{"S3cr3tV4lue99", "Ab+/Cd9/ZZtop==", "us3r@host:p.a~ss", "pässwörd-Ünïcode", "pct%41Secret99", `q"<>&;,?# x`} {
		var forms []string
		for _, x := range []string{secret, strings.ToLower(secret), strings.ToUpper(secret)} {
			for _, f := range []string{x, url.PathEscape(x), url.QueryEscape(x), (&url.URL{Path: x}).EscapedPath()} {
				forms = append(forms, "<"+f+">")
			}
			if got, want := escape(x, "$&+:=@", false), url.PathEscape(x); got != want {
				t.Errorf("path escape of %q = %q, want %q", x, got, want)
			}
			if got, want := escape(x, "", true), url.QueryEscape(x); got != want {
				t.Errorf("query escape of %q = %q, want %q", x, got, want)
			}
			if got, want := escape(x, "$&+,/:;=@", false), (&url.URL{Path: x}).EscapedPath(); got != want {
				t.Errorf("escaped path of %q = %q, want %q", x, got, want)
			}
		}
		in := strings.Join(forms, " ")
		out := Scrub(in, Collection{{Key: "T", Value: secret, Masked: true}})
		mask := Mask(secret, Collection{{Key: "T", Value: secret, Masked: true}})
		if want := strings.Repeat("<"+mask+"> ", len(forms)-1) + "<" + mask + ">"; out != want {
			t.Errorf("Scrub(%q)\n= %q\nwant %q", in, out, want)
		}
	}
}
