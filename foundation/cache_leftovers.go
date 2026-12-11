package foundation

import (
	"context"
	"errors"
	"time"

	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/console"
	golaraerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/foundation/maintenance"
	"github.com/samehelhawary/golara-framework/support/manager"
)

// errNoCache is returned when a cache-backed service is used before the
// cache manager is registered.
var errNoCache = errors.New("foundation: the cache is not registered yet")

// extendMaintenance adds the "cache" maintenance driver, the source
// framework's MaintenanceModeManager::createCacheDriver: the payload is kept
// under maintenance.CacheKey in the app.maintenance.store store, or the
// default cache store when that is empty. The store is resolved on use, so
// the driver can be chosen before the cache is registered.
func (a *App) extendMaintenance(m *manager.Manager[maintenance.Mode]) {
	maintenance.ExtendCache(m, func(context.Context) (maintenance.Store, error) {
		if a.cache == nil {
			return nil, errNoCache
		}
		if name := config.Get[string](a.config, "app.maintenance.store"); name != "" {
			return a.cache.Store(name)
		}
		return a.cache.Store()
	})
}

// registerCacheLeftovers wires the cache-backed services that other
// packages define: the exception handler's rate limiter, for
// errors.ThrottleUsing rate limits, is the application's RateLimiter (built
// later, so it is resolved on use).
func (a *App) registerCacheLeftovers() {
	if a.handler != nil {
		a.handler.UseRateLimiter(func() (golaraerrors.RateLimiter, error) {
			if a.limiter == nil {
				return nil, errNoCache
			}
			return a.limiter, nil
		})
	}
}

// resolveCacheMutexStore is the console.CacheResolver over the cache
// manager: every cache store provides atomic locks.
func (a *App) resolveCacheMutexStore(_ context.Context, store string) (console.MutexStore, console.LockFunc, error) {
	if a.cache == nil {
		return nil, nil, errNoCache
	}
	var names []string
	if store != "" {
		names = append(names, store)
	}
	s, err := a.cache.Store(names...)
	if err != nil {
		return nil, nil, err
	}
	return s, func(name string, ttl time.Duration) console.MutexLock { return s.Lock(name, ttl) }, nil
}

// isolationMutex is the console Mutex for --isolated: the source
// framework's CacheCommandMutex on the default cache store, which isolates
// runs across every server sharing the store. When the default store is
// process-local (the array or null driver) or the cache is not registered,
// it falls back to the file mutex, which isolates runs on this machine.
type isolationMutex struct {
	app   *App
	file  *console.FileMutex
	cache *console.CacheMutex
}

func newIsolationMutex(a *App) *isolationMutex {
	return &isolationMutex{
		app:   a,
		file:  &console.FileMutex{Dir: a.StoragePath("framework", "locks")},
		cache: console.NewCacheMutex(a.resolveCacheMutexStore),
	}
}

// shared reports whether the default cache store is shared between
// processes.
func (m *isolationMutex) shared() bool {
	if m.app.cache == nil {
		return false
	}
	name := config.Get[string](m.app.config, "cache.default")
	switch config.Get[string](m.app.config, "cache.stores."+name+".driver") {
	case "", "array", "null":
		return false
	}
	return true
}

// Acquire implements console.Mutex.
func (m *isolationMutex) Acquire(ctx context.Context, name string, ttl time.Duration) (func(), bool, error) {
	if m.shared() {
		return m.cache.Acquire(ctx, name, ttl)
	}
	return m.file.Acquire(ctx, name, ttl)
}
