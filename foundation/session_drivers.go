package foundation

import (
	"fmt"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/session"
	"github.com/samehelhawary/golara-framework/session/cachesession"
)

// registerSessionDrivers adds the cache-based session drivers (redis,
// memcached, dynamodb, apc) on the application's cache stores.
func (a *App) registerSessionDrivers() {
	if a.sessions == nil {
		return
	}
	cachesession.Register(a.sessions, a.sessionStore)
}

// sessionStore is SessionManager::createCacheHandler: the cache store
// named store. For the redis driver the store uses session.connection
// (the default connection when unset) and session.prefix when set, as
// createRedisDriver does.
func (a *App) sessionStore(cfg session.Config, driver, store string) (cachesession.Store, error) {
	if a.cache == nil {
		return nil, fmt.Errorf("foundation: the %s session driver needs the cache", driver)
	}
	s, err := a.cache.Store(store)
	if err != nil {
		return nil, err
	}
	if _, ok := s.(*cache.Redis); driver != "redis" || !ok {
		return s, nil
	}
	conn, err := a.redis.Connection(cfg.Connection)
	if err != nil {
		return nil, err
	}
	prefix := a.cache.Prefix()
	if p, ok := a.cache.Config().Stores[store]["prefix"]; ok && p != nil {
		prefix = fmt.Sprint(p)
	}
	if p := config.Get[string](a.config, "session.prefix"); p != "" {
		prefix = p
	}
	return cache.NewRedis(conn, nil, prefix), nil
}
