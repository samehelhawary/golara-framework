package cache

import (
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // the source framework's tagged key hash, not a security use
	"encoding/hex"
	"strconv"
	"strings"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// TagSet is a set of tag names over a store: the source framework's
// TagSet. Its namespace prefixes the keys of a tagged Repository, so
// resetting a tag makes every key stored under it unreachable.
type TagSet interface {
	// Names returns the tag names.
	Names() []string
	// Namespace returns the namespace of the tags: their ids joined
	// with "|".
	Namespace(ctx context.Context) (string, error)
	// Reset gives every tag a new id.
	Reset(ctx context.Context) error
	// Flush removes every tag's id.
	Flush(ctx context.Context) error
}

// taggedKey is TaggedCache::taggedItemKey: sha1 of the namespace, then
// the key.
func taggedKey(namespace, key string) string {
	sum := sha1.Sum([]byte(namespace)) //nolint:gosec // see the import
	return hex.EncodeToString(sum[:]) + ":" + key
}

// NewTagSet returns the source framework's TagSet of names on store: each
// tag's id is kept at "tag:{name}:key".
func NewTagSet(store Store, names []string) TagSet {
	return &tagSet{store: store, names: names}
}

type tagSet struct {
	store Store
	names []string
}

func (t *tagSet) Names() []string { return t.names }

func tagKey(name string) string { return "tag:" + name + ":key" }

// newTagID is PHP's uniqid with more entropy, without its dot: hex seconds and
// microseconds, then random digits.
func newTagID(ctx context.Context) string {
	now := chrono.Now(ctx)
	var b [4]byte
	_, _ = rand.Read(b[:])
	r := (uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])) % 100000000
	return strconv.FormatInt(now.Unix(), 16) + leftPad(strconv.FormatInt(int64(now.Nanosecond()/1000), 16), 5) + leftPad(strconv.FormatUint(uint64(r), 10), 8)
}

func leftPad(s string, n int) string {
	if len(s) >= n {
		return s
	}
	return strings.Repeat("0", n-len(s)) + s
}

func (t *tagSet) resetTag(ctx context.Context, name string) (string, error) {
	id := newTagID(ctx)
	return id, t.store.Forever(ctx, tagKey(name), []byte(id))
}

func (t *tagSet) tagID(ctx context.Context, name string) (string, error) {
	v, ok, err := t.store.Get(ctx, tagKey(name))
	if err != nil {
		return "", err
	}
	if ok && len(v) > 0 {
		return string(v), nil
	}
	return t.resetTag(ctx, name)
}

func (t *tagSet) Namespace(ctx context.Context) (string, error) {
	ids := make([]string, len(t.names))
	for i, n := range t.names {
		id, err := t.tagID(ctx, n)
		if err != nil {
			return "", err
		}
		ids[i] = id
	}
	return strings.Join(ids, "|"), nil
}

func (t *tagSet) Reset(ctx context.Context) error {
	for _, n := range t.names {
		if _, err := t.resetTag(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

func (t *tagSet) Flush(ctx context.Context) error {
	for _, n := range t.names {
		if _, err := t.store.Forget(ctx, tagKey(n)); err != nil {
			return err
		}
	}
	return nil
}

// RedisTagSet is the source framework's RedisTagSet: each tag is a sorted
// set at "tag:{name}:entries" of the keys stored under it, scored by
// their expiration timestamp (-1: forever), so tags stay interoperable
// with PHP applications sharing the Redis database and prefix.
type RedisTagSet struct {
	store *Redis
	names []string
}

var _ TagSet = (*RedisTagSet)(nil)

// Names returns the tag names.
func (t *RedisTagSet) Names() []string { return t.names }

func redisTagKey(name string) string { return "tag:" + name + ":entries" }

// Namespace returns the tag keys joined with "|": Redis tag ids never
// change.
func (t *RedisTagSet) Namespace(context.Context) (string, error) {
	ids := make([]string, len(t.names))
	for i, n := range t.names {
		ids[i] = redisTagKey(n)
	}
	return strings.Join(ids, "|"), nil
}

// Reset removes every tag's sorted set.
func (t *RedisTagSet) Reset(ctx context.Context) error { return t.Flush(ctx) }

// Flush removes every tag's sorted set.
func (t *RedisTagSet) Flush(ctx context.Context) error {
	for _, n := range t.names {
		if _, err := t.store.Forget(ctx, redisTagKey(n)); err != nil {
			return err
		}
	}
	return nil
}

// AddEntry records key (a tagged key, without the cache prefix) in every
// tag: scored by its expiration, or -1 for a ttl of 0 or less. With nx it
// only adds missing entries (the source's updateWhen "NX").
func (t *RedisTagSet) AddEntry(ctx context.Context, key string, ttl time.Duration, nx bool) error {
	score := float64(-1)
	if s := ttlSeconds(ttl); s > 0 {
		score = float64(chrono.Now(ctx).Unix() + s)
	}
	c := t.store.conn
	for _, n := range t.names {
		k := t.store.key(redisTagKey(n))
		var err error
		if nx {
			err = c.ZAddNX(ctx, k, zMember(score, key)).Err()
		} else {
			err = c.ZAdd(ctx, k, zMember(score, key)).Err()
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// Entries calls fn with the entries of every tag, in batches of at most
// 1000 (ZSCAN).
func (t *RedisTagSet) Entries(ctx context.Context, fn func(entries []string) error) error {
	for _, n := range t.names {
		if err := t.tagEntries(ctx, n, fn); err != nil {
			return err
		}
	}
	return nil
}

func (t *RedisTagSet) tagEntries(ctx context.Context, name string, fn func(entries []string) error) error {
	k := t.store.key(redisTagKey(name))
	var cursor uint64
	for {
		res, next, err := t.store.conn.ZScan(ctx, k, cursor, "*", 1000).Result()
		if err != nil {
			return err
		}
		// ZSCAN returns member, score pairs.
		seen := make(map[string]bool, len(res)/2)
		batch := make([]string, 0, len(res)/2)
		for i := 0; i < len(res); i += 2 {
			if !seen[res[i]] {
				seen[res[i]] = true
				batch = append(batch, res[i])
			}
		}
		if len(batch) > 0 {
			if err := fn(batch); err != nil {
				return err
			}
		}
		if next == 0 {
			return nil
		}
		cursor = next
	}
}

// FlushStaleEntries removes the expired entries of every tag
// (ZREMRANGEBYSCORE 0 now, in one pipeline).
func (t *RedisTagSet) FlushStaleEntries(ctx context.Context) error {
	now := strconv.FormatInt(chrono.Now(ctx).Unix(), 10)
	pipe := t.store.conn.Pipeline()
	for _, n := range t.names {
		pipe.ZRemRangeByScore(ctx, t.store.key(redisTagKey(n)), "0", now)
	}
	_, err := pipe.Exec(ctx)
	return err
}
