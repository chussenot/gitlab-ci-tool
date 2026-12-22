// Upstream: lib/gitlab/ci/config/normalizer/factory.rb

package normalize

import (
	"strconv"

	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// instance is one job a parallel strategy generates (NumberStrategy or
// MatrixStrategy).
type instance struct {
	name         tree.RubyString
	index, total int
	// from is the value the instance comes from: the matrix row, or the
	// parallel value of parallel: N.
	from *tree.Node
	// row is the matrix row, nil for parallel: N; keys and elems are the
	// combination: the row's keys and one element of each value list.
	row         *tree.Node
	keys, elems []*tree.Node
}

// create is Factory#create: NumberStrategy, then MatrixStrategy; no
// instance when neither applies.
func (nz *normalizer) create(name tree.RubyString, config *tree.Node) []*instance {
	m := mapOf(config)
	number := config
	if m != nil {
		number, _ = m.Get("number") // nil when absent
	}
	if number != nil {
		if total, ok := number.Int(); ok {
			out := make([]*instance, total)
			for i := range out {
				out[i] = &instance{name: nz.join(config, "", name, tree.Text(" "+strconv.Itoa(i+1)+"/"+strconv.FormatInt(total, 10))), index: i + 1, total: int(total), from: config}
			}
			return out
		}
	}
	if m != nil {
		if matrix, ok := m.Get("matrix"); ok {
			return nz.matrix(name, matrix)
		}
	}
	return nil
}

// matrix is MatrixStrategy.build_from: per row, the Cartesian product of its
// value lists, the first key varying slowest.
func (nz *normalizer) matrix(name tree.RubyString, matrix *tree.Node) []*instance {
	var out []*instance
	for _, row := range matrix.ItemSlice() {
		m := mapOf(row)
		if m == nil {
			continue
		}
		keys := make([]*tree.Node, 0, m.Len())
		lists := make([][]*tree.Node, 0, m.Len())
		for k, v := range m.All() {
			keys = append(keys, k)
			lists = append(lists, v.ItemSlice())
		}
		for _, combo := range product(lists) {
			out = append(out, &instance{from: row, row: row, keys: keys, elems: combo})
		}
	}
	for i, in := range out {
		in.index, in.total = i+1, len(out)
		labels := make([]tree.RubyString, 0, len(in.elems))
		for _, e := range in.elems {
			if l := label(e); l != nil && l.Kind() != tree.KindNull { // labels.values.compact
				labels = append(labels, nz.toS(l))
			}
		}
		in.name = nz.join(in.row, "", name, tree.Text(": ["), nz.join(in.row, ", ", labels...), tree.Text("]"))
	}
	return out
}

// product is values[0].product(*values.from(1)).
func product(lists [][]*tree.Node) [][]*tree.Node {
	if len(lists) == 0 {
		return nil
	}
	out := [][]*tree.Node{{}}
	for _, l := range lists {
		next := make([][]*tree.Node, 0, len(out)*len(l))
		for _, prefix := range out {
			for _, e := range l {
				next = append(next, append(prefix[:len(prefix):len(prefix)], e))
			}
		}
		out = next
	}
	return out
}

// value is MatrixValue.value: an alias hash's :value, else the element.
func value(e *tree.Node) *tree.Node {
	if mapOf(e) != nil {
		return get(e, "value")
	}
	return e
}

// label is MatrixValue.label: an alias hash's :alias, else the element.
func label(e *tree.Node) *tree.Node {
	if mapOf(e) != nil {
		return get(e, "alias")
	}
	return e
}

// aliased is `job.labels != job.resolved_variables` of a matrix job.
func (in *instance) aliased() bool {
	for _, e := range in.elems {
		if mapOf(e) != nil && !equal(label(e), value(e)) {
			return true
		}
	}
	return false
}

// matches compares in's resolved variables with need's, which never has
// aliases: all equal (Hash#==), or with alias, each equal to the value or
// the label.
func (in *instance) matches(need *instance, alias bool) bool {
	for i, k := range need.keys {
		j := in.indexOf(k)
		if j < 0 {
			return false
		}
		want := value(need.elems[i])
		if !equal(value(in.elems[j]), want) && (!alias || !equal(label(in.elems[j]), want)) {
			return false
		}
	}
	return true
}

func (in *instance) indexOf(k *tree.Node) int {
	id := tree.KeyOf(k)
	for i, x := range in.keys {
		if tree.KeyOf(x) == id {
			return i
		}
	}
	return -1
}

// equal is Ruby's == on two values, nil included.
func equal(a, b *tree.Node) bool {
	if a == nil || b == nil {
		return (a == nil || a.Kind() == tree.KindNull) && (b == nil || b.Kind() == tree.KindNull)
	}
	return tree.Equal(a, b)
}
