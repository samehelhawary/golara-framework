package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/support/str"
)

// Driver stores and hands out payloads: the part of a source framework
// queue that differs between backends.
type Driver interface {
	// Push stores payload on queue, to be available after delay, and
	// returns the job's id.
	Push(ctx context.Context, queue string, payload []byte, delay time.Duration) (string, error)
	// Pop reserves the next available job of queue; nil when there is
	// none.
	Pop(ctx context.Context, queue string) (RawJob, error)
	// Size counts the jobs of queue.
	Size(ctx context.Context, queue string) (int64, error)
}

// immediate is implemented by the built-in drivers that run jobs instead
// of storing them (sync, background, deferred) or drop them (null).
type immediate interface {
	pushNow(ctx context.Context, c *Connection, job Handler, t *jobType, queue string) error
}

// Connection is a configured queue: a driver with its name and settings.
type Connection struct {
	m            *Manager
	name         string
	driver       Driver
	defaultQueue string
	afterCommit  bool
}

func newConnection(m *Manager, name string, d Driver, cfg map[string]any) *Connection {
	c := &Connection{m: m, name: name, driver: d, defaultQueue: "default"}
	if q, ok := cfg["queue"].(string); ok && q != "" {
		c.defaultQueue = q
	}
	c.afterCommit, _ = cfg["after_commit"].(bool)
	return c
}

// Name is the connection's name.
func (c *Connection) Name() string { return c.name }

// Driver is the connection's driver.
func (c *Connection) Driver() Driver { return c.driver }

// RunsAtOnce reports whether the connection runs (or drops) jobs when
// they are pushed instead of storing them: the sync, background,
// deferred and null drivers. Such a connection cannot delay a job.
func (c *Connection) RunsAtOnce() bool {
	_, ok := c.driver.(immediate)
	return ok
}

// Manager is the connection's manager.
func (c *Connection) Manager() *Manager { return c.m }

// DefaultQueue is the queue used when none is given.
func (c *Connection) DefaultQueue() string { return c.defaultQueue }

// Close closes the driver when it holds resources.
func (c *Connection) Close() error {
	if cl, ok := c.driver.(io.Closer); ok {
		return cl.Close()
	}
	return nil
}

// QueueName returns queue, or the connection's default queue.
func (c *Connection) QueueName(queue string) string {
	if queue == "" {
		return c.defaultQueue
	}
	return queue
}

// PushOptions are the per-dispatch settings of Push.
type PushOptions struct {
	Queue string
	// Delay makes the job available later; 0 uses the job's own delay,
	// a negative one none.
	Delay time.Duration
	// AfterCommit, when set, overrides the job and the connection.
	AfterCommit *bool
	// Key is queue.KeyFor[J](), which finds J's registration without a
	// search; optional.
	Key any
}

// KeyFor returns the registry key of the job type J, for PushOptions.Key.
func KeyFor[J Handler]() any { return keyOf[J]() }

// afterCommitHook runs fn after the transaction in ctx commits.
var afterCommitHook atomic.Pointer[func(ctx context.Context, fn func(ctx context.Context))]

// SetAfterCommit installs the transaction hook for after-commit jobs; the
// application installs database.AfterCommit. Without it they are pushed
// at once. It is process-wide: not for parallel tests.
func SetAfterCommit(fn func(ctx context.Context, fn func(ctx context.Context))) {
	if fn == nil {
		afterCommitHook.Store(nil)
		return
	}
	afterCommitHook.Store(&fn)
}

func (c *Connection) shouldAfterCommit(job Handler, o PushOptions) bool {
	if o.AfterCommit != nil {
		return *o.AfterCommit
	}
	opts := optionsOf(job)
	if _, ok := job.(ShouldQueueAfterCommit); ok {
		return opts.AfterCommit == nil || *opts.AfterCommit
	}
	if opts.AfterCommit != nil {
		return *opts.AfterCommit
	}
	return c.afterCommit
}

// Push pushes job onto queue ("" for the default queue).
func (c *Connection) Push(ctx context.Context, job Handler, queue string) (string, error) {
	return c.PushJob(ctx, job, PushOptions{Queue: queue})
}

// Later pushes job onto queue, available after delay.
func (c *Connection) Later(ctx context.Context, delay time.Duration, job Handler, queue string) (string, error) {
	return c.PushJob(ctx, job, PushOptions{Queue: queue, Delay: delay})
}

// PushJob pushes job. On the sync connection it runs at once and its
// error is returned; an after-commit job waits for the transaction in
// ctx, and its id is "" when it waits.
func (c *Connection) PushJob(ctx context.Context, job Handler, o PushOptions) (string, error) {
	if f := c.m.fake.Load(); f != nil {
		return f.push(ctx, c, job, o, func() (string, error) { return c.pushJob(ctx, job, o) })
	}
	return c.pushJob(ctx, job, o)
}

func (c *Connection) pushJob(ctx context.Context, job Handler, o PushOptions) (string, error) {
	if fp, ok := c.driver.(jobPusher); ok {
		return fp.pushJob(ctx, job, o)
	}
	t, err := typeOf(o.Key, job)
	if err != nil {
		return "", err
	}
	switch {
	case o.Delay == 0:
		o.Delay = optionsOf(job).Delay
	case o.Delay < 0:
		o.Delay = 0
	}
	if im, ok := c.driver.(immediate); ok {
		if c.shouldAfterCommit(job, o) {
			if h := afterCommitHook.Load(); h != nil {
				(*h)(ctx, func(ctx context.Context) {
					c.m.report(ctx, im.pushNow(ctx, c, job, t, o.Queue))
				})
				return "", nil
			}
		}
		return "", im.pushNow(ctx, c, job, t, o.Queue)
	}
	p, raw, err := c.payload(ctx, job, t, o.Queue, o.Delay, o.Delay > 0)
	if err != nil {
		return "", err
	}
	if c.shouldAfterCommit(job, o) {
		if h := afterCommitHook.Load(); h != nil {
			var id string
			var perr error
			ran := false
			(*h)(ctx, func(ctx context.Context) {
				ran = true
				id, perr = c.enqueue(ctx, job, p, raw, o.Queue, o.Delay)
				if perr != nil {
					c.m.report(ctx, perr)
				}
			})
			if ran {
				return id, perr
			}
			return "", nil
		}
	}
	return c.enqueue(ctx, job, p, raw, o.Queue, o.Delay)
}

func (c *Connection) enqueue(ctx context.Context, job Handler, p *Payload, raw []byte, queue string, delay time.Duration) (string, error) {
	q := c.QueueName(queue)
	emit(ctx, c.m, JobQueueing{Connection: c.name, Queue: queue, Job: job, Payload: p, Delay: delay})
	id, err := c.driver.Push(ctx, q, raw, delay)
	if err != nil {
		return "", err
	}
	emit(ctx, c.m, JobQueued{Connection: c.name, Queue: queue, ID: id, Job: job, Payload: p, Delay: delay})
	return id, nil
}

// PushRaw pushes an encoded payload.
func (c *Connection) PushRaw(ctx context.Context, payload []byte, queue string, delay time.Duration) (string, error) {
	if f := c.m.fake.Load(); f != nil {
		return f.pushRaw(c, payload, queue, delay)
	}
	return c.driver.Push(ctx, c.QueueName(queue), payload, delay)
}

// Bulk pushes jobs onto queue.
func (c *Connection) Bulk(ctx context.Context, jobs []Handler, queue string) error {
	for _, j := range jobs {
		if _, err := c.Push(ctx, j, queue); err != nil {
			return err
		}
	}
	return nil
}

// Pop reserves the next job of queue ("" for the default); nil when the
// queue is empty.
func (c *Connection) Pop(ctx context.Context, queue string) (*Job, error) {
	q := c.QueueName(queue)
	raw, err := c.driver.Pop(ctx, q)
	if err != nil || raw == nil {
		return nil, err
	}
	return newJob(c, raw, q), nil
}

// Size counts the jobs of queue.
func (c *Connection) Size(ctx context.Context, queue string) (int64, error) {
	return c.driver.Size(ctx, c.QueueName(queue))
}

// CreatePayload encodes job's payload as the connection would push it.
func (c *Connection) CreatePayload(ctx context.Context, job Handler, queue string, delay time.Duration) ([]byte, error) {
	t, err := typeOf(nil, job)
	if err != nil {
		return nil, err
	}
	_, raw, err := c.payload(ctx, job, t, queue, delay, delay > 0)
	return raw, err
}

// payload builds a job's payload, the source framework's
// createObjectPayload; withDelay sets "delay" (pushes with a delay).
func (c *Connection) payload(ctx context.Context, job Handler, t *jobType, queue string, delay time.Duration, withDelay bool) (*Payload, []byte, error) {
	cmd, err := json.Marshal(job)
	if err != nil {
		return nil, nil, fmt.Errorf("queue: failed to serialize job of type [%s]: %w", t.name, err)
	}
	if cmd, err = c.m.encryptCommand(job, cmd); err != nil {
		return nil, nil, fmt.Errorf("queue: failed to serialize job of type [%s]: %w", t.name, err)
	}
	opts := optionsOf(job)
	p := &Payload{
		UUID:                     str.UUIDFor(ctx).String(),
		DisplayName:              t.name,
		Job:                      HandlerMarker,
		FailOnTimeout:            opts.FailOnTimeout,
		CountCrashesAsExceptions: opts.CountCrashesAsExceptions,
		Backoff:                  formatBackoff(opts.Backoff),
		DeleteWhenMissingModels:  opts.DeleteWhenMissingModels,
		Data:                     JobData{CommandName: t.name, Command: cmd},
		CreatedAt:                c.m.clock().Unix(),
	}
	if d, ok := job.(DisplayNamer); ok {
		p.DisplayName = d.DisplayName()
	}
	switch {
	case opts.Tries == Unlimited:
		p.MaxTries = intPtr(0)
	case opts.Tries > 0:
		p.MaxTries = intPtr(opts.Tries)
	}
	if opts.MaxExceptions > 0 {
		p.MaxExceptions = intPtr(opts.MaxExceptions)
	}
	if opts.Timeout > 0 {
		p.Timeout = intPtr(secondsInt(opts.Timeout))
	}
	if !opts.RetryUntil.IsZero() {
		u := opts.RetryUntil.Unix()
		p.RetryUntil = &u
	}
	if withDelay {
		p.Delay = intPtr(secondsInt(delay))
	}
	if pp, ok := c.driver.(payloadPreparer); ok {
		pp.preparePayload(p)
	}
	applyPayloadEdit(ctx, p)
	takeUniqueLock(ctx, p)
	c.m.hooksMu.RLock()
	hooks := c.m.hooks
	c.m.hooksMu.RUnlock()
	for _, h := range hooks {
		fields, err := h(ctx, c.name, queue, p)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range fields {
			p.Set(f.Key, f.Value)
		}
	}
	raw, err := p.MarshalJSON()
	if err != nil {
		return nil, nil, fmt.Errorf("queue: unable to JSON encode payload for job [%s] on queue [%s]: %w", p.DisplayName, queue, err)
	}
	return p, raw, nil
}

// runNow runs job at once, the source framework's SyncQueue::executeJob:
// the job is encoded and decoded as a worker would, and its error is
// returned after the job is failed.
func (c *Connection) runNow(ctx context.Context, job Handler, t *jobType, queue string) (err error) {
	_, raw, err := c.payload(ctx, job, t, queue, 0, false)
	if err != nil {
		return err
	}
	j := newJob(c, &syncRaw{body: raw}, c.QueueName(queue))
	return c.m.wrapJob(ctx, c.name, j, func(ctx context.Context) error { return c.runSync(ctx, j) })
}

func (c *Connection) runSync(ctx context.Context, j *Job) (err error) {
	emit(ctx, c.m, JobProcessing{Connection: c.name, Job: j})
	start := time.Now()
	defer func() {
		emit(ctx, c.m, JobAttempted{Connection: c.name, Job: j, Err: err, Duration: time.Since(start)})
	}()
	err = safeFire(ctx, j)
	if err == nil {
		emit(ctx, c.m, JobProcessed{Connection: c.name, Job: j, Duration: time.Since(start)})
		return nil
	}
	emit(ctx, c.m, JobExceptionOccurred{Connection: c.name, Job: j, Err: err})
	if ferr := j.Fail(ctx, err); ferr != nil {
		c.m.report(ctx, ferr)
	}
	return err
}
