package ratelimit

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Cache is the part of a cache store (cache.Store) the cache-backed
// counters use. Every cache.Store satisfies it.
type Cache interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error)
	Forget(ctx context.Context, key string) (bool, error)
	Increment(ctx context.Context, key string, by int64) (int64, error)
}

// CacheStore counts attempts in a cache store the way the source
// framework's RateLimiter does, so processes sharing the store share the
// limits: the hits under the cleaned key (CleanKey) and the end of the
// window, in Unix seconds, under key+":timer", both expiring with the
// window.
type CacheStore struct{ c Cache }

var _ Store = CacheStore{}

// NewCacheStore returns counters kept in c.
func NewCacheStore(c Cache) CacheStore { return CacheStore{c: c} }

// Cache returns the cache store.
func (s CacheStore) Cache() Cache { return s.c }

// Increment implements Store (RateLimiter::increment): the timer and a
// zero counter are added when missing, then the counter is incremented.
// A counter that expired between the two is stored again with the
// window's expiry.
func (s CacheStore) Increment(ctx context.Context, key string, amount int, decay time.Duration) (int, time.Time, error) {
	key = CleanKey(key)
	reset := chrono.Now(ctx).Add(decay)
	if _, err := s.c.Add(ctx, key+":timer", strconv.AppendInt(nil, reset.Unix(), 10), decay); err != nil {
		return 0, time.Time{}, err
	}
	added, err := s.c.Add(ctx, key, []byte("0"), decay)
	if err != nil {
		return 0, time.Time{}, err
	}
	n, err := s.c.Increment(ctx, key, int64(amount))
	if err != nil {
		return 0, time.Time{}, err
	}
	if !added && n == int64(amount) {
		if err := s.c.Put(ctx, key, strconv.AppendInt(nil, n, 10), decay); err != nil {
			return 0, time.Time{}, err
		}
	}
	_, at, err := s.timer(ctx, key)
	return int(n), at, err
}

func (s CacheStore) timer(ctx context.Context, key string) (bool, time.Time, error) {
	v, ok, err := s.c.Get(ctx, key+":timer")
	if err != nil || !ok {
		return false, time.Time{}, err
	}
	sec, err := strconv.ParseInt(string(v), 10, 64)
	if err != nil {
		return false, time.Time{}, nil //nolint:nilerr // a foreign value is no window
	}
	return true, time.Unix(sec, 0), nil
}

// Get implements Store. A counter without its timer belongs to no window:
// it is removed and counts as zero (RateLimiter::tooManyAttempts).
func (s CacheStore) Get(ctx context.Context, key string) (int, time.Time, error) {
	key = CleanKey(key)
	live, at, err := s.timer(ctx, key)
	if err != nil {
		return 0, time.Time{}, err
	}
	v, ok, err := s.c.Get(ctx, key)
	if err != nil || !ok {
		return 0, at, err
	}
	if !live {
		_, err := s.c.Forget(ctx, key)
		return 0, time.Time{}, err
	}
	n, err := strconv.Atoi(string(v))
	if err != nil {
		return 0, at, nil //nolint:nilerr // a foreign value counts as none
	}
	return n, at, nil
}

// Forget implements Store: it removes the counter and the timer
// (RateLimiter::clear).
func (s CacheStore) Forget(ctx context.Context, key string) error {
	key = CleanKey(key)
	if _, err := s.c.Forget(ctx, key); err != nil {
		return err
	}
	_, err := s.c.Forget(ctx, key+":timer")
	return err
}

// LazyStore resolves its Store on first use, for limiters built before
// the cache. A failed resolution is retried on the next call.
type LazyStore struct {
	resolve func() (Store, error)

	mu    sync.Mutex
	store atomic.Pointer[storeBox]
}

type storeBox struct{ s Store }

var _ Store = (*LazyStore)(nil)

// Lazy returns a Store that calls resolve once, on first use.
func Lazy(resolve func() (Store, error)) *LazyStore { return &LazyStore{resolve: resolve} }

// Store returns the resolved store.
func (l *LazyStore) Store() (Store, error) {
	if b := l.store.Load(); b != nil {
		return b.s, nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if b := l.store.Load(); b != nil {
		return b.s, nil
	}
	s, err := l.resolve()
	if err != nil {
		return nil, err
	}
	l.store.Store(&storeBox{s})
	return s, nil
}

// Increment implements Store.
func (l *LazyStore) Increment(ctx context.Context, key string, amount int, decay time.Duration) (int, time.Time, error) {
	s, err := l.Store()
	if err != nil {
		return 0, time.Time{}, err
	}
	return s.Increment(ctx, key, amount, decay)
}

// Get implements Store.
func (l *LazyStore) Get(ctx context.Context, key string) (int, time.Time, error) {
	s, err := l.Store()
	if err != nil {
		return 0, time.Time{}, err
	}
	return s.Get(ctx, key)
}

// Forget implements Store.
func (l *LazyStore) Forget(ctx context.Context, key string) error {
	s, err := l.Store()
	if err != nil {
		return err
	}
	return s.Forget(ctx, key)
}
