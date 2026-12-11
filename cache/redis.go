package cache

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/redis"
)

// The source framework's Lua scripts (Illuminate\Cache\LuaScripts).
var (
	addScript = goredis.NewScript(`return redis.call('exists',KEYS[1])<1 and redis.call('setex',KEYS[1],ARGV[2],ARGV[1])`)

	releaseLockScript = goredis.NewScript(`if redis.call("get",KEYS[1]) == ARGV[1] then
    return redis.call("del",KEYS[1])
else
    return 0
end`)

	// flushTagScript is RedisTaggedCache::flush's script: delete the keys
	// and remove them from the tag's sorted set.
	flushTagScript = goredis.NewScript(`local prefix = table.remove(ARGV, 1)

for i, key in ipairs(KEYS) do
    redis.call('DEL', key)

    for j, arg in ipairs(ARGV) do
        local zkey = string.gsub(key, prefix, "")
        redis.call('ZREM', arg, zkey)
    end
end`)

	refreshLockScript = goredis.NewScript(`if redis.call("get",KEYS[1]) == ARGV[1] then
    if tonumber(ARGV[2]) > 0 then
        return redis.call("expire",KEYS[1],ARGV[2])
    end

    redis.call("persist",KEYS[1])

    return 1
else
    return 0
end`)
)

// Redis stores values and locks in Redis, with the source framework's key
// names: the connection prefix (options.prefix), then the cache prefix,
// then the key. Locks use the lock connection, which is the store's
// connection unless set.
type Redis struct {
	conn     *redis.Conn
	lockConn *redis.Conn
	prefix   string
}

var (
	_ LockStore       = (*Redis)(nil)
	_ LockFlusher     = (*Redis)(nil)
	_ TagStore        = (*Redis)(nil)
	_ StaleTagFlusher = (*Redis)(nil)
)

// NewRedis returns a Redis store on conn, with locks on lockConn (conn
// when nil) and keys prefixed with prefix.
func NewRedis(conn, lockConn *redis.Conn, prefix string) *Redis {
	if lockConn == nil {
		lockConn = conn
	}
	return &Redis{conn: conn, lockConn: lockConn, prefix: prefix}
}

// Connection returns the store's connection.
func (s *Redis) Connection() *redis.Conn { return s.conn }

// LockConnection returns the connection of the store's locks.
func (s *Redis) LockConnection() *redis.Conn { return s.lockConn }

// Prefix returns the cache prefix.
func (s *Redis) Prefix() string { return s.prefix }

func (s *Redis) key(k string) string { return s.conn.Key(s.prefix + k) }

func zMember(score float64, m string) goredis.Z { return goredis.Z{Score: score, Member: m} }

// Get returns the value at key.
func (s *Redis) Get(ctx context.Context, key string) ([]byte, bool, error) {
	v, err := s.conn.Get(ctx, s.key(key)).Bytes()
	if errors.Is(err, goredis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return v, true, nil
}

// Many returns the values at keys with MGET; on a cluster, where the
// keys may hash to different slots, with one GET per key in a pipeline
// (the source's manyViaPipeline).
func (s *Redis) Many(ctx context.Context, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	if len(keys) == 0 {
		return out, nil
	}
	if s.clustered() {
		return s.manyViaPipeline(ctx, keys)
	}
	full := make([]string, len(keys))
	for i, k := range keys {
		full[i] = s.key(k)
	}
	vals, err := s.conn.MGet(ctx, full...).Result()
	if err != nil {
		return nil, err
	}
	for i, v := range vals {
		if b, ok := redisBytes(v); ok {
			out[keys[i]] = b
		}
	}
	return out, nil
}

// manyViaPipeline is the source's manyViaPipeline: one GET per key in a
// pipeline, for keys that may hash to different cluster slots.
func (s *Redis) manyViaPipeline(ctx context.Context, keys []string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(keys))
	if len(keys) < 2 {
		return manyEach(ctx, s, keys)
	}
	pipe := s.conn.Pipeline()
	cmds := make([]*goredis.StringCmd, len(keys))
	for i, k := range keys {
		cmds[i] = pipe.Get(ctx, s.key(k))
	}
	if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, goredis.Nil) {
		return nil, err
	}
	for i, c := range cmds {
		if b, err := c.Bytes(); err == nil {
			out[keys[i]] = b
		}
	}
	return out, nil
}

func redisBytes(v any) ([]byte, bool) {
	switch x := v.(type) {
	case string:
		return []byte(x), true
	case []byte:
		return x, true
	}
	return nil, false
}

// Put stores value at key: SETEX with whole seconds, or SET without a
// ttl.
func (s *Redis) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if secs := ttlSeconds(ttl); secs > 0 {
		return s.conn.SetEx(ctx, s.key(key), value, time.Duration(secs)*time.Second).Err()
	}
	return s.conn.Set(ctx, s.key(key), value, 0).Err()
}

// PutMany stores values in one MULTI/EXEC pipeline (SETEX, or SET
// without a ttl).
func (s *Redis) PutMany(ctx context.Context, values map[string][]byte, ttl time.Duration) error {
	if len(values) == 0 {
		return nil
	}
	if s.clustered() {
		return putManyEach(ctx, s, values, ttl)
	}
	secs := ttlSeconds(ttl)
	_, err := s.conn.TxPipelined(ctx, func(p goredis.Pipeliner) error {
		for k, v := range values {
			if secs > 0 {
				p.SetEx(ctx, s.key(k), v, time.Duration(secs)*time.Second)
			} else {
				p.Set(ctx, s.key(k), v, 0)
			}
		}
		return nil
	})
	return err
}

// clustered reports whether the connection is a Redis Cluster client,
// where multi-key commands must stay in one slot.
func (s *Redis) clustered() bool {
	_, ok := s.conn.UniversalClient.(*goredis.ClusterClient)
	return ok
}

// Forever stores value at key without expiry (SET).
func (s *Redis) Forever(ctx context.Context, key string, value []byte) error {
	return s.conn.Set(ctx, s.key(key), value, 0).Err()
}

// Add stores value at key when it is missing, with the source's add
// script (SET NX without a ttl).
func (s *Redis) Add(ctx context.Context, key string, value []byte, ttl time.Duration) (bool, error) {
	secs := ttlSeconds(ttl)
	if secs == 0 {
		return s.conn.SetNX(ctx, s.key(key), value, 0).Result()
	}
	res, err := addScript.Run(ctx, s.conn, []string{s.key(key)}, value, secs).Result()
	if errors.Is(err, goredis.Nil) {
		// Lua false becomes a nil reply.
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return truthy(res), nil
}

func isRedisNil(err error) bool { return errors.Is(err, goredis.Nil) }

func truthy(v any) bool {
	switch x := v.(type) {
	case int64:
		return x != 0
	case string:
		return x != "" && x != "0"
	case bool:
		return x
	}
	return v != nil
}

// Forget removes key.
func (s *Redis) Forget(ctx context.Context, key string) (bool, error) {
	n, err := s.conn.Del(ctx, s.key(key)).Result()
	return n > 0, err
}

// Increment runs INCRBY on key.
func (s *Redis) Increment(ctx context.Context, key string, by int64) (int64, error) {
	n, err := s.conn.IncrBy(ctx, s.key(key), by).Result()
	if err != nil && strings.Contains(err.Error(), "not an integer") {
		return 0, ErrNotInteger
	}
	return n, err
}

// Decrement runs DECRBY on key.
func (s *Redis) Decrement(ctx context.Context, key string, by int64) (int64, error) {
	n, err := s.conn.DecrBy(ctx, s.key(key), by).Result()
	if err != nil && strings.Contains(err.Error(), "not an integer") {
		return 0, ErrNotInteger
	}
	return n, err
}

// Touch sets a new ttl on key with EXPIRE (PERSIST for a ttl of 0 or
// less).
func (s *Redis) Touch(ctx context.Context, key string, ttl time.Duration) (bool, error) {
	if secs := ttlSeconds(ttl); secs > 0 {
		return s.conn.Expire(ctx, s.key(key), time.Duration(secs)*time.Second).Result()
	}
	n, err := s.conn.Exists(ctx, s.key(key)).Result()
	if err != nil || n == 0 {
		return false, err
	}
	return true, s.conn.Persist(ctx, s.key(key)).Err()
}

// Flush runs FLUSHDB on the store's connection, as the source does: it
// removes every key of the database, not only the cache's.
//
// On a cluster every master is flushed, as the source's
// PhpRedisClusterConnection::flushdb does: FLUSHDB without a key would
// reach one node only.
func (s *Redis) Flush(ctx context.Context) error {
	if cc, ok := s.conn.UniversalClient.(*goredis.ClusterClient); ok {
		return cc.ForEachMaster(ctx, func(ctx context.Context, c *goredis.Client) error {
			return c.FlushDB(ctx).Err()
		})
	}
	return s.conn.FlushDB(ctx).Err()
}

// FlushLocks runs FLUSHDB on the lock connection; it fails with
// ErrLocksShared when locks use the store's connection.
func (s *Redis) FlushLocks(ctx context.Context) error {
	if !s.HasSeparateLockStore() {
		return ErrLocksShared
	}
	return s.lockConn.FlushDB(ctx).Err()
}

// HasSeparateLockStore reports whether locks use another connection.
func (s *Redis) HasSeparateLockStore() bool { return s.lockConn != s.conn }

// TagSet returns the RedisTagSet of names.
func (s *Redis) TagSet(names []string) TagSet { return &RedisTagSet{store: s, names: names} }

// FlushStaleTags removes the expired entries of every tag of the store:
// it scans for "tag:*:entries" keys and prunes them 1000 tags at a time.
func (s *Redis) FlushStaleTags(ctx context.Context) error {
	prefix := s.key("")
	match := prefix + "tag:*:entries"
	var (
		cursor uint64
		batch  []string
		seen   = map[string]bool{}
	)
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		err := (&RedisTagSet{store: s, names: batch}).FlushStaleEntries(ctx)
		batch = nil
		return err
	}
	scan := func(ctx context.Context, c goredis.Cmdable) error {
		cursor = 0
		for {
			keys, next, err := c.Scan(ctx, cursor, match, 1000).Result()
			if err != nil {
				return err
			}
			for _, k := range keys {
				name, ok := strings.CutPrefix(k, prefix+"tag:")
				if !ok {
					continue
				}
				name, ok = strings.CutSuffix(name, ":entries")
				if !ok || seen[name] {
					continue
				}
				seen[name] = true
				batch = append(batch, name)
				if len(batch) == 1000 {
					if err := flush(); err != nil {
						return err
					}
				}
			}
			if next == 0 {
				return nil
			}
			cursor = next
		}
	}
	// SCAN without a key reaches one node of a cluster: scan each master.
	var err error
	if cc, ok := s.conn.UniversalClient.(*goredis.ClusterClient); ok {
		var mu sync.Mutex
		err = cc.ForEachMaster(ctx, func(ctx context.Context, c *goredis.Client) error {
			mu.Lock()
			defer mu.Unlock()
			return scan(ctx, c)
		})
	} else {
		err = scan(ctx, s.conn)
	}
	if err != nil {
		return err
	}
	return flush()
}

// Lock returns a lock on name in the lock connection.
func (s *Redis) Lock(name string, ttl time.Duration, owner ...string) Lock {
	o := ""
	if len(owner) > 0 {
		o = owner[0]
	}
	return NewLock(redisLocks{s.lockConn}, s.lockConn.Key(s.prefix+name), ttl, o)
}

// RestoreLock returns the lock on name for owner.
func (s *Redis) RestoreLock(name, owner string) Lock { return s.Lock(name, 0, owner) }

// redisLocks is the source framework's RedisLock; names are full keys.
type redisLocks struct{ c *redis.Conn }

func (d redisLocks) Acquire(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	exp := time.Duration(ttlSeconds(ttl)) * time.Second
	return d.c.SetNX(ctx, name, owner, exp).Result()
}

func (d redisLocks) Release(ctx context.Context, name, owner string) (bool, error) {
	res, err := releaseLockScript.Run(ctx, d.c, []string{name}, owner).Result()
	if err != nil {
		return false, err
	}
	return truthy(res), nil
}

func (d redisLocks) ForceRelease(ctx context.Context, name string) error {
	return d.c.Del(ctx, name).Err()
}

func (d redisLocks) CurrentOwner(ctx context.Context, name string) (string, bool, error) {
	v, err := d.c.Get(ctx, name).Result()
	if errors.Is(err, goredis.Nil) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (d redisLocks) Refresh(ctx context.Context, name, owner string, ttl time.Duration) (bool, error) {
	res, err := refreshLockScript.Run(ctx, d.c, []string{name}, owner, strconv.FormatInt(ttlSeconds(ttl), 10)).Result()
	if err != nil {
		return false, err
	}
	return truthy(res), nil
}
