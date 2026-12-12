package strata

import (
	"context"
	"fmt"
	"strings"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/support/str"
)

// This file implements the polymorphic relations (the source framework's
// MorphOne, MorphMany, MorphTo, MorphToMany and MorphedByMany). Their type
// columns hold morph aliases (see MorphAlias in morph.go): the morph map
// is always enforced. MorphToMany and MorphedByMany are BelongsToMany
// relations whose pivot rows also carry a type (relation_pivot.go).

// Morph is the field type of a MorphTo relation: the parent model of
// whatever type the row's type column names.
//
//	//golara:model
//	type Comment struct {
//		strata.IDModel
//		CommentableType string
//		CommentableID   int64
//		Commentable     *strata.Morph `rel:"morphTo"`
//	}
//
//	post, ok := strata.As[*Post](comment.Commentable)
type Morph struct {
	// Type is the morph alias of the model (see MorphAlias).
	Type string
	// Model is a T of the model type registered for Type.
	Model any
}

// As returns the model of a MorphTo field as a T; ok is false when m is
// nil or holds another type.
func As[T any](m *Morph) (T, bool) {
	if m == nil {
		return *new(T), false
	}
	t, ok := m.Model.(T)
	return t, ok
}

// MorphTypes configures the eager load of a MorphTo relation per morph
// type (the source framework's MorphTo::morphWith, constrain and
// morphWithCount), keyed by alias: With adds nested loads for the models
// of that type, Constrain holds a func(*strata.Q[T]) for the type's model
// T, and Count lists the relations of that type's models to count, as
// WithCount does. Pass it to RelMorph for a relation value, or as the
// constraint of a string path:
//
//	strata.Query[*Comment](ctx).With(strata.RelMorph(CommentRel.Commentable, strata.MorphTypes{
//		With:      map[string][]any{"post": {"author"}},
//		Constrain: map[string]any{"video": func(q *strata.Q[*Video]) { q.Where("public", true) }},
//	}))
//	strata.Query[*Comment](ctx).With(map[string]any{
//		"commentable": strata.MorphTypes{With: map[string][]any{"post": {"author"}}},
//	})
//
// Nested loads given to the relation itself ("commentable.author", or
// MorphEagerLoad.With) apply to every type; a type without that
// relation fails the load with a *RelationNotFoundError, as in the
// source.
type MorphTypes struct {
	With      map[string][]any
	Constrain map[string]any
	Count     map[string][]any
}

// MorphEagerLoad is an eager load of a MorphTo relation with per-type
// nested loads, constraints and counts. Build it with RelMorph; like
// EagerLoad it is immutable.
type MorphEagerLoad[P any] struct {
	name   string
	rel    Relationship[P]
	nested []any
	types  MorphTypes
}

// RelMorph returns an eager load of the MorphTo relation r configured per
// morph type by types.
func RelMorph[P any](r *Relation[P, *Morph], types MorphTypes) *MorphEagerLoad[P] {
	e := &MorphEagerLoad[P]{name: r.Name, rel: r}
	return e.MorphWith(types.With).MorphConstrain(types.Constrain).MorphWithCount(types.Count)
}

// RelMorphWith returns an eager load of the MorphTo relation that loads the
// nested relations of each type's models: types maps aliases to With
// items for that type's model (the source's morphWith).
//
// Deprecated: use RelMorph(r, MorphTypes{With: types}). RelMorphWith will
// be removed in 1.0.
func RelMorphWith[P, R any](r *Relation[P, R], types map[string][]any) *MorphEagerLoad[P] {
	return (&MorphEagerLoad[P]{name: r.Name, rel: r}).MorphWith(types)
}

// RelMorphConstrain returns an eager load of the MorphTo relation whose
// query for each type the constraint constrains: types maps aliases to a
// func(*strata.Q[T]) for that type's model T (the source's constrain).
//
// Deprecated: use RelMorph(r, MorphTypes{Constrain: types}).
// RelMorphConstrain will be removed in 1.0.
func RelMorphConstrain[P, R any](r *Relation[P, R], types map[string]any) *MorphEagerLoad[P] {
	return (&MorphEagerLoad[P]{name: r.Name, rel: r}).MorphConstrain(types)
}

// MorphWith returns e with more per-type nested loads.
//
// Deprecated: put every per-type load in the MorphTypes given to
// RelMorph. MorphWith will be removed in 1.0.
func (e *MorphEagerLoad[P]) MorphWith(types map[string][]any) *MorphEagerLoad[P] {
	c := *e
	c.types.With = make(map[string][]any, len(e.types.With)+len(types))
	for k, v := range e.types.With {
		c.types.With[k] = v
	}
	for k, v := range types {
		c.types.With[k] = append(append([]any(nil), c.types.With[k]...), v...)
	}
	return &c
}

// MorphConstrain returns e with more per-type constraints.
//
// Deprecated: put every per-type constraint in the MorphTypes given to
// RelMorph. MorphConstrain will be removed in 1.0.
func (e *MorphEagerLoad[P]) MorphConstrain(types map[string]any) *MorphEagerLoad[P] {
	c := *e
	c.types.Constrain = make(map[string]any, len(e.types.Constrain)+len(types))
	for k, v := range e.types.Constrain {
		c.types.Constrain[k] = v
	}
	for k, v := range types {
		c.types.Constrain[k] = v
	}
	return &c
}

// RelMorphWithCount returns an eager load of the MorphTo relation that
// counts relations of the models of each type: types maps aliases to
// WithCount items for that type's model (the source's morphWithCount).
//
// Deprecated: use RelMorph(r, MorphTypes{Count: types}). RelMorphWithCount
// will be removed in 1.0.
func RelMorphWithCount[P, R any](r *Relation[P, R], types map[string][]any) *MorphEagerLoad[P] {
	return (&MorphEagerLoad[P]{name: r.Name, rel: r}).MorphWithCount(types)
}

// MorphWithCount returns e with more per-type relation counts.
//
// Deprecated: put every per-type count in the MorphTypes given to
// RelMorph. MorphWithCount will be removed in 1.0.
func (e *MorphEagerLoad[P]) MorphWithCount(types map[string][]any) *MorphEagerLoad[P] {
	c := *e
	c.types.Count = make(map[string][]any, len(e.types.Count)+len(types))
	for k, v := range e.types.Count {
		c.types.Count[k] = v
	}
	for k, v := range types {
		c.types.Count[k] = append(append([]any(nil), c.types.Count[k]...), v...)
	}
	return &c
}

// With returns e with nested loads for the models of every type.
func (e *MorphEagerLoad[P]) With(nested ...any) *MorphEagerLoad[P] {
	c := *e
	c.nested = append(append([]any(nil), e.nested...), nested...)
	return &c
}

func (e *MorphEagerLoad[P]) eagerNode() *eagerNode[P] {
	return &eagerNode[P]{name: e.name, rel: e.rel, nested: e.nested, constrain: e.types}
}

// --- resolution -------------------------------------------------------------------

// morphTable is the source's default pivot table of a morph name: the
// plural of its last word ("taggable" → "taggables").
func morphTable(name string) string {
	i := strings.LastIndexByte(name, '_')
	return name[:i+1] + str.Plural(name[i+1:])
}

// resolveMorph fills the defaults of a morph relation and checks it
// against the models. MorphTo relations have no related Meta (R is
// Morph): the related model depends on each row's type.
func relResolveMorph[P, R any](r *Relation[P, R]) error {
	pm, err := MetaOf[P]()
	if err != nil {
		return err
	}
	r.pm, r.index = pm, -1
	for i, rel := range pm.Relations {
		if rr, ok := rel.(*Relation[P, R]); ok && rr == r {
			r.index = i
			break
		}
	}
	fail := func(format string, args ...any) error {
		return fmt.Errorf("strata: relation %s.%s (%s): %s", pm.Name, r.Name, r.Kind, fmt.Sprintf(format, args...))
	}
	switch {
	case r.Kind.one() && r.One == nil:
		return fail("One is not set")
	case !r.Kind.one() && r.Many == nil:
		return fail("Many is not set")
	}
	name := r.MorphName
	if name == "" {
		if r.Kind != MorphTo {
			return fail("MorphName is not set")
		}
		// The source's morphTo takes the relation (method) name.
		name = snakeName(r.Name)
		r.MorphName = name
	}
	if r.MorphType == "" {
		r.MorphType = name + "_type"
	}
	if r.MorphID == "" {
		r.MorphID = name + "_id"
	}
	var ok bool
	if r.Kind == MorphTo {
		if _, ok = any(*new(R)).(*Morph); !ok {
			return fail("the related type must be strata.Morph")
		}
		if _, ok = pm.column(r.MorphType); !ok {
			return fail("%s has no column %q", pm.Name, r.MorphType)
		}
		if r.pCol, ok = pm.column(r.MorphID); !ok {
			return fail("%s has no column %q", pm.Name, r.MorphID)
		}
		if r.OfMany != "" || r.OfManyColumn != "" {
			return fail("a morphTo relation cannot be one of many")
		}
		return nil
	}
	rm, err := MetaOf[R]()
	if err != nil {
		return err
	}
	r.rm = rm
	var pName, rName string
	switch r.Kind {
	case MorphOne, MorphMany:
		if r.LocalKey == "" {
			r.LocalKey = pm.PrimaryKey
		}
		r.ForeignKey = r.MorphID
		if _, ok = rm.column(r.MorphType); !ok {
			return fail("%s has no column %q", rm.Name, r.MorphType)
		}
		pName, rName = r.LocalKey, r.MorphID
	default: // MorphToMany, MorphedByMany
		if r.Table == "" {
			r.Table = morphTable(name)
		}
		if r.ParentKey == "" {
			r.ParentKey = pm.PrimaryKey
		}
		if r.RelatedKey == "" {
			r.RelatedKey = rm.PrimaryKey
		}
		if r.Kind == MorphToMany {
			if r.ForeignPivotKey == "" {
				r.ForeignPivotKey = r.MorphID
			}
			if r.RelatedPivotKey == "" {
				r.RelatedPivotKey = snakeName(rm.Name) + "_" + rm.PrimaryKey
			}
		} else {
			if r.ForeignPivotKey == "" {
				r.ForeignPivotKey = snakeName(pm.Name) + "_" + pm.PrimaryKey
			}
			if r.RelatedPivotKey == "" {
				r.RelatedPivotKey = r.MorphID
			}
		}
		if r.PivotAccessor == "" {
			r.PivotAccessor = "pivot"
		}
		pName, rName = r.ParentKey, r.RelatedKey
	}
	if r.pCol, ok = pm.column(pName); !ok {
		return fail("%s has no column %q", pm.Name, pName)
	}
	if r.rCol, ok = rm.column(rName); !ok {
		return fail("%s has no column %q", rm.Name, rName)
	}
	return relResolveOfMany(r)
}

// morphClass is the type value of a morph relation's rows: P's alias,
// except for MorphedByMany, whose pivot rows name the related model.
func relMorphClass[P, R any](r *Relation[P, R]) (string, error) {
	if r.Kind == MorphedByMany {
		return MorphAliasOf[R]()
	}
	return MorphAliasOf[P]()
}

// --- querying --------------------------------------------------------------------

// morphQuery returns the relation's query for one parent: R constrained
// to p's key and P's alias (MorphOne, MorphMany), or the pivot query
// (MorphToMany, MorphedByMany). A MorphTo relation has no single related
// type, so its query fails; use RelMorphQuery.
func relMorphQuery[P, R any](ctx context.Context, r *Relation[P, R], p P) *Q[R] {
	switch r.Kind {
	case MorphTo:
		return errQ[R](fmt.Errorf("strata: %s.%s is a morphTo relation: query it with strata.RelMorphQuery[T]", r.pm.Name, r.Name))
	case MorphToMany, MorphedByMany:
		return relBelongsToManyQuery(ctx, r, p)
	}
	alias, err := relMorphClass(r)
	if err != nil {
		return errQ[R](err)
	}
	conn, err := relParentConn(ctx, r)
	if err != nil {
		return errQ[R](err)
	}
	fk, typ, key := r.rm.qualify(r.MorphID), r.rm.qualify(r.MorphType), r.pm.Value(p, r.pCol)
	q := relRelatedQ(ctx, r, conn)
	if relIsOneOfMany(r) {
		// The parent constraint goes into the aggregate subquery too, as
		// the source framework's MorphOne::addOneOfManySubQueryConstraints.
		q = relApplyOneOfMany(ctx, r, conn, q, []string{r.MorphID, r.MorphType}, func(sub *Q[R]) {
			sub.Where(fk, "=", key).WhereNotNull(fk).Where(typ, "=", alias)
		})
	}
	return relInverseAfterQuery(r, q.Where(fk, "=", key).WhereNotNull(fk).Where(typ, "=", alias), p)
}

// RelMorphQuery returns the query for the model p's MorphTo relation r
// points at, as a query for T (the source framework's
// $comment->commentable()): a *ClassMorphViolationError when T has no
// alias, and an error when p points at another type.
func RelMorphQuery[T, P any](ctx context.Context, r *Relation[P, *Morph], p P) *Q[T] {
	if err := r.Resolve(); err != nil {
		return errQ[T](err)
	}
	if r.Kind != MorphTo {
		return errQ[T](fmt.Errorf("strata: RelMorphQuery needs a morphTo relation, %s.%s is %s", r.pm.Name, r.Name, r.Kind))
	}
	alias, err := MorphAliasOf[T]()
	if err != nil {
		return errQ[T](err)
	}
	typ, _ := relMorphTypeOf(r, p)
	if typ != alias {
		return errQ[T](fmt.Errorf("strata: %s.%s points at type %q, not %q", r.pm.Name, r.Name, typ, alias))
	}
	entry, _ := morphModelOf(alias)
	conn, err := relParentConn(ctx, r)
	if err != nil {
		return errQ[T](err)
	}
	q := entry.(*morphOf[T]).query(ctx, conn, mustMeta[T]())
	meta, _, ownerKey, err := entry.(*morphOf[T]).ownerColumn(r.OwnerKey)
	if err != nil {
		return errQ[T](err)
	}
	return q.Where(meta.qualify(ownerKey), "=", r.pm.Value(p, r.pCol))
}

// mustMeta returns the Meta of T, which the caller knows is registered.
func mustMeta[T any]() *Meta[T] {
	m, _ := MetaOf[T]()
	return m
}

// morphTypeOf returns the type column value of p ("" when NULL).
func relMorphTypeOf[P, R any](r *Relation[P, R], p P) (string, error) {
	i, _ := r.pm.column(r.MorphType)
	v := r.pm.Value(p, i)
	if s, ok := v.(*string); ok {
		if s == nil {
			return "", nil
		}
		v = *s
	}
	if v == nil {
		return "", nil
	}
	return asString(v)
}

// --- eager loading -----------------------------------------------------------

// morphEager eager loads a morph relation for all parents.
func relMorphEager[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, parents []P, n *eagerNode[P]) error {
	switch r.Kind {
	case MorphTo:
		return relMorphToEager(ctx, r, conn, parents, n)
	case MorphToMany, MorphedByMany:
		rq := relEagerQuery(ctx, r, conn, n)
		relInitRelation(r, parents)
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
	alias, err := relMorphClass(r)
	if err != nil {
		return err
	}
	rq := relEagerQuery(ctx, r, conn, n)
	relInitRelation(r, parents)
	keys := keysOf(r.pm, parents, r.pCol)
	if len(keys) == 0 {
		relMorphMatchOne(r, parents, nil, nil, alias)
		relMarkAll(r, parents)
		return nil
	}
	fk, typ := r.rm.qualify(r.MorphID), r.rm.qualify(r.MorphType)
	if relIsOneOfMany(r) {
		rq = relApplyOneOfMany(ctx, r, conn, rq, []string{r.MorphID, r.MorphType}, func(sub *Q[R]) {
			sub.WhereIn(fk, keys).Where(typ, "=", alias)
		})
	} else {
		rq.WhereIn(fk, keys).Where(typ, "=", alias)
	}
	if err := relConstrainEager(r, rq, n); err != nil {
		return err
	}
	results, err := rq.Get(ctx)
	if err != nil {
		return err
	}
	if r.Kind == MorphMany {
		relAssignMany(r, parents, results)
	} else {
		// The first result of a key wins, as for HasOne.
		dict := make(map[any]int, len(results))
		for i := range results {
			if k, _, ok := matchKey(r.rm.Value(results[i], r.rCol)); ok {
				if _, seen := dict[k]; !seen {
					dict[k] = i
				}
			}
		}
		relMorphMatchOne(r, parents, results, dict, alias)
	}
	relMarkAll(r, parents)
	return nil
}

// morphMatchOne assigns MorphOne results, and the default model (with its
// morph id and type set, as the source's MorphOne::newRelatedInstanceFor)
// to parents without one when the relation has WithDefault.
func relMorphMatchOne[P, R any](r *Relation[P, R], parents []P, results []R, dict map[any]int, alias string) {
	if r.Kind != MorphOne {
		return
	}
	for _, p := range parents {
		if k, _, ok := matchKey(r.pm.Value(p, r.pCol)); ok {
			if i, found := dict[k]; found {
				*r.One(p) = results[i]
				continue
			}
		}
		if r.WithDefault {
			m := r.rm.New()
			_ = r.rm.set(m, r.rCol, r.pm.Value(p, r.pCol))
			if i, ok := r.rm.column(r.MorphType); ok {
				_ = r.rm.set(m, i, alias)
			}
			*r.One(p) = m
		}
	}
}

// morphSpec returns the per-type configuration of a MorphTo eager load.
func relMorphSpec[P, R any](r *Relation[P, R], n *eagerNode[P]) (MorphTypes, error) {
	switch c := n.constrain.(type) {
	case nil:
		return MorphTypes{}, nil
	case MorphTypes:
		return c, nil
	case *MorphTypes:
		if c == nil {
			return MorphTypes{}, nil
		}
		return *c, nil
	}
	return MorphTypes{}, fmt.Errorf("strata: the constraint of the morphTo relation %s.%s is a %T: constrain each type with strata.MorphTypes or MorphConstrain", r.pm.Name, r.Name, n.constrain)
}

// setMorphField stores m in p's MorphTo field.
func relSetMorphField[P, R any](r *Relation[P, R], p P, m *Morph) {
	if v, ok := any(m).(R); ok {
		*r.One(p) = v
	}
}

// morphField returns p's MorphTo field.
func relMorphField[P, R any](r *Relation[P, R], p P) *Morph {
	m, _ := any(*r.One(p)).(*Morph)
	return m
}

// morphKey returns the normalized and bind values of p's morph id for
// the model type entry: text ids match integer keys.
func relMorphKey[P, R any](r *Relation[P, R], p P, entry morphModel) (norm, bind any, ok bool) {
	norm, bind, ok = matchKey(r.pm.Value(p, r.pCol))
	if !ok {
		return nil, nil, false
	}
	if _, isText := bind.(string); isText && entry.intKeys(r.OwnerKey) {
		n, err := asInt(bind)
		if err != nil {
			return nil, nil, false
		}
		return n, n, true
	}
	return norm, bind, true
}

// morphToEager loads the MorphTo relation of all parents: one query per
// morph type (the source framework's MorphTo::getEager), on the parents'
// connection unless the type's model names its own.
func relMorphToEager[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, parents []P, n *eagerNode[P]) error {
	spec, err := relMorphSpec(r, n)
	if err != nil {
		return err
	}
	type group struct {
		entry  morphModel
		keys   []any
		seen   map[any]bool
		models map[any]any
	}
	groups := map[string]*group{}
	var order []string
	relInitRelation(r, parents)
	for _, p := range parents {
		typ, err := relMorphTypeOf(r, p)
		if err != nil {
			return err
		}
		if typ == "" {
			continue
		}
		g := groups[typ]
		if g == nil {
			entry, ok := morphModelOf(typ)
			if !ok {
				return &UnknownMorphTypeError{Type: typ}
			}
			g = &group{entry: entry, seen: map[any]bool{}}
			groups[typ] = g
			order = append(order, typ)
		}
		norm, bind, ok := relMorphKey(r, p, g.entry)
		if !ok || g.seen[norm] {
			continue
		}
		g.seen[norm] = true
		g.keys = append(g.keys, bind)
	}
	for _, typ := range order {
		g := groups[typ]
		if len(g.keys) == 0 {
			continue
		}
		ts := morphTypeLoad{
			nested:    append(append([]any(nil), n.nested...), spec.With[typ]...),
			without:   n.without,
			columns:   n.columns,
			constrain: spec.Constrain[typ],
			counts:    spec.Count[typ],
		}
		if g.models, err = g.entry.load(ctx, conn, r.OwnerKey, g.keys, ts); err != nil {
			return err
		}
	}
	for _, p := range parents {
		typ, _ := relMorphTypeOf(r, p)
		g := groups[typ]
		if g == nil || g.models == nil {
			continue
		}
		if norm, _, ok := relMorphKey(r, p, g.entry); ok {
			if m, found := g.models[norm]; found {
				relSetMorphField(r, p, &Morph{Type: typ, Model: m})
			}
		}
	}
	relMarkAll(r, parents)
	return nil
}

// morphToLoadMissing loads the MorphTo relation where it is missing and
// passes the nested loads on to the models of those that have it,
// grouped by type.
func relMorphToLoadMissing[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection, parents []P, n *eagerNode[P]) error {
	var need, have []P
	for _, p := range parents {
		if r.isLoaded(p) {
			have = append(have, p)
		} else {
			need = append(need, p)
		}
	}
	if len(need) > 0 {
		if err := relMorphToEager(ctx, r, conn, need, n); err != nil {
			return err
		}
	}
	spec, err := relMorphSpec(r, n)
	if err != nil {
		return err
	}
	byType := map[string][]any{}
	var order []string
	for _, p := range have {
		m := relMorphField(r, p)
		if m == nil || m.Model == nil {
			continue
		}
		if _, seen := byType[m.Type]; !seen {
			order = append(order, m.Type)
		}
		byType[m.Type] = append(byType[m.Type], m.Model)
	}
	for _, typ := range order {
		nested := append(append([]any(nil), n.nested...), spec.With[typ]...)
		if len(nested) == 0 {
			continue
		}
		entry, ok := morphModelOf(typ)
		if !ok {
			return &UnknownMorphTypeError{Type: typ}
		}
		if err := entry.loadMissing(ctx, conn, byType[typ], nested, n.without); err != nil {
			return err
		}
	}
	return nil
}

// --- writes -----------------------------------------------------------------------

// setMorphForeign sets m's morph id to p's key and its morph type to P's
// alias (MorphOne and MorphMany saves, the source's setForeignAttributesForCreate).
func relSetMorphForeign[P, R any](r *Relation[P, R], p P, m R) error {
	alias, err := relMorphClass(r)
	if err != nil {
		return err
	}
	if err := r.rm.set(m, r.rCol, r.pm.Value(p, r.pCol)); err != nil {
		return err
	}
	i, _ := r.rm.column(r.MorphType)
	return r.rm.set(m, i, alias)
}

// RelAssociateMorph points p's MorphTo relation r at m (the source
// framework's $comment->commentable()->associate($post)): the type column
// gets T's alias, the id column m's owner key, and the field m. It does
// not save p.
func RelAssociateMorph[P, T any](r *Relation[P, *Morph], p P, m T) error {
	if err := relNeed(r, "RelAssociateMorph", MorphTo); err != nil {
		return err
	}
	if isNil(m) {
		return RelDissociateMorph(r, p)
	}
	alias, err := MorphAliasOf[T]()
	if err != nil {
		return err
	}
	entry, _ := morphModelOf(alias)
	key, err := entry.keyOf(m, r.OwnerKey)
	if err != nil {
		return err
	}
	if err := r.pm.set(p, r.pCol, key); err != nil {
		return err
	}
	i, _ := r.pm.column(r.MorphType)
	if err := r.pm.set(p, i, alias); err != nil {
		return err
	}
	*r.One(p) = &Morph{Type: alias, Model: m}
	relMarkLoaded(r, p)
	return nil
}

// RelDissociateMorph clears p's MorphTo relation r: both columns become
// NULL (their zero value) and the field nil, marked loaded (the source's
// dissociate). It does not save p.
func RelDissociateMorph[P any](r *Relation[P, *Morph], p P) error {
	if err := relNeed(r, "RelDissociateMorph", MorphTo); err != nil {
		return err
	}
	if err := r.pm.set(p, r.pCol, nil); err != nil {
		return err
	}
	i, _ := r.pm.column(r.MorphType)
	if err := r.pm.set(p, i, nil); err != nil {
		return err
	}
	*r.One(p) = nil
	relMarkLoaded(r, p)
	return nil
}

// touchMorphTo touches the model p's MorphTo relation points at (the
// source's MorphTo::touch, a raw update of its update timestamp), then,
// when that model is loaded, fires saved on it and touches its owners.
// Unlike BelongsTo it does not load the model to do so.
func relTouchMorphTo[P, R any](ctx context.Context, r *Relation[P, R], p P, seen map[touchKey]bool) error {
	if off, _ := ctx.Value(withoutTouchingKey{}).(touchOff); off.all {
		// Touching is off for every model: skip before resolving the type.
		return nil
	}
	typ, err := relMorphTypeOf(r, p)
	if err != nil || typ == "" {
		return err
	}
	entry, ok := morphModelOf(typ)
	if !ok {
		return &UnknownMorphTypeError{Type: typ}
	}
	_, key, ok := relMorphKey(r, p, entry)
	if !ok {
		return nil
	}
	var model any
	if m := relMorphField(r, p); m != nil && m.Type == typ && r.isLoaded(p) {
		model = m.Model
	}
	conn, err := relParentConn(ctx, r)
	if err != nil {
		return err
	}
	return entry.touch(ctx, conn, r.OwnerKey, key, model, seen)
}
