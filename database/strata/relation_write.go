package strata

import (
	"context"
	"maps"

	"github.com/samehelhawary/golara-framework/database"
)

// setForeign sets the foreign key of the HasOne/HasMany model m to p's
// local key (the source framework's setForeignAttributesForCreate).
func relSetForeign[P, R any](r *Relation[P, R], p P, m R) error {
	var err error
	if r.Kind == MorphOne || r.Kind == MorphMany {
		err = relSetMorphForeign(r, p, m)
	} else {
		err = r.rm.set(m, r.rCol, r.pm.Value(p, r.pCol))
	}
	if err != nil {
		return err
	}
	return relInverseModel(r, m, p)
}

// saveRelated saves m on the relation's connection.
func relSaveRelated[P, R any](ctx context.Context, r *Relation[P, R], m R) error {
	conn, err := relRelatedConn(ctx, r)
	if err != nil {
		return err
	}
	return r.rm.save(ctx, conn, m)
}

// Save sets m's foreign key to p and saves m (the source framework's
// $user->posts()->save($post)). For BelongsToMany it saves m and attaches
// it to p.
func (r *Relation[P, R]) Save(ctx context.Context, p P, m R) error {
	if err := relNeed(r, "Save", HasOne, HasMany, BelongsToMany, MorphOne, MorphMany, MorphToMany, MorphedByMany); err != nil {
		return err
	}
	return relSave(ctx, r, p, m, nil)
}

// save is Save with the attributes the model was made from (nil for a
// model built elsewhere), which the pending attributes do not override.
func relSave[P, R any](ctx context.Context, r *Relation[P, R], p P, m R, provided map[string]any) error {
	if err := relApplyPending(r, m, provided); err != nil {
		return err
	}
	if r.Kind.pivoted() {
		return relBelongsToManySave(ctx, r, p, m, nil)
	}
	if err := relSetForeign(r, p, m); err != nil {
		return err
	}
	return relSaveRelated(ctx, r, m)
}

// RelSaveMany saves every model of ms through Save, in order.
func RelSaveMany[P, R any](ctx context.Context, r *Relation[P, R], p P, ms []R) error {
	for i := range ms {
		if err := r.Save(ctx, p, ms[i]); err != nil {
			return err
		}
	}
	return nil
}

// RelMake returns a new, unsaved related model filled with attrs (obeying
// the mass-assignment rules) with its foreign key set to p (the source
// framework's make).
func RelMake[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs map[string]any) (R, error) {
	var m R
	if err := relNeed(r, "Make", HasOne, HasMany, MorphOne, MorphMany); err != nil {
		return m, err
	}
	m = r.rm.New()
	if err := r.rm.fillGuarded(ctx, m, attrs); err != nil {
		return m, err
	}
	if err := relApplyPending(r, m, nonNil(attrs)); err != nil {
		return m, err
	}
	return m, relSetForeign(r, p, m)
}

// nonNil returns m, or an empty map when it is nil.
func nonNil(m map[string]any) map[string]any {
	if m == nil {
		return map[string]any{}
	}
	return m
}

// Create makes a related model from attrs, obeying the mass-assignment
// rules, and saves it through Save (the source framework's create).
func (r *Relation[P, R]) Create(ctx context.Context, p P, attrs map[string]any) (R, error) {
	var m R
	if err := relNeed(r, "Create", HasOne, HasMany, BelongsToMany, MorphOne, MorphMany, MorphToMany, MorphedByMany); err != nil {
		return m, err
	}
	m = r.rm.New()
	if err := r.rm.fillGuarded(ctx, m, attrs); err != nil {
		return m, err
	}
	return m, relSave(ctx, r, p, m, nonNil(attrs))
}

// RelForceCreate is Create without the mass-assignment rules.
func RelForceCreate[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs map[string]any) (R, error) {
	var m R
	if err := relNeed(r, "ForceCreate", HasOne, HasMany, BelongsToMany, MorphOne, MorphMany, MorphToMany, MorphedByMany); err != nil {
		return m, err
	}
	m = r.rm.New()
	if err := r.rm.fill(m, attrs); err != nil {
		return m, err
	}
	return m, relSave(ctx, r, p, m, nonNil(attrs))
}

// RelCreateMany creates a related model from each attribute map.
func RelCreateMany[P, R any](ctx context.Context, r *Relation[P, R], p P, records []map[string]any) ([]R, error) {
	out := make([]R, 0, len(records))
	for _, attrs := range records {
		m, err := r.Create(ctx, p, attrs)
		if err != nil {
			return out, err
		}
		out = append(out, m)
	}
	return out, nil
}

// merged returns attrs and values in one map.
func merged(attrs, values map[string]any) map[string]any {
	out := maps.Clone(attrs)
	if out == nil {
		out = map[string]any{}
	}
	maps.Copy(out, values)
	return out
}

// RelFirstOrNew returns the first related model of p matching attrs, or a
// new one made from attrs and values (the source framework's
// HasOneOrMany::firstOrNew).
func RelFirstOrNew[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, values map[string]any) (R, error) {
	if err := relNeed(r, "FirstOrNew", HasOne, HasMany, MorphOne, MorphMany, BelongsToMany, MorphToMany, MorphedByMany); err != nil {
		var zero R
		return zero, err
	}
	if r.Kind.pivoted() {
		return relPivotFirstOrNew(ctx, r, attrs, values)
	}
	m, ok, err := r.Query(ctx, p).Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	return RelMake(ctx, r, p, merged(attrs, values))
}

// RelFirstOrCreate returns the first related model of p matching attrs, or
// creates one from attrs and values through CreateOrFirst. For a pivot
// relation an existing R matching attrs is attached first, with the
// optional joining pivot attributes.
func RelFirstOrCreate[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, values map[string]any, joining ...map[string]any) (R, error) {
	if err := relNeed(r, "FirstOrCreate", HasOne, HasMany, MorphOne, MorphMany, BelongsToMany, MorphToMany, MorphedByMany); err != nil {
		var zero R
		return zero, err
	}
	if r.Kind.pivoted() {
		return relPivotFirstOrCreate(ctx, r, p, attrs, values, mergeAttrs(joining))
	}
	m, ok, err := r.Query(ctx, p).Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	return RelCreateOrFirst(ctx, r, p, attrs, values)
}

// RelCreateOrFirst tries to create a related model of p from attrs and
// values; when a unique constraint rejects it, it returns the related
// model matching attrs, read from the write connection. Inside a
// transaction the insert runs in a savepoint. For a pivot relation a
// rejected R is looked up among all R and attached, with the optional
// joining pivot attributes.
func RelCreateOrFirst[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, values map[string]any, joining ...map[string]any) (R, error) {
	var m R
	if err := relNeed(r, "CreateOrFirst", HasOne, HasMany, MorphOne, MorphMany, BelongsToMany, MorphToMany, MorphedByMany); err != nil {
		return m, err
	}
	if r.Kind.pivoted() {
		return relPivotCreateOrFirst(ctx, r, p, attrs, values, mergeAttrs(joining))
	}
	conn, err := relRelatedConn(ctx, r)
	if err != nil {
		return m, err
	}
	create := func(ctx context.Context) error {
		var err error
		m, err = r.Create(ctx, p, merged(attrs, values))
		return err
	}
	if conn.TransactionLevel(ctx) > 0 {
		err = conn.Transaction(ctx, create)
	} else {
		err = create(ctx)
	}
	if err == nil || !database.IsUniqueConstraintViolation(err) {
		return m, err
	}
	found, ok, ferr := r.Query(ctx, p).UseWriteConnection().Where(attrs).First(ctx)
	if ferr != nil {
		return found, ferr
	}
	if !ok {
		return found, err
	}
	return found, nil
}

// RelUpdateOrCreate updates the first related model of p matching attrs
// with values, or creates one from attrs and values.
func RelUpdateOrCreate[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, values map[string]any, joining ...map[string]any) (R, error) {
	m, err := RelFirstOrCreate(ctx, r, p, attrs, values, joining...)
	if err != nil || r.rm.Model(m).st().wasRecentlyCreated {
		return m, err
	}
	if err := r.rm.fillGuarded(ctx, m, values); err != nil {
		return m, err
	}
	return m, relSaveRelated(ctx, r, m)
}

// --- BelongsTo ---------------------------------------------------------------------

// Associate sets p's foreign key to owner's key and stores owner as the
// loaded relation (the source framework's associate). It does not save p.
func (r *Relation[P, R]) Associate(p P, owner R) error {
	if err := relNeed(r, "Associate", BelongsTo); err != nil {
		return err
	}
	if isNil(owner) {
		return r.Dissociate(p)
	}
	if err := r.pm.set(p, r.pCol, r.rm.Value(owner, r.rCol)); err != nil {
		return err
	}
	*r.One(p) = owner
	relMarkLoaded(r, p)
	return nil
}

// RelAssociateKey sets p's foreign key to key and unsets the loaded
// relation (associate with a key instead of a model).
func RelAssociateKey[P, R any](r *Relation[P, R], p P, key any) error {
	if err := relNeed(r, "AssociateKey", BelongsTo); err != nil {
		return err
	}
	if err := r.pm.set(p, r.pCol, key); err != nil {
		return err
	}
	r.unset(p)
	return nil
}

// Dissociate clears p's foreign key (its zero value, or NULL for a
// nullable field) and sets the relation to nil (the source framework's
// dissociate). It does not save p.
func (r *Relation[P, R]) Dissociate(p P) error {
	if err := relNeed(r, "Dissociate", BelongsTo); err != nil {
		return err
	}
	if err := r.pm.set(p, r.pCol, nil); err != nil {
		return err
	}
	*r.One(p) = *new(R)
	relMarkLoaded(r, p)
	return nil
}

// RelIs reports whether m is the model related to p through this one
// relation, comparing keys without a query (the source framework's
// $post->author()->is($user)).
func RelIs[P, R any](r *Relation[P, R], p P, m R) bool {
	if isNil(m) || r.Resolve() != nil || !r.Kind.one() {
		return false
	}
	if r.Kind == MorphTo {
		return relIsMorph(r, p, any(m).(*Morph))
	}
	a, _, ok := matchKey(r.pm.Value(p, r.pCol))
	if !ok {
		return false
	}
	if r.Kind.through() {
		// R holds no key of the far parent: only a row loaded through
		// this relation carries it (as its through key). Otherwise use
		// RelIsCurrent, which asks the database.
		v := r.rm.Model(m).st().throughKeyValue()
		if s, isStr := v.(string); isStr {
			if _, isStrKey := a.(string); !isStrKey {
				if n, err := asInt(s); err == nil {
					v = n
				}
			}
		}
		b, _, ok := matchKey(v)
		return ok && equivalent(a, b)
	}
	b, _, ok := matchKey(r.rm.Value(m, r.rCol))
	return ok && equivalent(a, b)
}

// RelIsNot is the opposite of RelIs.
func RelIsNot[P, R any](r *Relation[P, R], p P, m R) bool { return !RelIs(r, p, m) }
