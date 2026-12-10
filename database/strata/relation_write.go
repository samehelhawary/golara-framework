package strata

import (
	"context"
	"maps"

	"github.com/samehelhawary/golara-framework/database"
)

// setForeign sets the foreign key of the HasOne/HasMany model m to p's
// local key (the source framework's setForeignAttributesForCreate).
func (r *Relation[P, R]) setForeign(p *P, m *R) error {
	var err error
	if r.Kind == MorphOne || r.Kind == MorphMany {
		err = r.setMorphForeign(p, m)
	} else {
		err = r.rm.set(m, r.rCol, r.pm.Value(p, r.pCol))
	}
	if err != nil {
		return err
	}
	return r.inverseModel(m, p)
}

// saveRelated saves m on the relation's connection.
func (r *Relation[P, R]) saveRelated(ctx context.Context, m *R) error {
	conn, err := r.relatedConn(ctx)
	if err != nil {
		return err
	}
	return r.rm.save(ctx, conn, m)
}

// Save sets m's foreign key to p and saves m (the source framework's
// $user->posts()->save($post)). For BelongsToMany it saves m and attaches
// it to p.
func (r *Relation[P, R]) Save(ctx context.Context, p *P, m *R) error {
	if err := r.need("Save", HasOne, HasMany, BelongsToMany, MorphOne, MorphMany, MorphToMany, MorphedByMany); err != nil {
		return err
	}
	return r.save(ctx, p, m, nil)
}

// save is Save with the attributes the model was made from (nil for a
// model built elsewhere), which the pending attributes do not override.
func (r *Relation[P, R]) save(ctx context.Context, p *P, m *R, provided map[string]any) error {
	if err := r.applyPending(m, provided); err != nil {
		return err
	}
	if r.Kind.pivoted() {
		return r.belongsToManySave(ctx, p, m, nil)
	}
	if err := r.setForeign(p, m); err != nil {
		return err
	}
	return r.saveRelated(ctx, m)
}

// SaveMany saves every model of ms through Save, in order.
func (r *Relation[P, R]) SaveMany(ctx context.Context, p *P, ms []R) error {
	for i := range ms {
		if err := r.Save(ctx, p, &ms[i]); err != nil {
			return err
		}
	}
	return nil
}

// Make returns a new, unsaved related model filled with attrs (obeying
// the mass-assignment rules) with its foreign key set to p (the source
// framework's make).
func (r *Relation[P, R]) Make(ctx context.Context, p *P, attrs map[string]any) (R, error) {
	var m R
	if err := r.need("Make", HasOne, HasMany, MorphOne, MorphMany); err != nil {
		return m, err
	}
	if err := r.rm.fillGuarded(ctx, &m, attrs); err != nil {
		return m, err
	}
	if err := r.applyPending(&m, nonNil(attrs)); err != nil {
		return m, err
	}
	return m, r.setForeign(p, &m)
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
func (r *Relation[P, R]) Create(ctx context.Context, p *P, attrs map[string]any) (R, error) {
	var m R
	if err := r.need("Create", HasOne, HasMany, BelongsToMany, MorphOne, MorphMany, MorphToMany, MorphedByMany); err != nil {
		return m, err
	}
	if err := r.rm.fillGuarded(ctx, &m, attrs); err != nil {
		return m, err
	}
	return m, r.save(ctx, p, &m, nonNil(attrs))
}

// ForceCreate is Create without the mass-assignment rules.
func (r *Relation[P, R]) ForceCreate(ctx context.Context, p *P, attrs map[string]any) (R, error) {
	var m R
	if err := r.need("ForceCreate", HasOne, HasMany, BelongsToMany, MorphOne, MorphMany, MorphToMany, MorphedByMany); err != nil {
		return m, err
	}
	if err := r.rm.fill(&m, attrs); err != nil {
		return m, err
	}
	return m, r.save(ctx, p, &m, nonNil(attrs))
}

// CreateMany creates a related model from each attribute map.
func (r *Relation[P, R]) CreateMany(ctx context.Context, p *P, records []map[string]any) ([]R, error) {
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

// FirstOrNew returns the first related model of p matching attrs, or a
// new one made from attrs and values (the source framework's
// HasOneOrMany::firstOrNew).
func (r *Relation[P, R]) FirstOrNew(ctx context.Context, p *P, attrs, values map[string]any) (R, error) {
	if err := r.need("FirstOrNew", HasOne, HasMany, MorphOne, MorphMany, BelongsToMany, MorphToMany, MorphedByMany); err != nil {
		var zero R
		return zero, err
	}
	if r.Kind.pivoted() {
		return r.pivotFirstOrNew(ctx, attrs, values)
	}
	m, ok, err := r.Query(ctx, p).Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	return r.Make(ctx, p, merged(attrs, values))
}

// FirstOrCreate returns the first related model of p matching attrs, or
// creates one from attrs and values through CreateOrFirst. For a pivot
// relation an existing R matching attrs is attached first, with the
// optional joining pivot attributes.
func (r *Relation[P, R]) FirstOrCreate(ctx context.Context, p *P, attrs, values map[string]any, joining ...map[string]any) (R, error) {
	if err := r.need("FirstOrCreate", HasOne, HasMany, MorphOne, MorphMany, BelongsToMany, MorphToMany, MorphedByMany); err != nil {
		var zero R
		return zero, err
	}
	if r.Kind.pivoted() {
		return r.pivotFirstOrCreate(ctx, p, attrs, values, mergeAttrs(joining))
	}
	m, ok, err := r.Query(ctx, p).Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	return r.CreateOrFirst(ctx, p, attrs, values)
}

// CreateOrFirst tries to create a related model of p from attrs and
// values; when a unique constraint rejects it, it returns the related
// model matching attrs, read from the write connection. Inside a
// transaction the insert runs in a savepoint. For a pivot relation a
// rejected R is looked up among all R and attached, with the optional
// joining pivot attributes.
func (r *Relation[P, R]) CreateOrFirst(ctx context.Context, p *P, attrs, values map[string]any, joining ...map[string]any) (R, error) {
	var m R
	if err := r.need("CreateOrFirst", HasOne, HasMany, MorphOne, MorphMany, BelongsToMany, MorphToMany, MorphedByMany); err != nil {
		return m, err
	}
	if r.Kind.pivoted() {
		return r.pivotCreateOrFirst(ctx, p, attrs, values, mergeAttrs(joining))
	}
	conn, err := r.relatedConn(ctx)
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
	found, ok, ferr := r.Query(ctx, p).UseWritePDO().Where(attrs).First(ctx)
	if ferr != nil {
		return found, ferr
	}
	if !ok {
		return found, err
	}
	return found, nil
}

// UpdateOrCreate updates the first related model of p matching attrs
// with values, or creates one from attrs and values.
func (r *Relation[P, R]) UpdateOrCreate(ctx context.Context, p *P, attrs, values map[string]any, joining ...map[string]any) (R, error) {
	m, err := r.FirstOrCreate(ctx, p, attrs, values, joining...)
	if err != nil || r.rm.State(&m).WasRecentlyCreated {
		return m, err
	}
	if err := r.rm.fillGuarded(ctx, &m, values); err != nil {
		return m, err
	}
	return m, r.saveRelated(ctx, &m)
}

// --- BelongsTo ---------------------------------------------------------------------

// Associate sets p's foreign key to owner's key and stores owner as the
// loaded relation (the source framework's associate). It does not save p.
func (r *Relation[P, R]) Associate(p *P, owner *R) error {
	if err := r.need("Associate", BelongsTo); err != nil {
		return err
	}
	if owner == nil {
		return r.Dissociate(p)
	}
	if err := r.pm.set(p, r.pCol, r.rm.Value(owner, r.rCol)); err != nil {
		return err
	}
	*r.One(p) = owner
	r.markLoaded(p)
	return nil
}

// AssociateKey sets p's foreign key to key and unsets the loaded
// relation (associate with a key instead of a model).
func (r *Relation[P, R]) AssociateKey(p *P, key any) error {
	if err := r.need("AssociateKey", BelongsTo); err != nil {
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
func (r *Relation[P, R]) Dissociate(p *P) error {
	if err := r.need("Dissociate", BelongsTo); err != nil {
		return err
	}
	if err := r.pm.set(p, r.pCol, nil); err != nil {
		return err
	}
	*r.One(p) = nil
	r.markLoaded(p)
	return nil
}

// Is reports whether m is the model related to p through this one
// relation, comparing keys without a query (the source framework's
// $post->author()->is($user)).
func (r *Relation[P, R]) Is(p *P, m *R) bool {
	if m == nil || r.Resolve() != nil || !r.Kind.one() {
		return false
	}
	if r.Kind == MorphTo {
		return r.isMorph(p, any(m).(*Morph))
	}
	a, _, ok := matchKey(r.pm.Value(p, r.pCol))
	if !ok {
		return false
	}
	if r.Kind.through() {
		// R holds no key of the far parent: only a row loaded through
		// this relation carries it (as its through key). Otherwise use
		// IsCurrent, which asks the database.
		v := r.rm.State(m).throughKeyValue()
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

// IsNot is the opposite of Is.
func (r *Relation[P, R]) IsNot(p *P, m *R) bool { return !r.Is(p, m) }
