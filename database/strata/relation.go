package strata

import (
	"context"
	"database/sql/driver"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unsafe"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

// This file is the relation contract between "golara gen models" and the
// runtime. For every field tagged rel:"..." the generator emits a
// *Relation[P, R] (P the model declaring the field, R the related model)
// in the model's <Model>Rel variable and in Meta.Relations:
//
//	//golara:model
//	type User struct {
//		strata.IDModel
//		Posts   []*Post   `rel:"hasMany"`
//		Profile *Profile `rel:"hasOne"`
//		Roles   []*Role   `rel:"belongsToMany,withPivot=expires_at,timestamps"`
//	}
//
//	//golara:model
//	type Post struct {
//		strata.IDModel
//		UserID int64
//		Author *User `rel:"belongsTo,foreignKey=user_id,touch"`
//	}
//
//	var UserRel = struct {
//		Posts   *strata.Relation[*User, *Post]
//		...
//	}{Posts: &strata.Relation[*User, *Post]{Name: "posts", Kind: strata.HasMany,
//		Many: func(m *User) *[]*Post { return &m.Posts }}, ...}
//
// One relations (BelongsTo, HasOne) are R fields: nil when there is no
// related row (or a zero R with the withDefault option). Many relations
// (HasMany, BelongsToMany) are []R fields.
//
// Key names left "" are resolved by the runtime from the two Metas on
// first use, with the source framework's defaults (snake is the Go-style
// snake case of the generator's column names: PostComment is
// post_comment):
//
//	BelongsTo      ForeignKey = snake(Name) + "_" + OwnerKey; OwnerKey = R's key
//	HasOne/HasMany ForeignKey = snake(P's Name) + "_" + LocalKey; LocalKey = P's key
//	BelongsToMany  Table = the two snake model names, sorted, joined by "_"
//	               ("role_user"); ForeignPivotKey = snake(P) + "_" + P's key;
//	               RelatedPivotKey = snake(R) + "_" + R's key;
//	               ParentKey = P's key; RelatedKey = R's key

// RelKind is the kind of a relation.
type RelKind uint8

// The relation kinds. HasOne and MorphOne also cover the source's
// latestOfMany, oldestOfMany and ofMany (see Relation.OfMany).
const (
	BelongsTo RelKind = iota + 1
	HasOne
	HasMany
	BelongsToMany
	HasOneThrough
	HasManyThrough
	MorphOne
	MorphMany
	MorphTo
	MorphToMany
	MorphedByMany
)

// String returns the source framework's name of the kind ("belongsTo").
func (k RelKind) String() string {
	switch k {
	case BelongsTo:
		return "belongsTo"
	case HasOne:
		return "hasOne"
	case HasMany:
		return "hasMany"
	case BelongsToMany:
		return "belongsToMany"
	case HasOneThrough:
		return "hasOneThrough"
	case HasManyThrough:
		return "hasManyThrough"
	case MorphOne:
		return "morphOne"
	case MorphMany:
		return "morphMany"
	case MorphTo:
		return "morphTo"
	case MorphToMany:
		return "morphToMany"
	case MorphedByMany:
		return "morphedByMany"
	}
	return "unknown"
}

// one reports whether the kind loads a single model (a R field; a
// *Morph field for MorphTo).
func (k RelKind) one() bool {
	return k == BelongsTo || k == HasOne || k == HasOneThrough || k == MorphOne || k == MorphTo
}

// pivoted reports whether the kind goes through a pivot table: the
// relation_pivot.go code handles all three, adding the morph type
// constraint for the morph kinds.
func (k RelKind) pivoted() bool {
	return k == BelongsToMany || k == MorphToMany || k == MorphedByMany
}

// morph reports whether the kind is polymorphic (relation_morph.go).
func (k RelKind) morph() bool { return k >= MorphOne && k <= MorphedByMany }

// through reports whether the kind goes through an intermediate model
// (relation_through.go).
func (k RelKind) through() bool { return k == HasOneThrough || k == HasManyThrough }

// Relationship is the type-erased view of a relation of model P, as held
// in Meta.Relations. Only *Relation implements it.
type Relationship[P any] interface {
	// RelationName returns the relation name ("posts").
	RelationName() string
	// RelationKind returns the relation kind.
	RelationKind() RelKind
	relationship(P)

	// The runtime's view, implemented by *Relation[P, R] for its R.
	eagerLoad(ctx context.Context, conn *database.Connection, parents []P, n *eagerNode[P]) error
	loadMissing(ctx context.Context, conn *database.Connection, parents []P, n *eagerNode[P]) error
	isLoaded(p P) bool
	unset(p P)
	touchRelated(ctx context.Context, p P, seen map[touchKey]bool) error
	touches() bool
	relatesTo(zero any) bool
	inverseSetter(parent any, alias func() (string, error)) func(child P, parent any)

	// Existence queries and aggregates (relation_exists.go,
	// relation_aggregate.go).
	hasQuery(conn *database.Connection, p parentRef, s hasSpec) (*query.Builder, error)
	aggregateQuery(conn *database.Connection, p parentRef, column any, fn string, constrain any) (*query.Builder, error)
	relatedKeys(v any) (relatedKeySet, bool, error)
	morphParts() (typeColumn, idColumn, ownerKey string, err error)
	morphValue(p P) *Morph
	eagerConstraint(fn any) (any, error)

	// Serialization (serialize.go).
	appendJSON(e *jsonEnc, p P) error

	// Queued references (queueable.go).
	queueRelations(p P) []string
	mapValue(enc *mapEnc, p P) (any, error)
}

// Relation describes one relation from model P to model R. The generator
// fills the exported fields; the runtime resolves the empty key names
// once (see the file comment) and owns the unexported state.
type Relation[P, R any] struct {
	// Name is the relation name: the field name with a lower-case first
	// letter ("posts", "profilePhoto"), as the source's method names, and
	// the segment used in string eager-load paths ("posts.comments").
	Name string
	// Kind is the relation kind.
	Kind RelKind

	// ForeignKey is, for BelongsTo, the column on P holding R's key, and
	// for HasOne/HasMany the column on R holding P's key.
	ForeignKey string
	// LocalKey is the column on P that HasOne/HasMany match ForeignKey to.
	LocalKey string
	// OwnerKey is the column on R that BelongsTo matches ForeignKey to.
	OwnerKey string

	// Table is the BelongsToMany pivot table.
	Table string
	// ForeignPivotKey is the pivot column holding P's key; RelatedPivotKey
	// the pivot column holding R's key.
	ForeignPivotKey, RelatedPivotKey string
	// ParentKey is the column on P and RelatedKey the column on R that
	// the pivot keys refer to.
	ParentKey, RelatedKey string
	// PivotColumns are extra pivot columns loaded with the related models
	// (withPivot).
	PivotColumns []string
	// PivotTimestamps maintains created_at/updated_at on the pivot table
	// (withTimestamps).
	PivotTimestamps bool
	// PivotAccessor names the pivot in serialized output (the source's
	// as(); default "pivot").
	PivotAccessor string

	// Touch updates the related models' update timestamp whenever P is
	// saved or deleted (the source's $touches), for BelongsTo and
	// BelongsToMany.
	Touch bool
	// WithDefault makes BelongsTo and HasOne load a new zero R instead of
	// nil when there is no related row (the source's withDefault()).
	WithDefault bool

	// Through is the intermediate model of HasOneThrough and
	// HasManyThrough: ThroughOf[M]().
	Through *ThroughModel
	// FirstKey is the column on the intermediate model holding P's key
	// (default snake(P) + "_" + LocalKey); SecondKey the column on R
	// holding the intermediate model's key (default snake(M) + "_" +
	// SecondLocalKey); SecondLocalKey the intermediate model's column
	// SecondKey refers to (default its key). LocalKey is P's column.
	FirstKey, SecondKey, SecondLocalKey string

	// MorphName is the morph name ("commentable", "taggable"): the
	// prefix of the type and id columns.
	MorphName string
	// MorphType and MorphID are the type and id columns (default
	// MorphName + "_type" and MorphName + "_id"): on R for MorphOne and
	// MorphMany, on P for MorphTo, on the pivot table for MorphToMany and
	// MorphedByMany (whose MorphID is the foreign or related pivot key).
	// The type column holds morph aliases (see MorphAlias); the morph map
	// is always enforced.
	MorphType, MorphID string

	// OfMany turns a HasOne, MorphOne or HasOneThrough into the source's
	// one-of-many relation: "max" or "min" of OfManyColumn per parent.
	// The generator sets "max" for latestOfMany, "min" for oldestOfMany
	// and both fields for ofMany=column:aggregate. OfManyColumn defaults
	// to R's key; several columns separated by "|" aggregate in turn,
	// then R's key breaks ties.
	OfMany, OfManyColumn string

	// Chaperone links the models of a HasOne, HasMany, MorphOne or
	// MorphMany relation back to their parent through their inverse
	// BelongsTo or MorphTo relation whenever the relation is loaded,
	// queried for one parent or written through (the source's
	// chaperone() / inverse()). Inverse names that relation on R; when it
	// is "" the runtime guesses it as the source does (from the foreign
	// key, the parent's name, "owner", or "parent" for a self relation).
	// Setting Inverse implies Chaperone.
	Chaperone bool
	Inverse   string

	// Attributes are the relation's pending attributes (the source's
	// withAttributes): set on models made or created through the
	// relation, and, unless PendingAttributes is true, also where
	// conditions on its queries.
	Attributes        map[string]any
	PendingAttributes bool

	// PivotValues are pivot columns with a fixed value for a pivot
	// relation (the source's withPivotValue): where conditions on its
	// queries and pivot statements, and written on attach.
	PivotValues map[string]any

	// One returns the field of a one relation (BelongsTo, HasOne,
	// HasOneThrough, MorphOne; for MorphTo R is Morph).
	One func(p P) *R
	// Many returns the field of a many relation (HasMany, BelongsToMany,
	// HasManyThrough, MorphMany, MorphToMany, MorphedByMany).
	Many func(p P) *[]R

	// index is the relation's position in Meta[P].Relations, found when
	// the relation is resolved (-1 when it is not listed there); it
	// selects the bit in State.loaded.
	index int

	once sync.Once
	err  error
	pm   *Meta[P]
	rm   *Meta[R]
	// pCol is the column of P the relation matches on (BelongsTo: the
	// foreign key; HasOne/HasMany: the local key; BelongsToMany: the
	// parent key) and rCol the column of R (BelongsTo: the owner key;
	// HasOne/HasMany: the foreign key; BelongsToMany: the related key).
	pCol, rCol int
	// tm is the intermediate model of a through relation, and tscan R's
	// Meta plus the through key column (see relation_through.go).
	tm    *throughMeta
	tscan *Meta[R]
}

// RelationName returns the relation name.
func (r *Relation[P, R]) RelationName() string { return r.Name }

// RelationKind returns the relation kind.
func (r *Relation[P, R]) RelationKind() RelKind { return r.Kind }

func (r *Relation[P, R]) relationship(P) {}

func (r *Relation[P, R]) touches() bool { return r.Touch }

// relatesTo reports whether r's related model type is zero's dynamic
// type (pass a zero model, such as any(*new(Post))).
func (r *Relation[P, R]) relatesTo(zero any) bool {
	_, ok := zero.(R)
	return ok
}

// Resolve fills the empty key names with their defaults and checks the
// relation against the two models; the runtime calls it before using the
// relation, and it is safe to call concurrently. The exported fields
// must not be changed afterwards.
func (r *Relation[P, R]) Resolve() error {
	r.once.Do(func() { r.err = relResolve(r) })
	return r.err
}

func relResolve[P, R any](r *Relation[P, R]) error {
	switch {
	case r.Kind.morph():
		return relResolveMorph(r)
	case r.Kind.through():
		return relResolveThrough(r)
	}
	pm, err := MetaOf[P]()
	if err != nil {
		return err
	}
	rm, err := MetaOf[R]()
	if err != nil {
		return err
	}
	r.pm, r.rm, r.index = pm, rm, -1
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
	var pName, rName string
	switch r.Kind {
	case BelongsTo:
		if r.OwnerKey == "" {
			r.OwnerKey = rm.PrimaryKey
		}
		if r.ForeignKey == "" {
			r.ForeignKey = snakeName(r.Name) + "_" + r.OwnerKey
		}
		pName, rName = r.ForeignKey, r.OwnerKey
	case HasOne, HasMany:
		if r.LocalKey == "" {
			r.LocalKey = pm.PrimaryKey
		}
		if r.ForeignKey == "" {
			r.ForeignKey = snakeName(pm.Name) + "_" + r.LocalKey
		}
		pName, rName = r.LocalKey, r.ForeignKey
	case BelongsToMany:
		if r.ParentKey == "" {
			r.ParentKey = pm.PrimaryKey
		}
		if r.RelatedKey == "" {
			r.RelatedKey = rm.PrimaryKey
		}
		if r.ForeignPivotKey == "" {
			r.ForeignPivotKey = snakeName(pm.Name) + "_" + pm.PrimaryKey
		}
		if r.RelatedPivotKey == "" {
			r.RelatedPivotKey = snakeName(rm.Name) + "_" + rm.PrimaryKey
		}
		if r.Table == "" {
			segs := []string{snakeName(rm.Name), snakeName(pm.Name)}
			slices.Sort(segs)
			r.Table = strings.ToLower(strings.Join(segs, "_"))
		}
		if r.PivotAccessor == "" {
			r.PivotAccessor = "pivot"
		}
		pName, rName = r.ParentKey, r.RelatedKey
	default:
		return fail("unknown kind %d", r.Kind)
	}
	var ok bool
	if r.pCol, ok = pm.column(pName); !ok {
		return fail("%s has no column %q", pm.Name, pName)
	}
	if r.rCol, ok = rm.column(rName); !ok {
		return fail("%s has no column %q", rm.Name, rName)
	}
	return relResolveOfMany(r)
}

// snakeName is the Go-style snake case of the generator's column names:
// initialisms stay together (UserID is user_id, profilePhoto is
// profile_photo).
func snakeName(s string) string {
	var b strings.Builder
	rs := []rune(s)
	for i, c := range rs {
		if unicode.IsUpper(c) && i > 0 {
			prev := rs[i-1]
			nextLower := i+1 < len(rs) && unicode.IsLower(rs[i+1])
			if unicode.IsLower(prev) || unicode.IsDigit(prev) || (unicode.IsUpper(prev) && nextLower) {
				b.WriteByte('_')
			}
		}
		b.WriteRune(unicode.ToLower(c))
	}
	return b.String()
}

// need returns an error unless the relation is of one of the kinds.
func relNeed[P, R any](r *Relation[P, R], op string, kinds ...RelKind) error {
	if err := r.Resolve(); err != nil {
		return err
	}
	if !slices.Contains(kinds, r.Kind) {
		return fmt.Errorf("strata: %s is not supported by the %s relation %s.%s", op, r.Kind, r.pm.Name, r.Name)
	}
	return nil
}

// errQ returns a query that fails with err.
func errQ[T any](err error) *Q[T] {
	return &Q[T]{err: err, b: query.NewBuilder(nil, nil, nil)}
}

// parentConn returns the connection of the parent model in ctx.
func relParentConn[P, R any](ctx context.Context, r *Relation[P, R]) (*database.Connection, error) {
	return r.pm.conn(ctx)
}

// relatedQ starts a query for R: on R's own connection when it names one,
// else on the parent's connection conn (the source framework gives a
// related model without a connection its parent's connection).
func relRelatedQ[P, R any](ctx context.Context, r *Relation[P, R], conn *database.Connection) *Q[R] {
	var q *Q[R]
	if r.rm.Connection != "" {
		q = Query[R](ctx)
	} else {
		q = newQ(r.rm, conn)
	}
	return relAttributeConditions(r, q, r.rm.Table)
}

// relatedConn returns the connection writes of R use, as relatedQ.
func relRelatedConn[P, R any](ctx context.Context, r *Relation[P, R]) (*database.Connection, error) {
	if r.rm.Connection != "" {
		return r.rm.conn(ctx)
	}
	return relParentConn(ctx, r)
}

// Query returns the query for the models related to p (the source
// framework's $user->posts()): constrained to p, with R's global scopes.
// Add constraints and run it like any query:
//
//	posts, err := UserRel.Posts.Query(ctx, &user).Where("published", true).Get(ctx)
func (r *Relation[P, R]) Query(ctx context.Context, p P) *Q[R] {
	if err := r.Resolve(); err != nil {
		return errQ[R](err)
	}
	switch {
	case r.Kind.morph():
		return relMorphQuery(ctx, r, p)
	case r.Kind.through():
		return relThroughQuery(ctx, r, p)
	case r.Kind.pivoted():
		return relBelongsToManyQuery(ctx, r, p)
	}
	conn, err := relParentConn(ctx, r)
	if err != nil {
		return errQ[R](err)
	}
	q := relRelatedQ(ctx, r, conn)
	if r.Kind == BelongsTo {
		return q.Where(r.rm.qualify(r.OwnerKey), "=", r.pm.Value(p, r.pCol))
	}
	fk := r.rm.qualify(r.ForeignKey)
	key := r.pm.Value(p, r.pCol)
	if relIsOneOfMany(r) {
		q = relApplyOneOfMany(ctx, r, conn, q, []string{r.ForeignKey}, func(sub *Q[R]) {
			sub.Where(fk, "=", key).WhereNotNull(fk)
		})
	}
	return relInverseAfterQuery(r, q.Where(fk, "=", key).WhereNotNull(fk), p)
}

// Get runs the relation's query for p and returns the related models.
// A BelongsTo relation whose foreign key on p is NULL has none and runs
// no query, as the source framework's getResults.
func (r *Relation[P, R]) Get(ctx context.Context, p P) ([]R, error) {
	if relNullForeignKey(r, p) {
		return []R{}, nil
	}
	return r.Query(ctx, p).Get(ctx)
}

// First runs the relation's query for p and returns the first related
// model; ok is false when there is none. A BelongsTo relation whose
// foreign key on p is NULL has none and runs no query.
func (r *Relation[P, R]) First(ctx context.Context, p P) (R, bool, error) {
	if relNullForeignKey(r, p) {
		return *new(R), false, nil
	}
	return r.Query(ctx, p).First(ctx)
}

// nullForeignKey reports whether r is a BelongsTo relation and p's
// foreign key is NULL (or the zero key the NULL-tolerant scanning
// stores for it), so no related model can match: the source framework's
// BelongsTo::getResults returns without a query then.
func relNullForeignKey[P, R any](r *Relation[P, R], p P) bool {
	if r.Resolve() != nil || r.Kind != BelongsTo {
		return false
	}
	_, _, ok := matchKey(r.pm.Value(p, r.pCol))
	return !ok
}

// --- loaded state ------------------------------------------------------------

// RelLoaded reports whether the relation was loaded into p (the source
// framework's relationLoaded).
func RelLoaded[P, R any](r *Relation[P, R], p P) bool { return r.isLoaded(p) }

func (r *Relation[P, R]) isLoaded(p P) bool {
	return r.Resolve() == nil && r.index >= 0 && r.pm.Model(p).st().relationLoaded(r.index)
}

// RelSet stores related models in p's field and marks the relation loaded
// (the source framework's setRelation): for a one relation the first
// model, or nil without models.
func RelSet[P, R any](r *Relation[P, R], p P, related ...R) error {
	if err := r.Resolve(); err != nil {
		return err
	}
	if r.Kind.one() {
		var v R
		if len(related) > 0 {
			v = related[0]
		}
		*r.One(p) = v
	} else {
		if related == nil {
			related = []R{}
		}
		*r.Many(p) = related
	}
	relMarkLoaded(r, p)
	return nil
}

// RelUnset clears p's field and marks the relation as not loaded (the
// source framework's unsetRelation).
func RelUnset[P, R any](r *Relation[P, R], p P) { r.unset(p) }

func (r *Relation[P, R]) unset(p P) {
	if r.Resolve() != nil {
		return
	}
	if r.Kind.one() {
		*r.One(p) = *new(R)
	} else {
		*r.Many(p) = nil
	}
	if r.index >= 0 {
		r.pm.Model(p).st().setRelationLoaded(r.index, false)
	}
}

func relMarkLoaded[P, R any](r *Relation[P, R], p P) {
	if r.index >= 0 {
		r.pm.Model(p).st().setRelationLoaded(r.index, true)
	}
}

// relationLoaded reports whether bit i is set.
func (s *modelState) relationLoaded(i int) bool {
	if i < 64 {
		return s.loaded&(1<<uint(i)) != 0
	}
	return s.extra != nil && s.extra.loadedMore[i]
}

// setRelationLoaded sets or clears bit i.
func (s *modelState) setRelationLoaded(i int, on bool) {
	switch {
	case i < 64 && on:
		s.loaded |= 1 << uint(i)
	case i < 64:
		s.loaded &^= 1 << uint(i)
	case on:
		x := s.more()
		if x.loadedMore == nil {
			x.loadedMore = map[int]bool{}
		}
		x.loadedMore[i] = true
	case s.extra != nil:
		delete(s.extra.loadedMore, i)
	}
}

// relationByName returns the relation of meta named name.
func (meta *Meta[T]) relationByName(name string) (Relationship[T], bool) {
	for _, rel := range meta.Relations {
		if rel.RelationName() == name {
			return rel, true
		}
	}
	return nil, false
}

// RelationLoaded reports whether the relation name was loaded into m.
func RelationLoaded[T any](m T, name string) bool {
	meta, err := MetaOf[T]()
	if err != nil {
		return false
	}
	rel, ok := meta.relationByName(name)
	return ok && rel.isLoaded(m)
}

// UnsetRelation clears the named relations of m, or all of them without
// names (the source framework's unsetRelation and unsetRelations). A
// relation that does not resolve is left alone.
func UnsetRelation[T any](m T, names ...string) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	for _, rel := range meta.Relations {
		if len(names) == 0 || slices.Contains(names, rel.RelationName()) {
			rel.unset(m)
		}
	}
	return nil
}

// --- keys ----------------------------------------------------------------------

// matchKey returns the dictionary key and the binding of a key value: a
// nil, NULL or zero key (the NULL-tolerant scanning stores 0 or "" for
// NULL) has none.
func matchKey(v any) (norm, bind any, ok bool) {
	switch x := v.(type) {
	case nil:
		return nil, nil, false
	case *int64:
		if x == nil {
			return nil, nil, false
		}
		v = *x
	case *int:
		if x == nil {
			return nil, nil, false
		}
		v = *x
	case *int32:
		if x == nil {
			return nil, nil, false
		}
		v = *x
	case *uint64:
		if x == nil {
			return nil, nil, false
		}
		v = *x
	case *string:
		if x == nil {
			return nil, nil, false
		}
		v = *x
	case driver.Valuer:
		dv, err := valuerValue(x)
		if err != nil {
			return nil, nil, false
		}
		v = dv
	}
	if isZeroKey(v) {
		return nil, nil, false
	}
	return normalizeKey(v), v, true
}

// valuerValue calls Value: a nil pointer is NULL, and so is a panic in
// Value.
//
// The nil check must come first. Calling Value on a nil pointer faults
// in hardware, and on Windows the OS handles the fault on the
// goroutine's own stack: a large exception record can overrun a small
// goroutine stack and abort the process ("exception dispatched below
// goroutine stack bottom"), which recover cannot catch.
func valuerValue(v driver.Valuer) (out driver.Value, err error) {
	if nilData(v) {
		return nil, nil
	}
	defer func() {
		if recover() != nil {
			out, err = nil, nil
		}
	}()
	return v.Value()
}

// keysOf returns the distinct non-NULL values of column col of the
// models, sorted, as the source framework's getKeys.
func keysOf[T any](meta *Meta[T], models []T, col int) []any {
	type kv struct{ norm, bind any }
	seen := make(map[any]struct{}, len(models))
	keys := make([]kv, 0, len(models))
	for _, m := range models {
		norm, bind, ok := matchKey(meta.Value(m, col))
		if !ok {
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		keys = append(keys, kv{norm, bind})
	}
	slices.SortStableFunc(keys, func(a, b kv) int { return compareKeys(a.norm, b.norm) })
	out := make([]any, len(keys))
	for i, k := range keys {
		out[i] = k.bind
	}
	return out
}

// compareKeys orders integer keys numerically and string keys
// lexically; other keys keep their order.
func compareKeys(a, b any) int {
	switch x := a.(type) {
	case int64:
		if y, ok := b.(int64); ok {
			switch {
			case x < y:
				return -1
			case x > y:
				return 1
			}
		}
	case string:
		if y, ok := b.(string); ok {
			return strings.Compare(x, y)
		}
	}
	return 0
}

// nilData reports whether the dynamic value of the non-nil interface v is
// a nil pointer (or another nil pointer-shaped value: a map, channel or
// func), from the interface's data word.
func nilData(v driver.Valuer) bool {
	return (*[2]unsafe.Pointer)(unsafe.Pointer(&v))[1] == nil
}
