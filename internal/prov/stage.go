package prov

import "fmt"

// Stage is a processing stage of the engine, in GitLab's order
// (docs/explanation/architecture.md §3). Stages compare with < and >: a
// smaller Stage runs earlier.
//
// The first eight stages are named after the snapshot each one produces, as
// `dump --stage <name>` accepts it; the last two produce no snapshot. The zero
// value, StageNone, is not a stage: it means "no stage" (for example "do not
// stop early" in an engine request).
type Stage uint8

// The stages, in processing order.
const (
	// StageNone is the zero value: no stage.
	StageNone Stage = iota
	// StageLoaded is stage 1, load: YAML parsing and $[[ ]] interpolation,
	// one tree per document (yamlx, interp).
	StageLoaded
	// StageIncluded is stage 2, include: documents fetched and deep-merged
	// into the root; include: removed (include, source).
	StageIncluded
	// StageExtended is stage 3, extends: jobs merged with their bases.
	StageExtended
	// StageReferenced is stage 4, reference: !reference tags replaced.
	StageReferenced
	// StageMerged is stage 5, edge stages: stages: wrapped in .pre/.post.
	// Its snapshot is GitLab's merged_yaml.
	StageMerged
	// StageInjected is stage 5b, server injection: recorded server-side
	// injections (pipeline execution policies, required templates) applied.
	StageInjected
	// StageComposed is stage 6, entry: typed configuration composed,
	// default: inherited, shorthands normalised, implicit defaults added.
	StageComposed
	// StageNormalized is stage 7, normalize: parallel and parallel:matrix
	// expanded, needs and dependencies rewritten.
	StageNormalized
	// StageLogic is stage 8, logical validations (undefined stages, needs,
	// cycles). It produces diagnostics, not a snapshot.
	StageLogic
	// StageSimulate is pipeline-creation simulation (rule evaluation against
	// an evaluation context), run after the engine. No snapshot.
	StageSimulate

	stageEnd // one past the last stage
)

var stageNames = [...]string{
	StageNone:       "none",
	StageLoaded:     "loaded",
	StageIncluded:   "included",
	StageExtended:   "extended",
	StageReferenced: "referenced",
	StageMerged:     "merged",
	StageInjected:   "injected",
	StageComposed:   "composed",
	StageNormalized: "normalized",
	StageLogic:      "logic",
	StageSimulate:   "simulate",
}

// Stages returns every stage, StageLoaded through StageSimulate, in
// processing order. The slice is newly allocated.
func Stages() []Stage {
	out := make([]Stage, 0, stageEnd-1)
	for s := StageLoaded; s < stageEnd; s++ {
		out = append(out, s)
	}
	return out
}

// IsValid reports whether s is one of StageLoaded through StageSimulate.
func (s Stage) IsValid() bool { return s > StageNone && s < stageEnd }

// HasSnapshot reports whether the stage produces a tree snapshot that
// `dump --stage` can show (StageLoaded through StageNormalized).
func (s Stage) HasSnapshot() bool { return s >= StageLoaded && s <= StageNormalized }

// String returns the stable name of the stage: "loaded", "included",
// "extended", "referenced", "merged", "injected", "composed", "normalized",
// "logic", "simulate", "none" for StageNone, and "stage(N)" for an unknown
// value. Names are part of the CLI and output contract and never change.
func (s Stage) String() string {
	if s < stageEnd {
		return stageNames[s]
	}
	return fmt.Sprintf("stage(%d)", uint8(s))
}

// ParseStage returns the stage named name (as String spells it). "none" and
// unknown names are errors.
func ParseStage(name string) (Stage, error) {
	for s := StageLoaded; s < stageEnd; s++ {
		if stageNames[s] == name {
			return s, nil
		}
	}
	return StageNone, fmt.Errorf("prov: unknown stage %q", name)
}

// MarshalText implements encoding.TextMarshaler with the stage name.
func (s Stage) MarshalText() ([]byte, error) {
	if !s.IsValid() {
		return nil, fmt.Errorf("prov: cannot marshal invalid stage %d", uint8(s))
	}
	return []byte(s.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseStage.
func (s *Stage) UnmarshalText(b []byte) error {
	v, err := ParseStage(string(b))
	if err != nil {
		return err
	}
	*s = v
	return nil
}
