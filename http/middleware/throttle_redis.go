package middleware

import (
	"context"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// RedisResolver returns the Redis connection a Redis throttle counts on.
type RedisResolver func(ctx context.Context) (*redis.Conn, error)

// ThrottleRedis makes the throttle count in Redis with the
// DurationLimiter scripts, the source framework's
// ThrottleRequestsWithRedis: one round trip per limit instead of the
// cache store's several. conn is called for each request, as the source
// resolves the default connection each time. Named limiters still come
// from the throttle's ratelimit.Limiter.
func ThrottleRedis(conn RedisResolver) ThrottleOption {
	return func(t *Throttle) { t.redis = conn }
}

// runRedis is ThrottleRequestsWithRedis::handleRequest: a limit without
// an After callback acquires an attempt up front; one with a callback
// only checks the window, and acquires after the response when the
// callback accepts it.
func (t *Throttle) runRedis(c *http.Ctx, next http.Handler, s *throttleState) error {
	conn, err := t.redis(c)
	if err != nil {
		return err
	}
	limits, remaining := s.limits, s.remaining
	for i := range limits {
		lim := &limits[i]
		dl := redis.NewDurationLimiter(conn, lim.Key, lim.MaxAttempts, lim.Decay)
		var (
			w    redis.Window
			over bool
		)
		if lim.AfterFunc != nil {
			over, w, err = dl.TooManyAttempts(c)
		} else {
			w, err = dl.Acquire(c)
			over = !w.Acquired
		}
		if err != nil {
			return err
		}
		if over {
			return tooManyIn(c, lim, w.DecaysAt.Unix()-chrono.Now(c).Unix())
		}
		remaining[i] = w.Remaining
	}
	c.W.BeforeWriteHeader(s.writeHeaders)
	err = next(c)
	var status int
	for i := range limits {
		lim := &limits[i]
		if lim.AfterFunc == nil {
			continue
		}
		if status == 0 {
			status = responseStatus(c, err)
		}
		if lim.AfterFunc(status) {
			w, herr := redis.NewDurationLimiter(conn, lim.Key, lim.MaxAttempts, lim.Decay).Acquire(c)
			if herr != nil {
				if err == nil {
					err = herr
				}
				continue
			}
			// Seen by the headers when the response is rendered later
			// (an error response).
			remaining[i] = w.Remaining
		}
	}
	return err
}
