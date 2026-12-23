package prov

import (
	"fmt"
	"slices"
)

// Op is the operation that produced a value (docs/explanation/provenance.md
// §3). The zero value, OpNone, is not an operation.
type Op uint8

// The operations. The comment on each says when it is produced, what its
// inputs and shadowed derivations are, and which Detail type it carries.
const (
	// OpNone is the zero value: no operation. A derivation never has it.
	OpNone Op = iota
	// OpParse: a value read from a document. Terminal (no inputs); always has
	// a position. Detail: ParseDetail.
	OpParse
	// OpCoerce: a plain scalar resolved by YAML 1.1 rules to a non-string
	// (on → true, 1.10 → 1.1, 010 → 8). Input: the parse derivation.
	// Detail: CoerceDetail.
	OpCoerce
	// OpAlias: an *alias expanded. Input: the anchored value. Detail:
	// AliasDetail.
	OpAlias
	// OpYAMLMerge: a "<<:" merge key contributed keys. Inputs: the merged
	// map(s). Shadowed: keys the explicit map overrode. Detail:
	// YAMLMergeDetail.
	OpYAMLMerge
	// OpDuplicateKey: a mapping repeated a key; the last value wins (Psych).
	// Input: the last value. Shadowed: the earlier values. Detail:
	// DuplicateKeyDetail.
	OpDuplicateKey
	// OpInterpolate: $[[ inputs.x ]] replaced. Inputs: the template string
	// and each input value used. Detail: InterpolateDetail.
	OpInterpolate
	// OpInputDefault: an input took its spec:inputs:<name>:default. Input:
	// the default node. Detail: InputDefaultDetail.
	OpInputDefault
	// OpIncludeMerge: documents deep-merged into the root. Inputs: the
	// merged maps. Detail: IncludeMergeDetail.
	OpIncludeMerge
	// OpOverride: a deep merge replaced a non-map value. Input: the winning
	// value. Shadowed: the losing value(s). Emitted by every merge-like
	// operation (include, extends, yaml-merge, default…), so one query answers
	// "what overrode this?". Detail: OverrideDetail.
	OpOverride
	// OpExtends: a job inherited a key from an extends base. Input: the base
	// value. Detail: ExtendsDetail.
	OpExtends
	// OpReference: !reference [a, b] replaced. Inputs: the target value, then
	// (for a resolved reference) the !reference node's own derivation, the
	// route (extends, <<) by which the tag reached its position; that second
	// input is not an origin of the value. Detail: ReferenceDetail.
	OpReference
	// OpFlatten: a keyword's nested sequences flattened when the entry builds
	// its value (script, rules, stages; the entry stage, StageComposed).
	// Inputs: the nested sequences. Detail: FlattenDetail.
	OpFlatten
	// OpInject: the engine synthesised a value GitLab also synthesises
	// (.pre/.post stages, the default stage list, when: on_success).
	// Terminal; no position. Detail: InjectDetail.
	OpInject
	// OpDefault: a job inherited a key from default:. Input: the default:
	// value. Detail: DefaultDetail.
	OpDefault
	// OpInheritVariables: a job received a global variable. Input: the
	// value the job ends with: the global variable, or the job-level value
	// that overrides a global it would have received, which is then
	// Shadowed. Detail: InheritVariablesDetail.
	OpInheritVariables
	// OpNormalize: a shorthand expanded to its canonical form
	// (image: x → {name: x}). Input: the shorthand. Detail: NormalizeDetail.
	OpNormalize
	// OpMatrixExpand: a parallel job cloned per instance. Inputs: the
	// original job and the matrix row. Detail: MatrixExpandDetail.
	OpMatrixExpand
	// OpPolicyInject: a value present in a recorded GitLab result has no
	// source in the repository (EE policies, required templates). Terminal;
	// no position. Detail: PolicyInjectDetail.
	OpPolicyInject

	opEnd // one past the last op
)

var opNames = [...]string{
	OpNone:             "none",
	OpParse:            "parse",
	OpCoerce:           "coerce",
	OpAlias:            "alias",
	OpYAMLMerge:        "yaml-merge",
	OpDuplicateKey:     "duplicate-key",
	OpInterpolate:      "interpolate",
	OpInputDefault:     "input-default",
	OpIncludeMerge:     "include-merge",
	OpOverride:         "override",
	OpExtends:          "extends",
	OpReference:        "reference",
	OpFlatten:          "flatten",
	OpInject:           "inject",
	OpDefault:          "default",
	OpInheritVariables: "inherit-variables",
	OpNormalize:        "normalize",
	OpMatrixExpand:     "matrix-expand",
	OpPolicyInject:     "policy-inject",
}

// opStages lists, for each op, the stages allowed to emit it. Check enforces
// it. The first entry is the op's home stage.
var opStages = [...][]Stage{
	OpParse:            {StageLoaded},
	OpCoerce:           {StageLoaded},
	OpAlias:            {StageLoaded},
	OpYAMLMerge:        {StageLoaded},
	OpDuplicateKey:     {StageLoaded},
	OpInterpolate:      {StageLoaded},
	OpInputDefault:     {StageLoaded},
	OpIncludeMerge:     {StageIncluded},
	OpOverride:         {StageIncluded, StageLoaded, StageExtended, StageInjected, StageComposed, StageNormalized},
	OpExtends:          {StageExtended},
	OpReference:        {StageReferenced},
	OpFlatten:          {StageComposed},
	OpInject:           {StageMerged, StageIncluded, StageComposed, StageNormalized},
	OpDefault:          {StageComposed},
	OpInheritVariables: {StageComposed},
	OpNormalize:        {StageComposed, StageNormalized},
	OpMatrixExpand:     {StageNormalized},
	OpPolicyInject:     {StageInjected},
}

// Ops returns every operation, OpParse through OpPolicyInject, in declaration
// order. The slice is newly allocated.
func Ops() []Op {
	out := make([]Op, 0, opEnd-1)
	for o := OpParse; o < opEnd; o++ {
		out = append(out, o)
	}
	return out
}

// IsValid reports whether o is one of OpParse through OpPolicyInject.
func (o Op) IsValid() bool { return o > OpNone && o < opEnd }

// String returns the stable name of the operation, as provenance.md §3 and
// the JSON output spell it ("parse", "yaml-merge", "inherit-variables", …),
// "none" for OpNone and "op(N)" for an unknown value. Names never change.
func (o Op) String() string {
	if o < opEnd {
		return opNames[o]
	}
	return fmt.Sprintf("op(%d)", uint8(o))
}

// ParseOp returns the operation named name (as String spells it). "none" and
// unknown names are errors.
func ParseOp(name string) (Op, error) {
	for o := OpParse; o < opEnd; o++ {
		if opNames[o] == name {
			return o, nil
		}
	}
	return OpNone, fmt.Errorf("prov: unknown op %q", name)
}

// IsTerminal reports whether derivations of this op are leaves of the DAG
// (they have no inputs): OpParse, OpInject and OpPolicyInject. Every other
// op derives its value from at least one input.
func (o Op) IsTerminal() bool {
	return o == OpParse || o == OpInject || o == OpPolicyInject
}

// NeedsPos reports whether derivations of this op must carry a position:
// true for OpParse only. Synthesised values (OpInject, OpPolicyInject) have
// no source position; every other op may or may not have a syntactic site.
func (o Op) NeedsPos() bool { return o == OpParse }

// CanShadow reports whether derivations of this op may have shadowed
// derivations (values they replaced): OpOverride, OpYAMLMerge,
// OpDuplicateKey and OpInheritVariables.
func (o Op) CanShadow() bool {
	switch o {
	case OpOverride, OpYAMLMerge, OpDuplicateKey, OpInheritVariables:
		return true
	default:
		return false
	}
}

// Stage returns the op's home stage: the stage that normally emits it
// (StageLoaded for parse, StageIncluded for override, …), or StageNone for an
// invalid op.
func (o Op) Stage() Stage {
	if !o.IsValid() {
		return StageNone
	}
	return opStages[o][0]
}

// AllowedIn reports whether a derivation of op o may be produced by stage s.
// Most ops belong to one stage. OpOverride may come from any merge-like stage
// (loaded for YAML merge keys, included, extended, injected, composed,
// normalized); OpInject from edge stages (merged), include metadata
// (included), composition (composed) or normalisation (normalized);
// OpNormalize from composed or normalized.
func (o Op) AllowedIn(s Stage) bool {
	if !o.IsValid() {
		return false
	}
	return slices.Contains(opStages[o], s)
}

// MarshalText implements encoding.TextMarshaler with the op name.
func (o Op) MarshalText() ([]byte, error) {
	if !o.IsValid() {
		return nil, fmt.Errorf("prov: cannot marshal invalid op %d", uint8(o))
	}
	return []byte(o.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler with ParseOp.
func (o *Op) UnmarshalText(b []byte) error {
	v, err := ParseOp(string(b))
	if err != nil {
		return err
	}
	*o = v
	return nil
}
