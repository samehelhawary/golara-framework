package strata

import (
	"context"
	"database/sql"
	"iter"
	"slices"
	"time"
	"unsafe"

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
	// models and snap are blocks of new models and of original copies,
	// handed out per row so a result costs one allocation per block
	// instead of one per row.
	models, snap modelBlock
	// aggs are the result columns of relation aggregates the model has
	// no field for, scanned into aggVals and kept with the model; empty
	// unless the query selected aggregates.
	aggs    []aggSlot
	aggVals []any
	// aggKeys are the aggregate names in select order, shared by every
	// model of the result as its aggregate order.
	aggKeys []string
	// loc is the zone the scanned times are converted to (SetLocation);
	// nil for none.
	loc *time.Location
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
	s := &scanner[T]{meta: meta, ctx: ctx, plan: meta.plan(cols), dest: make([]any, len(cols)), retrieved: meta.firesRetrieved(ctx), loc: location.Load()}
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
// modelBlock is a block of contiguous models from Meta.NewN: base is
// the first, i the next to hand out, n the count, next the size of the
// next block.
type modelBlock struct {
	base       unsafe.Pointer
	i, n, next int
}

// newModel returns a new zero model for the next row.
func (s *scanner[T]) newModel() T { return s.take(&s.models) }

// take hands out the next model of b, allocating a block of growing size
// (2, 8, 32 ... 4096 models) when it is used up.
func (s *scanner[T]) take(b *modelBlock) T {
	if b.i == b.n {
		switch {
		case b.next == 0:
			b.next = 2
		case b.next < 4096:
			b.next *= 4
		}
		first := s.meta.NewN(b.next)
		b.base, b.i, b.n = *(*unsafe.Pointer)(unsafe.Pointer(&first)), 0, b.next
	}
	p := unsafe.Add(b.base, uintptr(b.i)*s.meta.size)
	b.i++
	return *(*T)(unsafe.Pointer(&p))
}

func (s *scanner[T]) scan(rows *sql.Rows, m T) error {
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
	if s.loc != nil {
		relocate(*(*unsafe.Pointer)(unsafe.Pointer(&m)), s.meta.timeCols(), s.loc)
	}
	st := s.meta.Model(m).st()
	st.exists = true
	if len(s.aggs) > 0 {
		s.keepAggregates(st)
	}
	if s.meta.Track {
		orig := s.take(&s.snap)
		s.meta.Copy(orig, m)
		*s.meta.Model(orig).st() = modelState{}
		st.original = orig
	}
	if s.retrieved {
		return registryOf[T]().fire(s.ctx, Retrieved, m)
	}
	return nil
}

// keepAggregates stores the scanned aggregates of the row in st.
func (s *scanner[T]) keepAggregates(st *modelState) {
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
	q = qScoped(ctx, q)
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
		m := s.newModel()
		if err := s.scan(rows, m); err != nil {
			return nil, err
		}
		if len(out) == cap(out) {
			// Grow by the block just started: two allocations per block.
			out = slices.Grow(out, s.models.n)
		}
		out = append(out, m)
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
			m := q.meta.New() // not from a block: the caller may keep only some
			if err := s.scan(rows, m); err != nil {
				yield(zero, err)
				return
			}
			if preventLazy.Load() {
				q.meta.Model(m).st().lazyGuard = true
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
	m := meta.New()
	for j, c := range r.Columns() {
		if i, ok := meta.column(c); ok {
			if err := meta.set(m, i, r.Values()[j]); err != nil {
				return m, err
			}
		}
	}
	meta.inLocation(m)
	meta.Model(m).st().exists = true
	meta.syncOriginal(m)
	return m, nil
}
