package wsserver

import (
	"context"
	"testing"

	"github.com/samehelhawary/golara-framework/redis"
)

// testPrefix returns a key prefix of its own for a test and deletes its
// keys when the test ends.
func testPrefix(t *testing.T, conn *redis.Conn) string {
	t.Helper()
	prefix := "golara-wsserver-test-" + newSocketID()
	t.Cleanup(func() {
		ctx := context.Background()
		if keys, _ := conn.Keys(ctx, conn.Key("{"+prefix+"}:*")).Result(); len(keys) > 0 {
			conn.Del(ctx, keys...)
		}
	})
	return prefix
}

func TestRedisPresenceStore(t *testing.T) {
	conn := testRedis(t)
	prefix := testPrefix(t, conn)
	st := RedisPresenceStore(conn, prefix)
	storeContract(t, st, "1")
	if rs := RedisPresenceStore(conn, "").(*redisStore); rs.prefix != "{"+DefaultChannel+"}:" {
		t.Errorf("default prefix %q", rs.prefix)
	}
	// Every key was removed with the members.
	keys, err := conn.Keys(context.Background(), "{"+prefix+"}:*").Result()
	if err != nil || len(keys) != 0 {
		t.Errorf("keys left: %v %v", keys, err)
	}
}

func TestRedisPresenceAcrossNodes(t *testing.T) {
	conn := testRedis(t)
	prefix := testPrefix(t, conn)
	ps := RedisPubSub(conn, prefix)
	a, b := startShared(t, ps, RedisPresenceStore(conn, prefix)), startShared(t, ps, RedisPresenceStore(conn, prefix))
	link(t, a.harness, b.harness)
	presenceScenario(t, a, b)
}

func TestRedisDeadNodeCleanup(t *testing.T) {
	conn := testRedis(t)
	prefix := testPrefix(t, conn)
	ps := RedisPubSub(conn, prefix)
	a, b := startShared(t, ps, RedisPresenceStore(conn, prefix)), startShared(t, ps, RedisPresenceStore(conn, prefix))
	link(t, a.harness, b.harness)
	deadNodeScenario(t, a, b)
}
