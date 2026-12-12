package factory

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// Factory makes models of type T. It is immutable: the builder methods
// return a new factory.
type Factory[T any] struct {
	def           func(f *F) T
	count         int
	counted       bool
	states        []state[T]
	named         map[string]state[T]
	has           []Child[T]
	parents       []Owner[T]
	afterMaking   []func(ctx context.Context, m T) error
	afterCreating []func(ctx context.Context, m T) error
	recycle       []any
	connection    string
	err           error
}

// state changes a made model.
type state[T any] func(f *F, m T) error

// New returns a factory whose definition returns a new model (the
// source's definition()).
func New[T any](definition func(f *F) T) *Factory[T] {
	return &Factory[T]{def: definition}
}

// clone returns a shallow copy whose slices can be appended to without
// affecting f.
func (f *Factory[T]) clone() *Factory[T] {
	c := *f
	c.states = slices.Clip(f.states)
	c.has = slices.Clip(f.has)
	c.parents = slices.Clip(f.parents)
	c.afterMaking = slices.Clip(f.afterMaking)
	c.afterCreating = slices.Clip(f.afterCreating)
	c.recycle = slices.Clip(f.recycle)
	return &c
}

// fail records the first builder error; terminal methods return it.
func (f *Factory[T]) fail(err error) *Factory[T] {
	c := f.clone()
	if c.err == nil {
		c.err = err
	}
	return c
}

// Count sets how many models Make and Create return (the source's count).
// Without it they make one; a count below 1 makes none.
func (f *Factory[T]) Count(n int) *Factory[T] {
	c := f.clone()
	c.count, c.counted = n, true
	return c
}

// Define names a state, applied later with State(name): the Go form of a
// state method on the source's factory classes.
func (f *Factory[T]) Define(name string, s any) *Factory[T] {
	st, err := f.toState(s)
	if err != nil {
		return f.fail(err)
	}
	c := f.clone()
	c.named = maps.Clone(f.named)
	if c.named == nil {
		c.named = map[string]state[T]{}
	}
	c.named[name] = st
	return c
}

// State adds states applied after the definition (the source's state);
// see the package documentation for the accepted forms.
func (f *Factory[T]) State(states ...any) *Factory[T] {
	c := f.clone()
	for _, s := range states {
		st, err := f.toState(s)
		if err != nil {
			return f.fail(err)
		}
		c.states = append(c.states, st)
	}
	return c
}

// PrependState adds a state applied before the other states.
func (f *Factory[T]) PrependState(s any) *Factory[T] {
	st, err := f.toState(s)
	if err != nil {
		return f.fail(err)
	}
	c := f.clone()
	c.states = append([]state[T]{st}, f.states...)
	return c
}

// Set adds a state setting one column (the source's set).
func (f *Factory[T]) Set(column string, value any) *Factory[T] {
	return f.State(map[string]any{column: value})
}

// Trashed adds a state that soft deletes the models: their soft-delete
// column is set to at, by default a day before now (the source's
// trashed()). The model must soft delete.
func (f *Factory[T]) Trashed(at ...time.Time) *Factory[T] {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return f.fail(err)
	}
	if meta.SoftDelete == "" {
		return f.fail(fmt.Errorf("factory: %s does not soft delete", meta.Name))
	}
	col := meta.SoftDelete
	return f.State(func(fk *F, m T) error {
		t := strata.FreshTimestamp(fk.ctx).Add(-24 * time.Hour)
		if len(at) > 0 {
			t = at[0]
		}
		return strata.ForceFill(m, map[string]any{col: t})
	})
}

// Seq tells a sequence step its position: Index counts every model the
// sequence has been applied to, Count is the number of steps.
type Seq struct {
	Index, Count int
}

// Sequence adds a state cycling through steps, one per model (the
// source's sequence). The position is shared by every call on the
// returned factory and the factories built from it.
func (f *Factory[T]) Sequence(steps ...any) *Factory[T] {
	if len(steps) == 0 {
		return f
	}
	list := make([]func(*F, Seq, T) error, len(steps))
	for i, s := range steps {
		st, err := f.toSeqStep(s)
		if err != nil {
			return f.fail(err)
		}
		list[i] = st
	}
	var index atomic.Int64
	return f.State(state[T](func(fk *F, m T) error {
		i := int(index.Add(1) - 1)
		return list[i%len(list)](fk, Seq{Index: i, Count: len(list)}, m)
	}))
}

// ForEachSequence is Sequence plus Count(len(steps)).
func (f *Factory[T]) ForEachSequence(steps ...any) *Factory[T] {
	return f.Sequence(steps...).Count(len(steps))
}

// CrossJoinSequence adds a sequence of every combination of one step from
// each group, in order (the source's crossJoinSequence):
//
//	f.CrossJoinSequence([]any{admin, member}, []any{active, banned})
//
// cycles through admin+active, admin+banned, member+active, member+banned.
func (f *Factory[T]) CrossJoinSequence(groups ...[]any) *Factory[T] {
	combos := [][]any{{}}
	for _, g := range groups {
		var next [][]any
		for _, c := range combos {
			for _, s := range g {
				next = append(next, append(slices.Clip(c), s))
			}
		}
		combos = next
	}
	steps := make([]any, len(combos))
	for i, combo := range combos {
		parts := make([]func(*F, Seq, T) error, len(combo))
		for j, s := range combo {
			st, err := f.toSeqStep(s)
			if err != nil {
				return f.fail(err)
			}
			parts[j] = st
		}
		steps[i] = func(fk *F, s Seq, m T) error {
			for _, p := range parts {
				if err := p(fk, s, m); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return f.Sequence(steps...)
}

// AfterMaking adds a callback run on every made model (the source's
// afterMaking); Create runs it before saving. An error it returns stops
// Make or Create, which returns it.
func (f *Factory[T]) AfterMaking(fn func(ctx context.Context, m T) error) *Factory[T] {
	c := f.clone()
	c.afterMaking = append(c.afterMaking, fn)
	return c
}

// AfterCreating adds a callback run on every created model after it and
// its children are saved (the source's afterCreating). For a model created
// through Has, ParentOf(ctx) returns the parent.
func (f *Factory[T]) AfterCreating(fn func(ctx context.Context, m T) error) *Factory[T] {
	c := f.clone()
	c.afterCreating = append(c.afterCreating, fn)
	return c
}

// WithoutAfterMaking removes the AfterMaking callbacks.
func (f *Factory[T]) WithoutAfterMaking() *Factory[T] {
	c := f.clone()
	c.afterMaking = nil
	return c
}

// WithoutAfterCreating removes the AfterCreating callbacks.
func (f *Factory[T]) WithoutAfterCreating() *Factory[T] {
	c := f.clone()
	c.afterCreating = nil
	return c
}

// Has adds child relationships created after each model is saved (the
// source's has and hasAttached); build them with Children and Attached.
func (f *Factory[T]) Has(children ...Child[T]) *Factory[T] {
	c := f.clone()
	c.has = append(c.has, children...)
	return c
}

// For adds parent relationships resolved before each model is saved (the
// source's for); build them with Parent and MorphParent.
func (f *Factory[T]) For(parents ...Owner[T]) *Factory[T] {
	c := f.clone()
	c.parents = append(c.parents, parents...)
	return c
}

// Recycle provides models (*M, M, []M or []*M values) that parent
// relationships of this factory and of the factories it uses pick from
// instead of creating new parents (the source's recycle).
func (f *Factory[T]) Recycle(models ...any) *Factory[T] {
	c := f.clone()
	c.recycle = append(c.recycle, models...)
	return c
}

// Connection makes the factory read and write on the named connection,
// for models that do not name their own.
func (f *Factory[T]) Connection(name string) *Factory[T] {
	c := f.clone()
	c.connection = name
	return c
}

// toState normalizes a state value.
func (f *Factory[T]) toState(s any) (state[T], error) {
	switch v := s.(type) {
	case nil:
		return func(*F, T) error { return nil }, nil
	case state[T]:
		return v, nil
	case func(T):
		return func(_ *F, m T) error { v(m); return nil }, nil
	case func(*F, T):
		return func(fk *F, m T) error { v(fk, m); return nil }, nil
	case func(*F, T) error:
		return v, nil
	case map[string]any:
		attrs := maps.Clone(v)
		return func(_ *F, m T) error { return strata.ForceFill(m, attrs) }, nil
	case string:
		st, ok := f.named[v]
		if !ok {
			return nil, fmt.Errorf("factory: undefined state %q", v)
		}
		return st, nil
	}
	return nil, fmt.Errorf("factory: unsupported state %T", s)
}

// toSeqStep normalizes a sequence step.
func (f *Factory[T]) toSeqStep(s any) (func(*F, Seq, T) error, error) {
	switch v := s.(type) {
	case func(Seq, T):
		return func(_ *F, q Seq, m T) error { v(q, m); return nil }, nil
	case func(*F, Seq, T) error:
		return v, nil
	}
	st, err := f.toState(s)
	if err != nil {
		return nil, err
	}
	return func(fk *F, _ Seq, m T) error { return st(fk, m) }, nil
}
