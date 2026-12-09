package support

import (
	"context"
	"errors"
	"time"
)

// RetryOption configures [Retry].
type RetryOption func(*retryConfig)

type retryConfig struct {
	backoff []time.Duration
	fixed   time.Duration
	fn      func(attempt int, err error) time.Duration
	when    func(error) bool
}

// SleepFor waits d between attempts.
func SleepFor(d time.Duration) RetryOption { return func(c *retryConfig) { c.fixed = d } }

// Backoff waits ds[i] after failed attempt i+1. Later attempts fall back to
// [SleepFor] (or no wait). When times passed to [Retry] is zero or less, it
// becomes len(ds)+1.
func Backoff(ds ...time.Duration) RetryOption {
	return func(c *retryConfig) { c.backoff = ds }
}

// SleepWith computes the wait after a failed attempt from its number and
// error. It takes priority over [SleepFor] but not over [Backoff] entries.
func SleepWith(fn func(attempt int, err error) time.Duration) RetryOption {
	return func(c *retryConfig) { c.fn = fn }
}

// RetryWhen retries only errors for which pred returns true; other errors
// are returned at once.
func RetryWhen(pred func(error) bool) RetryOption { return func(c *retryConfig) { c.when = pred } }

// Retry calls fn until it succeeds or times attempts have failed, sleeping
// between attempts through [Sleep]. Attempts are numbered from 1. It returns
// the last error, joined with ctx.Err() when ctx ends the retries early.
func Retry[T any](ctx context.Context, times int, fn func(attempt int) (T, error), opts ...RetryOption) (T, error) {
	var cfg retryConfig
	for _, o := range opts {
		o(&cfg)
	}
	if times <= 0 {
		times = len(cfg.backoff) + 1
	}
	for attempt := 1; ; attempt++ {
		v, err := fn(attempt)
		if err == nil {
			return v, nil
		}
		if attempt >= times || cfg.when != nil && !cfg.when(err) {
			return v, err
		}
		wait := cfg.fixed
		switch {
		case attempt-1 < len(cfg.backoff):
			wait = cfg.backoff[attempt-1]
		case cfg.fn != nil:
			wait = cfg.fn(attempt, err)
		}
		if wait > 0 {
			if serr := Sleep(ctx, wait); serr != nil {
				return v, errors.Join(err, serr)
			}
		} else if cerr := ctx.Err(); cerr != nil {
			return v, errors.Join(err, cerr)
		}
	}
}
