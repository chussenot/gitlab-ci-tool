package compat

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
)

// Expected is GitLab's recorded result for one case (the oracle's JSON).
type Expected struct {
	Stamp     Value
	Valid     bool
	Errors    []string
	Warnings  []string
	YAMLError *YAMLError // nil when the recording says null
	Merged    Value
	Stages    Value // an array of strings, or null
	Jobs      Value
	Includes  Value
	// Composed is {stages, jobs} of Config (the entry stage's output), or null.
	Composed Value
	// Pipeline is what a dry_run case records besides; nil otherwise.
	Pipeline *Pipeline
	// Recorded lists the comparable fields the recording holds, null or not.
	Recorded Fields
	// merged_yaml is accepted but not compared: Merged is the comparable form.
}

// parseExpected reads a recording made under ruby ("": not checked).
func parseExpected(data []byte, pin Pin, ruby string) (*Expected, error) {
	root, err := ParseValue(data)
	if err != nil {
		return nil, err
	}
	if root.Kind != Object {
		return nil, errors.New("the recording must be a JSON object")
	}
	e := &Expected{}
	have := map[string]bool{}
	for _, m := range root.Members {
		have[m.Key] = true
		for _, n := range fieldNames {
			if n.name == m.Key {
				e.Recorded |= n.f
			}
		}
		v := m.Value
		switch m.Key {
		case "stamp":
			if v.Kind != Object {
				return nil, errors.New("stamp must be an object")
			}
			e.Stamp = v
		case "valid":
			if v.Kind != Bool {
				return nil, errors.New("valid must be a boolean")
			}
			e.Valid = v.Bool
		case "errors":
			if e.Errors, err = stringList(v, "errors"); err != nil {
				return nil, err
			}
		case "warnings":
			if e.Warnings, err = stringList(v, "warnings"); err != nil {
				return nil, err
			}
		case "stages":
			if v.Kind != Null {
				if v.Kind != Array || slices.ContainsFunc(v.Items, func(s Value) bool { return s.Kind != String && s.Kind != Sym && s.Kind != Bytes }) {
					return nil, errors.New("stages must be null or an array of strings and symbols")
				}
			}
			e.Stages = v
		case "yaml_error":
			if e.YAMLError, err = yamlError(v); err != nil {
				return nil, err
			}
		case "merged":
			e.Merged = v
		case "composed":
			if v.Kind != Object && v.Kind != Null {
				return nil, errors.New("composed must be an object or null")
			}
			e.Composed = v
		case "pipeline":
			if e.Pipeline, err = parsePipeline(v); err != nil {
				return nil, err
			}
		case "merged_yaml":
			if v.Kind != String && v.Kind != Null {
				return nil, errors.New("merged_yaml must be a string or null")
			}
		case "jobs", "includes":
			if v.Kind != Array && v.Kind != Null {
				return nil, fmt.Errorf("%s must be an array or null", m.Key)
			}
			if m.Key == "jobs" {
				e.Jobs = v
			} else {
				e.Includes = v
			}
		default:
			return nil, fmt.Errorf("unknown field %q", m.Key)
		}
	}
	for _, k := range []string{"stamp", "valid", "errors", "warnings"} {
		if !have[k] {
			return nil, fmt.Errorf("missing field %q", k)
		}
	}
	if err := checkStamp(e.Stamp, pin, ruby); err != nil {
		return nil, err
	}
	return e, nil
}

func checkStamp(stamp Value, pin Pin, ruby string) error {
	// The commit and the Ruby are checked when the pin names them: a recording
	// made with --allow-unpinned, or on another Ruby, is not one for this pin.
	for _, f := range []struct{ key, want string }{
		{"gitlab_version", pin.Version}, {"edition", pin.Edition},
		{"gitlab_commit", pin.Commit}, {"ruby", ruby},
	} {
		k, want := f.key, f.want
		if want == "" {
			continue
		}
		if v, ok := stamp.Get(k); ok && (v.Kind != String || v.Str != want) {
			return fmt.Errorf("stamp.%s is %s, the pin is %q", k, v.describe(), want)
		}
	}
	return nil
}

func stringList(v Value, name string) ([]string, error) {
	if v.Kind != Array {
		return nil, fmt.Errorf("%s must be an array of strings", name)
	}
	out := make([]string, 0, len(v.Items))
	for _, it := range v.Items {
		if it.Kind != String {
			return nil, fmt.Errorf("%s must be an array of strings", name)
		}
		out = append(out, it.Str)
	}
	return out, nil
}

func yamlError(v Value) (*YAMLError, error) {
	if v.Kind == Null {
		return nil, nil
	}
	if v.Kind != Object {
		return nil, errors.New("yaml_error must be an object or null")
	}
	ye := &YAMLError{}
	hasLine, hasColumn := false, false
	for _, m := range v.Members {
		switch m.Key {
		case "line", "column":
			n, err := strconv.ParseFloat(m.Value.Str, 64)
			if m.Value.Kind != Number || err != nil || n != math.Trunc(n) {
				return nil, fmt.Errorf("yaml_error.%s must be an integer", m.Key)
			}
			if m.Key == "line" {
				ye.Line, hasLine = int(n), true
			} else {
				ye.Column, hasColumn = int(n), true
			}
		case "problem", "context":
			if m.Value.Kind != String && m.Value.Kind != Null {
				return nil, fmt.Errorf("yaml_error.%s must be a string or null", m.Key)
			}
			if m.Key == "problem" {
				ye.Problem = m.Value.Str
			} else {
				ye.Context = m.Value.Str
			}
		default:
			return nil, fmt.Errorf("yaml_error: unknown field %q", m.Key)
		}
	}
	if !hasLine || !hasColumn {
		return nil, errors.New("yaml_error.line and yaml_error.column are required")
	}
	return ye, nil
}
