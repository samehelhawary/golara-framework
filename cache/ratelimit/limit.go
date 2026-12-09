package ratelimit

import (
	"math"
	stdhttp "net/http"
	"strconv"
	"time"

	"github.com/samehelhawary/golara-framework/http"
)

// Limit describes one rate limit: at most MaxAttempts hits per Decay for
// the key. Limits are values; the builder methods return modified copies.
type Limit struct {
	// Key identifies who is limited, for example a user ID or an IP.
	Key string
	// MaxAttempts is the number of hits allowed per window.
	MaxAttempts int
	// Decay is the length of the window.
	Decay time.Duration
	// AfterFunc, when set, decides from the response status whether the
	// request counts as a hit. Without it every request counts.
	AfterFunc func(status int) bool
	// ResponseFunc, when set, builds the response for a limited request
	// instead of the default 429 error. headers holds the rate limit
	// headers.
	ResponseFunc func(c *http.Ctx, headers stdhttp.Header) error

	unlimited bool
}

// NewLimit returns a limit of maxAttempts hits per decay for key.
func NewLimit(key string, maxAttempts int, decay time.Duration) Limit {
	return Limit{Key: key, MaxAttempts: maxAttempts, Decay: decay}
}

func decayOf(unit time.Duration, n []int) time.Duration {
	if len(n) > 0 {
		return unit * time.Duration(n[0])
	}
	return unit
}

// PerSecond allows maxAttempts hits per second, or per decaySeconds.
func PerSecond(maxAttempts int, decaySeconds ...int) Limit {
	return Limit{MaxAttempts: maxAttempts, Decay: decayOf(time.Second, decaySeconds)}
}

// PerMinute allows maxAttempts hits per minute, or per decayMinutes.
func PerMinute(maxAttempts int, decayMinutes ...int) Limit {
	return Limit{MaxAttempts: maxAttempts, Decay: decayOf(time.Minute, decayMinutes)}
}

// PerMinutes allows maxAttempts hits every decayMinutes minutes.
func PerMinutes(decayMinutes, maxAttempts int) Limit {
	return Limit{MaxAttempts: maxAttempts, Decay: time.Duration(decayMinutes) * time.Minute}
}

// PerHour allows maxAttempts hits per hour, or per decayHours.
func PerHour(maxAttempts int, decayHours ...int) Limit {
	return Limit{MaxAttempts: maxAttempts, Decay: decayOf(time.Hour, decayHours)}
}

// PerDay allows maxAttempts hits per day, or per decayDays.
func PerDay(maxAttempts int, decayDays ...int) Limit {
	return Limit{MaxAttempts: maxAttempts, Decay: decayOf(24*time.Hour, decayDays)}
}

// None returns a limit that never limits. A named limiter that returns it
// makes the throttle middleware pass the request straight through.
func None() Limit {
	return Limit{MaxAttempts: math.MaxInt, Decay: time.Minute, unlimited: true}
}

// Unlimited reports whether l is the result of None.
func (l Limit) Unlimited() bool { return l.unlimited }

// By returns a copy of l with the given key.
func (l Limit) By(key string) Limit {
	l.Key = key
	return l
}

// After returns a copy of l that counts a request only when fn returns
// true for its response status.
func (l Limit) After(fn func(status int) bool) Limit {
	l.AfterFunc = fn
	return l
}

// Response returns a copy of l that renders limited requests with fn.
func (l Limit) Response(fn func(c *http.Ctx, headers stdhttp.Header) error) Limit {
	l.ResponseFunc = fn
	return l
}

// FallbackKey returns the key used when several limits of one named
// limiter share a key: it adds the attempts and decay so they stay apart.
func (l Limit) FallbackKey() string {
	prefix := ""
	if l.Key != "" {
		prefix = l.Key + ":"
	}
	return prefix + "attempts:" + strconv.Itoa(l.MaxAttempts) + ":decay:" + strconv.Itoa(int(l.Decay/time.Second))
}
