package query

import (
	"context"
	"errors"
	"fmt"
	"iter"

	"github.com/samehelhawary/golara-framework/database"
)

// ErrStop stops Chunk, ChunkByID, Each and EachByID when a callback
// returns it; they then report completed=false and a nil error.
var ErrStop = errors.New("query: stop")

// ErrOrderRequired is returned by Chunk and Lazy on a query without an
// order by.
var ErrOrderRequired = errors.New("query: you must specify an orderBy clause when using this function")

func (b *Builder) enforceOrderBy() error {
	if len(b.q.Orders) == 0 && len(b.q.UnionOrders) == 0 {
		return ErrOrderRequired
	}
	return nil
}

// Chunk runs the query in pages of count rows (by offset) and calls fn
// with each page. The query must be ordered. It reports whether every page
// was processed (false when fn returned ErrStop).
func (b *Builder) Chunk(ctx context.Context, count int, fn func(records []database.Record, page int) error) (bool, error) {
	if err := b.enforceOrderBy(); err != nil {
		return false, err
	}
	skip, _ := b.GetOffset()
	remaining, limited := b.GetLimit()
	for page := 1; ; page++ {
		offset := (page-1)*count + skip
		limit := count
		if limited {
			limit = min(count, remaining)
		}
		if limit == 0 {
			return true, nil
		}
		records, err := b.Offset(offset).Limit(limit).Get(ctx)
		if err != nil {
			return false, err
		}
		n := len(records)
		if n == 0 {
			return true, nil
		}
		if limited {
			remaining = max(remaining-n, 0)
		}
		if err := fn(records, page); err != nil {
			if errors.Is(err, ErrStop) {
				return false, nil
			}
			return false, err
		}
		if n != count {
			return true, nil
		}
	}
}

// Each calls fn for every row, fetching count rows (default 1000) at a
// time.
func (b *Builder) Each(ctx context.Context, fn func(record database.Record, index int) error, count ...int) (bool, error) {
	size := firstInt(count, 1000)
	return b.Chunk(ctx, size, func(records []database.Record, _ int) error {
		for i, r := range records {
			if err := fn(r, i); err != nil {
				return err
			}
		}
		return nil
	})
}

func firstInt(v []int, def int) int {
	if len(v) > 0 && v[0] > 0 {
		return v[0]
	}
	return def
}

// ChunkByID pages by the id column (column defaults to "id"; alias is the
// column's name in the results, default column), which is faster and
// safer than Chunk when rows are updated while chunking.
func (b *Builder) ChunkByID(ctx context.Context, count int, fn func(records []database.Record, page int) error, column, alias string) (bool, error) {
	return b.orderedChunkByID(ctx, count, fn, column, alias, false)
}

// ChunkByIDDesc is ChunkByID in descending id order.
func (b *Builder) ChunkByIDDesc(ctx context.Context, count int, fn func(records []database.Record, page int) error, column, alias string) (bool, error) {
	return b.orderedChunkByID(ctx, count, fn, column, alias, true)
}

func (b *Builder) orderedChunkByID(ctx context.Context, count int, fn func([]database.Record, int) error, column, alias string, desc bool) (bool, error) {
	if column == "" {
		column = "id"
	}
	if alias == "" {
		alias = column
	}
	var lastID any
	skip, _ := b.GetOffset()
	remaining, limited := b.GetLimit()
	for page := 1; ; page++ {
		clone := b.Clone()
		if skip > 0 && page > 1 {
			clone.Offset(0)
		}
		limit := count
		if limited {
			limit = min(count, remaining)
		}
		if limit == 0 {
			return true, nil
		}
		if desc {
			clone.ForPageBeforeID(limit, lastID, column)
		} else {
			clone.ForPageAfterID(limit, lastID, column)
		}
		records, err := clone.Get(ctx)
		if err != nil {
			return false, err
		}
		n := len(records)
		if n == 0 {
			return true, nil
		}
		if limited {
			remaining = max(remaining-n, 0)
		}
		if err := fn(records, page); err != nil {
			if errors.Is(err, ErrStop) {
				return false, nil
			}
			return false, err
		}
		lastID = records[n-1].Value(alias)
		if lastID == nil {
			return false, fmt.Errorf("query: the chunkById operation was aborted because the [%s] column is not present in the query result", alias)
		}
		if n != count {
			return true, nil
		}
	}
}

// EachByID calls fn for every row, paging by id.
func (b *Builder) EachByID(ctx context.Context, fn func(record database.Record, index int) error, count int, column, alias string) (bool, error) {
	if count <= 0 {
		count = 1000
	}
	return b.ChunkByID(ctx, count, func(records []database.Record, page int) error {
		for i, r := range records {
			if err := fn(r, (page-1)*count+i); err != nil {
				return err
			}
		}
		return nil
	}, column, alias)
}

// Lazy yields every row, fetching chunkSize rows (default 1000) at a time
// by offset. The query must be ordered.
func (b *Builder) Lazy(ctx context.Context, chunkSize ...int) iter.Seq2[database.Record, error] {
	size := 1000
	if len(chunkSize) > 0 {
		size = chunkSize[0]
	}
	return func(yield func(database.Record, error) bool) {
		if size < 1 {
			yield(database.Record{}, errors.New("query: the chunk size should be at least 1"))
			return
		}
		if err := b.enforceOrderBy(); err != nil {
			yield(database.Record{}, err)
			return
		}
		skip, _ := b.GetOffset()
		remaining, limited := b.GetLimit()
		for page := 1; ; page++ {
			limit := size
			if limited {
				limit = min(size, remaining)
			}
			if limit == 0 {
				return
			}
			records, err := b.Offset((page-1)*size + skip).Limit(limit).Get(ctx)
			if err != nil {
				yield(database.Record{}, err)
				return
			}
			for _, r := range records {
				if !yield(r, nil) {
					return
				}
			}
			if limited {
				remaining = max(remaining-len(records), 0)
			}
			if len(records) < size {
				return
			}
		}
	}
}

// LazyByID yields every row, paging by the id column.
func (b *Builder) LazyByID(ctx context.Context, chunkSize int, column, alias string) iter.Seq2[database.Record, error] {
	return b.orderedLazyByID(ctx, chunkSize, column, alias, false)
}

// LazyByIDDesc yields every row, paging by id in descending order.
func (b *Builder) LazyByIDDesc(ctx context.Context, chunkSize int, column, alias string) iter.Seq2[database.Record, error] {
	return b.orderedLazyByID(ctx, chunkSize, column, alias, true)
}

func (b *Builder) orderedLazyByID(ctx context.Context, size int, column, alias string, desc bool) iter.Seq2[database.Record, error] {
	if column == "" {
		column = "id"
	}
	if alias == "" {
		alias = column
	}
	return func(yield func(database.Record, error) bool) {
		if size < 1 {
			yield(database.Record{}, errors.New("query: the chunk size should be at least 1"))
			return
		}
		skip, _ := b.GetOffset()
		remaining, limited := b.GetLimit()
		var lastID any
		for page := 1; ; page++ {
			clone := b.Clone()
			if skip > 0 && page > 1 {
				clone.Offset(0)
			}
			limit := size
			if limited {
				limit = min(size, remaining)
			}
			if limit == 0 {
				return
			}
			if desc {
				clone.ForPageBeforeID(limit, lastID, column)
			} else {
				clone.ForPageAfterID(limit, lastID, column)
			}
			records, err := clone.Get(ctx)
			if err != nil {
				yield(database.Record{}, err)
				return
			}
			for _, r := range records {
				if !yield(r, nil) {
					return
				}
			}
			if limited {
				remaining = max(remaining-len(records), 0)
			}
			if len(records) < size {
				return
			}
			lastID = records[len(records)-1].Value(alias)
			if lastID == nil {
				yield(database.Record{}, fmt.Errorf("query: the lazyById operation was aborted because the [%s] column is not present in the query result", alias))
				return
			}
		}
	}
}

// Cursor runs the select and yields its rows one at a time from a single
// result set.
func (b *Builder) Cursor(ctx context.Context) iter.Seq2[database.Record, error] {
	return func(yield func(database.Record, error) bool) {
		if b.q.Columns == nil {
			b.q.Columns = []any{"*"}
		}
		sql, err := b.ToSQL()
		if err != nil {
			yield(database.Record{}, err)
			return
		}
		if b.useWriter {
			ctx = b.conn.UseWriteConnectionWhenReading(ctx)
		}
		for r, err := range b.conn.Cursor(ctx, sql, b.Bindings()...) {
			if err != nil {
				yield(database.Record{}, err)
				return
			}
			if len(b.after) > 0 {
				out := b.applyAfterQueryCallbacks([]database.Record{r})
				if len(out) == 0 {
					continue
				}
				r = out[0]
			}
			if !yield(r, nil) {
				return
			}
		}
	}
}
