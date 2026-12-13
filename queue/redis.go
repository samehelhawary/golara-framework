package queue

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/samehelhawary/golara-framework/redis"
	"github.com/samehelhawary/golara-framework/support/str"
)

// The source framework's Queue\LuaScripts (pop with one change, see
// redisPopScript): a Go worker and a PHP worker can share a Redis queue.
var (
	redisSizeScript = goredis.NewScript(`return redis.call('llen', KEYS[1]) + redis.call('zcard', KEYS[2]) + redis.call('zcard', KEYS[3])`)

	redisPushScript = goredis.NewScript(`-- Push the job onto the queue...
redis.call('rpush', KEYS[1], ARGV[1])
-- Push a notification onto the "notify" queue...
redis.call('rpush', KEYS[2], 1)`)

	redisLaterScript = goredis.NewScript(`-- Push the job onto the delayed queue...
redis.call('zadd', KEYS[1], ARGV[1], ARGV[2])`)

	// redisPopScript is the source's pop script, except that a payload
	// ending with its attempts (Go's and the source's do) has them
	// incremented in place: re-encoding with cjson, as the source does,
	// turns [] into {} and reorders the keys, which Go jobs cannot decode.
	// Other payloads take the source's path.
	redisPopScript = goredis.NewScript(`-- Pop the first job off of the queue...
local job = redis.call('lpop', KEYS[1])
local reserved = false

if(job ~= false) then
    -- Increment the attempt count and place job on the reserved queue...
    local n = #job
    local at = string.find(job, ',"attempts":', math.max(1, n - 32), true)
    local digits = at and string.sub(job, at + 12, n - 1)
    if(digits ~= nil and string.byte(job, n) == 125 and string.find(digits, '^%d+$') ~= nil) then
        reserved = string.sub(job, 1, at + 11) .. string.format('%d', tonumber(digits) + 1) .. '}'
    else
        reserved = cjson.decode(job)
        reserved['attempts'] = reserved['attempts'] + 1
        reserved = cjson.encode(reserved)
    end
    redis.call('zadd', KEYS[2], ARGV[1], reserved)
    redis.call('lpop', KEYS[3])
end

return {job, reserved}`)

	redisReleaseScript = goredis.NewScript(`-- Remove the job from the current queue...
redis.call('zrem', KEYS[2], ARGV[1])

-- Add the job onto the "delayed" queue...
redis.call('zadd', KEYS[1], ARGV[2], ARGV[1])

return true`)

	redisMigrateScript = goredis.NewScript(`-- Get all of the jobs with an expired "score"...
local val = redis.call('zrangebyscore', KEYS[1], '-inf', ARGV[1], 'limit', 0, ARGV[2])

-- If we have values in the array, we will remove them from the first queue
-- and add them onto the destination queue in chunks of 100, which moves
-- all of the appropriate jobs onto the destination queue very safely.
if(next(val) ~= nil) then
    redis.call('zremrangebyrank', KEYS[1], 0, #val - 1)

    for i = 1, #val, 100 do
        redis.call('rpush', KEYS[2], unpack(val, i, math.min(i+99, #val)))
        -- Push a notification for every job that was migrated...
        for j = i, math.min(i+99, #val) do
            redis.call('rpush', KEYS[3], 1)
        end
    end
end

return val`)

	// redisMigratePopScript runs, in one call, what the source's pop does
	// in three: migrateExpiredJobs from the delayed set, then from the
	// reserved set when retry_after is set (ARGV[4] = 1), then the pop
	// (redisPopScript). Each script call costs Redis about as much as the
	// work, so this triples the jobs a Redis server hands out.
	// It also reserves up to ARGV[5] jobs at once, one per worker
	// goroutine waiting in Pop (see popGroup): each job still gets its own
	// entry and expiry in the reserved set, as with single pops.
	// KEYS: queue, delayed, reserved, notify. ARGV: now, batch size,
	// reservation expiry, migrate reserved, jobs to reserve. It returns
	// the jobs and their reserved payloads, in pairs.
	redisMigratePopScript = goredis.NewScript(`local function migrate(from, to, notify)
    local val = redis.call('zrangebyscore', from, '-inf', ARGV[1], 'limit', 0, ARGV[2])
    if(next(val) ~= nil) then
        redis.call('zremrangebyrank', from, 0, #val - 1)
        for i = 1, #val, 100 do
            redis.call('rpush', to, unpack(val, i, math.min(i+99, #val)))
            for j = i, math.min(i+99, #val) do
                redis.call('rpush', notify, 1)
            end
        end
    end
end

migrate(KEYS[2], KEYS[1], KEYS[4])
if(ARGV[4] == '1') then
    migrate(KEYS[3], KEYS[1], KEYS[4])
end

local out = {}
for i = 1, tonumber(ARGV[5]) do
    local job = redis.call('lpop', KEYS[1])
    if(job == false) then
        break
    end
    local reserved
    local n = #job
    local at = string.find(job, ',"attempts":', math.max(1, n - 32), true)
    local digits = at and string.sub(job, at + 12, n - 1)
    if(digits ~= nil and string.byte(job, n) == 125 and string.find(digits, '^%d+$') ~= nil) then
        reserved = string.sub(job, 1, at + 11) .. string.format('%d', tonumber(digits) + 1) .. '}'
    else
        reserved = cjson.decode(job)
        reserved['attempts'] = reserved['attempts'] + 1
        reserved = cjson.encode(reserved)
    end
    redis.call('zadd', KEYS[3], ARGV[3], reserved)
    redis.call('lpop', KEYS[4])
    out[#out + 1] = job
    out[#out + 1] = reserved
end

return out`)

	redisClearScript = goredis.NewScript(`local size = redis.call('llen', KEYS[1]) + redis.call('zcard', KEYS[2]) + redis.call('zcard', KEYS[3])
redis.call('del', KEYS[1], KEYS[2], KEYS[3], KEYS[4])
return size`)
)

// RedisOptions configure a Redis queue: the source framework's redis
// queue connection keys.
type RedisOptions struct {
	// RetryAfter is how long a reserved job may run before it is handed
	// out again (retry_after, 60 seconds by default; the same fallback
	// applies to a configured connection without the key, as in the
	// source framework, while the default configuration sets 90). Zero with
	// NoRetryAfter set never hands reserved jobs out again (the source's
	// null retry_after).
	RetryAfter   time.Duration
	NoRetryAfter bool
	// BlockFor makes Pop wait for a job (block_for, in the source framework
	// a number of seconds); nil does not wait, 0 waits until ctx ends.
	BlockFor *time.Duration
	// MigrationBatchSize caps the expired jobs migrated per pop
	// (migration_batch_size, -1 for all).
	MigrationBatchSize int
	// Now is the clock (time.Now when nil).
	Now func() time.Time
}

// RedisDriver is the source framework's RedisQueue: a list per queue
// ("queues:<name>"), sorted sets of delayed and reserved jobs
// ("queues:<name>:delayed", ":reserved") and a "notify" list for
// blocking pops, managed with the source's Lua scripts, so Go and PHP
// workers can share a queue. Keys carry the Redis connection's prefix.
type RedisDriver struct {
	conn func(ctx context.Context) (*redis.Conn, error)
	opts RedisOptions
	// pops and deletes group concurrent pops and deletes per queue key.
	pops    sync.Map // key → *coalescer[struct{}, redisPopped]
	deletes sync.Map // key → *coalescer[string, struct{}]
}

// redisPopped is a job a grouped pop reserved.
type redisPopped struct{ job, reserved string }

// Group sizes: the jobs one pop script reserves, the members one ZREM
// removes.
const (
	redisPopGroup    = 32
	redisDeleteGroup = 128
)

// NewRedisDriver returns a Redis queue on the connection conn returns.
func NewRedisDriver(conn func(ctx context.Context) (*redis.Conn, error), o RedisOptions) *RedisDriver {
	if o.RetryAfter == 0 && !o.NoRetryAfter {
		o.RetryAfter = 60 * time.Second
	}
	if o.MigrationBatchSize == 0 {
		o.MigrationBatchSize = -1
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &RedisDriver{conn: conn, opts: o}
}

// RedisDriverFactory builds "redis" drivers from their configuration
// (connection, queue, retry_after, block_for, migration_batch_size), on
// the Redis connections resolve returns.
func RedisDriverFactory(resolve func(name string) (*redis.Conn, error)) DriverFactory {
	return func(c DriverConfig) (Driver, error) {
		o := RedisOptions{Now: c.Manager.clock, MigrationBatchSize: c.Int("migration_batch_size", -1)}
		if v, ok := c.Options["retry_after"]; ok && v == nil {
			o.NoRetryAfter = true
		} else {
			o.RetryAfter = time.Duration(c.Int("retry_after", 60)) * time.Second
		}
		if v, ok := c.Options["block_for"]; ok && v != nil {
			d := time.Duration(c.Int("block_for", 0)) * time.Second
			o.BlockFor = &d
		}
		name := c.String("connection", "default")
		return NewRedisDriver(func(context.Context) (*redis.Conn, error) { return resolve(name) }, o), nil
	}
}

func (d *RedisDriver) key(c *redis.Conn, queue string) string { return c.Key("queues:" + queue) }

func (d *RedisDriver) availableAt(delay time.Duration) int64 {
	return d.opts.Now().Add(delay).Unix()
}

// preparePayload adds the redis payload fields, the source's
// RedisQueue::createPayloadArray: a random id and the attempts count.
func (*RedisDriver) preparePayload(p *Payload) {
	p.ID = str.Random(32)
	p.Attempts = intPtr(0)
}

// Push stores payload on queue, in the delayed set when delay > 0.
func (d *RedisDriver) Push(ctx context.Context, queue string, payload []byte, delay time.Duration) (string, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return "", err
	}
	key := d.key(c, queue)
	if delay > 0 {
		err = redisLaterScript.Run(ctx, c, []string{key + ":delayed"}, d.availableAt(delay), payload).Err()
	} else {
		err = redisPushScript.Run(ctx, c, []string{key, key + ":notify"}, payload).Err()
	}
	if err != nil && !errors.Is(err, goredis.Nil) {
		return "", fmt.Errorf("queue: redis push: %w", err)
	}
	id, _ := redisPayloadFields(payload)
	return id, nil
}

// Pop migrates the delayed jobs that are due (and the reserved ones past
// retry_after) onto the queue, then reserves its first job; with
// block_for it waits for one.
func (d *RedisDriver) Pop(ctx context.Context, queue string) (RawJob, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return nil, err
	}
	key := d.key(c, queue)
	var job, reserved string
	if d.opts.BlockFor == nil {
		// Worker goroutines popping the same queue at the same time
		// share one script call, which reserves a job for each of them.
		var r redisPopped
		r, err = d.popGroup(key).do(ctx, struct{}{})
		job, reserved = r.job, r.reserved
	} else {
		job, reserved, err = d.retrieve(ctx, c, key, true)
	}
	if err != nil || job == "" {
		return nil, err
	}
	if reserved == "" {
		// The source framework returns no job then either.
		return nil, nil
	}
	body := []byte(job)
	id, attempts := redisPayloadFields(body)
	return &redisJob{d: d, c: c, key: key, job: body, reserved: reserved, id: id, attempts: attempts + 1}, nil
}

// retrieve migrates the due jobs and pops, in one script call (only the
// pop after a blocking wait, as in the source framework).
func (d *RedisDriver) retrieve(ctx context.Context, c *redis.Conn, key string, migrate bool) (job, reserved string, err error) {
	keys := []string{key, key + ":reserved", key + ":notify"}
	expiry := d.availableAt(d.opts.RetryAfter)
	var res []any
	if migrate {
		reservedToo := "1"
		if d.opts.NoRetryAfter {
			reservedToo = "0"
		}
		res, err = redisMigratePopScript.Run(ctx, c, []string{key, key + ":delayed", key + ":reserved", key + ":notify"},
			d.opts.Now().Unix(), d.opts.MigrationBatchSize, expiry, reservedToo, 1).Slice()
	} else {
		res, err = redisPopScript.Run(ctx, c, keys, expiry).Slice()
	}
	if err != nil && !errors.Is(err, goredis.Nil) {
		if ctx.Err() != nil {
			return "", "", nil // a pop cut short by its ctx finds no job
		}
		return "", "", fmt.Errorf("queue: redis pop: %w", err)
	}
	if len(res) > 0 {
		job, _ = res[0].(string)
	}
	if len(res) > 1 {
		reserved, _ = res[1].(string)
	}
	if job != "" || d.opts.BlockFor == nil || !migrate {
		return job, reserved, nil
	}
	ok, err := d.block(ctx, c, key+":notify")
	if err != nil || !ok {
		return "", "", err
	}
	return d.retrieve(ctx, c, key, false)
}

// popGroup returns the pop group of the queue key: its run migrates the
// due jobs and reserves one job per waiting Pop in one script call.
func (d *RedisDriver) popGroup(key string) *coalescer[struct{}, redisPopped] {
	if g, ok := d.pops.Load(key); ok {
		return g.(*coalescer[struct{}, redisPopped])
	}
	g, _ := d.pops.LoadOrStore(key, &coalescer[struct{}, redisPopped]{max: redisPopGroup,
		run: func(ctx context.Context, in []struct{}) ([]redisPopped, error) { return d.popMany(ctx, key, len(in)) }})
	return g.(*coalescer[struct{}, redisPopped])
}

// popMany migrates the due jobs and reserves up to n jobs.
func (d *RedisDriver) popMany(ctx context.Context, key string, n int) ([]redisPopped, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return nil, err
	}
	reservedToo := "1"
	if d.opts.NoRetryAfter {
		reservedToo = "0"
	}
	res, err := redisMigratePopScript.Run(ctx, c, []string{key, key + ":delayed", key + ":reserved", key + ":notify"},
		d.opts.Now().Unix(), d.opts.MigrationBatchSize, d.availableAt(d.opts.RetryAfter), reservedToo, n).Slice()
	if err != nil && !errors.Is(err, goredis.Nil) {
		if ctx.Err() != nil {
			return nil, nil // a pop cut short by its ctx finds no job
		}
		return nil, fmt.Errorf("queue: redis pop: %w", err)
	}
	out := make([]redisPopped, 0, len(res)/2)
	for i := 0; i+1 < len(res); i += 2 {
		job, _ := res[i].(string)
		reserved, _ := res[i+1].(string)
		out = append(out, redisPopped{job, reserved})
	}
	return out, nil
}

// deleteGroup returns the delete group of the queue key: its run removes
// the reserved payloads of the jobs deleted at the same time in one ZREM.
func (d *RedisDriver) deleteGroup(c *redis.Conn, key string) *coalescer[string, struct{}] {
	if g, ok := d.deletes.Load(key); ok {
		return g.(*coalescer[string, struct{}])
	}
	g, _ := d.deletes.LoadOrStore(key, &coalescer[string, struct{}]{max: redisDeleteGroup,
		run: func(ctx context.Context, in []string) ([]struct{}, error) {
			members := make([]any, len(in))
			for i, m := range in {
				members[i] = m
			}
			if err := c.ZRem(ctx, key+":reserved", members...).Err(); err != nil {
				return nil, fmt.Errorf("queue: redis delete: %w", err)
			}
			return nil, nil
		}})
	return g.(*coalescer[string, struct{}])
}

// block waits on the notify list for at most BlockFor (until ctx ends
// for 0), in steps of a second so that ctx is honoured.
func (d *RedisDriver) block(ctx context.Context, c *redis.Conn, notify string) (bool, error) {
	wait := *d.opts.BlockFor
	forever := wait <= 0
	for {
		if err := ctx.Err(); err != nil {
			return false, nil
		}
		step := time.Second
		if !forever && wait < step {
			step = wait
		}
		if step < time.Second && step > 0 {
			// BLPOP takes seconds; sub-second waits round up.
			step = time.Second
		}
		_, err := c.BLPop(ctx, step, notify).Result()
		switch {
		case err == nil:
			return true, nil
		case errors.Is(err, goredis.Nil):
		case ctx.Err() != nil:
			return false, nil
		default:
			return false, fmt.Errorf("queue: redis blpop: %w", err)
		}
		if !forever {
			wait -= step
			if wait <= 0 {
				return false, nil
			}
		}
	}
}

// Size counts the queue's ready, delayed and reserved jobs.
func (d *RedisDriver) Size(ctx context.Context, queue string) (int64, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return 0, err
	}
	key := d.key(c, queue)
	n, err := redisSizeScript.Run(ctx, c, []string{key, key + ":delayed", key + ":reserved"}).Int64()
	if err != nil {
		return 0, fmt.Errorf("queue: redis size: %w", err)
	}
	return n, nil
}

// PendingSize counts the queue's ready jobs.
func (d *RedisDriver) PendingSize(ctx context.Context, queue string) (int64, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return 0, err
	}
	return c.LLen(ctx, d.key(c, queue)).Result()
}

// DelayedSize counts the queue's delayed jobs.
func (d *RedisDriver) DelayedSize(ctx context.Context, queue string) (int64, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return 0, err
	}
	return c.ZCard(ctx, d.key(c, queue)+":delayed").Result()
}

// ReservedSize counts the queue's reserved jobs.
func (d *RedisDriver) ReservedSize(ctx context.Context, queue string) (int64, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return 0, err
	}
	return c.ZCard(ctx, d.key(c, queue)+":reserved").Result()
}

// OldestPending returns when the first ready job was created, read from
// its payload's createdAt: the source's creationTimeOfOldestPendingJob.
func (d *RedisDriver) OldestPending(ctx context.Context, queue string) (time.Time, bool, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return time.Time{}, false, err
	}
	raw, err := c.LIndex(ctx, d.key(c, queue), 0).Result()
	if errors.Is(err, goredis.Nil) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, err
	}
	var v struct {
		CreatedAt float64 `json:"createdAt"`
	}
	if json.Unmarshal([]byte(raw), &v) != nil || v.CreatedAt == 0 {
		return time.Time{}, false, nil
	}
	return time.Unix(int64(v.CreatedAt), 0), true, nil
}

// Clear deletes the queue's jobs and returns how many there were.
func (d *RedisDriver) Clear(ctx context.Context, queue string) (int64, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return 0, err
	}
	key := d.key(c, queue)
	n, err := redisClearScript.Run(ctx, c, []string{key, key + ":delayed", key + ":reserved", key + ":notify"}).Int64()
	if err != nil {
		return 0, fmt.Errorf("queue: redis clear: %w", err)
	}
	return n, nil
}

// MigrateExpiredJobs moves the jobs of the sorted set from that are due
// onto the list to, the source's migrateExpiredJobs; keys are unprefixed.
func (d *RedisDriver) MigrateExpiredJobs(ctx context.Context, from, to string) ([]string, error) {
	c, err := d.conn(ctx)
	if err != nil {
		return nil, err
	}
	from, to = c.Key(from), c.Key(to)
	return redisMigrateScript.Run(ctx, c, []string{from, to, to + ":notify"}, d.opts.Now().Unix(), d.opts.MigrationBatchSize).StringSlice()
}

// redisJob is a reserved job: job is the payload as it was on the queue,
// reserved the one in the reserved set (with its attempts incremented),
// which deleting and releasing need verbatim.
type redisJob struct {
	d        *RedisDriver
	c        *redis.Conn
	key      string
	job      []byte
	reserved string
	id       string
	attempts int
}

func (j *redisJob) ID() string    { return j.id }
func (j *redisJob) Body() []byte  { return j.job }
func (j *redisJob) Attempts() int { return j.attempts }

// Reserved is the payload as it is in the reserved set.
func (j *redisJob) Reserved() string { return j.reserved }

// Delete removes the job from the reserved set; jobs deleted at the same
// time share one ZREM. A shared ZREM runs without the callers' ctx
// cancellation, so that one caller's cancellation cannot fail the others.
func (j *redisJob) Delete(ctx context.Context) error {
	_, err := j.d.deleteGroup(j.c, j.key).do(context.WithoutCancel(ctx), j.reserved)
	return err
}

func (j *redisJob) Release(ctx context.Context, delay time.Duration) error {
	err := redisReleaseScript.Run(ctx, j.c, []string{j.key + ":delayed", j.key + ":reserved"}, j.reserved, j.d.availableAt(delay)).Err()
	if err != nil && !errors.Is(err, goredis.Nil) {
		return fmt.Errorf("queue: redis release: %w", err)
	}
	return nil
}

var idTail = []byte(`,"id":"`)

// redisPayloadFields reads a payload's top-level "id" and "attempts".
// Payloads written by Go and by the source framework end with them; others
// are decoded.
func redisPayloadFields(payload []byte) (string, int) {
	if i := bytes.LastIndex(payload, idTail); i >= 0 {
		rest := payload[i+len(idTail):]
		if q := bytes.IndexByte(rest, '"'); q >= 0 {
			id, tail := rest[:q], rest[q+1:]
			if n, ok := attemptsTail(tail); ok && !bytes.ContainsAny(id, `\`) {
				return string(id), n
			}
		}
	}
	var v struct {
		ID       any `json:"id"`
		Attempts any `json:"attempts"`
	}
	if json.Unmarshal(payload, &v) != nil {
		return "", 0
	}
	return anyString(v.ID), anyInt(v.Attempts)
}

// attemptsTail parses `,"attempts":N}` (the end of the payload).
func attemptsTail(b []byte) (int, bool) {
	const pre = `,"attempts":`
	if !bytes.HasPrefix(b, []byte(pre)) || len(b) < len(pre)+2 || b[len(b)-1] != '}' {
		return 0, false
	}
	n, err := strconv.Atoi(string(b[len(pre) : len(b)-1]))
	return n, err == nil
}

func anyString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

func anyInt(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case string:
		n, _ := strconv.Atoi(strings.TrimSpace(x))
		return n
	}
	return 0
}

// payloadPreparer is a driver that adds fields to the payloads pushed
// onto it, such as the redis driver's id and attempts.
type payloadPreparer interface {
	preparePayload(p *Payload)
}

// coalescer groups concurrent calls: the first caller leads and runs one
// batch of the calls waiting at that moment (itself first, at most max),
// then hands the lead to the next waiting call. Every call gets its own
// result; a batch error is every call's error. Callers wait only for the
// batch they are in, so a call is never delayed by more than one batch.
type coalescer[I, O any] struct {
	mu      sync.Mutex
	waiting []*coalesced[I, O]
	leading bool
	max     int
	run     func(ctx context.Context, in []I) ([]O, error)
}

type coalesced[I, O any] struct {
	in   I
	out  O
	err  error
	done chan bool // false: the result is set; true: lead the next batch
}

func (c *coalescer[I, O]) do(ctx context.Context, in I) (O, error) {
	w := &coalesced[I, O]{in: in, done: make(chan bool, 1)}
	c.mu.Lock()
	c.waiting = append(c.waiting, w)
	if c.leading {
		c.mu.Unlock()
		if lead := <-w.done; !lead {
			return w.out, w.err
		}
	} else {
		c.leading = true
		c.mu.Unlock()
	}
	// w leads and is first in waiting: when the lead is free, waiting is
	// empty, and a handed-over lead keeps its call at the front.
	c.mu.Lock()
	n := min(len(c.waiting), c.max)
	batch := make([]*coalesced[I, O], n)
	copy(batch, c.waiting)
	c.waiting = append(c.waiting[:0], c.waiting[n:]...)
	c.mu.Unlock()
	ins := make([]I, n)
	for i, b := range batch {
		ins[i] = b.in
	}
	outs, err := c.run(ctx, ins)
	for i, b := range batch {
		if err != nil {
			b.err = err
		} else if i < len(outs) {
			b.out = outs[i]
		}
		if b != w {
			b.done <- false
		}
	}
	c.mu.Lock()
	if len(c.waiting) == 0 {
		c.leading = false
		c.mu.Unlock()
	} else {
		next := c.waiting[0]
		c.mu.Unlock()
		next.done <- true
	}
	return w.out, w.err
}
