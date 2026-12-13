package strata

// Relation aggregates: WithCount, WithSum... select a correlated
// subquery per relation ("(select count(*) from posts where users.id =
// posts.user_id) as posts_count"), and LoadCount, LoadSum... load them
// into models already fetched (the source framework's withAggregate and
// loadAggregate).
//
// An aggregate lands in the model's field for that column when the
// model has one (a field tagged readonly:"", listed in Meta.ReadOnly, so
// it is never written back); otherwise it is kept with the model and
// read with Aggregate, AggregateInt, AggregateFloat or AggregateBool.

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/str"
)

// RelationAlias names the column of a relation aggregate: the source's
// "posts as recent_posts_count". Build it with Alias.
type RelationAlias struct {
	// Relation is the relation: a name, a relation or an EagerLoad.
	Relation any
	// As is the column name.
	As string
}

// Alias names the aggregate column of rel:
//
//	strata.Query[*User](ctx).WithCount(strata.Alias(UserRel.Posts.Constrain(published), "published_posts_count"))
func Alias(rel any, as string) RelationAlias { return RelationAlias{Relation: rel, As: as} }

// aggregateItem is one parsed relation of WithCount and the like.
type aggregateItem[T any] struct {
	name, alias string
	rel         Relationship[T]
	constrain   any
}

// aggregateItems parses the relations of an aggregate: names ("posts",
// "posts as alias"), relations, EagerLoads, RelationAlias values, maps
// of names to constraints (in key order) and slices of these.
func qAggregateItems[T any](q *Q[T], items []any, out []aggregateItem[T]) ([]aggregateItem[T], error) {
	for _, it := range items {
		switch v := it.(type) {
		case string:
			x, err := qAggregateName(q, v, nil)
			if err != nil {
				return nil, err
			}
			out = append(out, x)
		case []string:
			for _, s := range v {
				x, err := qAggregateName(q, s, nil)
				if err != nil {
					return nil, err
				}
				out = append(out, x)
			}
		case map[string]any:
			for _, k := range slices.Sorted(maps.Keys(v)) {
				x, err := qAggregateName(q, k, v[k])
				if err != nil {
					return nil, err
				}
				out = append(out, x)
			}
		case []any:
			var err error
			if out, err = qAggregateItems(q, v, out); err != nil {
				return nil, err
			}
		case RelationAlias:
			parsed, err := qAggregateItems(q, []any{v.Relation}, nil)
			if err != nil {
				return nil, err
			}
			for _, x := range parsed {
				x.alias = v.As
				out = append(out, x)
			}
		case eagerItem[T]:
			n := v.eagerNode()
			out = append(out, aggregateItem[T]{name: n.name, rel: n.rel, constrain: n.constrain})
		default:
			return nil, fmt.Errorf("strata: cannot aggregate %T on %s: use a relation name, a relation or an EagerLoad of %s", it, q.meta.Name, q.meta.Name)
		}
	}
	return out, nil
}

// aggregateName parses "name" or "name as alias".
func qAggregateName[T any](q *Q[T], s string, constrain any) (aggregateItem[T], error) {
	name, alias := s, ""
	if seg := strings.Split(s, " "); len(seg) == 3 && strings.EqualFold(seg[1], "as") {
		name, alias = seg[0], seg[2]
	}
	r, ok := q.meta.relationByName(name)
	if !ok {
		return aggregateItem[T]{}, &RelationNotFoundError{Model: q.meta.Name, Relation: name}
	}
	return aggregateItem[T]{name: name, alias: alias, rel: r, constrain: constrain}, nil
}

// columnText returns the SQL text of an aggregate column: a column name
// or an expression.
func columnText(g query.Grammar, column any) (string, bool) {
	switch c := column.(type) {
	case string:
		return c, false
	case query.Expression:
		return c.SQL, true
	case *query.Expression:
		return c.SQL, true
	case query.GrammarExpression:
		return c.Value(g), true
	}
	return fmt.Sprint(column), true
}

// aggregateAlias is the default column of an aggregate: the snake case
// of "relation fn column" without punctuation ("posts_count",
// "orders_sum_price"), as the source.
func aggregateAlias(name, fn, column string) string {
	raw := name + " " + fn + " " + strings.ToLower(column)
	clean := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) || r == '_' {
			return r
		}
		return -1
	}, raw)
	return str.Snake(clean)
}

// aggregateQuery returns the subquery of an aggregate of the relation
// for the parent query p: fn ("count", "sum", "exists"…)
// of column, or column itself when fn is empty, over the related rows
// matching constrain.
func (r *Relation[P, R]) aggregateQuery(conn *database.Connection, p parentRef, column any, fn string, constrain any) (*query.Builder, error) {
	q, rt, err := relExistenceQuery(r, conn, p)
	if err != nil {
		return nil, err
	}
	q.ctx = p.ctx
	g := q.b.Grammar()
	text, isExpr := columnText(g, column)
	expr := text
	if fn != "" {
		agg := text
		if !isExpr && text != "*" {
			if !strings.Contains(text, ".") {
				text = rt + "." + text
			}
			agg = query.NewCompiler(g, conn.TablePrefix()).Wrap(text)
		}
		expr = agg
		if fn != "exists" {
			expr = fn + "(" + agg + ")"
		}
	}
	q.b.Select(query.Raw(expr))
	q.b.SetBindings(nil, query.BindingSelect)
	c, err := constraintOf[R](constrain)
	if err != nil {
		return nil, err
	}
	if c != nil {
		qCallScope(q, c)
	}
	if err := q.Err(); err != nil {
		return nil, err
	}
	b := q.ToBase()
	cl := b.Clauses()
	cl.Orders = nil
	b.SetBindings(nil, query.BindingOrder)
	if len(cl.Columns) > 1 {
		cl.Columns = cl.Columns[:1]
		b.SetBindings(nil, query.BindingSelect)
	}
	return b, nil
}

// withAggregate selects an aggregate of each relation in items (the
// source's withAggregate). The query selects its table's columns when it
// selects nothing yet.
func qWithAggregate[T any](q *Q[T], items []any, column any, fn string) *Q[T] {
	if q.meta == nil || q.err != nil || len(items) == 0 {
		return q
	}
	parsed, err := qAggregateItems(q, items, nil)
	if err != nil {
		return qFail(q, err)
	}
	from := qFromName(q)
	if q.b.Clauses().Columns == nil {
		q.b.Select(from + ".*")
	}
	g := q.b.Grammar()
	text, _ := columnText(g, column)
	aliases := slices.Clip(q.aggs)
	for _, it := range parsed {
		sub, err := it.rel.aggregateQuery(q.conn, qParentRef(q), column, fn, it.constrain)
		if err != nil {
			return qFail(q, err)
		}
		alias := it.alias
		if alias == "" {
			alias = aggregateAlias(it.name, fn, text)
		}
		if fn == "exists" {
			sql, err := sub.ToSQL()
			if err != nil {
				return qFail(q, err)
			}
			wrapped := query.NewCompiler(g, q.conn.TablePrefix()).Wrap(alias)
			q.b.SelectRaw(g.CompileExistsColumn(sql)+" as "+wrapped, sub.Bindings()...)
		} else {
			if fn == "" {
				sub.Limit(1)
			}
			q.b.SelectSub(sub, alias)
		}
		if !slices.Contains(aliases, alias) {
			aliases = append(aliases, alias)
		}
	}
	q.aggs = aliases
	return q
}

// WithCount selects the number of related models of each relation as
// "<relation>_count" (the source's withCount). A relation is a name, a
// relation, an EagerLoad whose constraint filters the counted models, a
// map of names to constraints, or an Alias; "posts as total" names the
// column.
func (q *Q[T]) WithCount(rels ...any) *Q[T] { return qWithAggregate(q, rels, "*", "count") }

// WithMax selects the maximum of column over the related models as
// "<relation>_max_<column>".
func (q *Q[T]) WithMax(rel any, column any) *Q[T] {
	return qWithAggregate(q, []any{rel}, column, "max")
}

// WithMin selects the minimum of column over the related models as
// "<relation>_min_<column>".
func (q *Q[T]) WithMin(rel any, column any) *Q[T] {
	return qWithAggregate(q, []any{rel}, column, "min")
}

// WithSum selects the sum of column over the related models as
// "<relation>_sum_<column>".
func (q *Q[T]) WithSum(rel any, column any) *Q[T] {
	return qWithAggregate(q, []any{rel}, column, "sum")
}

// WithAvg selects the average of column over the related models as
// "<relation>_avg_<column>".
func (q *Q[T]) WithAvg(rel any, column any) *Q[T] {
	return qWithAggregate(q, []any{rel}, column, "avg")
}

// WithExists selects whether each relation has a related model as
// "<relation>_exists".
func (q *Q[T]) WithExists(rels ...any) *Q[T] { return qWithAggregate(q, rels, "*", "exists") }

// AggregateFunc is the SQL aggregate function of WithAggregate and
// LoadAggregate. Other functions the database supports can be given as
// AggregateFunc("name").
type AggregateFunc string

// The common aggregate functions. AggFirst selects the column of the
// first related row instead of aggregating.
const (
	AggCount AggregateFunc = "count"
	AggSum   AggregateFunc = "sum"
	AggAvg   AggregateFunc = "avg"
	AggMin   AggregateFunc = "min"
	AggMax   AggregateFunc = "max"
	AggFirst AggregateFunc = ""
)

// WithAggregate selects fn of column over the related models as
// "<relation>_<fn>_<column>". With AggFirst it selects column of the
// first related row.
func (q *Q[T]) WithAggregate(rel any, column any, fn AggregateFunc) *Q[T] {
	return qWithAggregate(q, []any{rel}, column, strings.ToLower(string(fn)))
}

// --- reading -----------------------------------------------------------------------

// Aggregate returns the aggregate name ("posts_count") loaded into m by
// WithCount, LoadCount and the like; ok is false when m has none. An
// aggregate the model has a ReadOnly field for is that field's value.
func Aggregate[T any](m T, name string) (any, bool) {
	meta, err := MetaOf[T]()
	if err != nil || isNil(m) {
		return nil, false
	}
	if st := meta.Model(m).st(); st.extra != nil {
		if v, ok := st.extra.aggregates[name]; ok {
			return v, true
		}
	}
	if slices.Contains(meta.ReadOnly, name) {
		if i, ok := meta.column(name); ok {
			return meta.Value(m, i), true
		}
	}
	return nil, false
}

// AggregateInt returns an aggregate as an integer (counts, integer sums).
func AggregateInt[T any](m T, name string) (int64, bool) {
	v, ok := Aggregate(m, name)
	if !ok || v == nil {
		return 0, false
	}
	n, err := asInt(v)
	if err != nil {
		if f, ferr := asFloat(v); ferr == nil {
			return int64(f), true
		}
		return 0, false
	}
	return n, true
}

// AggregateFloat returns an aggregate as a float (averages, sums).
func AggregateFloat[T any](m T, name string) (float64, bool) {
	v, ok := Aggregate(m, name)
	if !ok || v == nil {
		return 0, false
	}
	f, err := asFloat(v)
	return f, err == nil
}

// AggregateBool returns an aggregate as a bool (WithExists).
func AggregateBool[T any](m T, name string) (bool, bool) {
	v, ok := Aggregate(m, name)
	if !ok || v == nil {
		return false, false
	}
	b, err := asBool(v)
	return b, err == nil
}

// setAggregate stores an aggregate in m: in its field for name, else
// with the model.
func (meta *Meta[T]) setAggregate(m T, name string, v any) error {
	if i, ok := meta.index[name]; ok {
		if err := meta.set(m, i, v); err != nil {
			return err
		}
		if orig, ok := meta.Model(m).st().original.(T); ok && !isNil(orig) {
			return meta.set(orig, i, v)
		}
		return nil
	}
	x := meta.Model(m).st().more()
	if x.aggregates == nil {
		x.aggregates = map[string]any{}
	}
	if _, seen := x.aggregates[name]; !seen {
		// Copy on append: the key list may be shared with other models.
		x.aggKeys = append(x.aggKeys[:len(x.aggKeys):len(x.aggKeys)], name)
	}
	x.aggregates[name] = v
	return nil
}

// --- loading -------------------------------------------------------------------------

// loadAggregate loads aggregates of relations into models with one query
// for all of them (the source's Collection::loadAggregate): the models'
// keys with the aggregates, without global scopes on T.
func loadAggregate[T any](ctx context.Context, models []T, items []any, column any, fn string) error {
	if len(models) == 0 || len(items) == 0 {
		return nil
	}
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	meta.buildIndex()
	if meta.pk < 0 {
		return fmt.Errorf("strata: %s has no primary key column", meta.Name)
	}
	keys := make([]any, 0, len(models))
	for _, m := range models {
		if !isNil(m) {
			keys = append(keys, meta.Value(m, meta.pk))
		}
	}
	q := Query[T](ctx).WithoutGlobalScopes().WhereKey(keys).Select(meta.PrimaryKey)
	qWithAggregate(q, items, column, fn)
	results, err := q.Get(ctx)
	if err != nil {
		return err
	}
	byKey := make(map[any]T, len(results))
	for i := range results {
		if k, _, ok := matchKey(meta.Value(results[i], meta.pk)); ok {
			byKey[k] = results[i]
		}
	}
	for _, m := range models {
		if isNil(m) {
			continue
		}
		k, _, ok := matchKey(meta.Value(m, meta.pk))
		if !ok {
			continue
		}
		res, found := byKey[k]
		if !found {
			continue
		}
		for _, name := range q.aggs {
			v, ok := Aggregate(res, name)
			if !ok {
				i, has := meta.index[name]
				if !has {
					continue
				}
				v = meta.Value(res, i)
			}
			if err := meta.setAggregate(m, name, v); err != nil {
				return err
			}
		}
	}
	return nil
}

// LoadCount loads the counts of related models into m, as WithCount
// (the source's loadCount).
func LoadCount[T any](ctx context.Context, m T, rels ...any) error {
	return loadAggregate(ctx, []T{m}, rels, "*", "count")
}

// LoadCountMany loads the counts of related models into every model of
// models with one query.
func LoadCountMany[T any](ctx context.Context, models []T, rels ...any) error {
	return loadAggregate(ctx, models, rels, "*", "count")
}

// LoadExists loads whether each relation has a related model into m.
func LoadExists[T any](ctx context.Context, m T, rels ...any) error {
	return loadAggregate(ctx, []T{m}, rels, "*", "exists")
}

// LoadExistsMany is LoadExists for every model of models, in one query.
func LoadExistsMany[T any](ctx context.Context, models []T, rels ...any) error {
	return loadAggregate(ctx, models, rels, "*", "exists")
}

// LoadMax loads the maximum of column over the related models into m.
func LoadMax[T any](ctx context.Context, m T, rel any, column any) error {
	return loadAggregate(ctx, []T{m}, []any{rel}, column, "max")
}

// LoadMaxMany is LoadMax for every model of models, in one query.
func LoadMaxMany[T any](ctx context.Context, models []T, rel any, column any) error {
	return loadAggregate(ctx, models, []any{rel}, column, "max")
}

// LoadMin loads the minimum of column over the related models into m.
func LoadMin[T any](ctx context.Context, m T, rel any, column any) error {
	return loadAggregate(ctx, []T{m}, []any{rel}, column, "min")
}

// LoadMinMany is LoadMin for every model of models, in one query.
func LoadMinMany[T any](ctx context.Context, models []T, rel any, column any) error {
	return loadAggregate(ctx, models, []any{rel}, column, "min")
}

// LoadSum loads the sum of column over the related models into m.
func LoadSum[T any](ctx context.Context, m T, rel any, column any) error {
	return loadAggregate(ctx, []T{m}, []any{rel}, column, "sum")
}

// LoadSumMany is LoadSum for every model of models, in one query.
func LoadSumMany[T any](ctx context.Context, models []T, rel any, column any) error {
	return loadAggregate(ctx, models, []any{rel}, column, "sum")
}

// LoadAvg loads the average of column over the related models into m.
func LoadAvg[T any](ctx context.Context, m T, rel any, column any) error {
	return loadAggregate(ctx, []T{m}, []any{rel}, column, "avg")
}

// LoadAvgMany is LoadAvg for every model of models, in one query.
func LoadAvgMany[T any](ctx context.Context, models []T, rel any, column any) error {
	return loadAggregate(ctx, models, []any{rel}, column, "avg")
}

// LoadAggregate loads fn of column over the related models into m.
func LoadAggregate[T any](ctx context.Context, m T, rel any, column any, fn AggregateFunc) error {
	return loadAggregate(ctx, []T{m}, []any{rel}, column, strings.ToLower(string(fn)))
}

// LoadAggregateMany is LoadAggregate for every model of models, in one
// query.
func LoadAggregateMany[T any](ctx context.Context, models []T, rel any, column any, fn AggregateFunc) error {
	return loadAggregate(ctx, models, []any{rel}, column, strings.ToLower(string(fn)))
}

// loadAggregate implements morphModel for the models of one morph type.
func (m *morphOf[T]) loadAggregate(ctx context.Context, models []any, items []any, column any, fn string) error {
	ptrs := make([]T, 0, len(models))
	for _, x := range models {
		if t, ok := x.(T); ok && !isNil(t) {
			ptrs = append(ptrs, t)
		}
	}
	return loadAggregate(ctx, ptrs, items, column, fn)
}

// LoadMorphCount loads relation counts into the models a MorphTo
// relation of m has loaded: types maps morph aliases to WithCount items
// for that type's model (the source's loadMorphCount). Models whose
// relation is not loaded are skipped.
func LoadMorphCount[T any](ctx context.Context, m T, rel any, types map[string][]any) error {
	return loadMorphCount(ctx, []T{m}, rel, types)
}

// LoadMorphCountMany is LoadMorphCount for every model of models: one
// query per type.
func LoadMorphCountMany[T any](ctx context.Context, models []T, rel any, types map[string][]any) error {
	return loadMorphCount(ctx, models, rel, types)
}

func loadMorphCount[T any](ctx context.Context, models []T, rel any, types map[string][]any) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	r, _, _, err := qRelationArg((&Q[T]{meta: meta}), rel)
	if err != nil {
		return err
	}
	if _, _, _, err := r.morphParts(); err != nil {
		return err
	}
	groups := map[string][]any{}
	for _, p := range models {
		if isNil(p) {
			continue
		}
		if mv := r.morphValue(p); mv != nil && mv.Model != nil {
			groups[mv.Type] = append(groups[mv.Type], mv.Model)
		}
	}
	for _, alias := range slices.Sorted(maps.Keys(types)) {
		if len(groups[alias]) == 0 || len(types[alias]) == 0 {
			continue
		}
		entry, ok := morphModelOf(alias)
		if !ok {
			return &UnknownMorphTypeError{Type: alias}
		}
		if err := entry.loadAggregate(ctx, groups[alias], types[alias], "*", "count"); err != nil {
			return err
		}
	}
	return nil
}
