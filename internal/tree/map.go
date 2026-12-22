package tree

import (
	"errors"
	"iter"
	"maps"
	"slices"
)

// indexThreshold is the size from which a Map keeps a hash index; smaller
// maps are scanned linearly.
const indexThreshold = 16

// Entry is one key/value pair of a Map.
type Entry struct {
	Key, Value *Node
}

type entry struct {
	key, value *Node
	id         KeyID
}

// Map is an immutable, insertion-ordered Ruby Hash. Keys are nodes of any
// kind, compared by KeyOf (Ruby eql?): 1, "1" and :"1" are distinct keys.
// Build one with a MapBuilder. A nil *Map behaves as the empty map.
type Map struct {
	entries []entry
	index   map[KeyID]int // nil below indexThreshold
}

var emptyMap = &Map{}

// Len returns the number of entries.
func (m *Map) Len() int {
	if m == nil {
		return 0
	}
	return len(m.entries)
}

// At returns entry i in insertion order. It panics if i is out of range.
func (m *Map) At(i int) Entry {
	e := m.entries[i]
	return Entry{e.key, e.value}
}

// All iterates over the entries in insertion order.
func (m *Map) All() iter.Seq2[*Node, *Node] {
	return func(yield func(*Node, *Node) bool) {
		if m == nil {
			return
		}
		for _, e := range m.entries {
			if !yield(e.key, e.value) {
				return
			}
		}
	}
}

// Keys iterates over the keys in insertion order.
func (m *Map) Keys() iter.Seq[*Node] {
	return func(yield func(*Node) bool) {
		for k := range m.All() {
			if !yield(k) {
				return
			}
		}
	}
}

// Entries returns a new slice of the entries in insertion order.
func (m *Map) Entries() []Entry {
	out := make([]Entry, m.Len())
	for i := range out {
		out[i] = m.At(i)
	}
	return out
}

// IndexOf returns the position of key, or -1.
func (m *Map) IndexOf(key *Node) int {
	if m == nil {
		return -1
	}
	return find(m.entries, m.index, KeyOf(key))
}

// Lookup returns the value stored under key (compared with KeyOf) and true,
// or nil and false.
func (m *Map) Lookup(key *Node) (*Node, bool) {
	i := m.IndexOf(key)
	if i < 0 {
		return nil, false
	}
	return m.entries[i].value, true
}

// Entry returns the stored entry for key (its stored key node, which keeps
// the first position, and its value) and true, or a zero Entry and false.
func (m *Map) Entry(key *Node) (Entry, bool) {
	i := m.IndexOf(key)
	if i < 0 {
		return Entry{}, false
	}
	return m.At(i), true
}

// Get returns the value under the Symbol key :name and true, or nil and false.
// It is the lookup every stage after load uses: GitLab symbolises String keys
// when it loads a document, and looks jobs, keywords and !reference paths up
// by Symbol, so an Integer key 1 or a Bool key true is never found by name.
func (m *Map) Get(name string) (*Node, bool) {
	i := m.indexOfText(KindSym, name)
	if i < 0 {
		return nil, false
	}
	return m.entries[i].value, true
}

// GetStr returns the value under the String key "name" and true, or nil and
// false. It is for code running before symbolisation (inside the load
// stage).
func (m *Map) GetStr(name string) (*Node, bool) {
	i := m.indexOfText(KindStr, name)
	if i < 0 {
		return nil, false
	}
	return m.entries[i].value, true
}

func (m *Map) indexOfText(k Kind, name string) int {
	if m == nil {
		return -1
	}
	if m.index != nil {
		return find(m.entries, m.index, textID(k, name))
	}
	for i, e := range m.entries {
		if kk := e.key.val(); kk.kind == k && kk.s == name && !kk.bin {
			return i
		}
	}
	return -1
}

func find(entries []entry, index map[KeyID]int, id KeyID) int {
	if index != nil {
		if i, ok := index[id]; ok {
			return i
		}
		return -1
	}
	for i := range entries {
		if entries[i].id == id {
			return i
		}
	}
	return -1
}

// Builder returns a MapBuilder initialised with m's entries. The builder
// shares m's storage until its first modification, so deriving a map that
// changes a few keys costs one copy of the entry list, and every unchanged
// value is shared by pointer.
func (m *Map) Builder() *MapBuilder {
	if m == nil {
		return NewMapBuilder(0)
	}
	return &MapBuilder{entries: m.entries, index: m.index, shared: true}
}

// MapBuilder builds a Map. It is not safe for concurrent use. After Freeze it
// refuses every modification (they panic).
type MapBuilder struct {
	entries []entry
	index   map[KeyID]int
	shared  bool // entries and index belong to a frozen Map
	frozen  *Map
}

// NewMapBuilder returns an empty builder with room for capacity entries.
func NewMapBuilder(capacity int) *MapBuilder {
	return &MapBuilder{entries: make([]entry, 0, capacity)}
}

// ErrDuplicateKey is returned by Rename and Replace when the new key is
// already used by another entry.
var ErrDuplicateKey = errors.New("tree: key already present")

// ErrNoKey is returned by Rename and Replace when the old key is absent.
var ErrNoKey = errors.New("tree: key not present")

func (b *MapBuilder) mutable() {
	if b.frozen != nil {
		panic("tree: MapBuilder used after Freeze")
	}
	if b.shared {
		b.entries = slices.Clone(b.entries)
		if b.index != nil {
			b.index = maps.Clone(b.index)
		}
		b.shared = false
	}
}

// Len returns the number of entries so far.
func (b *MapBuilder) Len() int { return len(b.entries) }

// IndexOf returns the position of key, or -1.
func (b *MapBuilder) IndexOf(key *Node) int { return find(b.entries, b.index, KeyOf(key)) }

// Lookup returns the value under key and true, or nil and false.
func (b *MapBuilder) Lookup(key *Node) (*Node, bool) {
	i := b.IndexOf(key)
	if i < 0 {
		return nil, false
	}
	return b.entries[i].value, true
}

// At returns entry i. It panics if i is out of range.
func (b *MapBuilder) At(i int) Entry {
	e := b.entries[i]
	return Entry{e.key, e.value}
}

// Set stores value under key with Ruby Hash#[]= semantics: an existing key
// keeps its position and its stored key node (Ruby keeps the original key
// object) and takes the new value; a new key is appended. It panics if key or
// value is nil.
func (b *MapBuilder) Set(key, value *Node) {
	if key == nil || value == nil {
		panic("tree: nil map key or value")
	}
	id := KeyOf(key)
	if i := find(b.entries, b.index, id); i >= 0 {
		b.setValueAt(i, value)
		return
	}
	b.appendEntry(entry{key, value, id})
}

func (b *MapBuilder) setValueAt(i int, v *Node) {
	if b.entries[i].value == v {
		return
	}
	b.mutable()
	b.entries[i].value = v
}

// appendEntry appends e, whose key must be absent.
func (b *MapBuilder) appendEntry(e entry) {
	b.mutable()
	b.entries = append(b.entries, e)
	if b.index != nil {
		b.index[e.id] = len(b.entries) - 1
	} else if len(b.entries) >= indexThreshold {
		b.reindex()
	}
}

// Delete removes key and reports whether it was present. Later entries move
// up one position.
func (b *MapBuilder) Delete(key *Node) bool {
	i := b.IndexOf(key)
	if i < 0 {
		return false
	}
	b.mutable()
	b.entries = slices.Delete(b.entries, i, i+1)
	if b.index != nil {
		b.reindex()
	}
	return true
}

// Rename replaces the key node of the entry stored under old with newKey,
// keeping the entry's position and value. It returns ErrNoKey if old is
// absent and ErrDuplicateKey if newKey identifies another entry. newKey may
// be the same key as old (KeyOf), to replace only the key node.
func (b *MapBuilder) Rename(old, newKey *Node) error {
	i := b.IndexOf(old)
	if i < 0 {
		return ErrNoKey
	}
	return b.Replace(old, newKey, b.entries[i].value)
}

// Replace replaces the entry stored under old by newKey and value, at the
// same position. It returns ErrNoKey if old is absent and ErrDuplicateKey if
// newKey identifies another entry. It panics if newKey or value is nil.
func (b *MapBuilder) Replace(old, newKey, value *Node) error {
	if newKey == nil || value == nil {
		panic("tree: nil map key or value")
	}
	i := b.IndexOf(old)
	if i < 0 {
		return ErrNoKey
	}
	id := KeyOf(newKey)
	if j := find(b.entries, b.index, id); j >= 0 && j != i {
		return ErrDuplicateKey
	}
	b.mutable()
	oldID := b.entries[i].id
	b.entries[i] = entry{newKey, value, id}
	if b.index != nil && oldID != id {
		delete(b.index, oldID)
		b.index[id] = i
	}
	return nil
}

func (b *MapBuilder) reindex() {
	b.index = make(map[KeyID]int, len(b.entries))
	for i, e := range b.entries {
		b.index[e.id] = i
	}
}

// Freeze returns the built Map. The builder cannot be modified afterwards;
// calling Freeze again returns the same Map. When the builder was derived
// from a Map and never modified, the result shares that Map's storage.
func (b *MapBuilder) Freeze() *Map {
	if b.frozen != nil {
		return b.frozen
	}
	if len(b.entries) == 0 {
		b.frozen = emptyMap
		return b.frozen
	}
	if b.index == nil && len(b.entries) >= indexThreshold {
		b.reindex()
	} else if b.index != nil && len(b.entries) < indexThreshold && !b.shared {
		b.index = nil
	}
	b.frozen = &Map{entries: b.entries, index: b.index}
	return b.frozen
}

// Node freezes the builder and returns a Map node holding the result.
func (b *MapBuilder) Node(m Meta) *Node { return NewMap(b.Freeze(), m) }
