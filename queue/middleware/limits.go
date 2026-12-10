package middleware

import (
	"context"
	"crypto/md5" //nolint:gosec // the source framework's key hash, not for security
	"encoding/hex"
	"strconv"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// cacheCounters counts rate limit hits in a cache store the way the
// source framework's RateLimiter does: the hits under key and the end of
// the window under key+":timer", both expiring with the window, so that
// workers sharing the store share the counters.
type cacheCounters struct{ s cache.Store }

func (c cacheCounters) Increment(ctx context.Context, key string, amount int, decay time.Duration) (int, time.Time, error) {
	reset := chrono.Now(ctx).Add(decay)
	if _, err := c.s.Add(ctx, key+":timer", []byte(strconv.FormatInt(reset.Unix(), 10)), decay); err != nil {
		return 0, time.Time{}, err
	}
	if _, err := c.s.Add(ctx, key, []byte("0"), decay); err != nil {
		return 0, time.Time{}, err
	}
	n, err := c.s.Increment(ctx, key, int64(amount))
	if err != nil {
		return 0, time.Time{}, err
	}
	_, at, err := c.timer(ctx, key)
	return int(n), at, err
}

func (c cacheCounters) timer(ctx context.Context, key string) (bool, time.Time, error) {
	v, ok, err := c.s.Get(ctx, key+":timer")
	if err != nil || !ok {
		return false, time.Time{}, err
	}
	sec, err := strconv.ParseInt(string(v), 10, 64)
	if err != nil {
		return false, time.Time{}, nil //nolint:nilerr // a foreign value is no window
	}
	return true, time.Unix(sec, 0), nil
}

func (c cacheCounters) Get(ctx context.Context, key string) (int, time.Time, error) {
	live, at, err := c.timer(ctx, key)
	if err != nil || !live {
		return 0, time.Time{}, err
	}
	v, ok, err := c.s.Get(ctx, key)
	if err != nil || !ok {
		return 0, at, err
	}
	n, err := strconv.Atoi(string(v))
	if err != nil {
		return 0, at, nil //nolint:nilerr // a foreign value counts as none
	}
	return n, at, nil
}

func (c cacheCounters) Forget(ctx context.Context, key string) error {
	if _, err := c.s.Forget(ctx, key); err != nil {
		return err
	}
	_, err := c.s.Forget(ctx, key+":timer")
	return err
}

// limiterFor returns a rate limiter counting in the job manager's cache.
func limiterFor(job *queue.Job) (*ratelimit.Limiter, error) {
	s, err := job.Manager().Cache()
	if err != nil {
		return nil, err
	}
	return ratelimit.New(cacheCounters{s: s}), nil
}

// JobLimiter returns the limits that apply to a job, for RateLimited;
// none (or ratelimit.None()) means no limit.
type JobLimiter func(ctx context.Context, job queue.Handler) []ratelimit.Limit

var limiters = struct {
	sync.RWMutex
	named map[string]JobLimiter
}{named: map[string]JobLimiter{}}

// For registers the named job limiter used by RateLimited(name), the
// source framework's RateLimiter::for. It is process-wide: register
// limiters at boot.
func For(name string, fn JobLimiter) {
	limiters.Lock()
	limiters.named[name] = fn
	limiters.Unlock()
}

// Forget removes the named job limiter.
func Forget(name string) {
	limiters.Lock()
	delete(limiters.named, name)
	limiters.Unlock()
}

func limiterNamed(name string) (JobLimiter, bool) {
	limiters.RLock()
	defer limiters.RUnlock()
	fn, ok := limiters.named[name]
	return fn, ok && fn != nil
}

// Limited is the source framework's RateLimited: a job over one of its
// named limiter's limits is released until the limit's window ends (or
// after ReleaseAfter), or deleted with DontRelease.
type Limited struct {
	name         string
	releaseAfter time.Duration
	release      bool
}

// RateLimited returns the middleware for the named limiter (For). A name
// without a limiter does not limit.
func RateLimited(name string) *Limited { return &Limited{name: name, release: true} }

// ReleaseAfter releases a limited job after d instead of when the window
// ends.
func (l *Limited) ReleaseAfter(d time.Duration) *Limited {
	l.releaseAfter = d
	return l
}

// DontRelease deletes a limited job instead of releasing it.
func (l *Limited) DontRelease() *Limited {
	l.release = false
	return l
}

// Handle runs the job when it is within its limits and counts the hit.
func (l *Limited) Handle(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	fn, ok := limiterNamed(l.name)
	if !ok {
		return next(ctx)
	}
	limits := fn(ctx, job.Instance())
	rl, err := limiterFor(job)
	if err != nil {
		return err
	}
	type keyed struct {
		key   string
		limit ratelimit.Limit
	}
	var ks []keyed
	for _, lim := range limits {
		if lim.Unlimited() {
			continue
		}
		sum := md5.Sum([]byte(l.name + lim.Key)) //nolint:gosec // the source's key hash
		ks = append(ks, keyed{hex.EncodeToString(sum[:]), lim})
	}
	if len(ks) == 0 {
		return next(ctx)
	}
	for _, k := range ks {
		over, err := rl.TooManyAttempts(ctx, k.key, k.limit.MaxAttempts)
		if err != nil {
			return err
		}
		if over {
			if !l.release {
				return nil
			}
			delay := l.releaseAfter
			if delay == 0 {
				in, err := rl.AvailableIn(ctx, k.key)
				if err != nil {
					return err
				}
				delay = in + 3*time.Second
			}
			return job.Release(ctx, delay)
		}
	}
	for _, k := range ks {
		if _, err := rl.Hit(ctx, k.key, k.limit.Decay); err != nil {
			return err
		}
	}
	return next(ctx)
}
