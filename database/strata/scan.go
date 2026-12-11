package strata

import (
	"context"
	"database/sql"
	"iter"
	"slices"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/events"
)

// discard receives the columns of a row that the model does not have
// (joined or raw-selected columns).
type discard struct{}

func (*discard) Scan(any) error { return nil }

var sink = &discard{}

// plan maps the result columns to model column indexes (-1: discard).
func (meta *Meta[T]) plan(columns []string) []int {
	meta.buildIndex()
	out := make([]int, len(columns))
	for j, c := range columns {
		i, ok := meta.index[c]
		if !ok {
			i = -1
		}
		out[j] = i
	}
	return out
}

// scanner scans rows of one result set into models.
type scanner[T any] struct {
	meta *Meta[T]
	ctx  context.Context
	plan []int
	dest []any
	// retrieved is set when the model has a retrieved hook or listener.
	retrieved bool
	// snap is a block of original copies, handed out per row so a page
	// of rows costs one allocation instead of one per row.
	snap []T
	// aggs are the result columns of relation aggregates the model has
	// no field for, scanned into aggVals and kept with the model; empty
	// unless the query selected aggregates.
	aggs    []aggSlot
	aggVals []any
	// aggKeys are the aggregate names in select order, shared by every
	// model of the result as its aggregate order.
	aggKeys []string
}

// aggSlot is a result column kept as an aggregate.
type aggSlot struct {
	col  int
	name string
}

func (meta *Meta[T]) newScanner(ctx context.Context, rows *sql.Rows, aggs []string) (*scanner[T], error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	s := &scanner[T]{meta: meta, ctx: ctx, plan: meta.plan(cols), dest: make([]any, len(cols)), retrieved: meta.firesRetrieved(ctx)}
	if len(aggs) > 0 {
		for j, i := range s.plan {
			if i < 0 && slices.Contains(aggs, cols[j]) {
				s.aggs = append(s.aggs, aggSlot{col: j, name: cols[j]})
			}
		}
		s.aggVals = make([]any, len(s.aggs))
		s.aggKeys = make([]string, len(s.aggs))
		for k, a := range s.aggs {
			s.aggKeys[k] = a.name
		}
	}
	return s, nil
}

// firesRetrieved reports whether reads in ctx fire the retrieved event:
// checked once per query, so models without one pay nothing per row.
func (meta *Meta[T]) firesRetrieved(ctx context.Context) bool {
	return !eventsDisabled(ctx) && (registryOf[T]().has(Retrieved) || events.From(ctx).HasNamedListeners())
}

// scan reads the current row into m and marks it as existing.
func (s *scanner[T]) scan(rows *sql.Rows, m *T) error {
	for j, i := range s.plan {
		if i < 0 {
			s.dest[j] = sink
		} else {
			s.dest[j] = s.meta.Ptr(m, i)
		}
	}
	for k, a := range s.aggs {
		s.dest[a.col] = &s.aggVals[k]
	}
	if err := rows.Scan(s.dest...); err != nil {
		return err
	}
	st := s.meta.State(m)
	st.Exists = true
	if len(s.aggs) > 0 {
		s.keepAggregates(st)
	}
	if s.meta.Track {
		if len(s.snap) == 0 {
			s.snap = make([]T, 64)
		}
		orig := &s.snap[0]
		s.snap = s.snap[1:]
		*orig = *m
		*s.meta.State(orig) = State{}
		st.original = orig
	}
	if s.retrieved {
		return registryOf[T]().fire(s.ctx, Retrieved, m)
	}
	return nil
}

// keepAggregates stores the scanned aggregates of the row in st.
func (s *scanner[T]) keepAggregates(st *State) {
	x := st.more()
	if x.aggregates == nil {
		x.aggregates = make(map[string]any, len(s.aggs))
		x.aggKeys = s.aggKeys
	}
	for k, a := range s.aggs {
		v := s.aggVals[k]
		if b, ok := v.([]byte); ok {
			v = string(b)
		}
		x.aggregates[a.name] = v
		s.aggVals[k] = nil
	}
}

// readContext returns ctx for reads: on the write connection when the
// query asked for it.
func qReadContext[T any](ctx context.Context, q *Q[T]) context.Context {
	if q.writer {
		return q.conn.UseWriteConnectionWhenReading(ctx)
	}
	return ctx
}

// rows compiles the select (all columns when none are selected) and runs it.
func qRows[T any](ctx context.Context, q *Q[T]) (*sql.Rows, error) {
	if err := q.Err(); err != nil {
		return nil, err
	}
	q = qScoped(q)
	cl := q.b.Clauses()
	original := cl.Columns
	if cl.Columns == nil {
		cl.Columns = []any{"*"}
	}
	sqlText, err := q.b.ToSQL()
	cl.Columns = original
	if err != nil {
		return nil, err
	}
	return q.conn.Query(qReadContext(ctx, q), sqlText, q.b.Bindings()...)
}

// Get runs the query and returns the models.
func (q *Q[T]) Get(ctx context.Context) ([]T, error) {
	rows, err := qRows(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	s, err := q.meta.newScanner(ctx, rows, q.aggs)
	if err != nil {
		return nil, err
	}
	var out []T
	for rows.Next() {
		var zero T
		out = append(out, zero)
		if err := s.scan(rows, &out[len(out)-1]); err != nil {
			return nil, err
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	guardLazy(q.meta, out)
	if len(q.eager) > 0 {
		if err := eagerLoadModels(ctx, q.conn, out, q.eager); err != nil {
			return nil, err
		}
	}
	return qAfterQuery(ctx, q, out)
}

// Cursor runs the query once and yields the models one by one as the rows
// arrive, without loading them all (the source framework's cursor).
func (q *Q[T]) Cursor(ctx context.Context) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		var zero T
		rows, err := qRows(ctx, q)
		if err != nil {
			yield(zero, err)
			return
		}
		defer rows.Close()
		s, err := q.meta.newScanner(ctx, rows, q.aggs)
		if err != nil {
			yield(zero, err)
			return
		}
		for rows.Next() {
			var m T
			if err := s.scan(rows, &m); err != nil {
				yield(zero, err)
				return
			}
			if preventLazy.Load() {
				q.meta.State(&m).lazyGuard = true
			}
			if !yield(m, nil) {
				return
			}
		}
		if err := rows.Err(); err != nil {
			yield(zero, err)
		}
	}
}

// fromRecord builds a model from a query builder record.
func (meta *Meta[T]) fromRecord(r database.Record) (T, error) {
	var m T
	for j, c := range r.Columns() {
		if i, ok := meta.column(c); ok {
			if err := meta.set(&m, i, r.Values()[j]); err != nil {
				return m, err
			}
		}
	}
	meta.State(&m).Exists = true
	meta.syncOriginal(&m)
	return m, nil
}
