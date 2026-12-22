package evalctx

// State says what the context knows about a fact. The zero value is Unknown,
// so that a fact nothing filled in is never taken for an absent one.
type State uint8

// The three states of a fact.
const (
	// Unknown: the context does not say; whatever reads it is undecided.
	Unknown State = iota
	// Absent: GitLab has no such thing (a null variable, no diff, a ref
	// that does not resolve).
	Absent
	// Given: the value is known.
	Given
)

// Fact is a fact of the context in one of the three states.
type Fact[T any] struct {
	state State
	value T
}

// Value returns the given fact v.
func Value[T any](v T) Fact[T] { return Fact[T]{Given, v} }

// None returns a fact known to be absent.
func None[T any]() Fact[T] { return Fact[T]{state: Absent} }

// Get returns the value, meaningful only when the state is Given, and the
// state.
func (f Fact[T]) Get() (T, State) { return f.value, f.state }
