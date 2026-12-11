package strata

import (
	"context"
	"slices"

	"github.com/samehelhawary/golara-framework/database/query"
)

// touchKey identifies a model instance during one touchOwners run, so a
// cycle of touching relations stops (the source framework's
// withoutRecursion).
type touchKey struct {
	model, key any
}

type withoutTouchingKey struct{}

// touchOff is the WithoutTouching state in a context: all, or the model
// types (their metaKey) whose touches are ignored.
type touchOff struct {
	all    bool
	models []any
}

// WithoutTouching returns a context in which saving or deleting a model
// does not touch its owners (the source framework's
// Model::withoutTouching, for every model).
func WithoutTouching(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutTouchingKey{}, touchOff{all: true})
}

// WithoutTouchingOn returns a context in which models of type T are not
// touched as owners (the source framework's withoutTouchingOn).
func WithoutTouchingOn[T any](ctx context.Context) context.Context {
	cur, _ := ctx.Value(withoutTouchingKey{}).(touchOff)
	cur.models = append(slices.Clone(cur.models), metaKey[T]())
	return context.WithValue(ctx, withoutTouchingKey{}, cur)
}

// isIgnoringTouch reports whether models of type R are not touched in
// ctx: they have no update timestamp, or touching is off for them (the
// source framework's isIgnoringTouch).
func isIgnoringTouch[R any](ctx context.Context, rm *Meta[R]) bool {
	if !rm.Timestamps || rm.UpdatedAt == "" {
		return true
	}
	off, _ := ctx.Value(withoutTouchingKey{}).(touchOff)
	return off.all || slices.Contains(off.models, metaKey[R]())
}

// TouchOwners updates the update timestamp of the models m belongs to
// through its relations with the touch option, and of their owners in
// turn (the source framework's touchOwners). Save and Delete call it.
func TouchOwners[T any](ctx context.Context, m *T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	return meta.touchOwners(ctx, m, nil)
}

// hasTouches reports whether the model has touching relations.
func (meta *Meta[T]) hasTouches() bool {
	meta.buildIndex()
	return len(meta.touching) > 0
}

func (meta *Meta[T]) touchOwners(ctx context.Context, m *T, seen map[touchKey]bool) error {
	if !meta.hasTouches() {
		return nil
	}
	if seen == nil {
		seen = map[touchKey]bool{}
	}
	k := touchKey{metaKey[T](), normalizeKey(meta.key(m))}
	if seen[k] {
		return nil
	}
	seen[k] = true
	for _, rel := range meta.touching {
		if err := rel.touchRelated(ctx, m, seen); err != nil {
			return err
		}
	}
	return nil
}

// touchRelated touches the related models of p (the source framework's
// Relation::touch, a raw update of the update timestamp without global
// scopes), then fires saved on the owner and touches its owners, loading
// the owner only when it is not loaded and something would observe it.
func (r *Relation[P, R]) touchRelated(ctx context.Context, p *P, seen map[touchKey]bool) error {
	if err := r.Resolve(); err != nil {
		return err
	}
	switch r.Kind {
	case BelongsTo:
	case MorphTo:
		return relTouchMorphTo(ctx, r, p, seen)
	case BelongsToMany, MorphToMany, MorphedByMany:
		return relTouchBelongsToManyRelated(ctx, r, p, seen)
	default:
		return nil
	}
	if isIgnoringTouch(ctx, r.rm) {
		return nil
	}
	_, key, ok := matchKey(r.pm.Value(p, r.pCol))
	if !ok {
		return nil
	}
	conn, err := relRelatedConn(ctx, r)
	if err != nil {
		return err
	}
	if _, err := query.Table(conn, r.rm.Table).Where(r.rm.qualify(r.OwnerKey), "=", key).
		Update(ctx, map[string]any{r.rm.UpdatedAt: FreshTimestamp(ctx)}); err != nil {
		return err
	}
	owner := *r.One(p)
	if owner == nil || !r.isLoaded(p) {
		if !registryOf[R]().has(Saved) && !r.rm.hasTouches() {
			return nil
		}
		m, found, err := r.First(ctx, p)
		if err != nil || !found {
			return err
		}
		owner = &m
		*r.One(p) = owner
		relMarkLoaded(r, p)
	}
	if err := fire(ctx, Saved, owner); err != nil {
		return err
	}
	return r.rm.touchOwners(ctx, owner, seen)
}

// touchBelongsToManyRelated touches the models related to p through a
// BelongsToMany relation with the touch option (the update itself is the
// BelongsToMany code's touchBelongsToMany), then touches their owners in
// turn, as the source framework's touchOwners does for a collection.
func relTouchBelongsToManyRelated[P, R any](ctx context.Context, r *Relation[P, R], p *P, seen map[touchKey]bool) error {
	if isIgnoringTouch(ctx, r.rm) {
		return nil
	}
	if err := relTouchBelongsToMany(ctx, r, p); err != nil {
		return err
	}
	if !r.rm.hasTouches() {
		return nil
	}
	if !r.isLoaded(p) {
		related, err := r.Get(ctx, p)
		if err != nil {
			return err
		}
		*r.Many(p) = related
		relMarkLoaded(r, p)
	}
	related := *r.Many(p)
	for i := range related {
		if err := r.rm.touchOwners(ctx, &related[i], seen); err != nil {
			return err
		}
	}
	return nil
}
