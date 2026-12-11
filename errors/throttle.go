package errors

import (
	"context"
	"encoding/hex"
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"sync"
	"time"
)

// ThrottleKeyPrefix starts the default rate limiter key of a throttled
// error, followed by its Go type, as the source framework's
// illuminate:foundation:exceptions:{class}.
const ThrottleKeyPrefix = "illuminate:foundation:exceptions:"

type throttleKind uint8

const (
	throttleNone throttleKind = iota
	throttleUnlimited
	throttleLottery
	throttleLimit
)

// Throttle is what a ThrottleUsing callback decides for an error: Unlimited,
// a Lottery, or a rate limit (PerMinute, ...). The zero Throttle makes no
// decision, the source framework's null: the next callback is asked.
type Throttle struct {
	kind        throttleKind
	win         func() bool
	key         string
	maxAttempts int
	decay       time.Duration
}

// Unlimited reports every error, the source framework's Limit::none().
func Unlimited() Throttle { return Throttle{kind: throttleUnlimited} }

// Lottery reports an error when win returns true, the source framework's
// Lottery: sample errors instead of reporting all of them.
func Lottery(win func() bool) Throttle { return Throttle{kind: throttleLottery, win: win} }

// Odds reports chances out of outOf errors at random, the source framework's
// Lottery::odds(chances, outOf).
func Odds(chances, outOf int) Throttle {
	return Lottery(func() bool { return outOf > 0 && rand.IntN(outOf) < chances })
}

// RateLimit reports at most maxAttempts errors per decay window, counted in
// the Handler's RateLimiter, the source framework's Limit.
func RateLimit(maxAttempts int, decay time.Duration) Throttle {
	return Throttle{kind: throttleLimit, maxAttempts: maxAttempts, decay: decay}
}

// PerSecond is RateLimit(maxAttempts, time.Second).
func PerSecond(maxAttempts int) Throttle { return RateLimit(maxAttempts, time.Second) }

// PerMinute is RateLimit(maxAttempts, time.Minute).
func PerMinute(maxAttempts int) Throttle { return RateLimit(maxAttempts, time.Minute) }

// PerHour is RateLimit(maxAttempts, time.Hour).
func PerHour(maxAttempts int) Throttle { return RateLimit(maxAttempts, time.Hour) }

// PerDay is RateLimit(maxAttempts, 24*time.Hour).
func PerDay(maxAttempts int) Throttle { return RateLimit(maxAttempts, 24*time.Hour) }

// By sets the rate limiter key, which is otherwise ThrottleKeyPrefix and the
// error's type, so that errors sharing a key share the limit.
func (t Throttle) By(key string) Throttle {
	t.key = key
	return t
}

// RateLimiter counts throttled reports. The cache rate limiter
// (*ratelimit.Limiter) implements it: Attempt runs fn and reports true
// unless key has used up maxAttempts in its decay window.
type RateLimiter interface {
	Attempt(ctx context.Context, key string, maxAttempts int, decay time.Duration, fn func() error) (bool, error)
}

// ThrottleUsing registers a callback that throttles reported errors of type
// T, the source framework's throttleUsing. The callbacks are asked in order;
// the first one that returns a non-zero Throttle decides. Errors no callback
// decides on are not throttled. A callback that panics, or a rate limiter
// that fails, lets the error be reported.
func ThrottleUsing[T error](h *Handler, fn func(ctx context.Context, err T) Throttle) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.throttles = append(h.throttles, func(ctx context.Context, err error) Throttle {
		t, ok := AsType[T](err)
		if !ok {
			return Throttle{}
		}
		return fn(ctx, t)
	})
}

// UseRateLimiter sets how the rate limiter for RateLimit throttles is
// resolved; it is called for each rate-limited report. An error resolving it
// lets the error be reported. Without one, the Handler counts in memory, for
// this process only.
func (h *Handler) UseRateLimiter(resolve func() (RateLimiter, error)) {
	h.mu.Lock()
	h.limiter = resolve
	h.mu.Unlock()
}

// HashThrottleKeys sets whether rate limiter keys are hashed (the default),
// as the source framework's $hashThrottleKeys. Golara hashes with 128-bit
// FNV-1a where the source uses xxh128.
func (h *Handler) HashThrottleKeys(hash bool) {
	h.mu.Lock()
	h.keepThrottleKeys = !hash
	h.mu.Unlock()
}

// throttled reports whether the throttle callbacks drop err, the throttle
// half of the source framework's shouldntReport. Failures report the error.
func (h *Handler) throttled(ctx context.Context, err error, callbacks []func(context.Context, error) Throttle,
	resolve func() (RateLimiter, error), keepKeys bool) (drop bool) {
	if len(callbacks) == 0 {
		return false
	}
	defer func() {
		if recover() != nil {
			drop = false
		}
	}()
	var t Throttle
	for _, cb := range callbacks {
		if t = cb(ctx, err); t.kind != throttleNone {
			break
		}
	}
	switch t.kind {
	case throttleLottery:
		return t.win == nil || !t.win()
	case throttleLimit:
		limiter, rerr := h.rateLimiter(resolve)
		if rerr != nil || limiter == nil {
			return false
		}
		key := t.key
		if key == "" {
			key = ThrottleKeyPrefix + fmt.Sprintf("%T", err)
		}
		if !keepKeys {
			sum := fnv.New128a()
			_, _ = sum.Write([]byte(key))
			key = hex.EncodeToString(sum.Sum(nil))
		}
		ok, aerr := limiter.Attempt(ctx, key, t.maxAttempts, t.decay, func() error { return nil })
		return aerr == nil && !ok
	}
	return false
}

func (h *Handler) rateLimiter(resolve func() (RateLimiter, error)) (RateLimiter, error) {
	if resolve != nil {
		return resolve()
	}
	h.localOnce.Do(func() { h.local = &memoryLimiter{hits: map[string]memoryWindow{}, now: time.Now} })
	return h.local, nil
}

// memoryLimiter is the process-local fixed-window limiter used when no
// RateLimiter is set.
type memoryLimiter struct {
	mu   sync.Mutex
	hits map[string]memoryWindow
	now  func() time.Time
}

type memoryWindow struct {
	count   int
	resetAt time.Time
}

func (l *memoryLimiter) Attempt(_ context.Context, key string, maxAttempts int, decay time.Duration, fn func() error) (bool, error) {
	l.mu.Lock()
	now := l.now()
	w, ok := l.hits[key]
	if !ok || !now.Before(w.resetAt) {
		w = memoryWindow{resetAt: now.Add(decay)}
		if !ok && len(l.hits) >= 1024 {
			for k, old := range l.hits {
				if !now.Before(old.resetAt) {
					delete(l.hits, k)
				}
			}
		}
	}
	if w.count >= maxAttempts {
		l.mu.Unlock()
		return false, nil
	}
	w.count++
	l.hits[key] = w
	l.mu.Unlock()
	return true, fn()
}
