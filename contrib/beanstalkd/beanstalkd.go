package beanstalkd

import (
	"context"
	"errors"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/beanstalkd/go-beanstalk"

	"github.com/samehelhawary/golara-framework/queue"
)

// DefaultPriority is Pheanstalk's DEFAULT_PRIORITY.
const DefaultPriority = 1024

// DefaultTTR is Pheanstalk's DEFAULT_TTR: the seconds a reserved job may
// run before beanstalkd hands it out again.
const DefaultTTR = 60

// Config is the configuration of a beanstalkd connection.
type Config struct {
	// Addr is host:port of the server.
	Addr string
	// TTR is the time a reserved job may run before beanstalkd releases
	// it again: retry_after (60s by default).
	TTR time.Duration
	// BlockFor is how long Pop waits for a job: block_for (0: no wait).
	BlockFor time.Duration
	// Timeout is the dial timeout: timeout (10s by default).
	Timeout time.Duration
	// MaxIdle is the number of idle connections kept: the Go key
	// max_idle (4 by default).
	MaxIdle int
}

// ConfigFrom reads a connection's configuration: host, port (11300),
// retry_after, block_for and timeout in seconds, plus max_idle.
func ConfigFrom(c queue.DriverConfig) Config {
	host := c.String("host", "127.0.0.1")
	port := c.Int("port", 11300)
	if s, ok := c.Options["port"].(string); ok {
		if n, err := strconv.Atoi(s); err == nil {
			port = n
		}
	}
	return Config{
		Addr:     net.JoinHostPort(host, strconv.Itoa(port)),
		TTR:      time.Duration(c.Int("retry_after", DefaultTTR)) * time.Second,
		BlockFor: time.Duration(c.Int("block_for", 0)) * time.Second,
		Timeout:  time.Duration(c.Int("timeout", 10)) * time.Second,
		MaxIdle:  c.Int("max_idle", 4),
	}
}

// Driver keeps a connection's jobs in beanstalkd tubes: the source
// framework's BeanstalkdQueue. A reserved job belongs to the connection
// that reserved it, so each reserved job holds a connection of the pool
// until it is deleted or released. It is safe for concurrent use.
type Driver struct {
	cfg Config

	mu     sync.Mutex
	idle   []*conn
	closed bool
}

var (
	_ queue.Driver      = (*Driver)(nil)
	_ queue.Monitorable = (*Driver)(nil)
)

// New returns a driver for cfg. It connects on first use.
func New(cfg Config) *Driver {
	if cfg.TTR <= 0 {
		cfg.TTR = DefaultTTR * time.Second
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = beanstalk.DefaultDialTimeout
	}
	if cfg.MaxIdle <= 0 {
		cfg.MaxIdle = 4
	}
	return &Driver{cfg: cfg}
}

// Factory builds "beanstalkd" drivers: the source framework's
// BeanstalkdConnector.
func Factory(c queue.DriverConfig) (queue.Driver, error) { return New(ConfigFrom(c)), nil }

// Register adds the "beanstalkd" driver to m.
func Register(m *queue.Manager) { m.Extend("beanstalkd", Factory) }

// conn is one connection to the server with the net.Conn under it, so a
// ctx can interrupt a blocking command.
type conn struct {
	*beanstalk.Conn
	nc net.Conn
}

func (d *Driver) get(ctx context.Context) (*conn, error) {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return nil, net.ErrClosed
	}
	if n := len(d.idle); n > 0 {
		c := d.idle[n-1]
		d.idle = d.idle[:n-1]
		d.mu.Unlock()
		return c, nil
	}
	d.mu.Unlock()
	dialer := net.Dialer{Timeout: d.cfg.Timeout, KeepAlive: beanstalk.DefaultKeepAlivePeriod}
	nc, err := dialer.DialContext(ctx, "tcp", d.cfg.Addr)
	if err != nil {
		return nil, err
	}
	return &conn{Conn: beanstalk.NewConn(nc), nc: nc}, nil
}

// put returns c to the pool, or closes it when err shows it is broken.
func (d *Driver) put(c *conn, err error) {
	if err != nil && !isReply(err) {
		_ = c.Close()
		return
	}
	d.mu.Lock()
	if !d.closed && len(d.idle) < d.cfg.MaxIdle {
		d.idle = append(d.idle, c)
		d.mu.Unlock()
		return
	}
	d.mu.Unlock()
	_ = c.Close()
}

// isReply reports whether err is a reply of the server (the connection is
// fine) rather than a broken or interrupted connection. A malformed tube
// name is not: go-beanstalk leaves its pipelined request unanswered, so
// that connection cannot be used again.
func isReply(err error) bool {
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	for _, e := range []error{beanstalk.ErrNotFound, beanstalk.ErrTimeout, beanstalk.ErrDeadline, beanstalk.ErrBuried, beanstalk.ErrJobTooBig, beanstalk.ErrDraining, beanstalk.ErrBadFormat, beanstalk.ErrNotIgnored} {
		if errors.Is(err, e) {
			return true
		}
	}
	return false
}

// Close closes the idle connections; connections of reserved jobs close
// when the jobs are deleted or released.
func (d *Driver) Close() error {
	d.mu.Lock()
	idle := d.idle
	d.idle, d.closed = nil, true
	d.mu.Unlock()
	var errs []error
	for _, c := range idle {
		errs = append(errs, c.Close())
	}
	return errors.Join(errs...)
}

// withCtx makes ctx interrupt c's I/O while fn runs.
func withCtx[T any](ctx context.Context, c *conn, fn func() (T, error)) (T, error) {
	if ctx.Done() == nil {
		return fn()
	}
	stop := context.AfterFunc(ctx, func() { _ = c.nc.SetDeadline(time.Unix(1, 0)) })
	v, err := fn()
	if !stop() {
		// ctx ended mid-command: the connection is unusable.
		if err == nil {
			err = ctx.Err()
		}
		return v, errors.Join(ctx.Err(), err)
	}
	return v, err
}

// seconds is a delay in whole seconds, rounded up: secondsUntil.
func seconds(d time.Duration) time.Duration {
	if d <= 0 {
		return 0
	}
	return (d + time.Second - 1) / time.Second * time.Second
}

// Push puts payload on the tube queue: pushRaw and later.
func (d *Driver) Push(ctx context.Context, queue string, payload []byte, delay time.Duration) (string, error) {
	c, err := d.get(ctx)
	if err != nil {
		return "", err
	}
	tube := beanstalk.NewTube(c.Conn, queue)
	id, err := withCtx(ctx, c, func() (uint64, error) {
		return tube.Put(payload, DefaultPriority, seconds(delay), seconds(d.cfg.TTR))
	})
	d.put(c, err)
	if err != nil {
		return "", err
	}
	return strconv.FormatUint(id, 10), nil
}

// Pop reserves the next job of the tube queue, waiting up to block_for:
// pop, which watches only that tube.
func (d *Driver) Pop(ctx context.Context, queue string) (queue.RawJob, error) {
	c, err := d.get(ctx)
	if err != nil {
		return nil, err
	}
	ts := beanstalk.NewTubeSet(c.Conn, queue)
	type reserved struct {
		id   uint64
		body []byte
	}
	r, err := withCtx(ctx, c, func() (reserved, error) {
		id, body, err := ts.Reserve(d.cfg.BlockFor)
		return reserved{id, body}, err
	})
	if errors.Is(err, beanstalk.ErrTimeout) || errors.Is(err, beanstalk.ErrDeadline) {
		d.put(c, nil)
		return nil, nil
	}
	if err != nil {
		d.put(c, err)
		return nil, err
	}
	// BeanstalkdJob::attempts: the reserves of the job.
	stats, err := withCtx(ctx, c, func() (map[string]string, error) { return c.StatsJob(r.id) })
	if err != nil {
		d.put(c, err)
		return nil, err
	}
	attempts, _ := strconv.Atoi(stats["reserves"])
	return &Job{d: d, c: c, id: r.id, body: r.body, attempts: attempts}, nil
}

func (d *Driver) tubeStat(ctx context.Context, queue, key string) (int64, error) {
	stats, err := d.TubeStats(ctx, queue)
	if err != nil {
		return 0, err
	}
	n, _ := strconv.ParseInt(stats[key], 10, 64)
	return n, nil
}

// TubeStats returns the stats-tube of queue; an empty map for a tube that
// does not exist yet.
func (d *Driver) TubeStats(ctx context.Context, queue string) (map[string]string, error) {
	c, err := d.get(ctx)
	if err != nil {
		return nil, err
	}
	tube := beanstalk.NewTube(c.Conn, queue)
	stats, err := withCtx(ctx, c, tube.Stats)
	d.put(c, err)
	if errors.Is(err, beanstalk.ErrNotFound) {
		return map[string]string{}, nil
	}
	return stats, err
}

// Size counts the ready, delayed and reserved jobs of queue.
func (d *Driver) Size(ctx context.Context, queue string) (int64, error) {
	stats, err := d.TubeStats(ctx, queue)
	if err != nil {
		return 0, err
	}
	var n int64
	for _, k := range []string{"current-jobs-ready", "current-jobs-delayed", "current-jobs-reserved"} {
		v, _ := strconv.ParseInt(stats[k], 10, 64)
		n += v
	}
	return n, nil
}

// PendingSize counts the ready jobs of queue.
func (d *Driver) PendingSize(ctx context.Context, queue string) (int64, error) {
	return d.tubeStat(ctx, queue, "current-jobs-ready")
}

// DelayedSize counts the delayed jobs of queue.
func (d *Driver) DelayedSize(ctx context.Context, queue string) (int64, error) {
	return d.tubeStat(ctx, queue, "current-jobs-delayed")
}

// ReservedSize counts the reserved jobs of queue.
func (d *Driver) ReservedSize(ctx context.Context, queue string) (int64, error) {
	return d.tubeStat(ctx, queue, "current-jobs-reserved")
}

// OldestPending is not supported by beanstalkd: always false, as the
// source framework's creationTimeOfOldestPendingJob returns null.
func (d *Driver) OldestPending(context.Context, string) (time.Time, bool, error) {
	return time.Time{}, false, nil
}

// DeleteMessage deletes the job id: deleteMessage. Only a job that is not
// reserved by another connection can be deleted.
func (d *Driver) DeleteMessage(ctx context.Context, id string) error {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return err
	}
	c, err := d.get(ctx)
	if err != nil {
		return err
	}
	_, err = withCtx(ctx, c, func() (struct{}, error) { return struct{}{}, c.Delete(n) })
	d.put(c, err)
	return err
}

// Job is a reserved beanstalkd job: the source framework's BeanstalkdJob.
// It holds the connection that reserved it until Delete, Release or Bury.
type Job struct {
	d        *Driver
	mu       sync.Mutex
	c        *conn
	id       uint64
	body     []byte
	attempts int
}

var _ queue.RawJob = (*Job)(nil)

// ID returns the beanstalkd job id.
func (j *Job) ID() string { return strconv.FormatUint(j.id, 10) }

// Body returns the payload.
func (j *Job) Body() []byte { return j.body }

// Attempts returns the reserves of the job, this one included.
func (j *Job) Attempts() int { return j.attempts }

// finish runs fn on the job's connection and returns it to the pool; a
// second call does nothing.
func (j *Job) finish(ctx context.Context, fn func(c *conn) error) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.c == nil {
		return nil
	}
	c := j.c
	j.c = nil
	_, err := withCtx(ctx, c, func() (struct{}, error) { return struct{}{}, fn(c) })
	j.d.put(c, err)
	if errors.Is(err, beanstalk.ErrNotFound) {
		return nil // already gone (its TTR passed and another worker took it)
	}
	return err
}

// Delete removes the job.
func (j *Job) Delete(ctx context.Context) error {
	return j.finish(ctx, func(c *conn) error { return c.Delete(j.id) })
}

// Release puts the job back on its tube after delay, with the default
// priority.
func (j *Job) Release(ctx context.Context, delay time.Duration) error {
	return j.finish(ctx, func(c *conn) error { return c.Release(j.id, DefaultPriority, seconds(delay)) })
}

// Bury buries the job: it stays in the tube, out of reach of workers,
// until it is kicked.
func (j *Job) Bury(ctx context.Context) error {
	return j.finish(ctx, func(c *conn) error { return c.Bury(j.id, DefaultPriority) })
}
