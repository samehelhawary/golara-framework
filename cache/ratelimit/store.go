package ratelimit

import (
	"context"
	"hash/maphash"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Store keeps the attempt counters. Implementations must be safe for
// concurrent use; Increment must be atomic.
type Store interface {
	// Increment adds amount to the counter of key and returns the new
	// count and the end of its window. When the key has no live window, a
	// new one starts now and lasts for decay.
	Increment(ctx context.Context, key string, amount int, decay time.Duration) (hits int, resetAt time.Time, err error)
	// Get returns the counter of key and the end of its window. A key with
	// no live window returns zero values.
	Get(ctx context.Context, key string) (hits int, resetAt time.Time, err error)
	// Forget removes the counter of key.
	Forget(ctx context.Context, key string) error
}

const (
	shardCount = 64
	// minSweep is the fewest new keys a shard takes between sweeps.
	minSweep = 64
)

type window struct {
	hits    int
	resetAt time.Time
}

type shard struct {
	mu      sync.Mutex
	windows map[string]window
	inserts int
	next    int // inserts before the next sweep
}

// MemoryStore is an in-process Store. It is sharded to keep lock
// contention low and drops expired windows as new keys arrive.
type MemoryStore struct {
	seed   maphash.Seed
	shards [shardCount]shard
}

// NewMemoryStore returns an empty MemoryStore. It reads the time from the
// clock carried by the context (see chrono.WithClock).
func NewMemoryStore() *MemoryStore {
	s := &MemoryStore{seed: maphash.MakeSeed()}
	for i := range s.shards {
		s.shards[i].windows = map[string]window{}
	}
	return s
}

func (s *MemoryStore) shard(key string) *shard {
	return &s.shards[maphash.String(s.seed, key)%shardCount]
}

// Increment implements Store.
func (s *MemoryStore) Increment(ctx context.Context, key string, amount int, decay time.Duration) (int, time.Time, error) {
	now := chrono.Now(ctx)
	sh := s.shard(key)
	sh.mu.Lock()
	w, ok := sh.windows[key]
	if !ok || !now.Before(w.resetAt) {
		w = window{resetAt: now.Add(decay)}
		if !ok {
			sh.inserts++
			// Sweep once the new keys match the size left by the last
			// sweep, so the cost per insert stays constant.
			if sh.inserts >= max(minSweep, sh.next) {
				for k, v := range sh.windows {
					if !now.Before(v.resetAt) {
						delete(sh.windows, k)
					}
				}
				sh.inserts = 0
				sh.next = len(sh.windows)
			}
		}
	}
	w.hits += amount
	sh.windows[key] = w
	sh.mu.Unlock()
	return w.hits, w.resetAt, nil
}

// Get implements Store.
func (s *MemoryStore) Get(ctx context.Context, key string) (int, time.Time, error) {
	now := chrono.Now(ctx)
	sh := s.shard(key)
	sh.mu.Lock()
	w, ok := sh.windows[key]
	sh.mu.Unlock()
	if !ok || !now.Before(w.resetAt) {
		return 0, time.Time{}, nil
	}
	return w.hits, w.resetAt, nil
}

// Forget implements Store.
func (s *MemoryStore) Forget(_ context.Context, key string) error {
	sh := s.shard(key)
	sh.mu.Lock()
	delete(sh.windows, key)
	sh.mu.Unlock()
	return nil
}

// Len returns the number of windows held, live or expired but not yet
// swept. It is meant for tests and metrics.
func (s *MemoryStore) Len() int {
	n := 0
	for i := range s.shards {
		sh := &s.shards[i]
		sh.mu.Lock()
		n += len(sh.windows)
		sh.mu.Unlock()
	}
	return n
}
