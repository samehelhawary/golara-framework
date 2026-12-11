package cache

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/events"
)

// ErrAllStoresFailed is returned by a failover store without stores.
var ErrAllStoresFailed = errors.New("cache: all failover cache stores failed")

// Failover tries its stores in order and uses the first that does not
// fail: the source framework's FailoverStore. When a store fails it
// dispatches CacheFailedOver (once while the store keeps failing) and
// tries the next; when all fail it returns the last error.
type Failover struct {
	names   []string
	resolve func(name string) (LockStore, error)
	events  *events.Dispatcher

	mu      sync.Mutex
	failing []string
}

var (
	_ LockStore   = (*Failover)(nil)
	_ LockFlusher = (*Failover)(nil)
	_ TagStore    = (*Failover)(nil)
)

// NewFailover returns a failover store over the stores names, resolved by
// resolve (Manager.Store), dispatching CacheFailedOver through d (may be
// nil).
func NewFailover(names []string, resolve func(name string) (LockStore, error), d *events.Dispatcher) *Failover {
	return &Failover{names: names, resolve: resolve, events: d}
}

// Stores returns the names of the stores, in order.
func (f *Failover) Stores() []string { return f.names }

// attempt is the source's attemptOnAllStores.
func attempt[R any](ctx context.Context, f *Failover, fn func(s LockStore) (R, error)) (R, error) {
	var (
		last   error
		failed []string
		zero   R
	)
	f.mu.Lock()
	prev := f.failing
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.failing = failed
		f.mu.Unlock()
	}()
	for _, name := range f.names {
		s, err := f.resolve(name)
		var r R
		if err == nil {
			if r, err = fn(s); err == nil {
				return r, nil
			}
		}
		last = err
		failed = append(failed, name)
		if !slices.Contains(prev, name) && f.events != nil && events.Listening[CacheFailedOver](f.events) {
			_ = events.DispatchTo(ctx, f.events, CacheFailedOver{StoreName: name, Err: err})
		}
	}
	if last == nil {
		last = ErrAllStoresFailed
	}
	return zero, last
}

type none struct{}

func run(fn func(s LockStore) error) func(s LockStore) (none, error) {
	return func(s LockStore) (none, error) { return none{}, fn(s) }
}

// Get reads from the first working store.
func (f *Failover) Get(ctx context.Context, key string) ([]byte, bool, error) {
	type res struct {
		v  []byte
		ok bool
	}
	r, err := attempt(ctx, f, func(s LockStore) (res, error) {
		v, ok, err := s.Get(ctx, key)
		return res{v, ok}, err
	})
	return r.v, r.ok, err
}

// Many reads from the first working store.
func (f *Failover) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	return attempt(ctx, f, func(s LockStore) (map[string][]byte, error) { return s.Many(ctx, keys) })
}

// Put writes to the first working store.
func (f *Failover) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	_, err := attempt(ctx, f, run(func(s LockStore) error { return s.Put(ctx, key, value, ttl) }))
	return err
}

// PutMany writes to the first working store.
func (f *Failover) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	_, err := attempt(ctx, f, run(func(s LockStore) error { return s.PutMany(ctx, values, ttl) }))
	return err
}

// Add adds to the first working store.
func (f *Failover) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	return attempt(ctx, f, func(s LockStore) (bool, error) { return s.Add(ctx, key, value, ttl) })
}

// Forget removes from the first working store.
func (f *Failover) Forget(ctx context.Context, key string) (bool, error) {
	return attempt(ctx, f, func(s LockStore) (bool, error) { return s.Forget(ctx, key) })
}

// Increment increments in the first working store.
func (f *Failover) Increment(ctx context.Context, key string, by int64) (int64, error) {
	return attempt(ctx, f, func(s LockStore) (int64, error) { return s.Increment(ctx, key, by) })
}

// Decrement decrements in the first working store.
func (f *Failover) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	return attempt(ctx, f, func(s LockStore) (int64, error) { return s.Decrement(ctx, key, by) })
}

// Forever writes to the first working store.
func (f *Failover) Forever(ctx context.Context, key string, value []byte) error {
	_, err := attempt(ctx, f, run(func(s LockStore) error { return s.Forever(ctx, key, value) }))
	return err
}

// Touch touches in the first working store.
func (f *Failover) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	return attempt(ctx, f, func(s LockStore) (bool, error) { return s.Touch(ctx, key, ttl) })
}

// Flush flushes the first working store.
func (f *Failover) Flush(ctx context.Context) error {
	_, err := attempt(ctx, f, run(func(s LockStore) error { return s.Flush(ctx) }))
	return err
}

// TagSet returns a tag set of names kept in the failover store.
func (f *Failover) TagSet(names []string) TagSet { return NewTagSet(f, names) }

// FlushStaleTags prunes the tags of the first Redis store.
func (f *Failover) FlushStaleTags(ctx context.Context) error {
	for _, name := range f.names {
		s, err := f.resolve(name)
		if err != nil {
			continue
		}
		if r, ok := s.(*Redis); ok {
			return r.FlushStaleTags(ctx)
		}
	}
	return nil
}

// FlushLocks flushes the locks of every store that keeps them apart.
func (f *Failover) FlushLocks(ctx context.Context) error {
	var errs []error
	for _, name := range f.names {
		s, err := f.resolve(name)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if lf, ok := s.(LockFlusher); ok && lf.HasSeparateLockStore() {
			errs = append(errs, lf.FlushLocks(ctx))
		}
	}
	return errors.Join(errs...)
}

// HasSeparateLockStore reports true, as the source does.
func (f *Failover) HasSeparateLockStore() bool { return true }

// Lock returns a lock of the first store that resolves.
func (f *Failover) Lock(name string, ttl time.Duration, owner ...string) Lock {
	for _, n := range f.names {
		if s, err := f.resolve(n); err == nil {
			return s.Lock(name, ttl, owner...)
		}
	}
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(unsupportedLocks{}, name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (f *Failover) RestoreLock(name, owner string) Lock { return f.Lock(name, 0, owner) }
