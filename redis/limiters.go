package redis

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// ErrLimiterTimeout is returned when a limiter could not be acquired
// within its block timeout, the source framework's
// LimiterTimeoutException.
var ErrLimiterTimeout = errors.New("redis: limiter timeout")

// The source framework's DurationLimiter scripts. The window is a hash
// (start, end, count) at the limiter's key; KEYS[1] is the key, ARGV the
// current time with microseconds, the current Unix second, the decay in
// seconds and the attempts allowed per window.
var (
	durationAcquireScript = goredis.NewScript(`local function reset()
    redis.call('HMSET', KEYS[1], 'start', ARGV[2], 'end', ARGV[2] + ARGV[3], 'count', 1)
    return redis.call('EXPIRE', KEYS[1], ARGV[3] * 2)
end

if redis.call('EXISTS', KEYS[1]) == 0 then
    return {reset(), ARGV[2] + ARGV[3], ARGV[4] - 1}
end

if ARGV[1] >= redis.call('HGET', KEYS[1], 'start') and ARGV[1] <= redis.call('HGET', KEYS[1], 'end') then
    return {
        tonumber(redis.call('HINCRBY', KEYS[1], 'count', 1)) <= tonumber(ARGV[4]),
        redis.call('HGET', KEYS[1], 'end'),
        ARGV[4] - redis.call('HGET', KEYS[1], 'count')
    }
end

return {reset(), ARGV[2] + ARGV[3], ARGV[4] - 1}`)

	durationTooManyScript = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 0 then
    return {ARGV[2] + ARGV[3], tonumber(ARGV[4])}
end

if ARGV[1] >= redis.call('HGET', KEYS[1], 'start') and ARGV[1] <= redis.call('HGET', KEYS[1], 'end') then
    return {
        redis.call('HGET', KEYS[1], 'end'),
        ARGV[4] - redis.call('HGET', KEYS[1], 'count')
    }
end

return {ARGV[2] + ARGV[3], tonumber(ARGV[4])}`)

	// The source framework's ConcurrencyLimiter scripts: the slots are
	// keys holding the owner's id; KEYS are the slots, ARGV the slot
	// prefix, the release time in seconds and the owner.
	funnelLockScript = goredis.NewScript(`for index, value in pairs(redis.call('mget', unpack(KEYS))) do
    if not value then
        redis.call('set', KEYS[index], ARGV[3], "EX", ARGV[2])
        return ARGV[1]..index
    end
end`)

	funnelReleaseScript = goredis.NewScript(`if redis.call('get', KEYS[1]) == ARGV[1]
then
    return redis.call('del', KEYS[1])
else
    return 0
end`)
)

// Window is the state of a DurationLimiter's window after a call.
type Window struct {
	// Acquired reports whether Acquire took a slot of the window.
	Acquired bool
	// DecaysAt is when the window ends.
	DecaysAt time.Time
	// Remaining is how many attempts the window has left, never negative.
	Remaining int
}

// DurationLimiter allows maxLocks acquisitions per decay window under a
// key, the source framework's DurationLimiter, with its Lua scripts and
// key layout, so PHP and Go processes share the limit. It is safe for
// concurrent use.
type DurationLimiter struct {
	conn     *Conn
	name     string
	maxLocks int
	decay    time.Duration
}

// NewDurationLimiter returns the limiter for name on conn. The key is
// conn.Key(name).
func NewDurationLimiter(conn *Conn, name string, maxLocks int, decay time.Duration) *DurationLimiter {
	return &DurationLimiter{conn: conn, name: name, maxLocks: maxLocks, decay: decay}
}

func (l *DurationLimiter) args(ctx context.Context) []any {
	now := chrono.Now(ctx)
	micro := float64(now.UnixMicro()) / 1e6
	return []any{
		strconv.FormatFloat(micro, 'f', -1, 64), now.Unix(),
		int64(l.decay / time.Second), l.maxLocks,
	}
}

// Acquire takes one attempt of the current window, starting a new window
// when there is none.
func (l *DurationLimiter) Acquire(ctx context.Context) (Window, error) {
	res, err := durationAcquireScript.Run(ctx, l.conn, []string{l.conn.Key(l.name)}, l.args(ctx)...).Slice()
	if err != nil {
		return Window{}, err
	}
	if len(res) != 3 {
		return Window{}, fmt.Errorf("redis: duration limiter: unexpected reply %v", res)
	}
	return Window{
		Acquired:  luaInt(res[0]) != 0,
		DecaysAt:  time.Unix(luaInt(res[1]), 0),
		Remaining: max(0, int(luaInt(res[2]))),
	}, nil
}

// TooManyAttempts reports whether the current window has no attempts
// left, without taking one.
func (l *DurationLimiter) TooManyAttempts(ctx context.Context) (bool, Window, error) {
	res, err := durationTooManyScript.Run(ctx, l.conn, []string{l.conn.Key(l.name)}, l.args(ctx)...).Slice()
	if err != nil {
		return false, Window{}, err
	}
	if len(res) != 2 {
		return false, Window{}, fmt.Errorf("redis: duration limiter: unexpected reply %v", res)
	}
	remaining := int(luaInt(res[1]))
	w := Window{DecaysAt: time.Unix(luaInt(res[0]), 0), Remaining: max(0, remaining)}
	return remaining <= 0, w, nil
}

// Clear removes the window.
func (l *DurationLimiter) Clear(ctx context.Context) error {
	return l.conn.Del(ctx, l.conn.Key(l.name)).Err()
}

// Block acquires an attempt, retrying every sleep until timeout has
// passed, then runs fn (when not nil). It returns ErrLimiterTimeout when
// no attempt could be acquired.
func (l *DurationLimiter) Block(ctx context.Context, timeout, sleep time.Duration, fn func(ctx context.Context) error) error {
	if err := blockUntil(ctx, timeout, sleep, func() (bool, error) {
		w, err := l.Acquire(ctx)
		return w.Acquired, err
	}); err != nil {
		return err
	}
	if fn == nil {
		return nil
	}
	return fn(ctx)
}

// blockUntil retries try every sleep until it succeeds or timeout has
// passed since the first try, counted in whole seconds as in the source.
func blockUntil(ctx context.Context, timeout, sleep time.Duration, try func() (bool, error)) error {
	start := time.Now().Unix()
	for {
		ok, err := try()
		if err != nil || ok {
			return err
		}
		if time.Now().Unix()-int64(timeout/time.Second) >= start {
			return ErrLimiterTimeout
		}
		t := time.NewTimer(sleep)
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

// luaInt reads a Lua reply element: an integer, a numeric string, or nil
// (Lua false) as 0.
func luaInt(v any) int64 {
	switch x := v.(type) {
	case int64:
		return x
	case string:
		if n, err := strconv.ParseInt(x, 10, 64); err == nil {
			return n
		}
		f, _ := strconv.ParseFloat(x, 64)
		return int64(f)
	}
	return 0
}

// DurationLimiterBuilder configures a DurationLimiter, the source
// framework's DurationLimiterBuilder.
type DurationLimiterBuilder struct {
	conn     *Conn
	name     string
	maxLocks int
	decay    time.Duration
	timeout  time.Duration
	sleep    time.Duration
}

// Throttle returns a builder for the duration limiter name on conn, the
// source framework's Connection::throttle. The defaults block for 3
// seconds and retry every 750ms.
func Throttle(conn *Conn, name string) *DurationLimiterBuilder {
	return &DurationLimiterBuilder{conn: conn, name: name, timeout: 3 * time.Second, sleep: 750 * time.Millisecond}
}

// Throttle is redis.Throttle on c.
func (c *Conn) Throttle(name string) *DurationLimiterBuilder { return Throttle(c, name) }

// Allow sets the attempts allowed per window.
func (b *DurationLimiterBuilder) Allow(n int) *DurationLimiterBuilder {
	b.maxLocks = n
	return b
}

// Every sets the window's length, in whole seconds.
func (b *DurationLimiterBuilder) Every(d time.Duration) *DurationLimiterBuilder {
	b.decay = d
	return b
}

// Block sets how long Then waits for an attempt.
func (b *DurationLimiterBuilder) Block(timeout time.Duration) *DurationLimiterBuilder {
	b.timeout = timeout
	return b
}

// Sleep sets how long Then waits between tries.
func (b *DurationLimiterBuilder) Sleep(d time.Duration) *DurationLimiterBuilder {
	b.sleep = d
	return b
}

// Then runs fn once an attempt is acquired. When none is acquired in
// time it calls failure with ErrLimiterTimeout, or returns that error
// without failure.
func (b *DurationLimiterBuilder) Then(ctx context.Context, fn func(ctx context.Context) error, failure ...func(err error) error) error {
	err := NewDurationLimiter(b.conn, b.name, b.maxLocks, b.decay).Block(ctx, b.timeout, b.sleep, fn)
	return onTimeout(err, failure)
}

func onTimeout(err error, failure []func(error) error) error {
	if errors.Is(err, ErrLimiterTimeout) && len(failure) > 0 && failure[0] != nil {
		return failure[0](err)
	}
	return err
}

// ConcurrencyLimiter allows at most maxLocks holders at once, the source
// framework's ConcurrencyLimiter: each holder takes one of maxLocks slot
// keys, released when it is done or after releaseAfter. It is safe for
// concurrent use.
type ConcurrencyLimiter struct {
	conn         *Conn
	name         string
	maxLocks     int
	releaseAfter time.Duration
	prefix       string
}

// NewConcurrencyLimiter returns the limiter name on conn. On a cluster a
// name without a hash tag is wrapped in braces so that its slots share a
// hash slot.
func NewConcurrencyLimiter(conn *Conn, name string, maxLocks int, releaseAfter time.Duration) *ConcurrencyLimiter {
	prefix := name
	if conn.IsCluster() && !hasHashTag(name) {
		prefix = "{" + name + "}"
	}
	return &ConcurrencyLimiter{conn: conn, name: name, maxLocks: maxLocks, releaseAfter: releaseAfter, prefix: prefix}
}

// hasHashTag reports whether key has a non-empty {hash tag}, the source
// framework's Connection::hasHashTag.
func hasHashTag(key string) bool {
	open := strings.IndexByte(key, '{')
	if open < 0 {
		return false
	}
	end := strings.IndexByte(key[open+1:], '}')
	return end > 0
}

// Slots returns the slot keys, without the connection prefix.
func (l *ConcurrencyLimiter) Slots() []string {
	out := make([]string, l.maxLocks)
	for i := range out {
		out[i] = l.prefix + strconv.Itoa(i+1)
	}
	return out
}

// Acquire takes a free slot for id and returns its name, or "" when all
// slots are taken.
func (l *ConcurrencyLimiter) Acquire(ctx context.Context, id string) (string, error) {
	slots := l.Slots()
	keys := make([]string, len(slots))
	for i, s := range slots {
		keys[i] = l.conn.Key(s)
	}
	secs := max(int64(l.releaseAfter/time.Second), 1)
	slot, err := funnelLockScript.Run(ctx, l.conn, keys, l.prefix, secs, id).Text()
	if errors.Is(err, goredis.Nil) {
		return "", nil
	}
	return slot, err
}

// Release frees slot when id still holds it.
func (l *ConcurrencyLimiter) Release(ctx context.Context, slot, id string) error {
	return funnelReleaseScript.Run(ctx, l.conn, []string{l.conn.Key(slot)}, id).Err()
}

// Block takes a slot, retrying every sleep until timeout has passed, runs
// fn (when not nil) and frees the slot, also when fn fails or panics.
// Without fn the slot is kept until it expires. It returns
// ErrLimiterTimeout when no slot could be taken.
func (l *ConcurrencyLimiter) Block(ctx context.Context, timeout, sleep time.Duration, fn func(ctx context.Context) error) error {
	id := randomID()
	var slot string
	if err := blockUntil(ctx, timeout, sleep, func() (bool, error) {
		var err error
		slot, err = l.Acquire(ctx, id)
		return slot != "", err
	}); err != nil {
		return err
	}
	if fn == nil {
		return nil
	}
	defer func() {
		// The slot is freed even when ctx is canceled.
		_ = l.Release(context.WithoutCancel(ctx), slot, id)
	}()
	return fn(ctx)
}

// randomID returns 20 random alphanumeric characters, as Str::random(20).
func randomID() string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	var b [20]byte
	_, _ = rand.Read(b[:])
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b[:])
}

// ConcurrencyLimiterBuilder configures a ConcurrencyLimiter, the source
// framework's ConcurrencyLimiterBuilder.
type ConcurrencyLimiterBuilder struct {
	conn         *Conn
	name         string
	maxLocks     int
	releaseAfter time.Duration
	timeout      time.Duration
	sleep        time.Duration
}

// Funnel returns a builder for the concurrency limiter name on conn, the
// source framework's Connection::funnel. The defaults release slots
// after 60 seconds, block for 3 seconds and retry every 250ms.
func Funnel(conn *Conn, name string) *ConcurrencyLimiterBuilder {
	return &ConcurrencyLimiterBuilder{
		conn: conn, name: name, releaseAfter: time.Minute,
		timeout: 3 * time.Second, sleep: 250 * time.Millisecond,
	}
}

// Funnel is redis.Funnel on c.
func (c *Conn) Funnel(name string) *ConcurrencyLimiterBuilder { return Funnel(c, name) }

// Limit sets the number of slots.
func (b *ConcurrencyLimiterBuilder) Limit(n int) *ConcurrencyLimiterBuilder {
	b.maxLocks = n
	return b
}

// ReleaseAfter sets when a slot frees itself, in whole seconds.
func (b *ConcurrencyLimiterBuilder) ReleaseAfter(d time.Duration) *ConcurrencyLimiterBuilder {
	b.releaseAfter = d
	return b
}

// Block sets how long Then waits for a slot.
func (b *ConcurrencyLimiterBuilder) Block(timeout time.Duration) *ConcurrencyLimiterBuilder {
	b.timeout = timeout
	return b
}

// Sleep sets how long Then waits between tries.
func (b *ConcurrencyLimiterBuilder) Sleep(d time.Duration) *ConcurrencyLimiterBuilder {
	b.sleep = d
	return b
}

// Then runs fn in a slot. When none frees up in time it calls failure
// with ErrLimiterTimeout, or returns that error without failure.
func (b *ConcurrencyLimiterBuilder) Then(ctx context.Context, fn func(ctx context.Context) error, failure ...func(err error) error) error {
	err := NewConcurrencyLimiter(b.conn, b.name, b.maxLocks, b.releaseAfter).Block(ctx, b.timeout, b.sleep, fn)
	return onTimeout(err, failure)
}
