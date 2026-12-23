package main

import (
	"cmp"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/compat"
)

// unit is a part of an archive the minimiser can leave out: a whole member, or
// one line of a repository file.
type unit struct {
	member int
	line   int // -1: the member
}

// shrinking is the state of one finding's delta debugging.
type shrinking struct {
	signature string
	comment   string
	files     []compat.File
	removable map[int]bool // the members that can go
	split     map[int]bool // the members whose lines can go
	units     []unit       // what is left
	parts     int          // how many chunks the units are cut in
	best      string       // the smallest archive that shows the divergence, recorded unless the oracle refuses it
	done      bool
}

func newShrinking(signature, recorded string, pin compat.Pin) (*shrinking, error) {
	c, err := compat.ParseCase(recorded, pin)
	if err != nil {
		return nil, err
	}
	comment, files, err := compat.ParseArchive(recorded)
	if err != nil {
		return nil, err
	}
	s := &shrinking{signature: signature, comment: comment, best: recorded, parts: 2, removable: map[int]bool{}, split: map[int]bool{}}
	for _, f := range files {
		if strings.HasPrefix(f.Name, "expected/") {
			continue
		}
		m := len(s.files)
		s.files = append(s.files, f)
		_, repo := c.File(f.Name)
		if f.Name != c.Entry && f.Name != "case.yaml" && f.Name != "context.json" {
			s.removable[m] = true
			s.units = append(s.units, unit{m, -1})
		}
		if repo {
			s.split[m] = true
			for i := range strings.SplitAfter(f.Data, "\n") {
				s.units = append(s.units, unit{m, i})
			}
		}
	}
	return s, nil
}

// render is the archive that keeps only units.
func (s *shrinking) render(units []unit) string {
	keep := map[unit]bool{}
	for _, u := range units {
		keep[u] = true
	}
	var files []compat.File
	for m, f := range s.files {
		if s.removable[m] && !keep[unit{m, -1}] {
			continue
		}
		if s.split[m] {
			var b strings.Builder
			for i, l := range strings.SplitAfter(f.Data, "\n") {
				if keep[unit{m, i}] {
					b.WriteString(l)
				}
			}
			f.Data = b.String()
		}
		files = append(files, f)
	}
	return format(s.comment, files)
}

// candidates are the archives with one chunk of what is left removed.
func (s *shrinking) candidates() (archives []string, left [][]unit) {
	n := len(s.units)
	s.parts = min(s.parts, n)
	for i := range s.parts {
		rest := append(append([]unit{}, s.units[:i*n/s.parts]...), s.units[(i+1)*n/s.parts:]...)
		archives, left = append(archives, s.render(rest)), append(left, rest)
	}
	return archives, left
}

// minimize shrinks every finding until no single line or member can go. Each
// round asks the oracle once, about every candidate of every finding.
func (z *fuzzer) minimize(findings []*finding) error {
	states := make([]*shrinking, len(findings))
	for i, f := range findings {
		s, err := newShrinking(f.signature, f.archive, z.pin)
		if err != nil {
			return err
		}
		states[i] = s
	}
	for round := 1; ; round++ {
		type try struct {
			s    *shrinking
			left []unit
		}
		var archives []string
		var tries []try
		for _, s := range states {
			if s.done {
				continue
			}
			as, left := s.candidates()
			archives = append(archives, as...)
			for _, l := range left {
				tries = append(tries, try{s, l})
			}
		}
		if len(archives) == 0 {
			break
		}
		z.logf("minimising, round %d: %d candidates", round, len(archives))
		recs, err := z.oracle.record(archives)
		if err != nil {
			return err
		}
		shrunk := map[*shrinking]bool{}
		for i, rec := range recs {
			s := tries[i].s
			if shrunk[s] {
				continue
			}
			if v, err := z.verdictOf(archives[i], rec); err != nil || v.signature != s.signature {
				continue
			}
			shrunk[s] = true
			s.units, s.best = tries[i].left, cmp.Or(rec.archive, archives[i])
			s.parts = max(s.parts-1, 2)
			s.done = len(s.units) == 0
		}
		for _, s := range states {
			switch {
			case s.done || shrunk[s]:
			case s.parts >= len(s.units):
				s.done = true
			default:
				s.parts *= 2
			}
		}
	}
	for i, s := range states {
		findings[i].minimal = s.best
	}
	return nil
}
