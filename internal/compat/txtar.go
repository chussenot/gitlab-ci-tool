package compat

import (
	"fmt"
	"strings"
)

// File is one named file of a txtar archive.
type File struct {
	Name string
	Data string
}

// parseTxtar splits a txtar archive into its leading comment and its files.
// A marker is a line "-- name --"; a file's content runs to the next marker.
// The format is Go's golang.org/x/tools/txtar, minus its newline fix-up: the
// content is kept exactly as written, so a case can carry a file without a
// final newline.
func parseTxtar(data string) (comment string, files []File, err error) {
	lines := strings.SplitAfter(data, "\n")
	var cur *File
	var buf strings.Builder
	flush := func() {
		if cur != nil {
			cur.Data = buf.String()
			files = append(files, *cur)
		} else {
			comment = buf.String()
		}
		buf.Reset()
	}
	seen := map[string]bool{}
	for _, line := range lines {
		if name, ok := marker(line); ok {
			flush()
			if seen[name] {
				return "", nil, fmt.Errorf("txtar: file %q appears twice", name)
			}
			seen[name] = true
			cur = &File{Name: name}
			continue
		}
		buf.WriteString(line)
	}
	flush()
	return comment, files, nil
}

func marker(line string) (string, bool) {
	s := strings.TrimRight(line, "\r\n")
	if !strings.HasPrefix(s, "-- ") || !strings.HasSuffix(s, " --") || len(s) < 7 {
		return "", false
	}
	name := strings.TrimSpace(s[3 : len(s)-3])
	if name == "" {
		return "", false
	}
	return name, true
}

// ParseArchive splits an archive into its comment and its members, unvalidated:
// ParseCase reads the case it is.
func ParseArchive(archive string) (comment string, files []File, err error) {
	return parseTxtar(archive)
}
