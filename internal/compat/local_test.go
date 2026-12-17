package compat

import "testing"

func TestTypedStageMayRewrite(t *testing.T) {
	for name, tc := range map[string]struct {
		json string
		want bool
	}{
		"plain job":                {`{"j":{"script":"x"}}`, false},
		"empty":                    {`{}`, false},
		"artifacts without report": {`{"j":{"artifacts":{"paths":["a"]}}}`, false},
		"artifacts reports":        {`{"j":{"artifacts":{"reports":{"junit":"a"}}}}`, true},
		"reports in default":       {`{"default":{"artifacts":{"reports":{"junit":"a"}}}}`, true},
		"hidden job":               {`{".h":{"artifacts":{"reports":{"junit":["a"]}}}}`, true},
		"allow_failure bool":       {`{"j":{"allow_failure":true}}`, false},
		"allow_failure codes":      {`{"j":{"allow_failure":{"exit_codes":1}}}`, true},
		"retry number":             {`{"j":{"retry":2}}`, false},
		"retry max only":           {`{"j":{"retry":{"max":2}}}`, false},
		"retry when":               {`{"j":{"retry":{"when":"always"}}}`, true},
		"retry exit codes":         {`{"j":{"retry":{"exit_codes":3}}}`, true},
		"release assets":           {`{"j":{"release":{"assets":{"links":[]}}}}`, true},
		"release without assets":   {`{"j":{"release":{"tag_name":"v"}}}`, false},
		"scalar top-level":         {`{"stages":["a"],"variables":{"A":"b"}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			v, err := ParseValue([]byte(tc.json))
			if err != nil {
				t.Fatal(err)
			}
			if got := typedStageMayRewrite(v); got != tc.want {
				t.Errorf("typedStageMayRewrite(%s) = %v, want %v", tc.json, got, tc.want)
			}
		})
	}
}
