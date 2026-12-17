package compat

import (
	"errors"
	"fmt"
	"os"
	"path"
	"regexp"
	"strings"
)

// Case is one compatibility case: a txtar archive, parsed and validated.
type Case struct {
	Path        string // slash-separated, relative to the cases root (empty for an in-memory archive)
	Description string
	Area        string
	Features    []string
	Source      string

	Entry        string // the root configuration file, default .gitlab-ci.yml
	Mode         string // "lint" or "pipeline" (default)
	Settings     map[string]string
	FeatureFlags map[string]string
	Variables    map[string]string

	Files []File // the repository files, in archive order

	// Expected is GitLab's recorded result for the pinned version, nil when
	// the archive holds no recording for it.
	Expected *Expected
}

// File returns the content of a repository file.
func (c *Case) File(name string) (string, bool) {
	for _, f := range c.Files {
		if f.Name == name {
			return f.Data, true
		}
	}
	return "", false
}

// Pin is the GitLab version the recordings are relative to (gitlab-pin.yaml).
type Pin struct {
	Version string `json:"version"` // 19.7.0
	Tag     string `json:"tag"`     // v19.7.0-ee
	Commit  string `json:"commit"`
	Edition string `json:"edition"` // ce or ee
	Ruby    string `json:"ruby"`
}

// ExpectedName is the archive path of the recording for the pin.
func (p Pin) ExpectedName() string {
	return "expected/gitlab-src@v" + p.Version + "-" + p.Edition + ".json"
}

// ParsePin reads gitlab-pin.yaml.
func ParsePin(text string) (Pin, error) {
	doc, err := parseDoc(text)
	if err != nil {
		return Pin{}, err
	}
	var p Pin
	for _, e := range doc {
		if e.val.kind != nodeScalar {
			return Pin{}, fmt.Errorf("gitlab-pin.yaml: %q must be a scalar", e.key)
		}
		switch e.key {
		case "version":
			p.Version = e.val.scalar
		case "tag":
			p.Tag = e.val.scalar
		case "commit":
			p.Commit = e.val.scalar
		case "edition":
			p.Edition = e.val.scalar
		case "ruby":
			p.Ruby = e.val.scalar
		default:
			return Pin{}, fmt.Errorf("gitlab-pin.yaml: unknown key %q", e.key)
		}
	}
	if p.Version == "" || (p.Edition != "ce" && p.Edition != "ee") {
		return Pin{}, errors.New("gitlab-pin.yaml: needs version and edition (ce or ee)")
	}
	return p, nil
}

var (
	featureIDRE = regexp.MustCompile(`^[a-z0-9]+([.-][a-z0-9]+)*$`)
	sourceRE    = regexp.MustCompile(`^(hand-written|(spec-mined|corpus|template):\S+)$`)
)

// LoadCase reads and validates one case file; root is the cases directory the
// case's Path is relative to.
func LoadCase(root, file string, pin Pin) (*Case, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	c, err := ParseCase(string(data), pin)
	if c != nil {
		rel := strings.TrimLeft(strings.TrimPrefix(file, root), `/\`)
		c.Path = path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	}
	return c, err
}

// ParseCase parses and validates a txtar archive against the format of
// docs/reference/fixture-format.md. It is strict: a missing required header,
// an unknown key anywhere, a malformed recording or a recording stamped for
// another GitLab is an error, and so is an entry file the archive lacks.
func ParseCase(archive string, pin Pin) (*Case, error) {
	comment, files, err := parseTxtar(archive)
	if err != nil {
		return nil, err
	}
	c := &Case{Entry: ".gitlab-ci.yml", Mode: "pipeline",
		Settings: map[string]string{}, FeatureFlags: map[string]string{}, Variables: map[string]string{}}
	if err := c.parseHeader(comment); err != nil {
		return nil, err
	}
	var expectedData []byte
	for _, f := range files {
		switch {
		case f.Name == "case.yaml":
			if err := c.parseCaseYAML(f.Data); err != nil {
				return nil, fmt.Errorf("case.yaml: %w", err)
			}
		case f.Name == pin.ExpectedName():
			expectedData = []byte(f.Data)
		case strings.HasPrefix(f.Name, "expected/"):
			// A recording for another version: not ours to read.
		default:
			if strings.HasPrefix(f.Name, "/") || path.Clean(f.Name) != f.Name || strings.HasPrefix(f.Name, "../") {
				return nil, fmt.Errorf("repository file name %q is not a clean relative path", f.Name)
			}
			c.Files = append(c.Files, f)
		}
	}
	if _, ok := c.File(c.Entry); !ok {
		return nil, fmt.Errorf("the entry file %q is not in the archive", c.Entry)
	}
	if expectedData != nil {
		if c.Expected, err = parseExpected(expectedData, pin); err != nil {
			return nil, fmt.Errorf("%s: %w", pin.ExpectedName(), err)
		}
	}
	return c, nil
}

func (c *Case) parseHeader(comment string) error {
	lines := strings.Split(strings.TrimRight(comment, "\n"), "\n")
	first := strings.TrimSpace(lines[0])
	if first == "" {
		return errors.New("the archive comment must start with a one-line description")
	}
	for _, k := range []string{"area:", "features:", "source:"} {
		if strings.HasPrefix(first, k) {
			return errors.New("the first comment line must be the description, before the header lines")
		}
	}
	c.Description = first
	doc, err := parseDoc(strings.Join(lines[1:], "\n"))
	if err != nil {
		return fmt.Errorf("header: %w", err)
	}
	for _, e := range doc {
		switch e.key {
		case "area":
			if e.val.kind != nodeScalar || e.val.scalar == "" {
				return errors.New("header: area must be a non-empty scalar")
			}
			c.Area = e.val.scalar
		case "features":
			if e.val.kind != nodeList || len(e.val.list) == 0 {
				return errors.New("header: features must be a non-empty flow list")
			}
			seen := map[string]bool{}
			for _, id := range e.val.list {
				if !featureIDRE.MatchString(id) {
					return fmt.Errorf("header: %q is not a feature id", id)
				}
				if seen[id] {
					return fmt.Errorf("header: feature %q listed twice", id)
				}
				seen[id] = true
			}
			c.Features = e.val.list
		case "source":
			if e.val.kind != nodeScalar || !sourceRE.MatchString(e.val.scalar) {
				return fmt.Errorf("header: source must be hand-written, spec-mined:<path>:<line>, corpus:<path> or template:<path>, got %q", e.val.scalar)
			}
			c.Source = e.val.scalar
		default:
			return fmt.Errorf("header: unknown key %q", e.key)
		}
	}
	switch {
	case c.Area == "":
		return errors.New("header: area is required")
	case len(c.Features) == 0:
		return errors.New("header: features is required")
	case c.Source == "":
		return errors.New("header: source is required")
	}
	return nil
}

func (c *Case) parseCaseYAML(text string) error {
	doc, err := parseDoc(text)
	if err != nil {
		return err
	}
	for _, e := range doc {
		switch e.key {
		case "entry":
			if e.val.kind != nodeScalar || e.val.scalar == "" {
				return errors.New("entry must be a non-empty path")
			}
			c.Entry = e.val.scalar
		case "mode":
			if e.val.kind != nodeScalar || (e.val.scalar != "lint" && e.val.scalar != "pipeline") {
				return fmt.Errorf("mode must be lint or pipeline, got %q", e.val.scalar)
			}
			c.Mode = e.val.scalar
		case "settings", "feature_flags", "variables":
			if e.val.kind != nodeMap {
				return fmt.Errorf("%s must be a map", e.key)
			}
			switch e.key {
			case "settings":
				c.Settings = e.val.mapping
			case "feature_flags":
				c.FeatureFlags = e.val.mapping
			default:
				c.Variables = e.val.mapping
			}
		default:
			return fmt.Errorf("unknown key %q", e.key)
		}
	}
	return nil
}
