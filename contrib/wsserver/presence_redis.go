package wsserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/redis"
)

// The scripts of RedisPresenceStore. Each runs atomically, so that two
// nodes joining or leaving at once agree on who was first and last.
var (
	// KEYS: node's channels, nodes, app's channels, channel's nodes,
	// users, conns, node's users. ARGV: node, "app\nchannel", channel,
	// user ID ("" outside presence channels), user info.
	joinScript = goredis.NewScript(`
redis.call('SADD', KEYS[1], ARGV[2])
redis.call('SADD', KEYS[2], ARGV[1])
redis.call('HINCRBY', KEYS[3], ARGV[3], 1)
redis.call('HINCRBY', KEYS[4], ARGV[1], 1)
if ARGV[4] == '' then
  return {0}
end
redis.call('HINCRBY', KEYS[7], ARGV[4], 1)
redis.call('HSETNX', KEYS[5], ARGV[4], ARGV[5])
local first = 0
if redis.call('HINCRBY', KEYS[6], ARGV[4], 1) == 1 then
  first = 1
end
return {first, redis.call('HGETALL', KEYS[5])}`)

	// The keys of joinScript but the nodes; ARGV: node, "app\nchannel",
	// channel, user ID. Returns 1 when the user left the channel.
	leaveScript = goredis.NewScript(`
local n = tonumber(redis.call('HGET', KEYS[3], ARGV[1]) or '0')
if n <= 0 then
  return 0
end
if n == 1 then
  redis.call('HDEL', KEYS[3], ARGV[1])
  redis.call('SREM', KEYS[1], ARGV[2])
else
  redis.call('HINCRBY', KEYS[3], ARGV[1], -1)
end
if redis.call('HINCRBY', KEYS[2], ARGV[3], -1) <= 0 then
  redis.call('HDEL', KEYS[2], ARGV[3])
end
if ARGV[4] == '' then
  return 0
end
local u = tonumber(redis.call('HGET', KEYS[6], ARGV[4]) or '0')
if u <= 0 then
  return 0
end
if u == 1 then
  redis.call('HDEL', KEYS[6], ARGV[4])
else
  redis.call('HINCRBY', KEYS[6], ARGV[4], -1)
end
if redis.call('HINCRBY', KEYS[5], ARGV[4], -1) <= 0 then
  redis.call('HDEL', KEYS[5], ARGV[4])
  redis.call('HDEL', KEYS[4], ARGV[4])
  return 1
end
return 0`)

	// KEYS: heartbeat. ARGV: ttl in milliseconds. Returns 1 when the
	// previous heartbeat was alive.
	heartbeatScript = goredis.NewScript(`
local alive = redis.call('EXISTS', KEYS[1])
redis.call('SET', KEYS[1], '1', 'PX', ARGV[1])
return alive`)

	// KEYS: heartbeat, then the keys of leaveScript. ARGV: node,
	// "app\nchannel", channel. Returns {alive} and then the users that
	// left the channel.
	removeChannelScript = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then
  return {1}
end
local n = tonumber(redis.call('HGET', KEYS[4], ARGV[1]) or '0')
redis.call('HDEL', KEYS[4], ARGV[1])
if n > 0 and redis.call('HINCRBY', KEYS[3], ARGV[3], -n) <= 0 then
  redis.call('HDEL', KEYS[3], ARGV[3])
end
local out = {0}
local users = redis.call('HGETALL', KEYS[7])
for i = 1, #users, 2 do
  if redis.call('HINCRBY', KEYS[6], users[i], -tonumber(users[i + 1])) <= 0 then
    redis.call('HDEL', KEYS[6], users[i])
    redis.call('HDEL', KEYS[5], users[i])
    table.insert(out, users[i])
  end
end
redis.call('DEL', KEYS[7])
redis.call('SREM', KEYS[2], ARGV[2])
return out`)

	// KEYS: heartbeat, node's channels, nodes. ARGV: node. Forgets a
	// dead node that has no channel left.
	removeNodeScript = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 or redis.call('SCARD', KEYS[2]) > 0 then
  return 0
end
redis.call('SREM', KEYS[3], ARGV[1])
return 1`)
)

// RedisPresenceStore returns a PresenceStore in a Redis connection, the
// one the processes of a cluster share. Its keys start with the
// connection's prefix and "{prefix}:" (DefaultChannel when prefix is ""),
// a hash tag that keeps them in one slot of a Redis Cluster:
//
//	{p}:nodes                                  set of the nodes that joined channels
//	{p}:node:<node>                            the node's heartbeat (expires after the TTL)
//	{p}:node:<node>:channels                   set of "<app>\n<channel>" the node joined
//	{p}:app:<app>:channels                     hash channel -> subscriptions
//	{p}:app:<app>:channel:<ch>:nodes           hash node -> subscriptions
//	{p}:app:<app>:channel:<ch>:users           hash user ID -> user_info
//	{p}:app:<app>:channel:<ch>:conns           hash user ID -> connections
//	{p}:app:<app>:channel:<ch>:node:<node>     hash user ID -> connections through the node
func RedisPresenceStore(conn *redis.Conn, prefix string) PresenceStore {
	if prefix == "" {
		prefix = DefaultChannel
	}
	return &redisStore{conn: conn, prefix: conn.Key("{" + prefix + "}:")}
}

type redisStore struct {
	conn   *redis.Conn
	prefix string
}

func (r *redisStore) key(parts ...string) string { return r.prefix + strings.Join(parts, ":") }

func (r *redisStore) heartbeatKey(node string) string { return r.key("node", node) }

func (r *redisStore) nodeChannelsKey(node string) string { return r.key("node", node, "channels") }

// channelKeys are the keys of leaveScript.
func (r *redisStore) channelKeys(node, app, channel string) []string {
	ch := r.key("app", app, "channel", channel)
	return []string{r.nodeChannelsKey(node), r.key("app", app, "channels"), ch + ":nodes",
		ch + ":users", ch + ":conns", ch + ":node:" + node}
}

func (r *redisStore) Join(ctx context.Context, node string, m PresenceMember, info json.RawMessage) (bool, map[string]json.RawMessage, error) {
	keys := r.channelKeys(node, m.App, m.Channel)
	keys = slices.Insert(keys, 1, r.key("nodes"))
	res, err := joinScript.Run(ctx, r.conn, keys, node, m.App+"\n"+m.Channel, m.Channel, m.UserID, string(orNull(info))).Slice()
	if err != nil || m.UserID == "" {
		return false, nil, err
	}
	if len(res) != 2 {
		return false, nil, fmt.Errorf("wsserver: unexpected join result %v", res)
	}
	pairs, _ := res[1].([]any)
	members := make(map[string]json.RawMessage, len(pairs)/2)
	for i := 0; i+1 < len(pairs); i += 2 {
		id, _ := pairs[i].(string)
		info, _ := pairs[i+1].(string)
		members[id] = json.RawMessage(info)
	}
	return luaInt(res[0]) == 1, members, nil
}

func (r *redisStore) Leave(ctx context.Context, node string, m PresenceMember) (bool, error) {
	n, err := leaveScript.Run(ctx, r.conn, r.channelKeys(node, m.App, m.Channel), node, m.App+"\n"+m.Channel, m.Channel, m.UserID).Int()
	return n == 1, err
}

func (r *redisStore) Channels(ctx context.Context, app, prefix string) ([]ChannelInfo, error) {
	all, err := r.conn.HGetAll(ctx, r.key("app", app, "channels")).Result()
	if err != nil {
		return nil, err
	}
	out := []ChannelInfo{}
	for name, subs := range all {
		var n int
		if _, err := fmt.Sscan(subs, &n); err != nil || n <= 0 || !strings.HasPrefix(name, prefix) {
			continue
		}
		out = append(out, ChannelInfo{Name: name, Subscriptions: n})
	}
	slices.SortFunc(out, func(x, y ChannelInfo) int { return strings.Compare(x.Name, y.Name) })
	pipe := r.conn.Pipeline()
	counts := make([]*goredis.IntCmd, len(out))
	for i, ci := range out {
		if kindOf(ci.Name) == presence {
			counts[i] = pipe.HLen(ctx, r.key("app", app, "channel", ci.Name, "users"))
		}
	}
	if pipe.Len() > 0 {
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, err
		}
	}
	for i, c := range counts {
		if c != nil {
			out[i].Users = int(c.Val())
		}
	}
	return out, nil
}

func (r *redisStore) Members(ctx context.Context, app, channel string) (map[string]json.RawMessage, error) {
	all, err := r.conn.HGetAll(ctx, r.key("app", app, "channel", channel, "users")).Result()
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(all))
	for id, info := range all {
		out[id] = json.RawMessage(info)
	}
	return out, nil
}

func (r *redisStore) Heartbeat(ctx context.Context, node string, ttl time.Duration) (bool, error) {
	n, err := heartbeatScript.Run(ctx, r.conn, []string{r.heartbeatKey(node)}, max(ttl.Milliseconds(), 1)).Int()
	return n == 1, err
}

func (r *redisStore) Forget(ctx context.Context, node string) error {
	return r.conn.Del(ctx, r.heartbeatKey(node)).Err()
}

func (r *redisStore) DeadNodes(ctx context.Context) ([]string, error) {
	nodes, err := r.conn.SMembers(ctx, r.key("nodes")).Result()
	if err != nil || len(nodes) == 0 {
		return nil, err
	}
	slices.Sort(nodes)
	pipe := r.conn.Pipeline()
	exists := make([]*goredis.IntCmd, len(nodes))
	for i, n := range nodes {
		exists[i] = pipe.Exists(ctx, r.heartbeatKey(n))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, err
	}
	var dead []string
	for i, n := range nodes {
		if exists[i].Val() == 0 {
			dead = append(dead, n)
		}
	}
	return dead, nil
}

func (r *redisStore) RemoveNode(ctx context.Context, node string) ([]PresenceMember, error) {
	channels, err := r.conn.SMembers(ctx, r.nodeChannelsKey(node)).Result()
	if err != nil {
		return nil, err
	}
	slices.Sort(channels)
	var left []PresenceMember
	for _, ac := range channels {
		i := strings.LastIndexByte(ac, '\n')
		if i < 0 {
			continue
		}
		app, channel := ac[:i], ac[i+1:]
		keys := append([]string{r.heartbeatKey(node)}, r.channelKeys(node, app, channel)...)
		res, err := removeChannelScript.Run(ctx, r.conn, keys, node, ac, channel).Slice()
		if err != nil {
			return left, err
		}
		if len(res) == 0 || luaInt(res[0]) == 1 {
			return left, nil // alive again
		}
		for _, u := range res[1:] {
			id, _ := u.(string)
			left = append(left, PresenceMember{App: app, Channel: channel, UserID: id})
		}
	}
	err = removeNodeScript.Run(ctx, r.conn, []string{r.heartbeatKey(node), r.nodeChannelsKey(node), r.key("nodes")}, node).Err()
	if errors.Is(err, goredis.Nil) {
		err = nil
	}
	return left, err
}

// luaInt reads an integer of a script's reply.
func luaInt(v any) int64 {
	n, _ := v.(int64)
	return n
}
