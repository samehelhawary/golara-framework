package middleware

import (
	"context"
	"crypto/md5" //nolint:gosec // the source framework's key hash, not for security
	"encoding/hex"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/queue"
)

// limiterFor returns a rate limiter counting in the job manager's cache.
func limiterFor(job *queue.Job) (*ratelimit.Limiter, error) {
	s, err := job.Manager().Cache()
	if err != nil {
		return nil, err
	}
	return ratelimit.New(ratelimit.NewCacheStore(s)), nil
}

// keyedLimit is a limit with its counter key.
type keyedLimit struct {
	key   string
	limit ratelimit.Limit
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
	redis        bool   // RateLimitedWithRedis
	connection   string // its Redis connection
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
	var ks []keyedLimit
	for _, lim := range limits {
		if lim.Unlimited() {
			continue
		}
		sum := md5.Sum([]byte(l.name + lim.Key)) //nolint:gosec // the source's key hash
		ks = append(ks, keyedLimit{hex.EncodeToString(sum[:]), lim})
	}
	if len(ks) == 0 {
		return next(ctx)
	}
	if l.redis {
		return l.handleRedis(ctx, job, next, ks)
	}
	rl, err := limiterFor(job)
	if err != nil {
		return err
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
