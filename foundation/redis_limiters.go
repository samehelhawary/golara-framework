package foundation

import (
	"context"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/cache/ratelimit"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/http/middleware"
	qmw "github.com/samehelhawary/golara-framework/queue/middleware"
	"github.com/samehelhawary/golara-framework/redis"
)

// rateLimitStore is where the application's rate limiter counts: the
// cache store named by cache.limiter, else the default store, as the
// source framework's RateLimiter binding. The array store counts in the
// in-process ratelimit.MemoryStore, which is what the array store would
// do with fewer steps.
func (a *App) rateLimitStore() (ratelimit.Store, error) {
	s, err := a.cache.Store(config.Get[string](a.config, "cache.limiter"))
	if err != nil {
		return nil, err
	}
	if _, ok := s.(*cache.Memory); ok {
		return ratelimit.NewMemoryStore(), nil
	}
	return ratelimit.NewCacheStore(s), nil
}

// redisThrottle is the connection of the Redis throttle middleware
// (Middleware.ThrottleWithRedis): the default one.
func (a *App) redisThrottle(context.Context) (*redis.Conn, error) { return a.redis.Connection() }

// throttle is the "throttle" middleware: on Redis with ThrottleWithRedis,
// else on the application's rate limiter.
func (a *App) throttle(withRedis bool) *middleware.Throttle {
	if withRedis {
		return middleware.NewThrottle(a.limiter, middleware.ThrottleRedis(a.redisThrottle))
	}
	return middleware.NewThrottle(a.limiter)
}

// registerRedisLimiters points the queue's WithRedis middleware at the
// application's Redis connections.
func (a *App) registerRedisLimiters() {
	qmw.UseRedis(func(name string) (*redis.Conn, error) { return a.redis.Connection(name) })
}
