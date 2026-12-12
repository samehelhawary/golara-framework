package strata

import (
	"context"

	"github.com/samehelhawary/golara-framework/database"
)

// The BelongsToMany, MorphToMany and MorphedByMany forms of FirstOrNew,
// FirstOrCreate, CreateOrFirst and UpdateOrCreate (the source's
// BelongsToMany methods of those names). The related model is looked
// up among all R first, then attached; joining holds the pivot
// attributes of an attach.

// pivotFirstOrNew returns the first R matching attrs, attached or not,
// or a new R made from attrs and values (not saved, not attached).
func relPivotFirstOrNew[P, R any](ctx context.Context, r *Relation[P, R], attrs, values map[string]any) (R, error) {
	conn, err := relRelatedConn(ctx, r)
	if err != nil {
		var zero R
		return zero, err
	}
	m, ok, err := newQ(r.rm, conn).Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	made := r.rm.New()
	if err := r.rm.fillGuarded(ctx, made, merged(attrs, values)); err != nil {
		return made, err
	}
	return made, relApplyPending(r, made, nonNil(merged(attrs, values)))
}

// pivotFirstOrCreate returns the related model of p matching attrs; else
// the R matching attrs, attached to p (an attach a unique constraint
// rejects means it already is); else CreateOrFirst.
func relPivotFirstOrCreate[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, values, joining map[string]any) (R, error) {
	m, ok, err := r.Query(ctx, p).Where(attrs).First(ctx)
	if err != nil || ok {
		return m, err
	}
	conn, err := relRelatedConn(ctx, r)
	if err != nil {
		return m, err
	}
	m, ok, err = newQ(r.rm, conn).Where(attrs).First(ctx)
	if err != nil {
		return m, err
	}
	if !ok {
		return relPivotCreateOrFirst(ctx, r, p, attrs, values, joining)
	}
	err = withSavepoint(ctx, conn, func(ctx context.Context) error {
		return relAttachModel(ctx, r, p, m, joining)
	})
	if err != nil && !database.IsUniqueConstraintViolation(err) {
		return m, err
	}
	return m, nil
}

// pivotCreateOrFirst creates an R from attrs and values and attaches it
// to p; when a unique constraint rejects the R, it attaches the R
// matching attrs instead, and when that attach is rejected too, returns
// the attached R matching attrs, read from the write connection.
func relPivotCreateOrFirst[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, values, joining map[string]any) (R, error) {
	var m R
	conn, err := relRelatedConn(ctx, r)
	if err != nil {
		return m, err
	}
	err = withSavepoint(ctx, conn, func(ctx context.Context) error {
		var err error
		m, err = relCreatePivoted(ctx, r, p, merged(attrs, values), joining)
		return err
	})
	if err == nil || !database.IsUniqueConstraintViolation(err) {
		return m, err
	}
	createErr := err
	found, ok, err := newQ(r.rm, conn).UseWriteConnection().Where(attrs).First(ctx)
	if err != nil {
		return found, err
	}
	if !ok {
		return found, createErr
	}
	err = withSavepoint(ctx, conn, func(ctx context.Context) error {
		return relAttachModel(ctx, r, p, found, joining)
	})
	if err == nil || !database.IsUniqueConstraintViolation(err) {
		return found, err
	}
	attached, ok, ferr := r.Query(ctx, p).UseWriteConnection().Where(attrs).First(ctx)
	if ferr != nil {
		return attached, ferr
	}
	if !ok {
		return attached, err
	}
	return attached, nil
}

// createPivoted is Create with the joining pivot attributes.
func relCreatePivoted[P, R any](ctx context.Context, r *Relation[P, R], p P, attrs, joining map[string]any) (R, error) {
	m := r.rm.New()
	if err := r.rm.fillGuarded(ctx, m, attrs); err != nil {
		return m, err
	}
	if err := relApplyPending(r, m, nonNil(attrs)); err != nil {
		return m, err
	}
	return m, relBelongsToManySave(ctx, r, p, m, joining)
}

// attachModel attaches the saved m to p with the joining attributes.
func relAttachModel[P, R any](ctx context.Context, r *Relation[P, R], p P, m R, joining map[string]any) error {
	pr, err := relPivot(r)
	if err != nil {
		return err
	}
	if err := relAttach(ctx, r, pr, p, []PivotRecord{{ID: pr.relatedKeyOf(m), Attrs: joining}}); err != nil {
		return err
	}
	return relTouchIfTouching(ctx, r, pr, p)
}

// withSavepoint runs fn in a savepoint when conn is in a transaction (the
// source's withSavepointIfNeeded), else directly.
func withSavepoint(ctx context.Context, conn *database.Connection, fn func(context.Context) error) error {
	if conn.TransactionLevel(ctx) > 0 {
		return conn.Transaction(ctx, fn)
	}
	return fn(ctx)
}
