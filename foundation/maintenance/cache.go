package maintenance

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/samehelhawary/golara-framework/support/manager"
)

// CacheKey is the key the "cache" driver stores the payload under, the
// source framework's key.
const CacheKey = "illuminate:foundation:down"

// Store is the part of a cache store the "cache" driver uses. The cache
// package's stores implement it.
type Store interface {
	Get(ctx context.Context, key string) (value []byte, ok bool, err error)
	Put(ctx context.Context, key string, value []byte, ttl time.Duration) error
	Forget(ctx context.Context, key string) (bool, error)
}

// StoreResolver returns the cache store, the equivalent of the source
// framework's $cache->store($name). It is called on every operation, so the
// cache can be built after the driver.
type StoreResolver func(ctx context.Context) (Store, error)

// Cache is the "cache" driver, the source framework's
// CacheBasedMaintenanceMode. It keeps the payload, as the file driver's
// JSON, in a cache store, so every server sharing the store goes down
// together.
type Cache struct {
	store StoreResolver
	key   string
}

// NewCache returns a cache driver storing the payload under key (CacheKey
// when empty) in the store store returns.
func NewCache(store StoreResolver, key string) *Cache {
	if key == "" {
		key = CacheKey
	}
	return &Cache{store: store, key: key}
}

// Key returns the cache key.
func (c *Cache) Key() string { return c.key }

func (c *Cache) resolve(ctx context.Context) (Store, error) {
	s, err := c.store(ctx)
	if err != nil {
		return nil, fmt.Errorf("maintenance: cache store: %w", err)
	}
	return s, nil
}

// Activate stores the payload with no expiry.
func (c *Cache) Activate(ctx context.Context, p Payload) error {
	s, err := c.resolve(ctx)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(p, "", "    ")
	if err != nil {
		return err
	}
	if err := s.Put(ctx, c.key, data, 0); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	return nil
}

// Deactivate forgets the payload.
func (c *Cache) Deactivate(ctx context.Context) error {
	s, err := c.resolve(ctx)
	if err != nil {
		return err
	}
	if _, err := s.Forget(ctx, c.key); err != nil {
		return fmt.Errorf("maintenance: %w", err)
	}
	return nil
}

// Active reports whether the store holds the key.
func (c *Cache) Active(ctx context.Context) (bool, error) {
	s, err := c.resolve(ctx)
	if err != nil {
		return false, err
	}
	_, ok, err := s.Get(ctx, c.key)
	if err != nil {
		return false, fmt.Errorf("maintenance: %w", err)
	}
	return ok, nil
}

// Data returns the stored payload, or ErrNotActive when the key is missing
// (for example, maintenance mode was switched off after Active was read).
func (c *Cache) Data(ctx context.Context) (Payload, error) {
	s, err := c.resolve(ctx)
	if err != nil {
		return Payload{}, err
	}
	data, ok, err := s.Get(ctx, c.key)
	if err != nil {
		return Payload{}, fmt.Errorf("maintenance: %w", err)
	}
	if !ok {
		return Payload{}, ErrNotActive
	}
	var p Payload
	if err := json.Unmarshal(data, &p); err != nil {
		return Payload{}, fmt.Errorf("maintenance: read cached payload: %w", err)
	}
	return p, nil
}

// ExtendCache registers the "cache" driver on a manager from NewManager.
// store resolves the store named by the source framework's
// app.maintenance.store (or cache.default when that is empty).
func ExtendCache(m *manager.Manager[Mode], store StoreResolver) {
	m.Extend("cache", func(string, map[string]any) (Mode, error) {
		return NewCache(store, CacheKey), nil
	})
}
