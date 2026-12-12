package bus

import (
	"context"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/str"
)

// BatchRepository stores batches, the source framework's
// BatchRepository. Batches it returns are linked to the dispatcher that
// reads them; implementations return plain values.
type BatchRepository interface {
	// Get returns up to limit batches, newest first; those older than the
	// batch before only when it is not empty.
	Get(ctx context.Context, limit int, before string) ([]*Batch, error)
	// Find returns the batch id, or nil.
	Find(ctx context.Context, id string) (*Batch, error)
	// Store creates an empty batch.
	Store(ctx context.Context, name string, options BatchOptions) (*Batch, error)
	// IncrementTotalJobs adds n jobs to the batch, all pending.
	IncrementTotalJobs(ctx context.Context, id string, n int) error
	// DecrementPendingJobs records the job jobID as successful.
	DecrementPendingJobs(ctx context.Context, id, jobID string) (UpdatedBatchJobCounts, error)
	// IncrementFailedJobs records the job jobID as failed.
	IncrementFailedJobs(ctx context.Context, id, jobID string) (UpdatedBatchJobCounts, error)
	// MarkAsFinished sets the batch's finish time.
	MarkAsFinished(ctx context.Context, id string) error
	// Cancel cancels the batch (and marks it finished).
	Cancel(ctx context.Context, id string) error
	// Delete removes the batch.
	Delete(ctx context.Context, id string) error
	// Transaction runs fn atomically where the store can.
	Transaction(ctx context.Context, fn func(ctx context.Context) error) error
}

// PrunableBatchRepository is a repository that can prune old batches.
type PrunableBatchRepository interface {
	BatchRepository
	// Prune deletes the finished batches finished before before.
	Prune(ctx context.Context, before time.Time) (int64, error)
	// PruneUnfinished deletes the unfinished batches created before before.
	PruneUnfinished(ctx context.Context, before time.Time) (int64, error)
	// PruneCancelled deletes the cancelled batches created before before.
	PruneCancelled(ctx context.Context, before time.Time) (int64, error)
}

// MemoryBatchRepository keeps batches in memory: for tests, and for
// applications whose jobs run in the process that dispatches them (the
// sync, background and deferred connections). The source framework has
// no such repository.
type MemoryBatchRepository struct {
	mu      sync.Mutex
	batches map[string]*Batch
	now     func() time.Time
}

// NewMemoryBatchRepository returns an empty repository.
func NewMemoryBatchRepository() *MemoryBatchRepository {
	return &MemoryBatchRepository{batches: map[string]*Batch{}, now: time.Now}
}

// WithClock sets the clock (time.Now by default).
func (r *MemoryBatchRepository) WithClock(now func() time.Time) *MemoryBatchRepository {
	if now != nil {
		r.now = now
	}
	return r
}

func (r *MemoryBatchRepository) clock() time.Time { return r.now().Truncate(time.Second) }

// cp copies a stored batch, so callers never share its slices.
func cp(b *Batch) *Batch {
	c := *b
	c.FailedJobIDs = slices.Clone(b.FailedJobIDs)
	c.d, c.repo = nil, nil
	return &c
}

// Get returns batches, newest first.
func (r *MemoryBatchRepository) Get(_ context.Context, limit int, before string) ([]*Batch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	ids := make([]string, 0, len(r.batches))
	for id := range r.batches {
		if before == "" || id < before {
			ids = append(ids, id)
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(ids)))
	if limit > 0 && len(ids) > limit {
		ids = ids[:limit]
	}
	out := make([]*Batch, len(ids))
	for i, id := range ids {
		out[i] = cp(r.batches[id])
	}
	return out, nil
}

// Find returns the batch id, or nil.
func (r *MemoryBatchRepository) Find(_ context.Context, id string) (*Batch, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.batches[id]; ok {
		return cp(b), nil
	}
	return nil, nil
}

// Store creates a batch with an ordered UUID, as the source does.
func (r *MemoryBatchRepository) Store(ctx context.Context, name string, options BatchOptions) (*Batch, error) {
	b := &Batch{ID: str.OrderedUUIDFor(ctx).String(), Name: name, FailedJobIDs: []string{}, Options: options, CreatedAt: r.clock()}
	r.mu.Lock()
	r.batches[b.ID] = b
	r.mu.Unlock()
	return cp(b), nil
}

func (r *MemoryBatchRepository) update(id string, fn func(b *Batch)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if b, ok := r.batches[id]; ok {
		fn(b)
	}
}

// IncrementTotalJobs adds n pending jobs.
func (r *MemoryBatchRepository) IncrementTotalJobs(_ context.Context, id string, n int) error {
	r.update(id, func(b *Batch) {
		b.TotalJobs += n
		b.PendingJobs += n
		b.FinishedAt = nil
	})
	return nil
}

// DecrementPendingJobs records a successful job.
func (r *MemoryBatchRepository) DecrementPendingJobs(_ context.Context, id, jobID string) (UpdatedBatchJobCounts, error) {
	var c UpdatedBatchJobCounts
	r.update(id, func(b *Batch) {
		b.PendingJobs--
		b.FailedJobIDs = slices.DeleteFunc(b.FailedJobIDs, func(s string) bool { return s == jobID })
		c = UpdatedBatchJobCounts{PendingJobs: b.PendingJobs, FailedJobs: b.FailedJobs}
	})
	return c, nil
}

// IncrementFailedJobs records a failed job.
func (r *MemoryBatchRepository) IncrementFailedJobs(_ context.Context, id, jobID string) (UpdatedBatchJobCounts, error) {
	var c UpdatedBatchJobCounts
	r.update(id, func(b *Batch) {
		b.FailedJobs++
		if !slices.Contains(b.FailedJobIDs, jobID) {
			b.FailedJobIDs = append(b.FailedJobIDs, jobID)
		}
		c = UpdatedBatchJobCounts{PendingJobs: b.PendingJobs, FailedJobs: b.FailedJobs}
	})
	return c, nil
}

// MarkAsFinished sets the finish time.
func (r *MemoryBatchRepository) MarkAsFinished(_ context.Context, id string) error {
	now := r.clock()
	r.update(id, func(b *Batch) { b.FinishedAt = &now })
	return nil
}

// Cancel cancels the batch.
func (r *MemoryBatchRepository) Cancel(_ context.Context, id string) error {
	now := r.clock()
	r.update(id, func(b *Batch) { b.CancelledAt, b.FinishedAt = &now, &now })
	return nil
}

// Delete removes the batch.
func (r *MemoryBatchRepository) Delete(_ context.Context, id string) error {
	r.mu.Lock()
	delete(r.batches, id)
	r.mu.Unlock()
	return nil
}

// Transaction runs fn; the memory repository has no rollback.
func (r *MemoryBatchRepository) Transaction(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (r *MemoryBatchRepository) prune(match func(b *Batch) bool) int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	var n int64
	for id, b := range r.batches {
		if match(b) {
			delete(r.batches, id)
			n++
		}
	}
	return n
}

// Prune deletes the batches finished before before.
func (r *MemoryBatchRepository) Prune(_ context.Context, before time.Time) (int64, error) {
	return r.prune(func(b *Batch) bool { return b.FinishedAt != nil && b.FinishedAt.Before(before) }), nil
}

// PruneUnfinished deletes the unfinished batches created before before.
func (r *MemoryBatchRepository) PruneUnfinished(_ context.Context, before time.Time) (int64, error) {
	return r.prune(func(b *Batch) bool { return b.FinishedAt == nil && b.CreatedAt.Before(before) }), nil
}

// PruneCancelled deletes the cancelled batches created before before.
func (r *MemoryBatchRepository) PruneCancelled(_ context.Context, before time.Time) (int64, error) {
	return r.prune(func(b *Batch) bool { return b.CancelledAt != nil && b.CreatedAt.Before(before) }), nil
}
