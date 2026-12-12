package strata

import (
	"context"

	"github.com/samehelhawary/golara-framework/database/query"
)

// FillForInsert turns attribute maps into insert rows the way models are
// inserted (the source framework's fillForInsert): each map fills a new
// model, unguarded and through its casts, the model gets its unique IDs,
// and unset timestamps are set to now. A rows' incrementing key is left
// out when no row sets it. Like Save, every column is written: a column
// a map does not name gets its zero value.
func (q *Q[T]) FillForInsert(ctx context.Context, values ...map[string]any) ([]query.Row, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	meta := q.meta
	pk := meta.keyIndex()
	models := make([]T, len(values))
	omitKey := meta.Incrementing && pk >= 0
	now := FreshTimestamp(ctx)
	for j, attrs := range values {
		m := meta.New()
		models[j] = m
		if err := meta.fill(m, attrs); err != nil {
			return nil, err
		}
		if err := meta.setUniqueIDs(ctx, m); err != nil {
			return nil, err
		}
		if err := meta.stampInsert(ctx, m, now); err != nil {
			return nil, err
		}
		if omitKey && !isZeroKey(meta.Value(m, pk)) {
			omitKey = false
		}
	}
	rows := make([]query.Row, len(models))
	for j := range models {
		rows[j] = meta.insertRow(models[j], pk, omitKey)
	}
	return rows, nil
}

// FillAndInsert inserts the attribute maps in one statement after
// filling them as models would be (see FillForInsert; the source
// framework's fillAndInsert).
func (q *Q[T]) FillAndInsert(ctx context.Context, values ...map[string]any) error {
	rows, err := q.FillForInsert(ctx, values...)
	if err != nil || len(rows) == 0 {
		return err
	}
	return q.b.InsertRows(ctx, rows...)
}

// FillAndInsertOrIgnore is FillAndInsert ignoring rows that conflict
// with a unique constraint; it returns the number of rows inserted.
func (q *Q[T]) FillAndInsertOrIgnore(ctx context.Context, values ...map[string]any) (int64, error) {
	rows, err := q.FillForInsert(ctx, values...)
	if err != nil || len(rows) == 0 {
		return 0, err
	}
	return q.b.InsertOrIgnore(ctx, rowMaps(rows)...)
}

// FillAndInsertGetID inserts one attribute map filled as a model would
// be and returns the generated key (the source framework's
// fillAndInsertGetId).
func (q *Q[T]) FillAndInsertGetID(ctx context.Context, values map[string]any) (int64, error) {
	rows, err := q.FillForInsert(ctx, values)
	if err != nil {
		return 0, err
	}
	return q.b.InsertGetID(ctx, rowMaps(rows)[0], q.meta.PrimaryKey)
}

func rowMaps(rows []query.Row) []map[string]any {
	out := make([]map[string]any, len(rows))
	for j, row := range rows {
		m := make(map[string]any, len(row))
		for _, p := range row {
			m[p.Column] = p.Value
		}
		out[j] = m
	}
	return out
}
