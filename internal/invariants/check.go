package invariants

import (
	"fmt"
	"strings"

	"github.com/chussenot/gitlab-ci-tool/internal/diag"
	"github.com/chussenot/gitlab-ci-tool/internal/engine"
	"github.com/chussenot/gitlab-ci-tool/internal/prov"
	"github.com/chussenot/gitlab-ci-tool/internal/tree"
)

// The invariant names a Violation carries.
const (
	InvDerivation = "derivation"
	InvOrigin     = "origin"
	InvPosition   = "position"
	InvLexeme     = "lexeme"
	InvOverride   = "override"
	// InvOverrideSameSource is an override whose winner and shadowed value
	// are at the same site with the same origins: one written value that
	// reached the key by two routes.
	InvOverrideSameSource = "override-same-source"
	InvMonotonic          = "monotonic"
	// InvMonotonicKey is InvMonotonic's path check on a map key node.
	InvMonotonicKey = "monotonic-key"
	// InvReference is a resolved (or failed) !reference whose derivation
	// does not reach the derivation of the tag it replaced.
	InvReference = "reference"
	InvDiag      = "diag"
)

// Violation is one broken invariant.
type Violation struct {
	// Invariant is one of the Inv* names.
	Invariant string
	// Stage is the snapshot the violation was found in; StageNone for the
	// diagnostics.
	Stage prov.Stage
	// Path is the node's address in the snapshot ("" for the root or for a
	// diagnostic). Keys are written "path{key}".
	Path string
	// Msg says what is wrong.
	Msg string
}

func (v Violation) String() string {
	return fmt.Sprintf("[%s] %s %s: %s", v.Invariant, v.Stage, v.Path, v.Msg)
}

// sliceOps are the operations slices 1 to 3 may record: the ten of the
// local-composition slice (openspec/specs/provenance, from change
// add-local-composition), the entry stage's default, inherit-variables,
// normalize and flatten (change add-entry-validation), the normaliser's
// matrix-expand (change add-remaining-keywords-normalize), and stage 1's
// interpolate and input-default (change add-inputs-includes-lockfile).
var sliceOps = map[prov.Op]bool{
	prov.OpParse: true, prov.OpCoerce: true, prov.OpAlias: true, prov.OpYAMLMerge: true,
	prov.OpDuplicateKey: true, prov.OpIncludeMerge: true, prov.OpOverride: true,
	prov.OpExtends: true, prov.OpReference: true, prov.OpInject: true,
	prov.OpDefault: true, prov.OpInheritVariables: true, prov.OpNormalize: true, prov.OpFlatten: true,
	prov.OpMatrixExpand: true, prov.OpInterpolate: true, prov.OpInputDefault: true,
	prov.OpPolicyInject: true,
}

// overrideCauseStage is the stage that records an override of each cause in
// this slice.
var overrideCauseStage = map[prov.Op]prov.Stage{
	prov.OpYAMLMerge:    prov.StageLoaded,
	prov.OpDuplicateKey: prov.StageLoaded,
	prov.OpIncludeMerge: prov.StageIncluded,
	prov.OpExtends:      prov.StageExtended,
	prov.OpMatrixExpand: prov.StageNormalized,
	prov.OpPolicyInject: prov.StageInjected,
}

// visit is one node of a snapshot: its display path, a lookup key that tells
// keys of different kinds apart, and whether it is a map key.
type visit struct {
	path string
	id   string
	node *tree.Node
	key  bool
	// inSeq is set below a sequence item: the path of a value moved within a
	// rebuilt sequence names another value.
	inSeq bool
}

// nodes lists every node under root, keys included, in pre-order. A node
// reached again through an alias (or a shared subtree) is listed, but its
// children are not walked again, so an alias bomb costs its size in memory.
func nodes(root *tree.Node) []visit {
	var out []visit
	seen := map[*tree.Node]bool{}
	var rec func(path, id string, n *tree.Node, key, inSeq bool)
	rec = func(path, id string, n *tree.Node, key, inSeq bool) {
		out = append(out, visit{path, id, n, key, inSeq})
		v := n.Resolve()
		if v != n {
			out = append(out, visit{path + "(anchored)", id + "\x00&", v, key, inSeq})
		}
		if seen[v] {
			return
		}
		seen[v] = true
		switch v.Kind() {
		case tree.KindMap:
			for k, val := range v.Map().All() {
				ks := tree.KeyString(k)
				kid := id + "\x00" + string(tree.KeyOf(k))
				rec(path+"{"+ks+"}", kid+"\x00{}", k, true, inSeq)
				rec(joinPath(path, ks), kid, val, false, inSeq)
			}
		case tree.KindSeq:
			for i, it := range v.Items() {
				rec(fmt.Sprintf("%s[%d]", path, i), fmt.Sprintf("%s\x00[%d]", id, i), it, false, true)
			}
		case tree.KindRef:
			if p, ok := v.RefPayload(); ok {
				rec(path+"(!reference)", id+"\x00!", p, false, inSeq)
			}
		}
	}
	if root != nil {
		rec("", "", root, false, false)
	}
	return out
}

func joinPath(p, k string) string {
	if p == "" {
		return k
	}
	return p + "." + k
}

// snap is what the checker keeps of the previous snapshots.
type snap struct {
	stage      prov.Stage
	nodeDerivs map[*prov.Derivation]bool
	byID       map[string]*tree.Node
}

type checker struct {
	res  *engine.Result
	out  []Violation
	seen map[string]bool // de-duplicates identical violations
	// spans caches the verdict on each position already checked.
	spans map[prov.Span]string
	// earlier are the node derivations of every earlier snapshot.
	earlier map[*prov.Derivation]bool
}

func (c *checker) add(inv string, s prov.Stage, path, format string, args ...any) {
	v := Violation{Invariant: inv, Stage: s, Path: path, Msg: fmt.Sprintf(format, args...)}
	if k := v.String(); !c.seen[k] {
		c.seen[k] = true
		c.out = append(c.out, v)
	}
}

// Check runs every single-run invariant on res and returns the violations,
// in snapshot order then node order, diagnostics last. A nil result is one
// violation.
func Check(res *engine.Result) []Violation {
	c := &checker{res: res, seen: map[string]bool{}, spans: map[prov.Span]string{}, earlier: map[*prov.Derivation]bool{}}
	if res == nil || res.Registry == nil || res.Diags == nil {
		c.add(InvDiag, prov.StageNone, "", "incomplete result: %+v", res)
		return c.out
	}
	var prev *snap
	for _, sn := range res.Snapshots {
		cur := c.snapshot(sn, prev)
		for d := range cur.nodeDerivs {
			c.earlier[d] = true
		}
		prev = cur
	}
	if res.Builds != nil {
		// Result#builds, built from the normalised jobs.
		c.snapshot(engine.Snapshot{Stage: prov.StageNormalized, Root: res.Builds}, prev)
	}
	c.diags()
	return c.out
}

// snapshot checks one snapshot against the previous one.
func (c *checker) snapshot(sn engine.Snapshot, prev *snap) *snap {
	s := sn.Stage
	cur := &snap{stage: s, nodeDerivs: map[*prov.Derivation]bool{}, byID: map[string]*tree.Node{}}
	if sn.Root == nil {
		c.add(InvDerivation, s, "", "nil snapshot root")
		return cur
	}
	vis := nodes(sn.Root)
	checked := map[*prov.Derivation]bool{}
	reach := map[*prov.Derivation]string{} // reachable derivation → path of a node it was reached from
	var order []*prov.Derivation
	for _, v := range vis {
		if _, dup := cur.byID[v.id]; !dup {
			cur.byID[v.id] = v.node
		}
		d := v.node.Derivation()
		if d == nil {
			c.add(InvDerivation, s, v.path, "node without a derivation")
			continue
		}
		cur.nodeDerivs[d] = true
		c.nodeValue(s, v.path, v.node)
		if checked[d] {
			continue
		}
		checked[d] = true
		if err := d.Check(); err != nil {
			c.add(InvDerivation, s, v.path, "%v", err)
			continue // the walks below assume a well-formed DAG
		}
		origins := d.Origins()
		if len(origins) == 0 {
			c.add(InvOrigin, s, v.path, "no origin: %s", d)
		}
		for _, o := range origins {
			switch o.Op() {
			case prov.OpParse:
				if _, ok := o.Pos(); !ok {
					c.add(InvOrigin, s, v.path, "parse origin without a position: %s", o)
				}
			case prov.OpInject:
			case prov.OpPolicyInject:
				if s < prov.StageInjected {
					c.add(InvOrigin, s, v.path, "origin is policy-inject before stage 5b, neither parse nor inject: %s", o)
				}
			default:
				c.add(InvOrigin, s, v.path, "origin is %s, neither parse nor inject: %s", o.Op(), o)
			}
		}
		d.Walk(prov.AllEdges, func(x *prov.Derivation) bool {
			if _, ok := reach[x]; ok {
				return false
			}
			reach[x] = v.path
			order = append(order, x)
			return true
		})
	}
	for _, x := range order {
		c.derivation(s, reach[x], x)
	}
	if prev != nil {
		c.monotonic(vis, cur, prev)
		if s == prov.StageReferenced {
			c.reference(vis, prev)
		}
	}
	return cur
}

// reference checks that a value replacing a !reference keeps the tag's own
// derivation (its extends or << route) among its inputs.
func (c *checker) reference(vis []visit, prev *snap) {
	for _, v := range vis {
		p, ok := prev.byID[v.id]
		d := v.node.Derivation()
		if v.key || !ok || p.Kind() != tree.KindRef || d == nil || d.Op() != prov.OpReference {
			continue
		}
		reached := false
		d.Walk(prov.InputEdges, func(x *prov.Derivation) bool {
			reached = reached || x == p.Derivation()
			return !reached
		})
		if !reached {
			c.add(InvReference, prov.StageReferenced, v.path, "resolved !reference does not reach the tag's derivation %s", p.Derivation())
		}
	}
}

// derivation checks one reachable derivation: stage, op, positions, lexeme,
// coerce and override facts.
func (c *checker) derivation(s prov.Stage, path string, d *prov.Derivation) {
	if d.Stage() > s {
		c.add(InvDerivation, s, path, "derivation of a later stage: %s", d)
	}
	if !sliceOps[d.Op()] {
		c.add(InvDerivation, s, path, "op %s is not recorded by this slice: %s", d.Op(), d)
	}
	if sp, ok := d.Pos(); ok {
		if msg := c.span(sp); msg != "" {
			c.add(InvPosition, s, path, "%s: %s", d, msg)
		}
	}
	switch d.Op() {
	case prov.OpParse:
		c.lexeme(s, path, d)
	case prov.OpCoerce:
		cd, ok := d.Detail().(prov.CoerceDetail)
		in := d.Inputs()[0]
		for in.Op() == prov.OpAlias { // a symbolised alias key: `*a : v`
			in = in.Inputs()[0]
		}
		pd, pok := in.Detail().(prov.ParseDetail)
		switch {
		case !ok || !pok || in.Op() != prov.OpParse:
			c.add(InvDerivation, s, path, "coerce without its detail over a parse: %s", d)
		case cd.Lexeme != pd.Lexeme:
			c.add(InvLexeme, s, path, "coerce lexeme %q, parse lexeme %q", cd.Lexeme, pd.Lexeme)
		}
	case prov.OpOverride:
		c.override(s, path, d)
	}
}

// span checks that sp lies in a registered document and that its line and
// column agree with the document's bytes; it returns "" when it does.
func (c *checker) span(sp prov.Span) string {
	if msg, ok := c.spans[sp]; ok {
		return msg
	}
	msg := c.spanMsg(sp)
	c.spans[sp] = msg
	return msg
}

func (c *checker) spanMsg(sp prov.Span) string {
	if !sp.IsValid() {
		return "invalid span"
	}
	doc, ok := c.res.Registry.Get(sp.Doc())
	if !ok {
		return fmt.Sprintf("document %s is not registered", sp.Doc())
	}
	if int(sp.End.Offset) > len(doc.Bytes) {
		return fmt.Sprintf("span ends at byte %d of a %d-byte document", sp.End.Offset, len(doc.Bytes))
	}
	for _, p := range []prov.Pos{sp.Start, sp.End} {
		q := prov.PosOf(sp.Doc(), doc.Bytes, int(p.Offset))
		if q.Line != p.Line || q.Col != p.Col {
			return fmt.Sprintf("byte %d of %s is at %d:%d, not %d:%d", p.Offset, doc.Display, q.Line, q.Col, p.Line, p.Col)
		}
	}
	return ""
}

func (c *checker) source(sp prov.Span) (string, bool) {
	if c.span(sp) != "" {
		return "", false
	}
	doc, _ := c.res.Registry.Get(sp.Doc())
	return string(doc.Bytes[sp.Start.Offset:sp.End.Offset]), true
}

func isScalarStyle(st prov.Style) bool {
	return st >= prov.StylePlain && st <= prov.StyleFolded
}

// lexeme re-reads the bytes of a parse derivation and compares them with its
// recorded lexeme.
func (c *checker) lexeme(s prov.Stage, path string, d *prov.Derivation) {
	pd, ok := d.Detail().(prov.ParseDetail)
	if !ok {
		c.add(InvLexeme, s, path, "parse derivation without a ParseDetail: %s", d)
		return
	}
	if !isScalarStyle(pd.Style) {
		if pd.Lexeme != "" {
			c.add(InvLexeme, s, path, "non-scalar (style %s) with lexeme %q", pd.Style, pd.Lexeme)
		}
		return
	}
	sp, _ := d.Pos()
	src, ok := c.source(sp)
	if !ok {
		return // reported as a position violation
	}
	src = stripProperties(src)
	var got string
	switch pd.Style {
	case prov.StylePlain:
		got = src
	case prov.StyleSingleQuoted, prov.StyleDoubleQuoted:
		q := "'"
		if pd.Style == prov.StyleDoubleQuoted {
			q = `"`
		}
		if len(src) < 2 || !strings.HasPrefix(src, q) || !strings.HasSuffix(src, q) {
			c.add(InvLexeme, s, path, "%s scalar's span %q is not quoted with %s", pd.Style, src, q)
			return
		}
		got = src[1 : len(src)-1]
	case prov.StyleLiteral, prov.StyleFolded:
		ind := "|"
		if pd.Style == prov.StyleFolded {
			ind = ">"
		}
		if !strings.HasPrefix(src, ind) {
			c.add(InvLexeme, s, path, "%s scalar's span %q does not start with %s", pd.Style, src, ind)
			return
		}
		if i := strings.IndexAny(src, "\r\n"); i >= 0 {
			got = strings.TrimLeft(src[i:], "\r\n")
		}
	}
	if got != pd.Lexeme {
		c.add(InvLexeme, s, path, "bytes at %s read %q, lexeme is %q", sp, got, pd.Lexeme)
	}
}

// stripProperties drops the anchor and tag written before a node, with the
// blanks, line breaks and comments that follow them. It is written apart from
// yamlx's own on purpose: it is the independent reading the check relies on.
func stripProperties(src string) string {
	for {
		switch {
		case strings.HasPrefix(src, "!<"):
			i := strings.IndexByte(src, '>')
			if i < 0 {
				return src
			}
			src = src[i+1:]
		case strings.HasPrefix(src, "&"), strings.HasPrefix(src, "!"):
			i := strings.IndexAny(src, " \t\r\n")
			if i < 0 {
				return "" // a property alone: the node is empty
			}
			src = src[i:]
		default:
			return src
		}
		for {
			src = strings.TrimLeft(src, " \t\r\n")
			if !strings.HasPrefix(src, "#") {
				break
			}
			i := strings.IndexAny(src, "\r\n")
			if i < 0 {
				return ""
			}
			src = src[i:]
		}
	}
}

// nodeValue checks a node read directly from a one-line plain or quoted
// scalar: its string value must be the lexeme as YAML unquotes it.
//
// Exempt, because YAML transforms the text and checking it would mean
// re-implementing the scanner: multi-line flow scalars (line folding),
// block scalars (indentation, chomping, folding), double-quoted scalars with
// an escape, explicitly tagged scalars, and values that are not a String or
// Symbol (implicit typing is checked through the coerce lexeme instead).
func (c *checker) nodeValue(s prov.Stage, path string, n *tree.Node) {
	d := n.Derivation()
	if d == nil || d.Op() != prov.OpParse || n.IsAlias() {
		return
	}
	sp, _ := d.Pos()
	if n.Span() != sp {
		c.add(InvPosition, s, path, "node span %s differs from its parse position %s", n.Span(), sp)
	}
	pd, ok := d.Detail().(prov.ParseDetail)
	if !ok || pd.Explicit || strings.ContainsAny(pd.Lexeme, "\r\n") {
		return
	}
	val, isStr := n.Str()
	sym, isSym := n.Sym()
	if !isStr && !isSym {
		return
	}
	var want string
	switch pd.Style {
	case prov.StylePlain:
		want = pd.Lexeme
	case prov.StyleSingleQuoted:
		want = strings.ReplaceAll(pd.Lexeme, "''", "'")
	case prov.StyleDoubleQuoted:
		if strings.Contains(pd.Lexeme, `\`) {
			return
		}
		want = pd.Lexeme
	default:
		return
	}
	switch {
	case isStr && val != want:
		c.add(InvLexeme, s, path, "string %q read from lexeme %q (%s)", val, pd.Lexeme, pd.Style)
	case isSym && sym != want && ":"+sym != want:
		c.add(InvLexeme, s, path, "symbol :%s read from lexeme %q (%s)", sym, pd.Lexeme, pd.Style)
	}
}

// override checks one override derivation.
func (c *checker) override(s prov.Stage, path string, d *prov.Derivation) {
	if len(d.Inputs()) != 1 {
		c.add(InvOverride, s, path, "override with %d winners: %s", len(d.Inputs()), d)
		return
	}
	losers := d.Shadowed()
	if len(losers) == 0 {
		c.add(InvOverride, s, path, "override shadows nothing: %s", d)
	}
	winner := d.Inputs()[0]
	od, ok := d.Detail().(prov.OverrideDetail)
	if !ok {
		c.add(InvOverride, s, path, "override without an OverrideDetail: %s", d)
	} else {
		if want, known := overrideCauseStage[od.Cause]; !known {
			c.add(InvOverride, s, path, "override cause %s is not a merge of this slice: %s", od.Cause, d)
		} else if want != d.Stage() {
			c.add(InvOverride, s, path, "override caused by %s recorded in stage %s: %s", od.Cause, d.Stage(), d)
		}
		if len(od.Losers) != len(losers) {
			c.add(InvOverride, s, path, "detail lists %d loser documents for %d shadowed values: %s", len(od.Losers), len(losers), d)
		}
		if docs := originDocs(winner); len(docs) > 0 && !docs[od.Winner] {
			c.add(InvOverride, s, path, "detail names winner document %s, no origin of the winner is in it: %s", od.Winner, d)
		}
	}
	for i, l := range losers {
		if l.Stage() > d.Stage() {
			c.add(InvOverride, s, path, "shadowed value %s is younger than the override %s", l, d)
		}
		if !c.earlier[l] && !c.sourced(l) {
			c.add(InvOverride, s, path, "shadowed value %s is neither in an earlier snapshot nor from a source", l)
		}
		if l == winner {
			c.add(InvOverride, s, path, "shadowed value %d is the winner itself: %s", i, d)
			continue
		}
		// A value's position is where it was written: its origins. The
		// sites of the ops on the way (an extends name, a "<<" key) are not.
		if sameOrigins(winner, l) {
			c.add(InvOverrideSameSource, s, path, "winner and shadowed value %d were written at the same places: %s", i, d)
		}
		if docs := originDocs(l); ok && i < len(od.Losers) && len(docs) > 0 && !docs[od.Losers[i]] {
			c.add(InvOverride, s, path, "detail names loser %d in document %s, no origin of it is in it: %s", i, od.Losers[i], d)
		}
	}
}

// originDocs returns the documents of d's parse origins.
func originDocs(d *prov.Derivation) map[prov.DocID]bool {
	m := map[prov.DocID]bool{}
	for _, o := range d.Origins() {
		if sp, ok := o.Pos(); ok {
			m[sp.Doc()] = true
		}
	}
	return m
}

// sameOrigins reports whether a and b have the same set of origin sites. A
// policy-inject has no position: each injection is its own site.
func sameOrigins(a, b *prov.Derivation) bool {
	type site struct {
		span     prov.Span
		injected *prov.Derivation
	}
	set := func(d *prov.Derivation) map[site]bool {
		m := map[site]bool{}
		for _, o := range d.Origins() {
			var k site
			k.span, _ = o.Pos()
			if o.Op() == prov.OpPolicyInject {
				k.injected = o
			}
			m[k] = true
		}
		return m
	}
	sa, sb := set(a), set(b)
	if len(sa) != len(sb) {
		return false
	}
	for k := range sa {
		if !sb[k] {
			return false
		}
	}
	return true
}

// sourced reports whether every origin of d is a parse at a sound position or
// an inject.
func (c *checker) sourced(d *prov.Derivation) bool {
	origins := d.Origins()
	for _, o := range origins {
		switch o.Op() {
		case prov.OpInject, prov.OpPolicyInject:
		case prov.OpParse:
			sp, ok := o.Pos()
			if !ok || c.span(sp) != "" {
				return false
			}
		default:
			return false
		}
	}
	return len(origins) > 0
}

// monotonic checks that values a stage did not touch keep their derivation.
func (c *checker) monotonic(vis []visit, cur, prev *snap) {
	s := cur.stage
	for _, v := range vis {
		d := v.node.Derivation()
		if d == nil || d.Stage() >= s {
			continue
		}
		if s >= prov.StageExtended && !prev.nodeDerivs[d] {
			c.add(InvMonotonic, s, v.path, "derivation %s of an earlier stage was not a node's derivation in the %s snapshot", d, prev.stage)
		}
		if v.inSeq {
			continue
		}
		if p, ok := prev.byID[v.id]; ok && p.Derivation() != d && tree.Equal(p, v.node) {
			inv := InvMonotonic
			if v.key {
				inv = InvMonotonicKey
			}
			c.add(inv, s, v.path, "value unchanged since %s but re-derived: %s was %s", prev.stage, d, p.Derivation())
		}
	}
}

// diags checks the diagnostics against diag's marking rules.
func (c *checker) diags() {
	res := c.res
	all := res.Diags.All()
	add := func(format string, args ...any) { c.add(InvDiag, prov.StageNone, "", format, args...) }
	fatal, hasFatal := res.Diags.Fatal()
	stoppers := 0
	firstIncomplete := -1
	stopped := false
	for i, d := range all {
		info := d.Code.Info()
		if d.Code == diag.TOOLInternal {
			add("internal error (a recovered panic?): %s", d)
		}
		if !d.Stage.IsValid() || d.Stage > res.Last {
			add("diagnostic of stage %s from a run that ended at %s: %s", d.Stage, res.Last, d)
		}
		// A code without a GitLab text is one where GitLab says nothing (RUL010); and
		// simulate leaves the text out when it says that it does not know it.
		unknown := d.Stage == prov.StageSimulate && res.Diags.Incomplete()
		if d.Reported && d.GitLab == "" && info.GitLab != "" && !unknown {
			add("reported without a GitLab message: %s", d)
		}
		if d.Reported && stopped {
			add("in the GitLab view after GitLab stopped: %s", d)
		}
		if d.Fatal() {
			stoppers++
			stopped = true
			if stoppers == 1 && (!hasFatal || fatal.String() != d.String()) {
				add("GitLab-view error %s is not Diags.Fatal() %v", d, fatal)
			}
		}
		// A stage may record a diagnostic uncertain on its own; after the
		// first incomplete code every diagnostic must be.
		if firstIncomplete >= 0 && d.Certain {
			add("certain after incomplete diagnostic %d: %s", firstIncomplete, d)
		}
		if info.Incomplete && firstIncomplete < 0 {
			firstIncomplete = i
		}
	}
	if stoppers > 1 {
		add("%d GitLab-view errors from stages that stop at their first", stoppers)
	}
	// After the CI Lint's HTTP 500 the run has stopped with an empty GitLab view.
	if res.Diags.LintHTTP500() {
		if n := len(res.Diags.GitLabView()); n > 0 {
			add("%d diagnostics in the GitLab view after the CI Lint's HTTP 500", n)
		}
	} else if hasFatal != (stoppers == 1) {
		add("Diags.Fatal() is %v with %d GitLab-view stopping errors", hasFatal, stoppers)
	}
	if res.Failed() && res.Merged() != nil {
		add("a failed run has a merged value")
	}
	if !res.Failed() && res.Last == prov.StageMerged && res.Merged() == nil {
		add("a run that reached the merged stage without failing has no merged value")
	}
	if got := res.Diags.ExitCode(res.Complete); got != res.ExitCode {
		add("ExitCode %d, Diags.ExitCode(%v) is %d", res.ExitCode, res.Complete, got)
	}
	if res.Diags.Incomplete() && res.Complete {
		add("an incomplete diagnostic was recorded but the result is complete")
	}
}
