package strata

import (
	"context"
	"fmt"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/query"
)

type forceDeletingKey struct{}

// IsForceDeleting reports whether ctx belongs to a ForceDelete, for the
// deleting and deleted hooks (the source framework's isForceDeleting).
func IsForceDeleting(ctx context.Context) bool {
	on, _ := ctx.Value(forceDeletingKey{}).(bool)
	return on
}

// runSoftDelete sets the soft-delete column (and the update timestamp)
// of the row and of m, syncs those original values and fires trashed,
// the source framework's runSoftDelete.
func (meta *Meta[T]) runSoftDelete(ctx context.Context, conn *database.Connection, m *T, key any) error {
	now := FreshTimestamp(ctx)
	i, ok := meta.column(meta.SoftDelete)
	if !ok {
		return fmt.Errorf("strata: %s has no soft-delete column %q", meta.Name, meta.SoftDelete)
	}
	cols := []int{i}
	if meta.usesTimestamps(ctx) && meta.UpdatedAt != "" {
		if j, ok := meta.column(meta.UpdatedAt); ok {
			cols = append(cols, j)
		}
	}
	pairs := make([]query.Pair, len(cols))
	for n, c := range cols {
		if err := meta.set(m, c, now); err != nil {
			return err
		}
		pairs[n] = query.Pair{Column: meta.Columns[c], Value: now}
	}
	if _, err := query.Table(conn, meta.Table).Where(meta.PrimaryKey, "=", key).UpdatePairs(ctx, pairs...); err != nil {
		return err
	}
	if o := meta.orig(m); o != nil {
		for _, c := range cols {
			if err := meta.set(o, c, now); err != nil {
				return err
			}
		}
	}
	return fire(ctx, Trashed, m)
}

// errNotSoftDeleting is returned by the soft-delete operations on a model
// that does not soft delete.
func (meta *Meta[T]) errNotSoftDeleting() error {
	return fmt.Errorf("strata: %s does not soft delete; embed strata.SoftDeletes", meta.Name)
}

// ForceDelete deletes m's row even when the model soft deletes, firing
// forceDeleting, deleting, deleted and forceDeleted. For a model that
// does not soft delete it is Delete.
func ForceDelete[T any](ctx context.Context, m *T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	if meta.SoftDelete == "" {
		_, err := meta.delete(ctx, m)
		return err
	}
	if err := fire(ctx, ForceDeleting, m); err != nil {
		return err
	}
	deleted, err := meta.delete(context.WithValue(ctx, forceDeletingKey{}, true), m)
	if err != nil || !deleted {
		return err
	}
	return fire(ctx, ForceDeleted, m)
}

// ForceDeleteQuietly force deletes m without firing events.
func ForceDeleteQuietly[T any](ctx context.Context, m *T) error {
	return ForceDelete(WithoutEvents(ctx), m)
}

// Restore clears m's soft-delete column and saves it, firing restoring
// and restored.
func Restore[T any](ctx context.Context, m *T) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	if meta.SoftDelete == "" {
		return meta.errNotSoftDeleting()
	}
	if err := fire(ctx, Restoring, m); err != nil {
		return err
	}
	i, _ := meta.column(meta.SoftDelete)
	if err := meta.set(m, i, nil); err != nil {
		return err
	}
	meta.State(m).Exists = true
	if err := Save(ctx, m); err != nil {
		return err
	}
	return fire(ctx, Restored, m)
}

// RestoreQuietly restores m without firing events.
func RestoreQuietly[T any](ctx context.Context, m *T) error { return Restore(WithoutEvents(ctx), m) }

// IsTrashed reports whether m is soft deleted (the source framework's
// trashed).
func IsTrashed[T any](m *T) bool {
	meta, err := MetaOf[T]()
	if err != nil || meta.SoftDelete == "" {
		return false
	}
	i, ok := meta.column(meta.SoftDelete)
	return ok && !isUnset(meta.Value(m, i))
}

// SoftDeletable reports whether models of type T soft delete (the source
// framework's isSoftDeletable).
func SoftDeletable[T any]() bool {
	meta, err := MetaOf[T]()
	return err == nil && meta.SoftDelete != ""
}

// Destroy deletes the models with the given keys one by one, so their
// events fire, and returns how many were deleted (the source framework's
// destroy).
func Destroy[T any](ctx context.Context, ids ...any) (int, error) {
	return destroy[T](ctx, false, ids)
}

// ForceDestroy force deletes the models with the given keys, trashed
// ones included (the source framework's forceDestroy).
func ForceDestroy[T any](ctx context.Context, ids ...any) (int, error) {
	return destroy[T](ctx, true, ids)
}

func destroy[T any](ctx context.Context, force bool, ids []any) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	meta, err := MetaOf[T]()
	if err != nil {
		return 0, err
	}
	q := Query[T](ctx)
	if force {
		q.WithTrashed()
	}
	models, err := q.WhereIn(meta.PrimaryKey, ids).Get(ctx)
	if err != nil {
		return 0, err
	}
	n := 0
	for i := range models {
		var deleted bool
		if force && meta.SoftDelete != "" {
			if err := fire(ctx, ForceDeleting, &models[i]); err != nil {
				return n, err
			}
			if deleted, err = meta.delete(context.WithValue(ctx, forceDeletingKey{}, true), &models[i]); err == nil && deleted {
				err = fire(ctx, ForceDeleted, &models[i])
			}
		} else {
			deleted, err = meta.delete(ctx, &models[i])
		}
		if err != nil {
			return n, err
		}
		if deleted {
			n++
		}
	}
	return n, nil
}

// --- query methods -------------------------------------------------------------

// WithTrashed includes soft-deleted models in the results; WithTrashed(false)
// is WithoutTrashed.
func (q *Q[T]) WithTrashed(with ...bool) *Q[T] {
	if len(with) > 0 && !with[0] {
		return q.WithoutTrashed()
	}
	return q.WithoutGlobalScope(softDeleteScope)
}

// WithoutTrashed leaves soft-deleted models out of the results (the
// default for a model that soft deletes).
func (q *Q[T]) WithoutTrashed() *Q[T] {
	if !qSoftDeleting(q) {
		return q
	}
	q.WithoutGlobalScope(softDeleteScope)
	q.b.WhereNull(q.meta.qualify(q.meta.SoftDelete))
	return q
}

// OnlyTrashed returns only soft-deleted models.
func (q *Q[T]) OnlyTrashed() *Q[T] {
	if !qSoftDeleting(q) {
		return q
	}
	q.WithoutGlobalScope(softDeleteScope)
	q.b.WhereNotNull(q.meta.qualify(q.meta.SoftDelete))
	return q
}

// softDeleting reports whether the query's model soft deletes, recording
// an error when it does not.
func qSoftDeleting[T any](q *Q[T]) bool {
	if q.meta == nil {
		return false
	}
	if q.meta.SoftDelete == "" {
		if q.err == nil {
			q.err = q.meta.errNotSoftDeleting()
		}
		return false
	}
	return true
}

// Restore clears the soft-delete column of the matching rows, trashed or
// not, without models or events.
func (q *Q[T]) Restore(ctx context.Context) (int64, error) {
	if !qSoftDeleting(q) {
		return 0, q.Err()
	}
	col := q.meta.SoftDelete
	if len(q.b.Clauses().Joins) > 0 {
		col = q.meta.qualify(col)
	}
	return q.WithTrashed().Update(ctx, map[string]any{col: nil})
}

// RestoreOrCreate finds the first model matching attrs, trashed or not,
// or creates one, and restores it.
func (q *Q[T]) RestoreOrCreate(ctx context.Context, attrs, values map[string]any) (T, error) {
	return qRestoreAfter(ctx, q, func() (T, error) { return q.WithTrashed().FirstOrCreate(ctx, attrs, values) })
}

// CreateOrRestore creates a model from attrs and values, or finds the
// one matching attrs when a unique constraint rejects it, trashed or not,
// and restores it.
func (q *Q[T]) CreateOrRestore(ctx context.Context, attrs, values map[string]any) (T, error) {
	return qRestoreAfter(ctx, q, func() (T, error) { return q.WithTrashed().CreateOrFirst(ctx, attrs, values) })
}

func qRestoreAfter[T any](ctx context.Context, q *Q[T], find func() (T, error)) (T, error) {
	if !qSoftDeleting(q) {
		var zero T
		return zero, q.Err()
	}
	m, err := find()
	if err != nil {
		return m, err
	}
	return m, Restore(ctx, &m)
}
