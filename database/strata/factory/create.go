package factory

import (
	"context"
	"fmt"
	"slices"

	"github.com/brianvoe/gofakeit/v7"

	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/database/strata"
)

// run is one top-level factory call and every factory call it makes for
// parents and children: they share the Faker, the resolved parents and
// the recycled models.
type run struct {
	faker *gofakeit.Faker
	// parents holds the owner each Parent resolved to, so every model of
	// the call shares it (the source resolves a for() parent once).
	parents map[any]any
	recycle []any
}

type runKey struct{}

type parentKey struct{}

// ParentOf returns the parent model (a P) when ctx is the context of an
// AfterCreating callback of a model created through Has; nil otherwise.
func ParentOf(ctx context.Context) any { return ctx.Value(parentKey{}) }

// begin returns the run of ctx, starting one for a top-level call, and
// the context for this factory: its connection and its recycled models.
func (f *Factory[T]) begin(ctx context.Context) (context.Context, *run) {
	r, ok := ctx.Value(runKey{}).(*run)
	if !ok {
		r = &run{faker: newFaker(), parents: map[any]any{}}
		ctx = context.WithValue(ctx, runKey{}, r)
	}
	r.recycle = append(r.recycle, f.recycle...)
	if f.connection != "" {
		ctx = database.WithConnection(ctx, f.connection)
	}
	return ctx, r
}

// size is the number of models a call makes: the count, else one.
func (f *Factory[T]) size() int {
	if !f.counted {
		return 1
	}
	return max(f.count, 0)
}

// makeModels makes n models: the definition, the states, the extra states
// of the call, the parents, then fk (a child relationship's foreign key);
// then the AfterMaking callbacks. A parent relationship setting one of
// the fkCols columns is left out: fk sets them (the source's has() sets
// the foreign key with a state, so the child's for() parent is never
// resolved).
func (f *Factory[T]) makeModels(ctx context.Context, r *run, n int, parent any, extra []state[T], fk func(T) error, fkCols []string) ([]T, error) {
	if f.err != nil {
		return nil, f.err
	}
	if f.def == nil {
		return nil, fmt.Errorf("factory: %T factory has no definition", f)
	}
	out := make([]T, n)
	for i := range out {
		fk0 := &F{Faker: r.faker, Index: i, Count: n, Parent: parent, ctx: ctx}
		m := f.def(fk0)
		before := f.parentValues(m)
		for _, st := range f.states {
			if err := st(fk0, m); err != nil {
				return nil, err
			}
		}
		for _, st := range extra {
			if err := st(fk0, m); err != nil {
				return nil, err
			}
		}
		if err := f.applyParents(ctx, r, m, before, fkCols); err != nil {
			return nil, err
		}
		if fk != nil {
			if err := fk(m); err != nil {
				return nil, err
			}
		}
		out[i] = m
	}
	for i := range out {
		for _, fn := range f.afterMaking {
			if err := fn(ctx, out[i]); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// parentValues returns the foreign key values of every parent
// relationship before the states run, to tell whether a state set them.
func (f *Factory[T]) parentValues(m T) [][]any {
	if len(f.parents) == 0 {
		return nil
	}
	out := make([][]any, len(f.parents))
	for i, p := range f.parents {
		out[i] = p.values(m)
	}
	return out
}

// applyParents resolves and associates the parents, the last one of each
// relation winning; a parent whose foreign key a state changed is left
// out, as a state overrides a for() parent in the source.
func (f *Factory[T]) applyParents(ctx context.Context, r *run, m T, before [][]any, fkCols []string) error {
	for i, p := range f.parents {
		if laterSameRelation(f.parents, i) || !sameValues(before[i], p.values(m)) || setsColumn(p, fkCols) {
			continue
		}
		if err := p.apply(ctx, r, m); err != nil {
			return err
		}
	}
	return nil
}

// setsColumn reports whether parent p sets one of cols.
func setsColumn(p any, cols []string) bool {
	if len(cols) == 0 {
		return false
	}
	o, ok := p.(interface{ keyColumns() []string })
	if !ok {
		return false
	}
	for _, c := range o.keyColumns() {
		if c != "" && slices.Contains(cols, c) {
			return true
		}
	}
	return false
}

func laterSameRelation[T any](ps []Owner[T], i int) bool {
	for _, q := range ps[i+1:] {
		if q.relation() == ps[i].relation() {
			return true
		}
	}
	return false
}

func sameValues(a, b []any) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if fmt.Sprint(a[i]) != fmt.Sprint(b[i]) {
			return false
		}
	}
	return true
}

// createModels makes n models, saves each and creates its children, then
// runs the AfterCreating callbacks (the source's create and store).
func (f *Factory[T]) createModels(ctx context.Context, r *run, n int, parent any, extra []state[T], fk func(T) error, fkCols []string) ([]T, error) {
	out, err := f.makeModels(ctx, r, n, parent, extra, fk, fkCols)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if err := strata.Save(ctx, out[i]); err != nil {
			return nil, err
		}
		for _, c := range f.has {
			if err := c.createFor(ctx, r, out[i]); err != nil {
				return nil, err
			}
		}
	}
	if len(f.afterCreating) > 0 {
		cbCtx := ctx
		if parent != nil {
			cbCtx = context.WithValue(ctx, parentKey{}, parent)
		}
		for i := range out {
			for _, fn := range f.afterCreating {
				if err := fn(cbCtx, out[i]); err != nil {
					return nil, err
				}
			}
		}
	}
	return out, nil
}

// states normalizes the states given to a terminal method.
func (f *Factory[T]) callStates(states []any) ([]state[T], error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]state[T], 0, len(states))
	for _, s := range states {
		st, err := f.toState(s)
		if err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, nil
}

// Make makes the models without saving them (the source's make): Count
// of them, else one. States given here apply after the factory's own.
// Parents are still created, as in the source.
func (f *Factory[T]) Make(ctx context.Context, states ...any) ([]T, error) {
	extra, err := f.callStates(states)
	if err != nil {
		return nil, err
	}
	ctx, r := f.begin(ctx)
	return f.makeModels(ctx, r, f.size(), nil, extra, nil, nil)
}

// MakeOne makes one model, ignoring Count (the source's makeOne).
func (f *Factory[T]) MakeOne(ctx context.Context, states ...any) (T, error) {
	out, err := f.Count(1).Make(ctx, states...)
	if err != nil {
		var zero T
		return zero, err
	}
	return out[0], nil
}

// MakeMany makes one model per record, each record a state; with no
// records it makes Count models, else one (the source's makeMany).
func (f *Factory[T]) MakeMany(ctx context.Context, records ...any) ([]T, error) {
	return f.many(ctx, records, false)
}

// Create makes the models and saves them with their children (the
// source's create): Count of them, else one. Saving runs the model
// events, timestamps and unique IDs like strata.Save.
func (f *Factory[T]) Create(ctx context.Context, states ...any) ([]T, error) {
	extra, err := f.callStates(states)
	if err != nil {
		return nil, err
	}
	ctx, r := f.begin(ctx)
	return f.createModels(ctx, r, f.size(), nil, extra, nil, nil)
}

// CreateOne creates one model, ignoring Count (the source's createOne).
func (f *Factory[T]) CreateOne(ctx context.Context, states ...any) (T, error) {
	out, err := f.Count(1).Create(ctx, states...)
	if err != nil {
		var zero T
		return zero, err
	}
	return out[0], nil
}

// CreateMany creates one model per record, each record a state; with no
// records it creates Count models, else one (the source's createMany).
func (f *Factory[T]) CreateMany(ctx context.Context, records ...any) ([]T, error) {
	return f.many(ctx, records, true)
}

func (f *Factory[T]) many(ctx context.Context, records []any, create bool) ([]T, error) {
	if len(records) == 0 {
		if create {
			return f.Create(ctx)
		}
		return f.Make(ctx)
	}
	ctx, _ = f.begin(ctx)
	one := f.Count(1)
	out := make([]T, 0, len(records))
	for _, rec := range records {
		var (
			ms  []T
			err error
		)
		if create {
			ms, err = one.Create(ctx, rec)
		} else {
			ms, err = one.Make(ctx, rec)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, ms...)
	}
	return out, nil
}

// CreateQuietly is Create without model events (the source's
// createQuietly).
func (f *Factory[T]) CreateQuietly(ctx context.Context, states ...any) ([]T, error) {
	return f.Create(strata.WithoutEvents(ctx), states...)
}

// CreateOneQuietly is CreateOne without model events.
func (f *Factory[T]) CreateOneQuietly(ctx context.Context, states ...any) (T, error) {
	return f.CreateOne(strata.WithoutEvents(ctx), states...)
}

// CreateManyQuietly is CreateMany without model events.
func (f *Factory[T]) CreateManyQuietly(ctx context.Context, records ...any) ([]T, error) {
	return f.CreateMany(strata.WithoutEvents(ctx), records...)
}

// Lazy returns a function that creates the models when called (the
// source's lazy).
func (f *Factory[T]) Lazy(states ...any) func(ctx context.Context) ([]T, error) {
	return func(ctx context.Context) ([]T, error) { return f.Create(ctx, states...) }
}

// Raw makes the models and returns their columns by name (the source's
// raw), Count of them, else one.
func (f *Factory[T]) Raw(ctx context.Context, states ...any) ([]map[string]any, error) {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return nil, err
	}
	ms, err := f.Make(ctx, states...)
	if err != nil {
		return nil, err
	}
	out := make([]map[string]any, len(ms))
	for i := range ms {
		row := make(map[string]any, len(meta.Columns))
		for j, c := range meta.Columns {
			row[c] = meta.Value(ms[i], j)
		}
		out[i] = row
	}
	return out, nil
}

// RawOne is Raw for one model.
func (f *Factory[T]) RawOne(ctx context.Context, states ...any) (map[string]any, error) {
	rows, err := f.Count(1).Raw(ctx, states...)
	if err != nil {
		return nil, err
	}
	return rows[0], nil
}

// Insert makes the models and inserts them in one statement, without
// model events and without returning them (the source's insert): the
// timestamps and unique IDs are filled, an incrementing key is left to
// the database, and read-only columns are left out.
func (f *Factory[T]) Insert(ctx context.Context, states ...any) error {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return err
	}
	ms, err := f.Make(ctx, states...)
	if err != nil || len(ms) == 0 {
		return err
	}
	ctx, _ = f.begin(ctx)
	skip := map[string]bool{}
	for _, c := range meta.ReadOnly {
		skip[c] = true
	}
	unique := map[string]bool{}
	if meta.UniqueIDs != "" {
		cols := meta.UniqueIDColumns
		if len(cols) == 0 {
			cols = []string{meta.PrimaryKey}
		}
		for _, c := range cols {
			unique[c] = true
		}
	}
	now := strata.FreshTimestamp(ctx)
	rows := make([]map[string]any, len(ms))
	for i := range ms {
		row := make(map[string]any, len(meta.Columns))
		for j, c := range meta.Columns {
			if skip[c] {
				continue
			}
			v := meta.Value(ms[i], j)
			switch {
			case c == meta.PrimaryKey && meta.Incrementing && isZero(v):
				continue
			case unique[c] && isZero(v):
				v = strata.NewUniqueID[T]()
			case meta.Timestamps && (c == meta.CreatedAt || c == meta.UpdatedAt) && isZero(v):
				v = now
			}
			row[c] = v
		}
		rows[i] = row
	}
	return strata.Query[T](ctx).Insert(ctx, rows...)
}

// isZero reports whether a column value is unset.
func isZero(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case int64:
		return x == 0
	case int:
		return x == 0
	case int32:
		return x == 0
	case uint64:
		return x == 0
	case string:
		return x == ""
	case interface{ IsZero() bool }:
		return x.IsZero()
	}
	return false
}
