// Upstream: lib/gitlab/ci/config/entry/product/parallel.rb
// Upstream: lib/gitlab/ci/config/entry/product/matrix.rb
// Upstream: lib/gitlab/ci/config/entry/product/variables.rb
// Upstream: lib/gitlab/ci/config/entry/product/matrix_value.rb

package keyword

import (
	"math/big"

	"github.com/chussenot/gitlab-ci-tool/internal/entry"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

const (
	parallelUpstream = "lib/gitlab/ci/config/entry/product/parallel.rb"
	// parallelLimit is Entry::Product::Parallel::PARALLEL_LIMIT.
	parallelLimit = 200
)

// strategyAllowed is `opt(:allowed_strategies)` including strategy: true
// when the context names none.
func strategyAllowed(n *entry.Node, strategy string) bool {
	allowed := strs(n.Opt("allowed_strategies"))
	if allowed == nil {
		return true
	}
	for _, s := range allowed {
		if s == strategy {
			return true
		}
	}
	return false
}

// Parallel is Entry::Product::Parallel, `parallel:` on a job, a bridge or a
// need: a number (ParallelBuilds) or a Hash with `matrix` (MatrixBuilds).
// Expanding the jobs is the normaliser's work, not this entry's.
var Parallel = &entry.Def{
	Name:     "Parallel",
	Upstream: parallelUpstream,
	Strategies: []entry.Strategy{
		{Def: ParallelBuilds, If: func(c *tree.Node) bool { return isKind(c, tree.KindInt) || isKind(c, tree.KindFloat) }},
		{Def: MatrixBuilds, If: func(c *tree.Node) bool { return isKind(c, tree.KindMap) }},
	},
	Unknown: &entry.Def{
		Name:     "UnknownStrategy",
		Upstream: parallelUpstream,
		Errors:   func(n *entry.Node) []string { return []string{n.Location() + " should be an integer or a hash"} },
	},
}

// ParallelBuilds is Parallel::ParallelBuilds: `parallel: N`, an integer from
// 1 to 200, with the value {number: N}.
var ParallelBuilds = &entry.Def{
	Name:     "ParallelBuilds",
	Upstream: parallelUpstream,
	Validations: []entry.Validation{
		entry.Validates("config", entry.Numericality(true, entry.GreaterThanOrEqualTo(1), entry.LessThanOrEqualTo(parallelLimit))).AllowNil(),
		entry.Validate(func(v *entry.V) {
			if !strategyAllowed(v.Node(), "numeric") {
				v.Add("config", `cannot use "parallel: <number>".`)
			}
		}),
	},
	Value: func(n *entry.Node) *tree.Node {
		return symMap(n.Normalized(n.Config()), false, kv{"number", n.Config()})
	},
}

// MatrixBuilds is Parallel::MatrixBuilds: `parallel: {matrix: [...]}`.
var MatrixBuilds = &entry.Def{
	Name:     "MatrixBuilds",
	Upstream: parallelUpstream,
	Kind:     entry.Configurable,
	Validations: []entry.Validation{
		entry.Validates("config", entry.AllowedKeys("matrix")),
		entry.Validates("config", entry.RequiredKeys("matrix")),
		entry.Validate(func(v *entry.V) {
			if !strategyAllowed(v.Node(), "matrix") {
				v.Add("config", `cannot use "parallel: matrix".`)
			}
		}),
	},
	Children: []entry.Child{{Key: "matrix", Def: Matrix}},
}

// Matrix is Entry::Product::Matrix: an array of rows, each a Variables.
var Matrix = &entry.Def{
	Name:     "Matrix",
	Upstream: "lib/gitlab/ci/config/entry/product/matrix.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.ArrayOfHashes()),
		entry.Validate(func(v *entry.V) {
			if matrixJobs(v.Node()).Cmp(big.NewInt(parallelLimit)) > 0 {
				v.Add("config", "generates too many jobs (maximum is 200)")
			}
		}).On(entry.Composed),
		// The duplicate-name check needs value aliases, which are invalid
		// with the flag off and a TOOL diagnostic (in Variables) with it on.
	},
	Compose: func(n, _ *entry.Node) {
		for i := range n.Config().Items() {
			n.Create(entry.Spec{Def: MatrixVariables, Value: n.Config().Item(i), Path: n.Path().Index(i)})
		}
	},
	Value: func(n *entry.Node) *tree.Node {
		rows := make([]*tree.Node, 0, len(n.Children()))
		for _, c := range n.Children() {
			rows = append(rows, c.Value())
		}
		return tree.NewSeq(rows, n.Normalized(n.Config()))
	},
}

// matrixJobs is Matrix#number_of_generated_jobs: the sum over the rows of the
// product of their value counts.
func matrixJobs(n *entry.Node) *big.Int {
	total := new(big.Int)
	for _, c := range n.Children() {
		row := big.NewInt(1)
		for _, vals := range c.Value().Map().All() {
			row.Mul(row, big.NewInt(int64(vals.Len())))
		}
		total.Add(total, row)
	}
	return total
}

// MatrixVariables is Entry::Product::Variables, one row of a matrix: names
// to a value or an array of values. A {value:, alias:} value is invalid with
// ci_parallel_matrix_value_alias off, and a TOOL diagnostic with it on.
var MatrixVariables = &entry.Def{
	Name:     "Variables",
	Upstream: "lib/gitlab/ci/config/entry/product/variables.rb",
	Validations: []entry.Validation{
		entry.Validates("config", entry.Variables(true, true)),
		entry.Validates("config", entry.Length(entry.LengthOpts{Min: 1, TooShort: "requires at least %{count} items"})),
		entry.Validate(func(v *entry.V) {
			if !isKind(v.Config(), tree.KindMap) || !hasAlias(v.Config()) {
				return
			}
			if v.Node().FeatureFlag("ci_parallel_matrix_value_alias") {
				v.Check("config", entry.Skip("keyword.parallel", "`parallel:matrix` value aliases"))
				return
			}
			v.Add("config", "matrix value aliases are not supported")
		}),
	},
	Value: func(n *entry.Node) *tree.Node {
		b := tree.NewMapBuilder(n.Config().Len())
		for k, val := range n.Config().Map().All() {
			var items []*tree.Node
			if isKind(val, tree.KindSeq) {
				items = val.ItemSlice()
			} else {
				items = []*tree.Node{val}
			}
			strs := make([]*tree.Node, len(items))
			for i, it := range items {
				strs[i] = matrixString(n, it)
			}
			b.Set(tree.NewStr(tree.KeyString(k), n.Normalized(k)), tree.NewSeq(strs, n.Normalized(val)))
		}
		return b.Node(n.Normalized(n.Config()))
	},
}

// matrixString is `element.to_s`; a Hash element (a value alias, TOOL with
// the flag on and invalid otherwise) is left as it is.
func matrixString(n *entry.Node, it *tree.Node) *tree.Node {
	if isStr(it) || isKind(it, tree.KindMap) {
		return it
	}
	return tree.NewStr(toS(it), n.Normalized(it))
}

// hasAlias is `config.values.flatten(1).grep(Hash)` being not empty.
func hasAlias(c *tree.Node) bool {
	for _, val := range c.Map().All() {
		if isKind(val, tree.KindMap) {
			return true
		}
		if isKind(val, tree.KindSeq) {
			for _, it := range val.ItemSlice() {
				if isKind(it, tree.KindMap) {
					return true
				}
			}
		}
	}
	return false
}

// MatrixValue is Entry::Product::MatrixValue, a {value:, alias:} element of
// a matrix variable. It is built only with ci_parallel_matrix_value_alias
// on, which the tool reports as TOOL instead; it is declared so the entry
// inventory is complete.
var MatrixValue = &entry.Def{
	Name:     "MatrixValue",
	Upstream: "lib/gitlab/ci/config/entry/product/matrix_value.rb",
}
