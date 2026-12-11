package memcached

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/bradfitz/gomemcache/memcache"

	"github.com/samehelhawary/golara-framework/cache"
)

// Store is a cache store in memcached: the source framework's
// MemcachedStore. It is safe for concurrent use.
type Store struct {
	client *memcache.Client
	prefix string
	now    func() time.Time
}

var (
	_ cache.LockStore = (*Store)(nil)
	_ cache.TagStore  = (*Store)(nil)
)

// New returns a store on client with keys under prefix.
func New(client *memcache.Client, prefix string) *Store {
	return &Store{client: client, prefix: prefix, now: time.Now}
}

// Client returns the memcached client, the source framework's
// getMemcached.
func (s *Store) Client() *memcache.Client { return s.client }

// Prefix returns the key prefix.
func (s *Store) Prefix() string { return s.prefix }

// SetNow replaces the clock used for expiration timestamps (time.Now by
// default), as the source framework's availableAt follows the test clock.
func (s *Store) SetNow(now func() time.Time) { s.now = now }

// Close closes the client's idle connections.
func (s *Store) Close() error { return s.client.Close() }

// seconds is the whole-second ttl, at least one second for a positive ttl.
func seconds(ttl time.Duration) int64 {
	if ttl <= 0 {
		return 0
	}
	n := int64(ttl / time.Second)
	if ttl%time.Second != 0 {
		n++
	}
	return n
}

// expiration is MemcachedStore::calculateExpiration: an absolute Unix
// time for a positive ttl, 0 (no expiry) otherwise.
func (s *Store) expiration(ttl time.Duration) int32 {
	n := seconds(ttl)
	if n == 0 {
		return 0
	}
	return clamp32(s.now().Unix() + n)
}

func clamp32(n int64) int32 {
	if n > int64(^uint32(0)>>1) {
		return int32(^uint32(0) >> 1)
	}
	return int32(n) //nolint:gosec // bounded above
}

// Get returns the value at key.
func (s *Store) Get(_ context.Context, key string) ([]byte, bool, error) {
	it, err := s.client.Get(s.prefix + key)
	if errors.Is(err, memcache.ErrCacheMiss) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return it.Value, true, nil
}

// Many returns the values at keys in one request per server.
func (s *Store) Many(_ context.Context, keys []string) (map[string][]byte, error) {
	prefixed := make([]string, len(keys))
	for i, k := range keys {
		prefixed[i] = s.prefix + k
	}
	items, err := s.client.GetMulti(prefixed)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(items))
	for i, k := range keys {
		if it, ok := items[prefixed[i]]; ok {
			out[k] = it.Value
		}
	}
	return out, nil
}

// Put stores value at key.
func (s *Store) Put(_ context.Context, key string, value []byte, ttl time.Duration) error {
	return s.client.Set(&memcache.Item{Key: s.prefix + key, Value: value, Expiration: s.expiration(ttl)})
}

// PutMany stores every value with the same ttl. gomemcache has no
// multi-set, so each value is one request.
func (s *Store) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	for k, v := range values {
		if err := s.Put(ctx, k, v, ttl); err != nil {
			return err
		}
	}
	return nil
}

// Add stores value at key only when the key is missing.
func (s *Store) Add(_ context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	err := s.client.Add(&memcache.Item{Key: s.prefix + key, Value: value, Expiration: s.expiration(ttl)})
	if errors.Is(err, memcache.ErrNotStored) {
		return false, nil
	}
	return err == nil, err
}

// Forget removes key and reports whether it existed.
func (s *Store) Forget(_ context.Context, key string) (bool, error) {
	err := s.client.Delete(s.prefix + key)
	if errors.Is(err, memcache.ErrCacheMiss) {
		return false, nil
	}
	return err == nil, err
}

// Increment adds by to the integer at key. Memcached counters are
// unsigned: a missing key starts at 0 (stored without expiry, as the
// Store contract says; the source framework returns false instead) and a
// decrement stops at 0.
func (s *Store) Increment(ctx context.Context, key string, by int64) (int64, error) {
	if by < 0 {
		return s.Decrement(ctx, key, -by)
	}
	return s.incrDecr(key, by, false)
}

// Decrement subtracts by from the integer at key, stopping at 0.
func (s *Store) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	if by < 0 {
		return s.Increment(ctx, key, -by)
	}
	return s.incrDecr(key, by, true)
}

func (s *Store) incrDecr(key string, by int64, decr bool) (int64, error) {
	k := s.prefix + key
	for range 3 {
		var (
			n   uint64
			err error
		)
		if decr {
			n, err = s.client.Decrement(k, uint64(by))
		} else {
			n, err = s.client.Increment(k, uint64(by))
		}
		switch {
		case err == nil:
			return int64(n), nil //nolint:gosec // counters stay in int64 range
		case errors.Is(err, memcache.ErrCacheMiss):
			start := by
			if decr {
				start = 0
			}
			err = s.client.Add(&memcache.Item{Key: k, Value: []byte(strconv.FormatInt(start, 10))})
			if err == nil {
				return start, nil
			}
			if !errors.Is(err, memcache.ErrNotStored) {
				return 0, err
			}
			// Another client created the key first: count on it.
		case strings.Contains(err.Error(), "non-numeric"):
			return 0, cache.ErrNotInteger
		default:
			return 0, err
		}
	}
	return 0, errors.New("memcached: the counter kept changing")
}

// Forever stores value at key without expiry.
func (s *Store) Forever(ctx context.Context, key string, value []byte) error {
	return s.Put(ctx, key, value, 0)
}

// Touch sets a new ttl on key and reports whether it existed.
func (s *Store) Touch(_ context.Context, key string, ttl time.Duration) (bool, error) {
	err := s.client.Touch(s.prefix+key, s.expiration(ttl))
	if errors.Is(err, memcache.ErrCacheMiss) {
		return false, nil
	}
	return err == nil, err
}

// Flush removes every value of every server.
func (s *Store) Flush(context.Context) error { return s.client.FlushAll() }

// TagSet returns the generic tag set of names.
func (s *Store) TagSet(names []string) cache.TagSet { return cache.NewTagSet(s, names) }

// Lock returns a lock on name: the source framework's MemcachedLock.
func (s *Store) Lock(name string, ttl time.Duration, owner ...string) cache.Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return cache.NewLock(locks{s}, s.prefix+name, ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (s *Store) RestoreLock(name, owner string) cache.Lock { return s.Lock(name, 0, owner) }

// locks is MemcachedLock; names are full keys.
type locks struct{ s *Store }

// lockExpiration is MemcachedLock::calculateExpiration: relative seconds
// up to ten days, an absolute time beyond.
func (d locks) lockExpiration(ttl time.Duration) int32 {
	n := seconds(ttl)
	if n > 60*60*24*10 {
		return clamp32(d.s.now().Unix() + n)
	}
	return int32(n) //nolint:gosec // at most ten days
}

func (d locks) Acquire(_ context.Context, name, owner string, ttl time.Duration) (bool, error) {
	err := d.s.client.Add(&memcache.Item{Key: name, Value: []byte(owner), Expiration: d.lockExpiration(ttl)})
	if errors.Is(err, memcache.ErrNotStored) {
		return false, nil
	}
	return err == nil, err
}

// Release deletes the lock when owner holds it; as the source framework's
// it reads then deletes, which is not atomic.
func (d locks) Release(ctx context.Context, name, owner string) (bool, error) {
	cur, ok, err := d.CurrentOwner(ctx, name)
	if err != nil || !ok || cur != owner {
		return false, err
	}
	err = d.s.client.Delete(name)
	if errors.Is(err, memcache.ErrCacheMiss) {
		return false, nil
	}
	return err == nil, err
}

func (d locks) ForceRelease(_ context.Context, name string) error {
	err := d.s.client.Delete(name)
	if errors.Is(err, memcache.ErrCacheMiss) {
		return nil
	}
	return err
}

func (d locks) CurrentOwner(_ context.Context, name string) (string, bool, error) {
	it, err := d.s.client.Get(name)
	if errors.Is(err, memcache.ErrCacheMiss) {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return string(it.Value), true, nil
}

// Refresh resets the lock's ttl with a compare-and-swap when owner holds
// it, as MemcachedLock::refresh.
func (d locks) Refresh(_ context.Context, name, owner string, ttl time.Duration) (bool, error) {
	it, err := d.s.client.Get(name)
	if errors.Is(err, memcache.ErrCacheMiss) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if string(it.Value) != owner {
		return false, nil
	}
	it.Expiration = d.lockExpiration(ttl)
	err = d.s.client.CompareAndSwap(it)
	if errors.Is(err, memcache.ErrCASConflict) || errors.Is(err, memcache.ErrNotStored) {
		return false, nil
	}
	return err == nil, err
}
