package factory

import (
	"context"
	"fmt"
	"slices"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/database/strata"
)

// Child is a child relationship of model P, created after each P is
// saved: build one with Children or Attached and pass it to Has.
type Child[P any] interface {
	createFor(ctx context.Context, r *run, p P) error
}

// Owner is a parent relationship of model P, resolved before each P is
// saved: build one with Parent or MorphParent and pass it to For.
type Owner[P any] interface {
	// relation identifies the relation, so a later parent of the same
	// relation replaces an earlier one.
	relation() any
	// values returns P's foreign key values for the relation.
	values(m P) []any
	apply(ctx context.Context, r *run, m P) error
}

// columnValue returns column name of m, or nil.
func columnValue[T any](m T, name string) any {
	meta, err := strata.MetaOf[T]()
	if err != nil {
		return nil
	}
	if i := slices.Index(meta.Columns, name); i >= 0 {
		return meta.Value(m, i)
	}
	return nil
}

// --- children ----------------------------------------------------------------

type children[P, C any] struct {
	rel *strata.Relation[P, C]
	f   *Factory[C]
}

// Children creates f's models as children of each parent through rel, a
// hasOne, hasMany, morphOne or morphMany relation (which sets their
// foreign key, and the morph type) or a belongsToMany-style relation
// (which attaches them): the source's has().
func Children[P, C any](rel *strata.Relation[P, C], f *Factory[C]) Child[P] {
	return &children[P, C]{rel: rel, f: f}
}

func (c *children[P, C]) createFor(ctx context.Context, r *run, p P) error {
	if err := c.rel.Resolve(); err != nil {
		return err
	}
	ctx, _ = c.f.begin(ctx)
	switch c.rel.Kind {
	case strata.HasOne, strata.HasMany, strata.MorphOne, strata.MorphMany:
		cols := []string{c.rel.ForeignKey}
		if c.rel.Kind == strata.MorphOne || c.rel.Kind == strata.MorphMany {
			cols = []string{c.rel.MorphID, c.rel.MorphType}
		}
		template, err := strata.RelMake(ctx, c.rel, p, nil)
		if err != nil {
			return err
		}
		attrs := make(map[string]any, len(cols))
		for _, col := range cols {
			attrs[col] = columnValue(template, col)
		}
		_, err = c.f.createModels(ctx, r, c.f.size(), p, nil, func(m C) error {
			return strata.ForceFill(m, attrs)
		}, cols)
		return err
	case strata.BelongsToMany, strata.MorphToMany, strata.MorphedByMany:
		ms, err := c.f.createModels(ctx, r, c.f.size(), p, nil, nil, nil)
		if err != nil {
			return err
		}
		for i := range ms {
			if err := c.rel.Attach(ctx, p, ms[i]); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("factory: Children: relation %q is a %s relation", c.rel.Name, c.rel.Kind)
}

type attached[P, C any] struct {
	rel    *strata.Relation[P, C]
	f      *Factory[C]
	models []C
	pivot  func(p P, i int) map[string]any
}

// Attached attaches models to each parent through rel, a belongsToMany,
// morphToMany or morphedByMany relation (the source's hasAttached). src
// is a *Factory[C], whose models are created per parent, or existing
// models: a C or a []C. pivot, optional, gives the pivot columns:
// a map[string]any, a func(p P) map[string]any, or a []map[string]any
// sequence cycled per attachment (which also sets an uncounted factory's
// count to its length, as in the source).
func Attached[P, C any](rel *strata.Relation[P, C], src any, pivot ...any) Child[P] {
	a := &attached[P, C]{rel: rel}
	switch v := src.(type) {
	case *Factory[C]:
		a.f = v
	case C:
		a.models = []C{v}
	case []C:
		a.models = v
	default:
		return failChild[P](fmt.Errorf("factory: Attached: unsupported source %T", src))
	}
	if len(pivot) > 0 {
		switch v := pivot[0].(type) {
		case nil:
		case map[string]any:
			a.pivot = func(P, int) map[string]any { return v }
		case func(P) map[string]any:
			a.pivot = func(p P, _ int) map[string]any { return v(p) }
		case []map[string]any:
			if len(v) > 0 {
				var index atomic.Int64
				a.pivot = func(P, int) map[string]any {
					i := int(index.Add(1) - 1)
					return v[i%len(v)]
				}
				if a.f != nil && !a.f.counted {
					a.f = a.f.Count(len(v))
				}
			}
		default:
			return failChild[P](fmt.Errorf("factory: Attached: unsupported pivot %T", pivot[0]))
		}
	}
	return a
}

func (a *attached[P, C]) createFor(ctx context.Context, r *run, p P) error {
	if err := a.rel.Resolve(); err != nil {
		return err
	}
	models := a.models
	if a.f != nil {
		cctx, _ := a.f.begin(ctx)
		ms, err := a.f.createModels(cctx, r, a.f.size(), p, nil, nil, nil)
		if err != nil {
			return err
		}
		models = ms
	}
	for i, m := range models {
		var attrs []map[string]any
		if a.pivot != nil {
			attrs = []map[string]any{a.pivot(p, i)}
		}
		if err := a.rel.Attach(ctx, p, m, attrs...); err != nil {
			return err
		}
	}
	return nil
}

type failedChild[P any] struct{ err error }

func failChild[P any](err error) Child[P] { return failedChild[P]{err} }

func (c failedChild[P]) createFor(context.Context, *run, P) error { return c.err }

// --- parents -----------------------------------------------------------------

type parent[P, R any] struct {
	rel   *strata.Relation[P, R]
	f     *Factory[R]
	model R
	err   error
}

// Parent sets each model's parent through rel, a belongsTo relation (the
// source's for()). src is a *Factory[R], which creates one parent per
// top-level call shared by all its models unless Recycle provides one,
// or an existing model (an R).
func Parent[P, R any](rel *strata.Relation[P, R], src any) Owner[P] {
	p := &parent[P, R]{rel: rel}
	switch v := src.(type) {
	case *Factory[R]:
		p.f = v
	case R:
		p.model = v
	default:
		p.err = fmt.Errorf("factory: Parent: unsupported source %T", src)
	}
	return p
}

func (p *parent[P, R]) relation() any { return p.rel }

func (p *parent[P, R]) values(m P) []any {
	if p.rel.Resolve() != nil {
		return nil
	}
	return []any{columnValue(m, p.rel.ForeignKey)}
}

// keyColumns returns the column the parent sets.
func (p *parent[P, R]) keyColumns() []string {
	if p.rel.Resolve() != nil {
		return nil
	}
	return []string{p.rel.ForeignKey}
}

func (p *parent[P, R]) apply(ctx context.Context, r *run, m P) error {
	if p.err != nil {
		return p.err
	}
	if err := p.rel.Resolve(); err != nil {
		return err
	}
	if p.rel.Kind != strata.BelongsTo {
		return fmt.Errorf("factory: Parent: relation %q is a %s relation, not belongsTo", p.rel.Name, p.rel.Kind)
	}
	owner, err := resolveOwner(ctx, r, p, p.f, p.model)
	if err != nil {
		return err
	}
	return p.rel.Associate(m, owner)
}

type morphParent[P, M any] struct {
	rel   *strata.Relation[P, *strata.Morph]
	f     *Factory[M]
	model M
	err   error
}

// MorphParent sets each model's morphTo parent through rel to a model of
// type M (the source's for() on a morphTo relation): src is a
// *Factory[M] or an M, as for Parent. M must have a morph alias.
func MorphParent[P, M any](rel *strata.Relation[P, *strata.Morph], src any) Owner[P] {
	p := &morphParent[P, M]{rel: rel}
	switch v := src.(type) {
	case *Factory[M]:
		p.f = v
	case M:
		p.model = v
	default:
		p.err = fmt.Errorf("factory: MorphParent: unsupported source %T", src)
	}
	return p
}

func (p *morphParent[P, M]) relation() any { return p.rel }

func (p *morphParent[P, M]) values(m P) []any {
	if p.rel.Resolve() != nil {
		return nil
	}
	return []any{columnValue(m, p.rel.MorphType), columnValue(m, p.rel.MorphID)}
}

// keyColumns returns the columns the parent sets.
func (p *morphParent[P, M]) keyColumns() []string {
	if p.rel.Resolve() != nil {
		return nil
	}
	return []string{p.rel.MorphType, p.rel.MorphID}
}

func (p *morphParent[P, M]) apply(ctx context.Context, r *run, m P) error {
	if p.err != nil {
		return p.err
	}
	owner, err := resolveOwner(ctx, r, p, p.f, p.model)
	if err != nil {
		return err
	}
	return strata.RelAssociateMorph(p.rel, m, owner)
}

// resolveOwner returns the owner a parent relationship uses: the one it
// already resolved in this run, a recycled model, the given model, or a
// model created by its factory.
func resolveOwner[R any](ctx context.Context, r *run, key any, f *Factory[R], model R) (R, error) {
	if o, ok := r.parents[key]; ok {
		return o.(R), nil
	}
	var none R
	owner := model
	if any(owner) == any(none) {
		owner = recycled[R](r)
	}
	if any(owner) == any(none) {
		if f == nil {
			return none, fmt.Errorf("factory: parent relationship without a source")
		}
		m, err := f.CreateOne(ctx)
		if err != nil {
			return none, err
		}
		owner = m
	}
	r.parents[key] = owner
	return owner, nil
}

// recycled returns a random recycled model of type R, or nil.
func recycled[R any](r *run) R {
	var pool []R
	for _, x := range r.recycle {
		switch v := x.(type) {
		case R:
			pool = append(pool, v)
		case []R:
			pool = append(pool, v...)
		}
	}
	if len(pool) == 0 {
		return *new(R)
	}
	return pool[r.faker.IntN(len(pool))]
}
