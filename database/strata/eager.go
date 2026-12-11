package strata

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// eagerNode is one relation to eager load from models of type P: the
// relation, its constraint (a func(*Q[R]) for the relation's R), the
// selected columns and the nested loads and removals, passed on to the
// related query's With and Without.
type eagerNode[P any] struct {
	name      string
	rel       Relationship[P]
	constrain any
	columns   []any
	nested    []any
	without   []string
	// implied is set for a node added only as the parent of a nested
	// path ("posts" for "posts.comments"): a later explicit entry
	// replaces its constraint.
	implied bool
}

// eagerItem is anything With accepts besides strings: relations and
// EagerLoad values.
type eagerItem[P any] interface {
	eagerNode() *eagerNode[P]
}

func (r *Relation[P, R]) eagerNode() *eagerNode[P] {
	return &eagerNode[P]{name: r.Name, rel: r}
}

// EagerLoad is a relation to eager load with a constraint, selected
// columns or nested relations: the typed form of the source framework's
// with(['posts' => fn]) and with('posts.comments'). Build it from the
// relation:
//
//	strata.Query[User](ctx).With(
//		UserRel.Posts.Constrain(func(q *strata.Q[Post]) { q.Where("published", true) }).
//			With(PostRel.Comments),
//	)
//
// EagerLoad values are immutable: each method returns a new one.
type EagerLoad[P, R any] struct {
	rel       *Relation[P, R]
	constrain func(*Q[R])
	columns   []any
	nested    []any
}

// Constrain returns an eager load of the relation whose query fn
// constrains.
func (r *Relation[P, R]) Constrain(fn func(*Q[R])) *EagerLoad[P, R] {
	return &EagerLoad[P, R]{rel: r, constrain: fn}
}

// With returns an eager load of the relation that also loads the nested
// relations of R: relations of R, EagerLoad values from R or string
// paths ("comments.author").
func (r *Relation[P, R]) With(nested ...any) *EagerLoad[P, R] {
	return &EagerLoad[P, R]{rel: r, nested: slices.Clone(nested)}
}

// RelSelect returns an eager load of the relation that selects only the
// columns (the source framework's "posts:id,user_id,title"); include
// the keys the relation matches on.
func RelSelect[P, R any](r *Relation[P, R], columns ...any) *EagerLoad[P, R] {
	return &EagerLoad[P, R]{rel: r, columns: slices.Clone(columns)}
}

// Constrain returns e with fn as its constraint.
func (e *EagerLoad[P, R]) Constrain(fn func(*Q[R])) *EagerLoad[P, R] {
	c := *e
	c.constrain = fn
	return &c
}

// With returns e with more nested relations.
func (e *EagerLoad[P, R]) With(nested ...any) *EagerLoad[P, R] {
	c := *e
	c.nested = append(slices.Clone(e.nested), nested...)
	return &c
}

// Select returns e selecting only the columns.
func (e *EagerLoad[P, R]) Select(columns ...any) *EagerLoad[P, R] {
	c := *e
	c.columns = slices.Clone(columns)
	return &c
}

func (e *EagerLoad[P, R]) eagerNode() *eagerNode[P] {
	n := &eagerNode[P]{name: e.rel.Name, rel: e.rel, columns: e.columns, nested: e.nested}
	if e.constrain != nil {
		n.constrain = e.constrain
	}
	return n
}

// RelationNotFoundError is returned for an eager load of a relation the
// model does not have (the source framework's RelationNotFoundException).
type RelationNotFoundError struct {
	Model, Relation string
}

func (e *RelationNotFoundError) Error() string {
	return "Call to undefined relationship [" + e.Relation + "] on model [" + e.Model + "]."
}

// --- With, Without, WithOnly ------------------------------------------------------

// With adds relations to eager load when the query runs (the source
// framework's with). Each item is a relation of T (UserRel.Posts), an
// EagerLoad built from one, a dotted string path ("posts.comments", with
// ":col,col" selecting the last relation's columns, "posts:id,user_id"),
// a []string of paths, or a map[string]any from paths to constraints
// (func(*Q[R]) for the last relation's R). The loads run after Get, First,
// Find, the paginators, Chunk and Lazy, with one query per relation and
// level; Cursor does not eager load, as in the source framework.
func (q *Q[T]) With(items ...any) *Q[T] {
	if q.meta == nil || q.err != nil {
		return q
	}
	nodes := slices.Clone(q.eager)
	for _, it := range items {
		if err := addEager(q.meta, &nodes, it); err != nil {
			q.err = err
			return q
		}
	}
	q.eager = nodes
	return q
}

// Without removes relations from the eager loads (the source framework's
// without); a dotted path removes a nested load ("posts.comments").
func (q *Q[T]) Without(names ...string) *Q[T] {
	nodes := slices.Clone(q.eager)
	for _, name := range names {
		head, rest, nested := strings.Cut(name, ".")
		i := slices.IndexFunc(nodes, func(n *eagerNode[T]) bool { return n.name == head })
		switch {
		case i < 0:
		case nested:
			c := *nodes[i]
			c.without = append(slices.Clone(c.without), rest)
			nodes[i] = &c
		default:
			nodes = slices.Delete(nodes, i, i+1)
		}
	}
	q.eager = nodes
	return q
}

// WithOnly replaces the eager loads with items (the source framework's
// withOnly).
func (q *Q[T]) WithOnly(items ...any) *Q[T] {
	q.eager = nil
	return q.With(items...)
}

// EagerLoads returns the names of the relations the query eager loads.
func (q *Q[T]) EagerLoads() []string {
	out := make([]string, len(q.eager))
	for i, n := range q.eager {
		out[i] = n.name
	}
	return out
}

// addEager adds one With item to nodes.
func addEager[T any](meta *Meta[T], nodes *[]*eagerNode[T], it any) error {
	switch v := it.(type) {
	case string:
		return addPath(meta, nodes, v, nil)
	case []string:
		for _, s := range v {
			if err := addPath(meta, nodes, s, nil); err != nil {
				return err
			}
		}
		return nil
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(v)) {
			if err := addPath(meta, nodes, k, v[k]); err != nil {
				return err
			}
		}
		return nil
	case eagerItem[T]:
		n := v.eagerNode()
		if _, ok := meta.relationByName(n.name); !ok {
			return &RelationNotFoundError{Model: meta.Name, Relation: n.name}
		}
		mergeNode(nodes, n)
		return nil
	case nil:
		return nil
	}
	return fmt.Errorf("strata: cannot eager load %T on %s: use a relation of %s, an EagerLoad or a string path", it, meta.Name, meta.Name)
}

// addPath adds a string path: "posts" loads posts, "posts.comments" loads
// posts and passes "comments" on to them. A constraint or ":columns"
// belongs to the last segment.
func addPath[T any](meta *Meta[T], nodes *[]*eagerNode[T], path string, constrain any) error {
	name, columns, hasColumns := strings.Cut(path, ":")
	head, rest, nested := strings.Cut(name, ".")
	rel, ok := meta.relationByName(head)
	if !ok {
		return &RelationNotFoundError{Model: meta.Name, Relation: head}
	}
	n := &eagerNode[T]{name: head, rel: rel}
	if nested {
		n.implied = true
		if hasColumns {
			rest += ":" + columns
		}
		if constrain != nil {
			n.nested = []any{map[string]any{rest: constrain}}
		} else {
			n.nested = []any{rest}
		}
	} else {
		n.constrain = constrain
		if hasColumns {
			for c := range strings.SplitSeq(columns, ",") {
				if c = strings.TrimSpace(c); c != "" {
					n.columns = append(n.columns, c)
				}
			}
		}
	}
	mergeNode(nodes, n)
	return nil
}

// mergeNode adds n, merging it into an existing node of the same
// relation: nested loads accumulate; an explicit entry replaces the
// constraint and columns, as a later with() does in the source framework.
func mergeNode[T any](nodes *[]*eagerNode[T], n *eagerNode[T]) {
	i := slices.IndexFunc(*nodes, func(x *eagerNode[T]) bool { return x.name == n.name })
	if i < 0 {
		c := *n
		*nodes = append(*nodes, &c)
		return
	}
	c := *(*nodes)[i]
	c.nested = append(slices.Clone(c.nested), n.nested...)
	if !n.implied {
		c.constrain, c.columns, c.implied = n.constrain, n.columns, false
	}
	(*nodes)[i] = &c
}

// parseEager turns With items into nodes for models of type T.
func parseEager[T any](meta *Meta[T], items []any, without []string) ([]*eagerNode[T], error) {
	var nodes []*eagerNode[T]
	for _, it := range items {
		if err := addEager(meta, &nodes, it); err != nil {
			return nil, err
		}
	}
	if len(without) > 0 {
		q := &Q[T]{eager: nodes}
		q.Without(without...)
		nodes = q.eager
	}
	return nodes, nil
}

// eagerLoadModels runs the eager loads on models.
func eagerLoadModels[T any](ctx context.Context, conn *database.Connection, models []T, nodes []*eagerNode[T]) error {
	if len(models) == 0 || len(nodes) == 0 {
		return nil
	}
	parents := make([]*T, len(models))
	for i := range models {
		parents[i] = &models[i]
	}
	for _, n := range nodes {
		if err := n.rel.eagerLoad(ctx, conn, parents, n); err != nil {
			return err
		}
	}
	return nil
}

// --- the relation side -----------------------------------------------------------------

// eagerQuery builds the related query of an eager load: R's query with
// the nested loads and removals.
func relEagerQuery[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, n *eagerNode[P]) *Q[R] {
	rq := relRelatedQ(ctx, r, conn)
	if len(n.nested) > 0 {
		rq.With(n.nested...)
	}
	if len(n.without) > 0 {
		rq.Without(n.without...)
	}
	return rq
}

// constrainEager applies the node's columns and constraint to rq, after
// the eager constraints, in the source framework's order.
func relConstrainEager[P, R any](r *Relation[P, R], rq *Q[R], n *eagerNode[P]) error {
	if len(n.columns) > 0 {
		cols := n.columns
		if r.Kind.pivoted() || r.Kind.through() || relIsOneOfMany(r) {
			cols = make([]any, len(n.columns))
			for i, c := range n.columns {
				if s, ok := c.(string); ok {
					c = r.rm.qualify(s)
				}
				cols[i] = c
			}
		}
		rq.Select(cols...)
	}
	if n.constrain != nil {
		fn, ok := n.constrain.(func(*Q[R]))
		if !ok {
			return fmt.Errorf("strata: the constraint of %s.%s is a %T, not a func(*strata.Q[%s])", r.pm.Name, r.Name, n.constrain, r.rm.Name)
		}
		fn(rq)
	}
	relEagerLimit(r, rq)
	return nil
}

// eagerLimit turns a limit set on an eager query into a limit per parent
// (the source framework's limit on HasOneOrMany, BelongsToMany and
// HasOneOrManyThrough relations whose parent does not exist): the query
// numbers the related rows of each parent with row_number() and keeps
// the first n, after the offset if one is set. Other kinds keep a plain
// limit, as in the source.
func relEagerLimit[P, R any](r *Relation[P, R], rq *Q[R]) {
	cl := rq.b.Clauses()
	if !cl.HasLimit {
		return
	}
	col, ok := relGroupLimitColumn(r, rq)
	if !ok {
		return
	}
	rq.b.GroupLimit(cl.Limit, col)
	cl.Limit, cl.HasLimit = 0, false
}

// groupLimitColumn returns the column that groups the related rows by
// parent (the source's getExistenceCompareKey), or the alias the legacy
// MySQL group limit (before 8.0.11) partitions the derived table by.
func relGroupLimitColumn[P, R any](r *Relation[P, R], rq *Q[R]) (string, bool) {
	legacy := false
	if l, ok := rq.b.Grammar().(interface{ UseLegacyGroupLimit(*query.Builder) bool }); ok {
		legacy = l.UseLegacyGroupLimit(rq.b)
	}
	switch {
	case r.Kind == HasOne || r.Kind == HasMany || r.Kind == MorphOne || r.Kind == MorphMany:
		return r.rm.qualify(r.rm.Columns[r.rCol]), true
	case r.Kind.pivoted():
		pr, err := relPivot(r)
		if err != nil {
			return "", false
		}
		if legacy {
			return "pivot_" + pr.keys.foreignPivotKey, true
		}
		return pr.keys.table + "." + pr.keys.foreignPivotKey, true
	case r.Kind.through():
		if legacy {
			return throughKeyAlias, true
		}
		return r.tm.qualify(r.FirstKey), true
	}
	return "", false
}

// eagerLoad loads the relation for all parents with one query (the
// source framework's eagerLoadRelation: addEagerConstraints, the
// constraint, getEager and match).
func (r *Relation[P, R]) eagerLoad(ctx context.Context, conn *database.Connection, parents []*P, n *eagerNode[P]) error {
	if err := relEagerLoadRelation(ctx, r, conn, parents, n); err != nil {
		return err
	}
	return relApplyInverse(r, parents)
}

// eagerLoadRelation is eagerLoad before the inverse relation is applied.
func relEagerLoadRelation[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, parents []*P, n *eagerNode[P]) error {
	if err := r.Resolve(); err != nil {
		return err
	}
	if len(parents) == 0 {
		return nil
	}
	switch {
	case r.Kind.morph():
		return relMorphEager(ctx, r, conn, parents, n)
	case r.Kind.through():
		return relThroughEager(ctx, r, conn, parents, n)
	}
	rq := relEagerQuery(ctx, r, conn, n)
	relInitRelation(r, parents)
	if r.Kind.pivoted() {
		// Join the pivot first, so pivot clauses in the constraint
		// (WherePivot, OrderByPivot) see it.
		rq = relBelongsToManyJoin(r, rq)
		if err := relConstrainEager(r, rq, n); err != nil {
			return err
		}
		if err := relBelongsToManyEager(ctx, r, parents, rq); err != nil {
			return err
		}
		relMarkAll(r, parents)
		return nil
	}
	keys := keysOf(r.pm, parents, r.pCol)
	if len(keys) == 0 {
		// The source framework skips the query when no key was found.
		relMatchDefaults(r, parents)
		relMarkAll(r, parents)
		return nil
	}
	col := r.rm.qualify(r.rm.Columns[r.rCol])
	if relIsOneOfMany(r) {
		// The parent constraint goes into the aggregate subquery, as the
		// source framework's getRelationQuery.
		rq = relApplyOneOfMany(ctx, r, conn, rq, []string{r.rm.Columns[r.rCol]}, func(sub *Q[R]) { sub.WhereIn(col, keys) })
	} else {
		rq.WhereIn(col, keys)
	}
	if err := relConstrainEager(r, rq, n); err != nil {
		return err
	}
	results, err := rq.Get(ctx)
	if err != nil {
		return err
	}
	relMatch(r, parents, results)
	relMarkAll(r, parents)
	return nil
}

// initRelation empties the field on every parent (the source framework's
// initRelation): nil for one relations, an empty slice for many.
func relInitRelation[P, R any](r *Relation[P, R], parents []*P) {
	for _, p := range parents {
		if r.Kind.one() {
			*r.One(p) = nil
		} else {
			*r.Many(p) = []R{}
		}
	}
}

func relMarkAll[P, R any](r *Relation[P, R], parents []*P) {
	if r.index < 0 {
		return
	}
	for _, p := range parents {
		r.pm.State(p).setRelationLoaded(r.index, true)
	}
}

// matchDefaults gives one relations with WithDefault their default model.
func relMatchDefaults[P, R any](r *Relation[P, R], parents []*P) {
	if !r.WithDefault || !r.Kind.one() {
		return
	}
	for _, p := range parents {
		*r.One(p) = relDefaultModel(r, p)
	}
}

// defaultModel is the withDefault model: a new R, with the foreign key
// set for HasOne as in the source framework.
func relDefaultModel[P, R any](r *Relation[P, R], p *P) *R {
	m := new(R)
	if r.Kind == HasOne {
		_ = r.rm.set(m, r.rCol, r.pm.Value(p, r.pCol))
	}
	return m
}

// match assigns the results to their parents.
func relMatch[P, R any](r *Relation[P, R], parents []*P, results []R) {
	switch r.Kind {
	case BelongsTo:
		// The last result of a key wins, as the source's dictionary.
		dict := make(map[any]int, len(results))
		for i := range results {
			if k, _, ok := matchKey(r.rm.Value(&results[i], r.rCol)); ok {
				dict[k] = i
			}
		}
		relAssignOne(r, parents, results, dict)
	case HasOne:
		// The first result of a key wins.
		dict := make(map[any]int, len(results))
		for i := range results {
			if k, _, ok := matchKey(r.rm.Value(&results[i], r.rCol)); ok {
				if _, seen := dict[k]; !seen {
					dict[k] = i
				}
			}
		}
		relAssignOne(r, parents, results, dict)
	case HasMany:
		relAssignMany(r, parents, results)
	}
}

func relAssignOne[P, R any](r *Relation[P, R], parents []*P, results []R, dict map[any]int) {
	for _, p := range parents {
		if k, _, ok := matchKey(r.pm.Value(p, r.pCol)); ok {
			if i, found := dict[k]; found {
				*r.One(p) = &results[i]
				continue
			}
		}
		if r.WithDefault {
			*r.One(p) = relDefaultModel(r, p)
		}
	}
}

// assignMany groups the results by foreign key and gives every parent
// its group as a sub-slice of one backing array (capped, so appending to
// one parent's slice cannot overwrite another's).
func relAssignMany[P, R any](r *Relation[P, R], parents []*P, results []R) {
	groups := make(map[any]int, len(parents))
	gid := make([]int, len(results))
	var counts []int
	contiguous := true
	last := -1
	for i := range results {
		k, _, ok := matchKey(r.rm.Value(&results[i], r.rCol))
		if !ok {
			gid[i] = -1
			contiguous = false
			continue
		}
		g, seen := groups[k]
		if !seen {
			g = len(counts)
			groups[k] = g
			counts = append(counts, 0)
		} else if g != last {
			contiguous = false
		}
		gid[i], last = g, g
		counts[g]++
	}
	offsets := make([]int, len(counts))
	backing := results
	if contiguous {
		for i := len(results) - 1; i >= 0; i-- {
			offsets[gid[i]] = i
		}
	} else {
		for g := 1; g < len(counts); g++ {
			offsets[g] = offsets[g-1] + counts[g-1]
		}
		backing = make([]R, 0, len(results))
		backing = backing[:cap(backing)]
		pos := slices.Clone(offsets)
		n := 0
		for i := range results {
			if g := gid[i]; g >= 0 {
				backing[pos[g]] = results[i]
				pos[g]++
				n++
			}
		}
		backing = backing[:n]
	}
	for _, p := range parents {
		if k, _, ok := matchKey(r.pm.Value(p, r.pCol)); ok {
			if g, found := groups[k]; found {
				lo, hi := offsets[g], offsets[g]+counts[g]
				*r.Many(p) = backing[lo:hi:hi]
			}
		}
	}
}

// loadMissing loads the relation on the parents that do not have it
// and passes the nested loads on to the related models of those that do
// (the source framework's loadMissing).
func (r *Relation[P, R]) loadMissing(ctx context.Context, conn *database.Connection, parents []*P, n *eagerNode[P]) error {
	if err := r.Resolve(); err != nil {
		return err
	}
	if r.Kind == MorphTo {
		return relMorphToLoadMissing(ctx, r, conn, parents, n)
	}
	var need, have []*P
	for _, p := range parents {
		if r.isLoaded(p) {
			have = append(have, p)
		} else {
			need = append(need, p)
		}
	}
	if len(need) > 0 {
		if err := r.eagerLoad(ctx, conn, need, n); err != nil {
			return err
		}
	}
	if len(have) == 0 || len(n.nested) == 0 {
		return nil
	}
	children := relChildren(r, have)
	if len(children) == 0 {
		return nil
	}
	nodes, err := parseEager(r.rm, n.nested, n.without)
	if err != nil {
		return err
	}
	rconn := conn
	if r.rm.Connection != "" {
		if rconn, err = r.rm.conn(ctx); err != nil {
			return err
		}
	}
	for _, c := range nodes {
		if err := c.rel.loadMissing(ctx, rconn, children, c); err != nil {
			return err
		}
	}
	return nil
}

// children returns the distinct related models loaded into parents.
func relChildren[P, R any](r *Relation[P, R], parents []*P) []*R {
	var out []*R
	seen := map[*R]bool{}
	add := func(c *R) {
		if c != nil && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, p := range parents {
		if r.Kind.one() {
			add(*r.One(p))
			continue
		}
		s := *r.Many(p)
		for i := range s {
			add(&s[i])
		}
	}
	return out
}

// --- Load, LoadMany, LoadMissing ------------------------------------------------------

// Load loads relations into m (the source framework's $model->load): the
// same items as Q.With. It reloads relations already loaded. With
// PreventLazyLoading on, loading a relation that is not loaded into a
// model of a multi-row result is a lazy-loading violation: that is an
// N+1 query; eager load with With or LoadMany instead.
func Load[T any](ctx context.Context, m *T, rels ...any) error {
	return load(ctx, []*T{m}, rels, false, true)
}

// LoadMissing loads the relations m does not have yet, and the nested
// relations of those it has (the source framework's loadMissing).
func LoadMissing[T any](ctx context.Context, m *T, rels ...any) error {
	return load(ctx, []*T{m}, rels, true, true)
}

// LoadMany loads relations into every model of models with one query
// per relation (the source framework's $collection->load).
func LoadMany[T any](ctx context.Context, models []T, rels ...any) error {
	ptrs := make([]*T, len(models))
	for i := range models {
		ptrs[i] = &models[i]
	}
	return load(ctx, ptrs, rels, false, false)
}

// LoadMissingMany is LoadMissing for every model of models.
func LoadMissingMany[T any](ctx context.Context, models []T, rels ...any) error {
	ptrs := make([]*T, len(models))
	for i := range models {
		ptrs[i] = &models[i]
	}
	return load(ctx, ptrs, rels, true, false)
}

func load[T any](ctx context.Context, models []*T, rels []any, missing, single bool) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	if len(models) == 0 {
		return nil
	}
	nodes, err := parseEager(meta, rels, nil)
	if err != nil {
		return err
	}
	conn, err := meta.conn(ctx)
	if err != nil {
		return err
	}
	if single && preventLazy.Load() && meta.State(models[0]).lazyGuard {
		for _, n := range nodes {
			if !n.rel.isLoaded(models[0]) {
				if err := lazyLoadingViolation(ctx, meta.Name, n.name); err != nil {
					return err
				}
			}
		}
	}
	for _, n := range nodes {
		if missing {
			err = n.rel.loadMissing(ctx, conn, models, n)
		} else {
			err = n.rel.eagerLoad(ctx, conn, models, n)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// --- lazy loading prevention -----------------------------------------------------

var (
	preventLazy   atomic.Bool
	lazyViolation atomic.Pointer[func(ctx context.Context, err *LazyLoadingViolationError) error]
)

// PreventLazyLoading turns lazy-loading prevention on or off (the source
// framework's Model::preventLazyLoading). Relations are never loaded
// behind a field access in Go, so the violation is the explicit form of
// an N+1: Load or LoadMissing of a relation that is not loaded, on one
// model that came from a multi-row result (Get, the paginators, Chunk,
// Lazy and Cursor). Turn it on in development, at boot.
func PreventLazyLoading(on bool) { preventLazy.Store(on) }

// PreventsLazyLoading reports whether lazy-loading prevention is on.
func PreventsLazyLoading() bool { return preventLazy.Load() }

// HandleLazyLoadingViolationUsing installs fn to handle violations
// instead of returning a *LazyLoadingViolationError (the source
// framework's handleLazyLoadingViolationUsing): when fn returns nil the
// relation is loaded; nil removes the handler.
func HandleLazyLoadingViolationUsing(fn func(ctx context.Context, err *LazyLoadingViolationError) error) {
	if fn == nil {
		lazyViolation.Store(nil)
		return
	}
	lazyViolation.Store(&fn)
}

// LazyLoadingViolationError is returned when a relation is lazy loaded
// while PreventLazyLoading is on (the source framework's
// LazyLoadingViolationException).
type LazyLoadingViolationError struct {
	Model, Relation string
}

func (e *LazyLoadingViolationError) Error() string {
	return "Attempted to lazy load [" + e.Relation + "] on model [" + e.Model + "] but lazy loading is disabled."
}

func lazyLoadingViolation(ctx context.Context, model, relation string) error {
	err := &LazyLoadingViolationError{Model: model, Relation: relation}
	if fn := lazyViolation.Load(); fn != nil {
		return (*fn)(ctx, err)
	}
	return err
}

// guardLazy marks the models of a multi-row result while
// PreventLazyLoading is on.
func guardLazy[T any](meta *Meta[T], models []T) {
	if len(models) < 2 || !preventLazy.Load() {
		return
	}
	for i := range models {
		meta.State(&models[i]).lazyGuard = true
	}
}
