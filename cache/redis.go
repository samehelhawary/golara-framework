package cache

import (
	"context"
	"errors"
	"strconv"
	"strings"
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

var _ LockStore = (*Redis)(nil)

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

func (s *Redis) key(k string) string { return s.conn.Key(s.prefix + k) }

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

// Put stores value at key: SETEX with whole seconds, or SET without a
// ttl.
func (s *Redis) Put(ctx context.Context, key string, value []byte, ttl time.Duration) error {
	if secs := ttlSeconds(ttl); secs > 0 {
		return s.conn.SetEx(ctx, s.key(key), value, time.Duration(secs)*time.Second).Err()
	}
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
