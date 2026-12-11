package cache

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/samehelhawary/golara-framework/concurrency"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// NoExpiry is the ttl of a value kept until it is removed: the source
// framework's null ttl (forever).
const NoExpiry time.Duration = math.MaxInt64

// FlexibleCreatedKeyPrefix prefixes the key that records when a Flexible
// value was computed, as in the source framework.
const FlexibleCreatedKeyPrefix = "illuminate:cache:flexible:created:"

// DefaultTTL is a Repository's default time to live (the source's
// $default, 3600 seconds).
const DefaultTTL = time.Hour

var (
	// ErrTagsNotSupported is returned by Tags on a store without tags.
	ErrTagsNotSupported = errors.New("cache: this cache store does not support tagging")
	// ErrLocksNotSupported is returned for locks on a store without
	// locks.
	ErrLocksNotSupported = errors.New("cache: this cache store does not support locks")
	// ErrFlushLocksNotSupported is returned by FlushLocks on a store
	// whose locks cannot be flushed.
	ErrFlushLocksNotSupported = errors.New("cache: this cache store does not support flushing locks")
)

// Repository is the cache API over a Store: the source framework's
// Repository (and its TaggedCache and RedisTaggedCache when tagged). Its
// methods work on bytes; the typed helpers (Get, Put, Remember,
// Flexible…) encode values with the Repository's Codec. It dispatches the
// cache events when something listens. It is safe for concurrent use.
type Repository struct {
	store      Store
	name       string
	events     *events.Dispatcher
	codec      Codec
	defaultTTL time.Duration
	tags       TagSet

	group      *singleflight.Group
	refreshing *sync.Map // keys whose Flexible refresh is pending
}

// RepositoryOption configures a Repository.
type RepositoryOption func(*Repository)

// WithName sets the store name the events carry.
func WithName(name string) RepositoryOption { return func(r *Repository) { r.name = name } }

// WithEvents dispatches the cache events through d.
func WithEvents(d *events.Dispatcher) RepositoryOption {
	return func(r *Repository) { r.events = d }
}

// WithCodec sets the codec of the typed helpers (JSONCodec by default).
func WithCodec(c Codec) RepositoryOption { return func(r *Repository) { r.codec = c } }

// WithDefaultTTL sets the default time to live (DefaultTTL by default).
func WithDefaultTTL(d time.Duration) RepositoryOption {
	return func(r *Repository) { r.defaultTTL = d }
}

// NewRepository returns a Repository over store.
func NewRepository(store Store, opts ...RepositoryOption) *Repository {
	r := &Repository{store: store, codec: JSONCodec{}, defaultTTL: DefaultTTL, group: &singleflight.Group{}, refreshing: &sync.Map{}}
	for _, o := range opts {
		o(r)
	}
	return r
}

// Store returns the underlying store.
func (r *Repository) Store() Store { return r.store }

// Name returns the store name ("" for a Repository built without one).
func (r *Repository) Name() string { return r.name }

// Codec returns the codec of the typed helpers.
func (r *Repository) Codec() Codec { return r.codec }

// DefaultTTL returns the default time to live.
func (r *Repository) DefaultTTL() time.Duration { return r.defaultTTL }

// TagSet returns the tag set of a tagged Repository, nil otherwise.
func (r *Repository) TagSet() TagSet { return r.tags }

func (r *Repository) tagNames() []string {
	if r.tags == nil {
		return nil
	}
	return r.tags.Names()
}

// fire dispatches e when something listens for it.
func fire[E any](ctx context.Context, r *Repository, e E) error {
	if r.events == nil || !events.Listening[E](r.events) {
		return nil
	}
	return events.DispatchTo(ctx, r.events, e)
}

func listening[E any](r *Repository) bool {
	return r.events != nil && events.Listening[E](r.events)
}

// itemKey is the key in the store: the key itself, or the tagged key.
func (r *Repository) itemKey(ctx context.Context, key string) (string, error) {
	if r.tags == nil {
		return key, nil
	}
	ns, err := r.tags.Namespace(ctx)
	if err != nil {
		return "", err
	}
	return taggedKey(ns, key), nil
}

func (r *Repository) redisTags() (*RedisTagSet, bool) {
	t, ok := r.tags.(*RedisTagSet)
	return t, ok
}

// Get returns the value at key.
func (r *Repository) Get(ctx context.Context, key string) ([]byte, bool, error) {
	if err := fire(ctx, r, RetrievingKey{r.name, key, r.tagNames()}); err != nil {
		return nil, false, err
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return nil, false, err
	}
	v, ok, err := r.store.Get(ctx, ik)
	if err != nil {
		return nil, false, err
	}
	if !ok {
		return nil, false, fire(ctx, r, CacheMissed{r.name, key, r.tagNames()})
	}
	return v, true, fire(ctx, r, CacheHit{r.name, key, v, r.tagNames()})
}

// Has reports whether key has a value.
func (r *Repository) Has(ctx context.Context, key string) (bool, error) {
	_, ok, err := r.Get(ctx, key)
	return ok, err
}

// Missing reports whether key has no value.
func (r *Repository) Missing(ctx context.Context, key string) (bool, error) {
	ok, err := r.Has(ctx, key)
	return !ok, err
}

// Many returns the values at keys; missing keys are not in the map.
func (r *Repository) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	if listening[RetrievingManyKeys](r) {
		if err := fire(ctx, r, RetrievingManyKeys{r.name, keys, r.tagNames()}); err != nil {
			return nil, err
		}
	}
	items := make([]string, len(keys))
	for i, k := range keys {
		ik, err := r.itemKey(ctx, k)
		if err != nil {
			return nil, err
		}
		items[i] = ik
	}
	var (
		found map[string][]byte
		err   error
	)
	if rt, ok := r.redisTags(); ok {
		found, err = rt.store.manyViaPipeline(ctx, items)
	} else {
		found, err = r.store.Many(ctx, items)
	}
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(found))
	for i, k := range keys {
		v, ok := found[items[i]]
		if !ok {
			if err := fire(ctx, r, CacheMissed{r.name, k, r.tagNames()}); err != nil {
				return nil, err
			}
			continue
		}
		out[k] = v
		if err := fire(ctx, r, CacheHit{r.name, k, v, r.tagNames()}); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// Pull returns the value at key and removes it.
func (r *Repository) Pull(ctx context.Context, key string) ([]byte, bool, error) {
	v, ok, err := r.Get(ctx, key)
	if err != nil {
		return nil, false, err
	}
	if _, err := r.Forget(ctx, key); err != nil {
		return nil, false, err
	}
	return v, ok, nil
}

// Put stores value at key for ttl. NoExpiry keeps it until removed; a
// ttl of 0 or less removes the key, as the source does for a ttl in the
// past.
func (r *Repository) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if ttl == NoExpiry {
		return r.Forever(ctx, key, value)
	}
	secs := ttlSeconds(ttl)
	if secs <= 0 {
		_, err := r.Forget(ctx, key)
		return err
	}
	if err := fire(ctx, r, WritingKey{r.name, key, value, secs, r.tagNames()}); err != nil {
		return err
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return err
	}
	if err := r.store.Put(ctx, ik, value, ttl); err != nil {
		return errors.Join(err, fire(ctx, r, KeyWriteFailed{r.name, key, value, secs, r.tagNames()}))
	}
	if rt, ok := r.redisTags(); ok {
		if err := rt.AddEntry(ctx, ik, ttl, false); err != nil {
			return err
		}
	}
	return fire(ctx, r, KeyWritten{r.name, key, value, secs, r.tagNames()})
}

// Forever stores value at key until it is removed.
func (r *Repository) Forever(ctx context.Context, key string, value []byte) error {
	if err := fire(ctx, r, WritingKey{r.name, key, value, 0, r.tagNames()}); err != nil {
		return err
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return err
	}
	if err := r.store.Forever(ctx, ik, value); err != nil {
		return errors.Join(err, fire(ctx, r, KeyWriteFailed{r.name, key, value, 0, r.tagNames()}))
	}
	if rt, ok := r.redisTags(); ok {
		if err := rt.AddEntry(ctx, ik, 0, false); err != nil {
			return err
		}
	}
	return fire(ctx, r, KeyWritten{r.name, key, value, 0, r.tagNames()})
}

// PutMany stores values for ttl, with Put's ttl rules.
func (r *Repository) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	// A map has no order: keys are visited sorted, so writes and events
	// are deterministic (the source follows its array's order).
	keys := slices.Sorted(maps.Keys(values))
	if ttl == NoExpiry || r.tags != nil {
		// putManyForever, and TaggedCache's RetrievesMultipleKeys::putMany.
		for _, k := range keys {
			if err := r.Put(ctx, k, values[k], ttl); err != nil {
				return err
			}
		}
		return nil
	}
	secs := ttlSeconds(ttl)
	if secs <= 0 {
		_, err := r.ForgetMany(ctx, keys...)
		return err
	}
	if listening[WritingManyKeys](r) {
		vals := make([][]byte, 0, len(keys))
		for _, k := range keys {
			vals = append(vals, values[k])
		}
		if err := fire(ctx, r, WritingManyKeys{r.name, keys, vals, secs, nil}); err != nil {
			return err
		}
	}
	if err := r.store.PutMany(ctx, values, ttl); err != nil {
		for _, k := range keys {
			err = errors.Join(err, fire(ctx, r, KeyWriteFailed{r.name, k, values[k], secs, nil}))
		}
		return err
	}
	for _, k := range keys {
		if err := fire(ctx, r, KeyWritten{r.name, k, values[k], secs, nil}); err != nil {
			return err
		}
	}
	return nil
}

// Add stores value at key when it has no value and reports whether it
// did; it is atomic in every store. A ttl of 0 or less adds nothing.
func (r *Repository) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	if ttl != NoExpiry && ttlSeconds(ttl) <= 0 {
		return false, nil
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return false, err
	}
	storeTTL := ttl
	if ttl == NoExpiry {
		storeTTL = 0
	}
	added, err := r.store.Add(ctx, ik, value, storeTTL)
	if err != nil || !added {
		return false, err
	}
	if rt, ok := r.redisTags(); ok {
		if err := rt.AddEntry(ctx, ik, storeTTL, false); err != nil {
			return true, err
		}
	}
	return true, nil
}

// Increment adds by to the integer at key.
func (r *Repository) Increment(ctx context.Context, key string, by int64) (int64, error) {
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return 0, err
	}
	n, err := r.store.Increment(ctx, ik, by)
	if err != nil {
		return 0, err
	}
	if rt, ok := r.redisTags(); ok {
		return n, rt.AddEntry(ctx, ik, 0, true)
	}
	return n, nil
}

// Decrement subtracts by from the integer at key.
func (r *Repository) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return 0, err
	}
	n, err := r.store.Decrement(ctx, ik, by)
	if err != nil {
		return 0, err
	}
	if rt, ok := r.redisTags(); ok {
		return n, rt.AddEntry(ctx, ik, 0, true)
	}
	return n, nil
}

// Touch sets a new ttl on key and reports whether it had a value.
// NoExpiry removes the expiry; a ttl of 0 or less removes the key.
func (r *Repository) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if ttl != NoExpiry && ttlSeconds(ttl) <= 0 {
		return r.Forget(ctx, key)
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return false, err
	}
	storeTTL := ttl
	if ttl == NoExpiry {
		storeTTL = 0
	}
	ok, err := r.store.Touch(ctx, ik, storeTTL)
	if err != nil || !ok {
		return false, err
	}
	if rt, isRedis := r.redisTags(); isRedis {
		return true, rt.AddEntry(ctx, ik, storeTTL, false)
	}
	return true, nil
}

// Forget removes key and reports whether it existed.
func (r *Repository) Forget(ctx context.Context, key string) (bool, error) {
	if err := fire(ctx, r, ForgettingKey{r.name, key, r.tagNames()}); err != nil {
		return false, err
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return false, err
	}
	ok, err := r.store.Forget(ctx, ik)
	if err != nil || !ok {
		return false, errors.Join(err, fire(ctx, r, KeyForgetFailed{r.name, key, r.tagNames()}))
	}
	return true, fire(ctx, r, KeyForgotten{r.name, key, r.tagNames()})
}

// ForgetMany removes keys and reports whether every key existed (the
// source's deleteMultiple).
func (r *Repository) ForgetMany(ctx context.Context, keys ...string) (bool, error) {
	all := true
	for _, k := range keys {
		ok, err := r.Forget(ctx, k)
		if err != nil {
			return false, err
		}
		all = all && ok
	}
	return all, nil
}

// Flush removes every value of the store (the source's clear and
// flush). On a tagged Repository it removes the values of its tags only.
func (r *Repository) Flush(ctx context.Context) error {
	if err := fire(ctx, r, CacheFlushing{r.name, r.tagNames()}); err != nil {
		return err
	}
	var err error
	switch t := r.tags.(type) {
	case nil:
		err = r.store.Flush(ctx)
	case *RedisTagSet:
		err = flushRedisTags(ctx, t)
	default:
		err = t.Reset(ctx)
	}
	if err != nil {
		return errors.Join(err, fire(ctx, r, CacheFlushFailed{r.name, r.tagNames()}))
	}
	return fire(ctx, r, CacheFlushed{r.name, r.tagNames()})
}

// FlushLocks removes every lock of the store.
func (r *Repository) FlushLocks(ctx context.Context) error {
	lf, ok := r.store.(LockFlusher)
	if !ok {
		return ErrFlushLocksNotSupported
	}
	if err := fire(ctx, r, CacheLocksFlushing{r.name}); err != nil {
		return err
	}
	if err := lf.FlushLocks(ctx); err != nil {
		return errors.Join(err, fire(ctx, r, CacheLocksFlushFailed{r.name}))
	}
	return fire(ctx, r, CacheLocksFlushed{r.name})
}

// FlushStaleTags removes the expired entries of the store's tag sets
// (Redis only); it does nothing on other stores.
func (r *Repository) FlushStaleTags(ctx context.Context) error {
	if f, ok := r.store.(StaleTagFlusher); ok {
		return f.FlushStaleTags(ctx)
	}
	return nil
}

// SupportsTags reports whether the store supports tags.
func (r *Repository) SupportsTags() bool {
	switch r.store.(type) {
	case TagStore, *Memoized:
		return true
	}
	return false
}

// SupportsFlushingLocks reports whether the store's locks can be
// flushed.
func (r *Repository) SupportsFlushingLocks() bool {
	_, ok := r.store.(LockFlusher)
	return ok
}

// Tags returns a Repository whose keys belong to the tags names: flushing
// it removes them. Tags are kept in the store; Redis uses the source
// framework's sorted sets.
func (r *Repository) Tags(names ...string) (*Repository, error) {
	if ms, ok := r.store.(*Memoized); ok {
		inner, err := ms.repo.Tags(names...)
		if err != nil {
			return nil, err
		}
		return ms.taggedRepo(names, inner, r), nil
	}
	ts, ok := r.store.(TagStore)
	if !ok {
		return nil, ErrTagsNotSupported
	}
	c := *r
	c.tags = ts.TagSet(names)
	c.refreshing = &sync.Map{}
	return &c, nil
}

// Lock returns a lock on name in the store.
func (r *Repository) Lock(name string, ttl time.Duration, owner ...string) (Lock, error) {
	lp, ok := r.store.(LockProvider)
	if !ok {
		return nil, ErrLocksNotSupported
	}
	return lp.Lock(name, ttl, owner...), nil
}

// RestoreLock returns the lock on name for owner.
func (r *Repository) RestoreLock(name, owner string) (Lock, error) {
	lp, ok := r.store.(LockProvider)
	if !ok {
		return nil, ErrLocksNotSupported
	}
	return lp.RestoreLock(name, owner), nil
}

// WithoutOverlapping runs fn holding the lock key (held for lockFor, 0:
// until released), waiting up to waitFor for it: ErrLockTimeout when it
// cannot be acquired in time.
func (r *Repository) WithoutOverlapping(ctx context.Context, key string, lockFor, waitFor time.Duration, fn func(ctx context.Context) error, owner ...string) error {
	l, err := r.Lock(key, lockFor, owner...)
	if err != nil {
		return err
	}
	return BlockWith(ctx, l, waitFor, fn)
}

// Remember returns the value at key, or computes it with fn and stores
// it for ttl (NoExpiry: forever). Concurrent misses of the same key in
// this process wait for one computation (singleflight) instead of all
// running fn; waiters stop waiting when their ctx ends. The returned
// bytes may be shared by those callers: do not modify them.
func (r *Repository) Remember(ctx context.Context, key string, ttl time.Duration, fn func(ctx context.Context) ([]byte, error)) ([]byte, error) {
	v, ok, err := r.Get(ctx, key)
	if err != nil || ok {
		return v, err
	}
	return r.compute(ctx, key, func(ctx context.Context) ([]byte, error) {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		return v, r.Put(ctx, key, v, ttl)
	})
}

// RememberForever is Remember with NoExpiry.
func (r *Repository) RememberForever(ctx context.Context, key string, fn func(ctx context.Context) ([]byte, error)) ([]byte, error) {
	return r.Remember(ctx, key, NoExpiry, fn)
}

// Sear is RememberForever.
func (r *Repository) Sear(ctx context.Context, key string, fn func(ctx context.Context) ([]byte, error)) ([]byte, error) {
	return r.Remember(ctx, key, NoExpiry, fn)
}

// compute runs fn once for the concurrent callers of key.
func (r *Repository) compute(ctx context.Context, key string, fn func(ctx context.Context) ([]byte, error)) ([]byte, error) {
	sfKey := key
	if r.tags != nil {
		sfKey = strings.Join(r.tags.Names(), "\x00") + "\x00\x00" + key
	}
	ch := r.group.DoChan(sfKey, func() (any, error) { return fn(ctx) })
	select {
	case res := <-ch:
		if res.Err != nil {
			return nil, res.Err
		}
		v, _ := res.Val.([]byte)
		return v, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// FlexibleOptions configure Flexible's refresh lock.
type FlexibleOptions struct {
	// LockTTL is how long the refresh lock is held (0: until released).
	LockTTL time.Duration
	// LockOwner is the refresh lock's owner (random when empty).
	LockOwner string
}

// Flexible returns the value at key, computing it with fn when missing:
// the source framework's flexible (stale-while-revalidate). A value
// younger than fresh is returned as is; an older one (kept up to stale)
// is returned too, and refreshed after the request through
// concurrency.Defer, under a lock so one process recomputes it. In this
// process a key has at most one pending refresh.
func (r *Repository) Flexible(ctx context.Context, key string, fresh, stale time.Duration, fn func(ctx context.Context) ([]byte, error), opts ...FlexibleOptions) ([]byte, error) {
	createdKey := FlexibleCreatedKeyPrefix + key
	vals, err := r.Many(ctx, []string{key, createdKey})
	if err != nil {
		return nil, err
	}
	v, okV := vals[key]
	c, okC := vals[createdKey]
	store := func(ctx context.Context) ([]byte, error) {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		stamp, err := r.codec.Marshal(chrono.Now(ctx).Unix())
		if err != nil {
			return nil, err
		}
		return v, r.PutMany(ctx, map[string][]byte{key: v, createdKey: stamp}, stale)
	}
	if !okV || !okC {
		return r.compute(ctx, key, store)
	}
	var created int64
	if err := r.codec.Unmarshal(c, &created); err != nil {
		return nil, err
	}
	if created+ttlSeconds(fresh) > chrono.Now(ctx).Unix() {
		return v, nil
	}
	var o FlexibleOptions
	if len(opts) > 0 {
		o = opts[0]
	}
	ik, err := r.itemKey(ctx, key)
	if err != nil {
		return nil, err
	}
	if _, pending := r.refreshing.LoadOrStore(ik, struct{}{}); pending {
		return v, nil
	}
	refresh := func(ctx context.Context) error {
		defer r.refreshing.Delete(ik)
		run := func(ctx context.Context) error {
			cur, ok, err := r.Get(ctx, createdKey)
			if err != nil || !ok || !bytes.Equal(cur, c) {
				return err
			}
			_, err = store(ctx)
			return err
		}
		lp, ok := r.store.(LockProvider)
		if !ok {
			return run(ctx)
		}
		_, err := WithLock(ctx, lp.Lock("illuminate:cache:flexible:lock:"+ik, o.LockTTL, o.LockOwner), run)
		return err
	}
	concurrency.Defer(ctx, refresh)
	return v, nil
}

// flushRedisTags is RedisTaggedCache::flush: for each tag, delete the
// keys it holds (1000 at a time, with the source's script that also
// removes them from the tag's sorted set); on a cluster, delete the keys
// and the tag sets.
func flushRedisTags(ctx context.Context, t *RedisTagSet) error {
	s := t.store
	if s.clustered() {
		err := t.Entries(ctx, func(entries []string) error {
			for _, e := range entries {
				if err := s.conn.Del(ctx, s.key(e)).Err(); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			return err
		}
		return t.Flush(ctx)
	}
	cachePrefix := s.key("")
	pattern := strings.ReplaceAll(cachePrefix, "-", "%-")
	for _, name := range t.names {
		one := &RedisTagSet{store: s, names: []string{name}}
		tagKey := s.key(redisTagKey(name))
		err := one.Entries(ctx, func(entries []string) error {
			keys := make([]string, len(entries))
			for i, e := range entries {
				keys[i] = cachePrefix + e
			}
			return flushTagScript.Run(ctx, s.conn, keys, pattern, tagKey).Err()
		})
		if err != nil && !isRedisNil(err) {
			return err
		}
	}
	return nil
}
