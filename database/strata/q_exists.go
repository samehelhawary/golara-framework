package strata

// The relation existence constraints of Q: Has, WhereHas, WhereRelation,
// HasMorph, WhereMorphedTo, WhereBelongsTo and WhereAttachedTo (the
// source framework's QueriesRelationships).
//
// A relation is given as its name ("posts"), a dotted path of nested
// relations ("posts.comments"), the relation descriptor
// (UserRel.Posts), or an EagerLoad of it whose constraint constrains the
// related query, so the constraint is typed:
//
//	strata.Query[*User](ctx).WhereHas(UserRel.Posts.Constrain(func(q *strata.Q[*Post]) {
//		q.Where("published", true)
//	}))
//
// A constraint given beside the relation is a func(*strata.Q[R]) for the
// related model R (checked when the query is built) or a
// func(*query.Builder); for a dotted path it constrains the last
// relation.

import (
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/database/query"
	"github.com/samehelhawary/golara-framework/support/str"
)

// fail records err on the query unless it already failed.
func qFail[T any](q *Q[T], err error) *Q[T] {
	if q.err == nil {
		q.err = err
	}
	return q
}

// fromName returns the table the query selects from, for the correlated
// subqueries.
func qFromName[T any](q *Q[T]) string {
	if s, ok := q.b.Clauses().From.(string); ok {
		return s
	}
	return q.meta.Table
}

// parentRef describes the query as the parent of an existence subquery.
func qParentRef[T any](q *Q[T]) parentRef {
	return parentRef{from: qFromName(q), table: q.meta.Table, ctx: q.ctx}
}

// relationArg resolves a relation argument of T: a name, a dotted path
// (nested is the rest of it), a relation or an EagerLoad (constrain is
// its constraint).
func qRelationArg[T any](q *Q[T], rel any) (r Relationship[T], nested string, constrain any, err error) {
	switch v := rel.(type) {
	case string:
		head, rest, _ := strings.Cut(v, ".")
		r, ok := q.meta.relationByName(head)
		if !ok {
			return nil, "", nil, &RelationNotFoundError{Model: q.meta.Name, Relation: head}
		}
		return r, rest, nil, nil
	case eagerItem[T]:
		n := v.eagerNode()
		return n.rel, "", n.constrain, nil
	case nil:
	}
	return nil, "", nil, fmt.Errorf("strata: a relation of %s must be a name, a relation or an EagerLoad of %s, not %T", q.meta.Name, q.meta.Name, rel)
}

// constraintArg returns the optional constraint of a variadic argument.
func constraintArg(fns []any) any {
	switch len(fns) {
	case 0:
		return nil
	case 1:
		return fns[0]
	}
	return chain(fns)
}

// has adds a relation existence check (the source's has and hasNested).
func qHas[T any](q *Q[T], rel any, op string, count int, boolean string, fn any) *Q[T] {
	if q.meta == nil || q.err != nil {
		return q
	}
	r, nested, c, err := qRelationArg(q, rel)
	if err != nil {
		return qFail(q, err)
	}
	s := hasSpec{op: op, count: count, fn: combine(c, fn), ctx: q.ctx}
	if nested != "" {
		// The outer relations must exist; the last one gets the count
		// condition. "Has none" is checked as "not exists (... exists)".
		doesntHave := op == "<" && count == 1
		s.nested, s.innerOp, s.innerCount = nested, op, count
		s.op = ">="
		if doesntHave {
			s.op, s.innerOp = "<", ">="
		}
		s.count = 1
	}
	if r.RelationKind() == MorphTo {
		return qHasMorph(q, r, []string{"*"}, s, boolean)
	}
	sub, err := r.hasQuery(q.conn, qParentRef(q), s)
	if err != nil {
		return qFail(q, err)
	}
	addHasWhere(q.b, sub, s.op, s.count, boolean)
	return q
}

// Has keeps the models that have at least one related model (the source
// framework's has). rel is a relation name, a dotted path
// ("posts.comments": posts that have comments), a relation or an
// EagerLoad of it.
func (q *Q[T]) Has(rel any) *Q[T] { return qHas(q, rel, ">=", 1, "and", nil) }

// HasCount keeps the models whose count of related models compares to
// count with op: HasCount("posts", ">=", 3).
func (q *Q[T]) HasCount(rel any, op string, count int) *Q[T] {
	return qHas(q, rel, op, count, "and", nil)
}

// OrHas is Has joined with "or".
func (q *Q[T]) OrHas(rel any) *Q[T] { return qHas(q, rel, ">=", 1, "or", nil) }

// OrHasCount is HasCount joined with "or".
func (q *Q[T]) OrHasCount(rel any, op string, count int) *Q[T] {
	return qHas(q, rel, op, count, "or", nil)
}

// DoesntHave keeps the models without related models.
func (q *Q[T]) DoesntHave(rel any) *Q[T] { return qHas(q, rel, "<", 1, "and", nil) }

// OrDoesntHave is DoesntHave joined with "or".
func (q *Q[T]) OrDoesntHave(rel any) *Q[T] { return qHas(q, rel, "<", 1, "or", nil) }

// WhereHas keeps the models that have a related model matching the
// constraint: a func(*strata.Q[R]) or a func(*query.Builder).
func (q *Q[T]) WhereHas(rel any, fn ...any) *Q[T] {
	return qHas(q, rel, ">=", 1, "and", constraintArg(fn))
}

// WhereHasCount keeps the models whose count of related models matching
// fn compares to count with op.
func (q *Q[T]) WhereHasCount(rel any, fn any, op string, count int) *Q[T] {
	return qHas(q, rel, op, count, "and", fn)
}

// OrWhereHas is WhereHas joined with "or".
func (q *Q[T]) OrWhereHas(rel any, fn ...any) *Q[T] {
	return qHas(q, rel, ">=", 1, "or", constraintArg(fn))
}

// OrWhereHasCount is WhereHasCount joined with "or".
func (q *Q[T]) OrWhereHasCount(rel any, fn any, op string, count int) *Q[T] {
	return qHas(q, rel, op, count, "or", fn)
}

// WhereDoesntHave keeps the models without a related model matching the
// constraint.
func (q *Q[T]) WhereDoesntHave(rel any, fn ...any) *Q[T] {
	return qHas(q, rel, "<", 1, "and", constraintArg(fn))
}

// OrWhereDoesntHave is WhereDoesntHave joined with "or".
func (q *Q[T]) OrWhereDoesntHave(rel any, fn ...any) *Q[T] {
	return qHas(q, rel, "<", 1, "or", constraintArg(fn))
}

// WithWhereHas is WhereHas that also eager loads the relation with the
// same constraint (the source's withWhereHas). A name may select columns
// for the eager load: "posts:id,user_id,title".
func (q *Q[T]) WithWhereHas(rel any, fn ...any) *Q[T] {
	c := constraintArg(fn)
	name, isName := rel.(string)
	if isName {
		head, _, _ := strings.Cut(name, ":")
		qHas(q, head, ">=", 1, "and", c)
	} else {
		qHas(q, rel, ">=", 1, "and", c)
	}
	if q.err != nil {
		return q
	}
	if c == nil {
		return q.With(rel)
	}
	if isName {
		head, _, _ := strings.Cut(name, ":")
		path := strings.Split(head, ".")
		r, _, _, err := qRelationArg(q, path[0])
		if err != nil {
			return qFail(q, err)
		}
		if len(path) == 1 {
			ec, err := r.eagerConstraint(c)
			if err != nil {
				return qFail(q, err)
			}
			return q.With(map[string]any{name: ec})
		}
		// The constraint belongs to the last relation of the path, whose
		// type the eager load checks when it runs.
		return q.With(map[string]any{name: c})
	}
	r, _, rc, err := qRelationArg(q, rel)
	if err != nil {
		return qFail(q, err)
	}
	ec, err := r.eagerConstraint(combine(rc, c))
	if err != nil {
		return qFail(q, err)
	}
	n := &eagerNode[T]{name: r.RelationName(), rel: r, constrain: ec}
	if it, ok := rel.(eagerItem[T]); ok {
		base := it.eagerNode()
		n.columns, n.nested = base.columns, base.nested
	}
	nodes := append([]*eagerNode[T](nil), q.eager...)
	mergeNode(&nodes, n)
	q.eager = nodes
	return q
}

// --- whereRelation -----------------------------------------------------------

// WhereRelation keeps the models with a related model where column
// matches: WhereRelation("posts", "published", true) is WhereHas with
// that where (the source's whereRelation).
func (q *Q[T]) WhereRelation(rel any, column any, args ...any) *Q[T] {
	return qHas(q, rel, ">=", 1, "and", whereArgs{column, args})
}

// OrWhereRelation is WhereRelation joined with "or".
func (q *Q[T]) OrWhereRelation(rel any, column any, args ...any) *Q[T] {
	return qHas(q, rel, ">=", 1, "or", whereArgs{column, args})
}

// WhereDoesntHaveRelation keeps the models without a related model where
// column matches.
func (q *Q[T]) WhereDoesntHaveRelation(rel any, column any, args ...any) *Q[T] {
	return qHas(q, rel, "<", 1, "and", whereArgs{column, args})
}

// OrWhereDoesntHaveRelation is WhereDoesntHaveRelation joined with "or".
func (q *Q[T]) OrWhereDoesntHaveRelation(rel any, column any, args ...any) *Q[T] {
	return qHas(q, rel, "<", 1, "or", whereArgs{column, args})
}

// WithWhereRelation is WhereRelation that also eager loads the matching
// related models (the source's withWhereRelation).
func (q *Q[T]) WithWhereRelation(rel any, column any, args ...any) *Q[T] {
	return q.WithWhereHas(rel, whereArgs{column, args})
}

// --- morphTo -----------------------------------------------------------------

// hasMorph adds an existence check of a MorphTo relation for the models
// of types (morph aliases; "*" is every registered alias): one "type =
// alias and exists (...)" branch per type (the source's hasMorph).
func qHasMorph[T any](q *Q[T], rel any, types []string, s hasSpec, boolean string) *Q[T] {
	if q.meta == nil || q.err != nil {
		return q
	}
	s.ctx = q.ctx
	r, _, c, err := qRelationArg(q, rel)
	if err != nil {
		return qFail(q, err)
	}
	if c != nil {
		s.fn = combine(c, s.fn)
	}
	typeColumn, idColumn, ownerKey, err := r.morphParts()
	if err != nil {
		return qFail(q, err)
	}
	op, count := s.op, s.count
	star := len(types) == 1 && types[0] == "*"
	checkNull := star && ((op == "<" && count >= 1) || (op == "<=" && count >= 0) ||
		(op == "=" && count == 0) || (op == "!=" && count >= 1))
	if star {
		// The source reads the distinct stored types from the table; the
		// registered aliases are every type a row can name.
		types = MorphAliases()
	}
	if len(types) == 0 {
		if boolean == "or" {
			q.b.OrWhere(query.Raw("0"), op, count)
		} else {
			q.b.Where(query.Raw("0"), op, count)
		}
		return q
	}
	typeCol, idCol, from := q.meta.qualify(typeColumn), q.meta.qualify(idColumn), qFromName(q)
	subs := make([]*query.Builder, len(types))
	for i, alias := range types {
		entry, ok := morphModelOf(alias)
		if !ok {
			return qFail(q, &UnknownMorphTypeError{Type: alias})
		}
		ts := s
		if ts.nested == "" {
			ts.fn = morphConstraint(s.fn, alias)
		}
		if subs[i], err = entry.hasQuery(q.conn, from, idCol, ownerKey, ts); err != nil {
			return qFail(q, err)
		}
	}
	group := func(b *query.Builder) {
		for i, alias := range types {
			b.OrWhere(func(b *query.Builder) {
				b.Where(typeCol, "=", alias)
				addHasWhere(b, subs[i], op, count, "and")
			})
		}
		if checkNull {
			b.OrWhereNull(typeCol)
		}
	}
	if boolean == "or" {
		q.b.OrWhere(group)
	} else {
		q.b.Where(group)
	}
	return q
}

// HasMorph keeps the models whose MorphTo relation points at an existing
// model of one of types (morph aliases; "*" for any registered type).
func (q *Q[T]) HasMorph(rel any, types []string) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: ">=", count: 1}, "and")
}

// HasMorphCount is HasMorph with a count condition.
func (q *Q[T]) HasMorphCount(rel any, types []string, op string, count int) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: op, count: count}, "and")
}

// OrHasMorph is HasMorph joined with "or".
func (q *Q[T]) OrHasMorph(rel any, types []string) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: ">=", count: 1}, "or")
}

// DoesntHaveMorph keeps the models whose MorphTo relation does not point
// at an existing model of one of types.
func (q *Q[T]) DoesntHaveMorph(rel any, types []string) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: "<", count: 1}, "and")
}

// OrDoesntHaveMorph is DoesntHaveMorph joined with "or".
func (q *Q[T]) OrDoesntHaveMorph(rel any, types []string) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: "<", count: 1}, "or")
}

// WhereHasMorph is HasMorph with a constraint on the related query of
// each type: a func(*query.Builder, alias string) (the source's
// callback($query, $type)), a func(*query.Builder), or per-type
// constraints as a map[string]any or MorphTypes keyed by alias, each a
// func(*strata.Q[X]) for the type's model X.
func (q *Q[T]) WhereHasMorph(rel any, types []string, fn ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: ">=", count: 1, fn: constraintArg(fn)}, "and")
}

// WhereHasMorphCount is WhereHasMorph with a count condition.
func (q *Q[T]) WhereHasMorphCount(rel any, types []string, fn any, op string, count int) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: op, count: count, fn: fn}, "and")
}

// OrWhereHasMorph is WhereHasMorph joined with "or".
func (q *Q[T]) OrWhereHasMorph(rel any, types []string, fn ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: ">=", count: 1, fn: constraintArg(fn)}, "or")
}

// WhereDoesntHaveMorph is DoesntHaveMorph with a constraint.
func (q *Q[T]) WhereDoesntHaveMorph(rel any, types []string, fn ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: "<", count: 1, fn: constraintArg(fn)}, "and")
}

// OrWhereDoesntHaveMorph is WhereDoesntHaveMorph joined with "or".
func (q *Q[T]) OrWhereDoesntHaveMorph(rel any, types []string, fn ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: "<", count: 1, fn: constraintArg(fn)}, "or")
}

// WhereMorphRelation keeps the models whose MorphTo relation points at a
// model of one of types where column matches.
func (q *Q[T]) WhereMorphRelation(rel any, types []string, column any, args ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: ">=", count: 1, fn: whereArgs{column, args}}, "and")
}

// OrWhereMorphRelation is WhereMorphRelation joined with "or".
func (q *Q[T]) OrWhereMorphRelation(rel any, types []string, column any, args ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: ">=", count: 1, fn: whereArgs{column, args}}, "or")
}

// WhereMorphDoesntHaveRelation keeps the models whose MorphTo relation
// does not point at a model of one of types where column matches.
func (q *Q[T]) WhereMorphDoesntHaveRelation(rel any, types []string, column any, args ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: "<", count: 1, fn: whereArgs{column, args}}, "and")
}

// OrWhereMorphDoesntHaveRelation is WhereMorphDoesntHaveRelation joined
// with "or".
func (q *Q[T]) OrWhereMorphDoesntHaveRelation(rel any, types []string, column any, args ...any) *Q[T] {
	return qHasMorph(q, rel, types, hasSpec{op: "<", count: 1, fn: whereArgs{column, args}}, "or")
}

// morphGroup is the keys of the models of one morph type.
type morphGroup struct {
	alias string
	keys  []any
}

// morphGroups groups the models in v (a model, a slice of models, or a
// []any of them) by morph alias, in order of appearance.
func morphGroups(v any, ownerKey string) ([]morphGroup, error) {
	items := []any{v}
	if list, ok := v.([]any); ok {
		items = list
	}
	var out []morphGroup
	for _, it := range items {
		alias, keys, err := morphKeysOf(it, ownerKey)
		if err != nil {
			return nil, err
		}
		i := 0
		for i < len(out) && out[i].alias != alias {
			i++
		}
		if i == len(out) {
			out = append(out, morphGroup{alias: alias})
		}
		out[i].keys = append(out[i].keys, keys...)
	}
	return out, nil
}

// morphKeysOf returns the alias and owner keys of the models in v.
func morphKeysOf(v any, ownerKey string) (string, []any, error) {
	for _, alias := range MorphAliases() {
		entry, _ := morphModelOf(alias)
		keys, ok, err := entry.ownerKeys(v, ownerKey)
		if ok {
			return alias, keys, err
		}
	}
	return "", nil, &ClassMorphViolationError{Model: fmt.Sprintf("%T", v)}
}

// whereMorphedTo adds the source's whereMorphedTo (not unset) or
// whereNotMorphedTo (not set).
func qWhereMorphedTo[T any](q *Q[T], rel any, model any, boolean string, not bool) *Q[T] {
	if q.meta == nil || q.err != nil {
		return q
	}
	r, _, _, err := qRelationArg(q, rel)
	if err != nil {
		return qFail(q, err)
	}
	typeColumn, idColumn, ownerKey, err := r.morphParts()
	if err != nil {
		return qFail(q, err)
	}
	typeCol, idCol := q.meta.qualify(typeColumn), q.meta.qualify(idColumn)
	var group func(*query.Builder)
	switch m := model.(type) {
	case nil:
		if not {
			return qFail(q, fmt.Errorf("strata: WhereNotMorphedTo needs a model or a morph alias"))
		}
		if boolean == "or" {
			q.b.OrWhereNull(typeCol)
		} else {
			q.b.WhereNull(typeCol)
		}
		return q
	case string:
		if !not {
			if boolean == "or" {
				q.b.OrWhere(typeCol, "=", m)
			} else {
				q.b.Where(typeCol, "=", m)
			}
			return q
		}
		group = func(b *query.Builder) { b.WhereNullSafeEquals(typeCol, m) }
	default:
		groups, err := morphGroups(model, ownerKey)
		if err != nil {
			return qFail(q, err)
		}
		if len(groups) == 0 || len(groups) == 1 && len(groups[0].keys) == 0 {
			return qFail(q, fmt.Errorf("strata: the models given to WhereMorphedTo may not be empty"))
		}
		group = func(b *query.Builder) {
			for _, g := range groups {
				b.OrWhere(func(b *query.Builder) {
					if not {
						b.WhereNullSafeEquals(typeCol, g.alias)
					} else {
						b.Where(typeCol, "=", g.alias)
					}
					b.WhereIn(idCol, g.keys)
				})
			}
		}
	}
	switch {
	case not && boolean == "or":
		q.b.OrWhereNot(group)
	case not:
		q.b.WhereNot(group)
	case boolean == "or":
		q.b.OrWhere(group)
	default:
		q.b.Where(group)
	}
	return q
}

// WhereMorphedTo keeps the models whose MorphTo relation points at
// model: a model of a registered morph type (or a slice of them, or a
// []any mixing types), a morph alias (any model of that type), or nil
// (no model).
func (q *Q[T]) WhereMorphedTo(rel any, model any) *Q[T] {
	return qWhereMorphedTo(q, rel, model, "and", false)
}

// OrWhereMorphedTo is WhereMorphedTo joined with "or".
func (q *Q[T]) OrWhereMorphedTo(rel any, model any) *Q[T] {
	return qWhereMorphedTo(q, rel, model, "or", false)
}

// WhereNotMorphedTo keeps the models whose MorphTo relation does not
// point at model (models or a morph alias).
func (q *Q[T]) WhereNotMorphedTo(rel any, model any) *Q[T] {
	return qWhereMorphedTo(q, rel, model, "and", true)
}

// OrWhereNotMorphedTo is WhereNotMorphedTo joined with "or".
func (q *Q[T]) OrWhereNotMorphedTo(rel any, model any) *Q[T] {
	return qWhereMorphedTo(q, rel, model, "or", true)
}

// --- belongsTo / belongsToMany -------------------------------------------------

// relationFor finds the relation of T that the related models belong to:
// the one named name, or by default the first relation of the kind whose
// name is the model name in camel case (plural for belongsToMany), as
// the source's whereBelongsTo and whereAttachedTo.
func qRelationFor[T any](q *Q[T], method string, related any, name string, pivoted bool) (Relationship[T], relatedKeySet, error) {
	kindOK := func(k RelKind) bool {
		if pivoted {
			return k.pivoted()
		}
		return k == BelongsTo
	}
	want := "BelongsTo"
	if pivoted {
		want = "BelongsToMany"
	}
	if name != "" {
		r, ok := q.meta.relationByName(name)
		if !ok {
			return nil, relatedKeySet{}, &RelationNotFoundError{Model: q.meta.Name, Relation: name}
		}
		if !kindOK(r.RelationKind()) {
			return nil, relatedKeySet{}, fmt.Errorf("strata: %s needs a %s relation, %s.%s is %s", method, want, q.meta.Name, name, r.RelationKind())
		}
		set, ok, err := r.relatedKeys(related)
		if err != nil {
			return nil, set, err
		}
		if !ok {
			return nil, set, fmt.Errorf("strata: %s: %T is not a model of %s.%s", method, related, q.meta.Name, name)
		}
		return r, set, nil
	}
	var model string
	for _, r := range q.meta.Relations {
		if !kindOK(r.RelationKind()) {
			continue
		}
		set, ok, err := r.relatedKeys(related)
		if !ok {
			continue
		}
		if err != nil {
			return nil, set, err
		}
		model = str.Camel(set.model)
		if pivoted {
			model = str.Plural(model)
		}
		if r.RelationName() == model {
			return r, set, nil
		}
	}
	if model == "" {
		return nil, relatedKeySet{}, fmt.Errorf("strata: %s: %s has no %s relation to %T", method, q.meta.Name, want, related)
	}
	return nil, relatedKeySet{}, &RelationNotFoundError{Model: q.meta.Name, Relation: model}
}

// whereBelongsTo adds the source's whereBelongsTo.
func qWhereBelongsTo[T any](q *Q[T], related any, names []string, boolean string) *Q[T] {
	if q.meta == nil || q.err != nil {
		return q
	}
	name := ""
	if len(names) > 0 {
		name = names[0]
	}
	_, set, err := qRelationFor(q, "WhereBelongsTo", related, name, false)
	if err != nil {
		return qFail(q, err)
	}
	if boolean == "or" {
		q.b.OrWhereIn(set.column, set.keys)
	} else {
		q.b.WhereIn(set.column, set.keys)
	}
	return q
}

// WhereBelongsTo keeps the models that belong to related: a model or a
// slice of models of a BelongsTo relation of T, the relation named name
// or by default the one named after the related model ("user" for
// User).
func (q *Q[T]) WhereBelongsTo(related any, name ...string) *Q[T] {
	return qWhereBelongsTo(q, related, name, "and")
}

// OrWhereBelongsTo is WhereBelongsTo joined with "or".
func (q *Q[T]) OrWhereBelongsTo(related any, name ...string) *Q[T] {
	return qWhereBelongsTo(q, related, name, "or")
}

// whereAttachedTo adds the source's whereAttachedTo.
func qWhereAttachedTo[T any](q *Q[T], related any, names []string, boolean string) *Q[T] {
	if q.meta == nil || q.err != nil {
		return q
	}
	name := ""
	if len(names) > 0 {
		name = names[0]
	}
	r, set, err := qRelationFor(q, "WhereAttachedTo", related, name, true)
	if err != nil {
		return qFail(q, err)
	}
	return qHas(q, r, ">=", 1, boolean, whereKeys{set.keys})
}

// WhereAttachedTo keeps the models attached to related through a
// BelongsToMany relation of T: the relation named name, or by default
// the one named after the related model in plural ("roles" for Role).
func (q *Q[T]) WhereAttachedTo(related any, name ...string) *Q[T] {
	return qWhereAttachedTo(q, related, name, "and")
}

// OrWhereAttachedTo is WhereAttachedTo joined with "or".
func (q *Q[T]) OrWhereAttachedTo(related any, name ...string) *Q[T] {
	return qWhereAttachedTo(q, related, name, "or")
}
