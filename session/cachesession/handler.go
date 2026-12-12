// Package cachesession is the cache-based session driver, the source
// framework's CacheBasedSessionHandler: each session is a cache entry
// keyed by its ID that expires after the session lifetime. The "redis",
// "memcached", "dynamodb" and "apc" session drivers are this handler over
// the cache store of that name (or session.store); the application
// registers them at boot with Register.
package cachesession

import (
	"context"
	"time"

	"github.com/samehelhawary/golara-framework/session"
)

// Store is the part of a cache store (cache.Store) the handler uses.
// Every cache.Store satisfies it.
type Store interface {
	Get(ctx context.Context, key string) ([]byte, bool, error)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Forget(ctx context.Context, key string) (bool, error)
}

// Handler keeps sessions in a cache store. It is safe for concurrent use
// when the store is.
type Handler struct {
	store   Store
	minutes int
}

var _ session.Handler = (*Handler)(nil)

// New returns a handler keeping sessions in store for minutes.
func New(store Store, minutes int) *Handler {
	return &Handler{store: store, minutes: minutes}
}

// Store returns the cache store, the source framework's getCache.
func (h *Handler) Store() Store { return h.store }

// Read returns the session's payload, or an empty slice when the session
// is missing or expired.
func (h *Handler) Read(ctx context.Context, id string) ([]byte, error) {
	v, ok, err := h.store.Get(ctx, id)
	if err != nil || !ok {
		return []byte{}, err
	}
	return v, nil
}

// Write stores the payload for the session lifetime.
func (h *Handler) Write(ctx context.Context, id string, data []byte) error {
	return h.store.Put(ctx, id, data, time.Duration(h.minutes)*time.Minute)
}

// Destroy removes the session.
func (h *Handler) Destroy(ctx context.Context, id string) error {
	_, err := h.store.Forget(ctx, id)
	return err
}

// GC does nothing: the cache expires sessions itself.
func (h *Handler) GC(context.Context, time.Duration) (int, error) { return 0, nil }

// Exists reports whether the session is stored, the source framework's
// validateId.
func (h *Handler) Exists(ctx context.Context, id string) (bool, error) {
	_, ok, err := h.store.Get(ctx, id)
	return ok, err
}

// Resolver returns the cache store a cache-based driver keeps sessions
// in. store is session.store, or the driver's name when that is empty
// (SessionManager::createCacheHandler); driver is the session driver.
type Resolver func(cfg session.Config, driver, store string) (Store, error)

// Drivers returns the session drivers that keep sessions in a cache
// store, a new slice on every call.
func Drivers() []string { return []string{"redis", "memcached", "dynamodb", "apc"} }

// Register adds the cache-based drivers (Drivers) to m. Each resolves its
// store on first use.
func Register(m *session.Manager, resolve Resolver) {
	for _, d := range Drivers() {
		m.Extend(d, func(cfg session.Config) (session.Handler, error) {
			name := cfg.Store
			if name == "" {
				name = d
			}
			s, err := resolve(cfg, d, name)
			if err != nil {
				return nil, err
			}
			return New(s, cfg.Lifetime), nil
		})
	}
}
