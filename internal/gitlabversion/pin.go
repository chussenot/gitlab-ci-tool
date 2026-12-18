// Package gitlabversion records the one GitLab release this tool reproduces
// (ADR-0007) and the limits, application settings and feature flags of that
// release which the engine consults.
//
// It is layer L0: it imports nothing from this module and does no I/O. The pin
// is embedded at build time; the profile is plain typed data.
package gitlabversion

import (
	_ "embed"
	"fmt"
	"strings"
)

// The repository's canonical pin is gitlab-pin.yaml at the repository root; go:embed
// cannot reach outside the package directory, so a byte-identical copy lives here and
// TestEmbeddedPinMatchesRoot fails when the two differ. After a re-pin, run
// `cp gitlab-pin.yaml internal/gitlabversion/gitlab-pin.yaml` (or `go generate ./...`).
//
//go:generate cp ../../gitlab-pin.yaml gitlab-pin.yaml
//go:embed gitlab-pin.yaml
var pinYAML string

// Pin identifies the upstream GitLab commit the tool targets.
type Pin struct {
	Version string // release version without edition, e.g. "19.7.0"
	Tag     string // upstream tag, e.g. "v19.7.0-ee"
	Commit  string // full 40-hex commit SHA
	Edition string // "ee" or "ce"
	// Rubies are the Ruby versions GitLab supports at the pin (its
	// .tool-versions), the default first: "3.3.14", "3.4.13" (ADR-0011).
	Rubies []string
}

// ShortCommit is the first 12 characters of the commit.
func (p Pin) ShortCommit() string {
	if len(p.Commit) > 12 {
		return p.Commit[:12]
	}
	return p.Commit
}

// String renders "19.7.0-ee (e550935b1397)".
func (p Pin) String() string {
	return fmt.Sprintf("%s-%s (%s)", p.Version, p.Edition, p.ShortCommit())
}

// Current is the pin embedded at build time.
var Current = mustParsePin(pinYAML)

func mustParsePin(src string) Pin {
	p, err := parsePin(src)
	if err != nil {
		panic("gitlabversion: bad embedded gitlab-pin.yaml: " + err.Error())
	}
	return p
}

// parsePin reads the flat "key: value" subset gitlab-pin.yaml uses. No YAML
// dependency is wanted at L0, and the file is ours.
func parsePin(src string) (Pin, error) {
	vals := map[string]string{}
	for _, line := range strings.Split(src, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok {
			return Pin{}, fmt.Errorf("line %q is not key: value", line)
		}
		v = strings.TrimSpace(v)
		if i := strings.Index(v, " #"); i >= 0 {
			v = strings.TrimSpace(v[:i])
		}
		vals[strings.TrimSpace(k)] = strings.Trim(v, `"'`)
	}
	p := Pin{vals["version"], vals["tag"], vals["commit"], vals["edition"], strings.Fields(vals["ruby"])}
	for name, v := range map[string]string{"version": p.Version, "tag": p.Tag, "commit": p.Commit, "edition": p.Edition, "ruby": vals["ruby"]} {
		if v == "" {
			return Pin{}, fmt.Errorf("missing key %q", name)
		}
	}
	return p, nil
}
