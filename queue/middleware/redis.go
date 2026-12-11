package middleware

import (
	"context"
	"errors"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/queue"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// RedisResolver returns the named Redis connection, the default one for
// "".
type RedisResolver func(name string) (*redis.Conn, error)

var redisResolver atomic.Pointer[RedisResolver]

// ErrNoRedis is returned by the WithRedis middleware when no Redis
// connections are set (UseRedis).
var ErrNoRedis = errors.New("queue middleware: no redis connections: call middleware.UseRedis")

// UseRedis sets where RateLimitedWithRedis and
// ThrottlesExceptionsWithRedis find their connections, as the source
// framework resolves them from the container. The application sets it
// at boot; nil unsets it.
func UseRedis(fn RedisResolver) {
	if fn == nil {
		redisResolver.Store(nil)
		return
	}
	redisResolver.Store(&fn)
}

func redisConn(name string) (*redis.Conn, error) {
	fn := redisResolver.Load()
	if fn == nil {
		return nil, ErrNoRedis
	}
	return (*fn)(name)
}

// RateLimitedWithRedis is RateLimited counting with the Redis
// DurationLimiter scripts (the source framework's RateLimitedWithRedis)
// on the default connection, or the one named by Connection. Limits are
// registered with For, as for RateLimited.
func RateLimitedWithRedis(name string) *Limited {
	return &Limited{name: name, release: true, redis: true}
}

// Connection sets the Redis connection of RateLimitedWithRedis.
func (l *Limited) Connection(name string) *Limited {
	l.connection = name
	return l
}

// handleRedis is RateLimitedWithRedis::handleJob: every limit is checked
// first, so a limit already reached does not count a hit on the others,
// then one attempt of each is acquired.
func (l *Limited) handleRedis(ctx context.Context, job *queue.Job, next func(ctx context.Context) error, ks []keyedLimit) error {
	conn, err := redisConn(l.connection)
	if err != nil {
		return err
	}
	limited := func(w redis.Window) error {
		if !l.release {
			return nil
		}
		delay := l.releaseAfter
		if delay == 0 {
			delay = time.Duration(w.DecaysAt.Unix()-chrono.Now(ctx).Unix()+3) * time.Second
		}
		return job.Release(ctx, delay)
	}
	for _, k := range ks {
		over, w, err := redis.NewDurationLimiter(conn, k.key, k.limit.MaxAttempts, k.limit.Decay).TooManyAttempts(ctx)
		if err != nil {
			return err
		}
		if over {
			return limited(w)
		}
	}
	for _, k := range ks {
		w, err := redis.NewDurationLimiter(conn, k.key, k.limit.MaxAttempts, k.limit.Decay).Acquire(ctx)
		if err != nil {
			return err
		}
		if !w.Acquired {
			return limited(w)
		}
	}
	return next(ctx)
}

// ThrottlesExceptionsWithRedis is ThrottlesExceptions counting with the
// Redis DurationLimiter scripts (the source framework's
// ThrottlesExceptionsWithRedis) on the default connection, or the one
// named by Connection.
func ThrottlesExceptionsWithRedis(maxAttempts int, decay time.Duration) *Throttle {
	t := ThrottlesExceptions(maxAttempts, decay)
	t.redis = true
	return t
}

// Connection sets the Redis connection of ThrottlesExceptionsWithRedis.
func (t *Throttle) Connection(name string) *Throttle {
	t.connection = name
	return t
}

// handleRedis is ThrottlesExceptionsWithRedis::handle: an open circuit
// releases the job until the window ends; a success closes it; a
// throttled error counts one attempt and releases the job after its
// backoff.
func (t *Throttle) handleRedis(ctx context.Context, job *queue.Job, next func(ctx context.Context) error) error {
	conn, err := redisConn(t.connection)
	if err != nil {
		return err
	}
	dl := redis.NewDurationLimiter(conn, t.counterKey(job), t.maxAttempts, t.decay)
	over, w, err := dl.TooManyAttempts(ctx)
	if err != nil {
		return err
	}
	if over {
		return job.Release(ctx, time.Duration(w.DecaysAt.Unix()-chrono.Now(ctx).Unix())*time.Second)
	}
	jerr := next(ctx)
	if jerr == nil {
		return dl.Clear(ctx)
	}
	if t.when != nil && !t.when(jerr) {
		return jerr
	}
	if t.report != nil && t.report(jerr) {
		job.Manager().Report(ctx, jerr)
	}
	if anyMatch(t.deleteWhen, jerr) {
		return job.Delete(ctx)
	}
	if anyMatch(t.failWhen, jerr) {
		return job.Fail(ctx, jerr)
	}
	if _, err := dl.Acquire(ctx); err != nil {
		return err
	}
	var delay time.Duration
	if t.backoff != nil {
		delay = t.backoff(jerr)
	}
	return job.Release(ctx, delay)
}
