package query

import (
	"context"
	"iter"

	"github.com/samehelhawary/golara-framework/database"
)

// RecordScanner is implemented by types that fill themselves from a
// record, so Scan and ScanOne need no reflection. You write ScanRecord
// yourself; "golara gen models" does not, because Strata models are
// loaded with strata.Query.
type RecordScanner interface {
	ScanRecord(r database.Record) error
}

// Scan runs the select and scans every row into a T through *T's
// ScanRecord method.
func Scan[T any, PT interface {
	*T
	RecordScanner
}](ctx context.Context, b *Builder) ([]T, error) {
	records, err := b.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(records))
	for i, r := range records {
		if err := PT(&out[i]).ScanRecord(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ScanOne runs the select with limit 1 and scans the row; ok is false
// when there is none.
func ScanOne[T any, PT interface {
	*T
	RecordScanner
}](ctx context.Context, b *Builder) (T, bool, error) {
	var v T
	r, ok, err := b.First(ctx)
	if err != nil || !ok {
		return v, ok, err
	}
	return v, true, PT(&v).ScanRecord(r)
}

// ScanWith runs the select and converts every row with fn.
func ScanWith[T any](ctx context.Context, b *Builder, fn func(database.Record) (T, error)) ([]T, error) {
	records, err := b.Get(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]T, len(records))
	for i, r := range records {
		if out[i], err = fn(r); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ScanCursor streams the rows of the select converted with fn.
func ScanCursor[T any](ctx context.Context, b *Builder, fn func(database.Record) (T, error)) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		for r, err := range b.Cursor(ctx) {
			if err != nil {
				yield(zero, err)
				return
			}
			v, err := fn(r)
			if !yield(v, err) || err != nil {
				return
			}
		}
	}
}
