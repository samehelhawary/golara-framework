package ratelimit

import (
	"context"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// NamedLimiter returns the limits that apply to a request.
type NamedLimiter func(c *http.Ctx) []Limit

// Limiter counts attempts in a Store and holds the named limiters.
// It is safe for concurrent use.
type Limiter struct {
	store Store

	mu    sync.RWMutex
	named map[string]NamedLimiter
}

// New returns a Limiter backed by store.
func New(store Store) *Limiter {
	return &Limiter{store: store, named: map[string]NamedLimiter{}}
}

// Store returns the store the limiter counts in.
func (l *Limiter) Store() Store { return l.store }

// For registers a named limiter, replacing any with the same name.
func (l *Limiter) For(name string, fn NamedLimiter) *Limiter {
	l.mu.Lock()
	l.named[name] = fn
	l.mu.Unlock()
	return l
}

// Limiter returns the named limiter, wrapped so that limits sharing a key
// are moved to their fallback keys, or false when none is registered.
func (l *Limiter) Limiter(name string) (NamedLimiter, bool) {
	l.mu.RLock()
	fn, ok := l.named[name]
	l.mu.RUnlock()
	if !ok || fn == nil {
		return nil, false
	}
	return func(c *http.Ctx) []Limit { return dedupeKeys(fn(c)) }, true
}

func dedupeKeys(limits []Limit) []Limit {
	if len(limits) < 2 {
		return limits
	}
	dup := map[string]bool{}
	seen := make(map[string]bool, len(limits))
	for _, lim := range limits {
		if seen[lim.Key] {
			dup[lim.Key] = true
		}
		seen[lim.Key] = true
	}
	if len(dup) == 0 {
		return limits
	}
	out := make([]Limit, len(limits))
	for i, lim := range limits {
		if dup[lim.Key] {
			lim.Key = lim.FallbackKey()
		}
		out[i] = lim
	}
	return out
}

// Attempt runs fn and records a hit unless key has used up maxAttempts.
// It reports whether fn ran; the error is fn's or the store's.
func (l *Limiter) Attempt(ctx context.Context, key string, maxAttempts int, decay time.Duration, fn func() error) (bool, error) {
	limited, err := l.TooManyAttempts(ctx, key, maxAttempts)
	if err != nil || limited {
		return false, err
	}
	ferr := fn()
	if _, err := l.Hit(ctx, key, decay); err != nil {
		return true, err
	}
	return true, ferr
}

// TooManyAttempts reports whether key has used up maxAttempts in its
// current window.
func (l *Limiter) TooManyAttempts(ctx context.Context, key string, maxAttempts int) (bool, error) {
	hits, _, err := l.store.Get(ctx, key)
	if err != nil {
		return false, err
	}
	return hits >= maxAttempts, nil
}

// Hit records one attempt for key and returns the attempts in its window.
func (l *Limiter) Hit(ctx context.Context, key string, decay time.Duration) (int, error) {
	return l.Increment(ctx, key, decay, 1)
}

// Increment adds amount attempts to key.
func (l *Limiter) Increment(ctx context.Context, key string, decay time.Duration, amount int) (int, error) {
	hits, _, err := l.store.Increment(ctx, key, amount, decay)
	return hits, err
}

// Decrement removes amount attempts from key.
func (l *Limiter) Decrement(ctx context.Context, key string, decay time.Duration, amount int) (int, error) {
	return l.Increment(ctx, key, decay, -amount)
}

// Attempts returns the attempts recorded for key in its window.
func (l *Limiter) Attempts(ctx context.Context, key string) (int, error) {
	hits, _, err := l.store.Get(ctx, key)
	return hits, err
}

// ResetAttempts clears the attempts of key.
func (l *Limiter) ResetAttempts(ctx context.Context, key string) error {
	return l.store.Forget(ctx, key)
}

// Remaining returns how many attempts key has left.
func (l *Limiter) Remaining(ctx context.Context, key string, maxAttempts int) (int, error) {
	hits, err := l.Attempts(ctx, key)
	return max(0, maxAttempts-hits), err
}

// RetriesLeft is an alias of Remaining.
func (l *Limiter) RetriesLeft(ctx context.Context, key string, maxAttempts int) (int, error) {
	return l.Remaining(ctx, key, maxAttempts)
}

// Clear removes the counter and window of key.
func (l *Limiter) Clear(ctx context.Context, key string) error {
	return l.store.Forget(ctx, key)
}

// AvailableIn returns the time until the window of key ends, rounded up
// to whole seconds; zero when key has no window.
func (l *Limiter) AvailableIn(ctx context.Context, key string) (time.Duration, error) {
	_, resetAt, err := l.store.Get(ctx, key)
	if err != nil || resetAt.IsZero() {
		return 0, err
	}
	d := resetAt.Sub(chrono.Now(ctx))
	if d <= 0 {
		return 0, nil
	}
	return (d + time.Second - 1).Truncate(time.Second), nil
}
