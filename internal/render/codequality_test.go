package render

import (
	"encoding/json"
	"testing"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
)

// A position outside the repository takes the root file, and two identical
// diagnostics get two fingerprints.
func TestCodeQualityOutsideAndRepeated(t *testing.T) {
	at := prov.Span{Start: prov.Pos{Doc: 1, Line: 7, Col: 1}, End: prov.Pos{Doc: 1, Line: 7, Col: 2, Offset: 1}}
	d := diag.New(diag.SRCLockUnused, prov.Path{}, &at).WithMessage("m")
	data, err := CodeQuality([]diag.Diagnostic{d, d}, "ci.yml", func(prov.DocID) string { return "" },
		func(prov.DocID) string { return "https://example.com/x.yml" }, func(s string) string { return s })
	if err != nil {
		t.Fatal(err)
	}
	var out []codeQualityEntry
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	for _, e := range out {
		if e.Location.Path != "ci.yml" || e.Location.Lines.Begin != 1 || e.Description != "https://example.com/x.yml:7: m" {
			t.Errorf("%+v", e)
		}
	}
	if len(out) != 2 || out[0].Fingerprint == out[1].Fingerprint {
		t.Errorf("%s", data)
	}
}
