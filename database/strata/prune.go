package strata

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// A model is prunable when its pointer type declares one of
//
//	func (*Post) Prunable(q *strata.Q[*Post]) *strata.Q[*Post]     // the source's Prunable
//	func (*Post) MassPrunable(q *strata.Q[*Post]) *strata.Q[*Post] // the source's MassPrunable
//
// returning the query of the models to prune. Prunable models are loaded
// and deleted one by one, so their events fire, after an optional
// Pruning(ctx) error hook; MassPrunable models are deleted with bulk
// queries. Models that soft delete are force deleted.
type (
	prunableModel[T any]     interface{ Prunable(q *Q[T]) *Q[T] }
	massPrunableModel[T any] interface{ MassPrunable(q *Q[T]) *Q[T] }
	pruningHook              interface {
		Pruning(ctx context.Context) error
	}
	prunableChunkSize interface{ PrunableChunkSize() int }
)

// DefaultPruneChunk is the chunk size of Prune when none is given (the
// --chunk default of the source framework's model:prune).
const DefaultPruneChunk = 1000

// IsPrunable reports whether models of type T are prunable or mass
// prunable.
func IsPrunable[T any]() bool {
	var m any = *new(T)
	_, ok := m.(prunableModel[T])
	_, mass := m.(massPrunableModel[T])
	return ok || mass
}

// prunableQuery returns the model's prune query (trashed rows included for
// a model that soft deletes) and whether it is mass prunable.
func prunableQuery[T any](ctx context.Context) (*Q[T], bool, error) {
	var m any = *new(T)
	q := Query[T](ctx)
	var mass bool
	switch p := m.(type) {
	case massPrunableModel[T]:
		q, mass = p.MassPrunable(q), true
	case prunableModel[T]:
		q = p.Prunable(q)
	default:
		return nil, false, errors.New("strata: " + modelName[T]() + " is not prunable; declare Prunable or MassPrunable")
	}
	if q == nil {
		return nil, false, errors.New("strata: the prune query of " + modelName[T]() + " is nil")
	}
	if q.meta != nil && q.meta.SoftDelete != "" {
		q.WithTrashed()
	}
	return q, mass, q.Err()
}

// modelName returns the model name of T for messages.
func modelName[T any]() string {
	if meta, err := MetaOf[T](); err == nil {
		return meta.Name
	}
	return strings.TrimPrefix(fmt.Sprintf("%T", *new(T)), "*")
}

// PruneOptions configures Prune. The zero value prunes with the default
// chunk size and reports no progress.
type PruneOptions struct {
	// Chunk is how many models are deleted at a time; 0 is the model's
	// PrunableChunkSize, or DefaultPruneChunk.
	Chunk int
	// Progress, when not nil, receives the running total after each
	// chunk.
	Progress func(total int64)
}

// Prune deletes the models of type T matched by its Prunable or
// MassPrunable query, a chunk at a time, and returns how many it deleted
// (the source framework's pruneAll). A per-model error does not stop the
// pruning: the errors are joined and returned with the total.
func Prune[T any](ctx context.Context, opts PruneOptions) (int64, error) {
	chunk, progress := opts.Chunk, opts.Progress
	if chunk <= 0 {
		chunk = DefaultPruneChunk
		var zero T
		if c, ok := any(zero).(prunableChunkSize); ok && c.PrunableChunkSize() > 0 {
			chunk = c.PrunableChunkSize()
		}
	}
	q, mass, err := prunableQuery[T](ctx)
	if err != nil {
		return 0, err
	}
	if mass {
		return massPrune(ctx, q, chunk, progress)
	}
	var (
		total int64
		errs  []error
	)
	_, err = q.ChunkByID(ctx, chunk, func(models []T, _ int) error {
		for i := range models {
			if err := pruneOne(ctx, models[i]); err != nil {
				errs = append(errs, err)
				continue
			}
			total++
		}
		if progress != nil {
			progress(total)
		}
		return nil
	})
	if err != nil {
		errs = append(errs, err)
	}
	return total, errors.Join(errs...)
}

// pruneOne runs the Pruning hook and deletes m, force deleting a model
// that soft deletes (the source framework's prune).
func pruneOne[T any](ctx context.Context, m T) error {
	if h, ok := any(m).(pruningHook); ok {
		if err := h.Pruning(ctx); err != nil {
			return err
		}
	}
	return ForceDelete(ctx, m)
}

// massPrune deletes the matching rows in bulk, at most chunk rows per
// query unless the query has its own limit, until none is left.
func massPrune[T any](ctx context.Context, q *Q[T], chunk int, progress func(int64)) (int64, error) {
	if !q.b.Clauses().HasLimit {
		q.Limit(chunk)
	}
	var total int64
	for {
		var (
			n   int64
			err error
		)
		if q.meta.SoftDelete != "" {
			n, err = q.ForceDelete(ctx)
		} else {
			n, err = q.Delete(ctx)
		}
		if err != nil {
			return total, err
		}
		total += n
		if n == 0 {
			return total, nil
		}
		if progress != nil {
			progress(total)
		}
	}
}

// PrunableCount returns how many models Prune would delete (model:prune
// --pretend).
func PrunableCount[T any](ctx context.Context) (int64, error) {
	q, _, err := prunableQuery[T](ctx)
	if err != nil {
		return 0, err
	}
	return q.Count(ctx)
}

// PrunableModel is a registered prunable model type, for model:prune.
type PrunableModel struct {
	// Name is the model name (Meta.Name).
	Name string
	// Prune is Prune for the model type.
	Prune func(ctx context.Context, opts PruneOptions) (int64, error)
	// Count is PrunableCount for the model type.
	Count func(ctx context.Context) (int64, error)
}

// pruner is implemented by *Meta[T]; it reports the model type's
// PrunableModel when the type is prunable.
type pruner interface {
	prunableModel() (PrunableModel, bool)
}

func (meta *Meta[T]) prunableModel() (PrunableModel, bool) {
	if !IsPrunable[T]() {
		return PrunableModel{}, false
	}
	return PrunableModel{Name: meta.Name, Prune: Prune[T], Count: PrunableCount[T]}, true
}

// PrunableModels returns the registered model types that are prunable,
// sorted by name.
func PrunableModels() []PrunableModel {
	metasMu.RLock()
	var out []PrunableModel
	for _, m := range metas {
		if p, ok := m.(pruner); ok {
			if pm, ok := p.prunableModel(); ok {
				out = append(out, pm)
			}
		}
	}
	metasMu.RUnlock()
	slices.SortFunc(out, func(a, b PrunableModel) int { return cmp.Compare(a.Name, b.Name) })
	return out
}
