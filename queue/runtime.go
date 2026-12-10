package queue

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/samehelhawary/golara-framework/queue/phpserial"
)

// RawJob is a job as a driver reserved it.
type RawJob interface {
	// ID is the driver's id for the job ("" when it has none).
	ID() string
	// Body is the payload.
	Body() []byte
	// Attempts counts the reservations of the job, this one included.
	Attempts() int
	// Delete removes the job from the queue.
	Delete(ctx context.Context) error
	// Release puts the job back on the queue after delay.
	Release(ctx context.Context, delay time.Duration) error
}

// Job is a reserved job as the worker and the job itself see it, the
// source framework's Queue\Jobs\Job. A running job finds it with
// Current(ctx), to release, delete or fail itself.
type Job struct {
	raw        RawJob
	conn       *Connection
	connection string
	queue      string

	payloadOnce sync.Once
	payload     *Payload
	payloadErr  error

	mu       sync.Mutex
	instance Handler
	deleted  bool
	released bool
	failed   bool
	logged   bool
}

func newJob(c *Connection, raw RawJob, queue string) *Job {
	return &Job{raw: raw, conn: c, connection: c.name, queue: queue}
}

type jobKey struct{}

// Current returns the job being handled in ctx, or nil.
func Current(ctx context.Context) *Job {
	j, _ := ctx.Value(jobKey{}).(*Job)
	return j
}

// ID is the driver's id for the job.
func (j *Job) ID() string { return j.raw.ID() }

// Body is the raw payload.
func (j *Job) Body() []byte { return j.raw.Body() }

// Attempts counts the attempts, this one included.
func (j *Job) Attempts() int { return j.raw.Attempts() }

// ConnectionName is the queue connection's name.
func (j *Job) ConnectionName() string { return j.connection }

// Queue is the queue the job came from.
func (j *Job) Queue() string { return j.queue }

// Payload decodes the payload once.
func (j *Job) Payload() (*Payload, error) {
	j.payloadOnce.Do(func() { j.payload, j.payloadErr = DecodePayload(j.raw.Body()) })
	return j.payload, j.payloadErr
}

func (j *Job) p() *Payload {
	if p, err := j.Payload(); err == nil {
		return p
	}
	return &Payload{}
}

// UUID is the payload's uuid.
func (j *Job) UUID() string { return j.p().UUID }

// Name is the payload's "job" field.
func (j *Job) Name() string { return j.p().Job }

// ResolveName is the job's display name.
func (j *Job) ResolveName() string {
	if p := j.p(); p.DisplayName != "" {
		return p.DisplayName
	}
	return j.p().Data.CommandName
}

// MaxTries is the payload's maxTries; ok is false when it is not set.
func (j *Job) MaxTries() (n int, ok bool) {
	if p := j.p(); p.MaxTries != nil {
		return *p.MaxTries, true
	}
	return 0, false
}

// MaxExceptions is the payload's maxExceptions (0 when not set).
func (j *Job) MaxExceptions() int {
	if p := j.p(); p.MaxExceptions != nil {
		return *p.MaxExceptions
	}
	return 0
}

// Backoff is the payload's backoff, else its delay (as in the source).
func (j *Job) Backoff() []time.Duration {
	p := j.p()
	if b := p.BackoffDurations(); b != nil {
		return b
	}
	if p.Delay != nil {
		return []time.Duration{time.Duration(*p.Delay) * time.Second}
	}
	return nil
}

// Timeout is the payload's timeout (0 when not set).
func (j *Job) Timeout() time.Duration {
	if p := j.p(); p.Timeout != nil {
		return time.Duration(*p.Timeout) * time.Second
	}
	return 0
}

// RetryUntil is the payload's retryUntil (zero when not set).
func (j *Job) RetryUntil() time.Time {
	if p := j.p(); p.RetryUntil != nil {
		return time.Unix(*p.RetryUntil, 0)
	}
	return time.Time{}
}

// ShouldFailOnTimeout is the payload's failOnTimeout.
func (j *Job) ShouldFailOnTimeout() bool { return j.p().FailOnTimeout }

// Instance is the decoded job once the job ran or failed.
func (j *Job) Instance() Handler {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.instance
}

// Delete removes the job from the queue.
func (j *Job) Delete(ctx context.Context) error {
	j.mu.Lock()
	j.deleted = true
	j.mu.Unlock()
	return j.raw.Delete(ctx)
}

// Release puts the job back on the queue after delay.
func (j *Job) Release(ctx context.Context, delay time.Duration) error {
	j.mu.Lock()
	j.released = true
	j.mu.Unlock()
	if err := j.raw.Release(ctx, delay); err != nil {
		return err
	}
	emit(ctx, j.conn.m, JobReleased{Connection: j.connection, Job: j, Delay: delay})
	return nil
}

// ReleaseUsingBackoff releases the job with the job's backoff for this
// attempt (the last one repeats; none releases at once).
func (j *Job) ReleaseUsingBackoff(ctx context.Context) error {
	return j.Release(ctx, backoffFor(j.Backoff(), j.Attempts()))
}

func backoffFor(b []time.Duration, attempts int) time.Duration {
	if len(b) == 0 {
		return 0
	}
	if i := attempts - 1; i >= 0 && i < len(b) {
		return b[i]
	}
	return b[len(b)-1]
}

// IsDeleted reports whether the job was deleted.
func (j *Job) IsDeleted() bool { j.mu.Lock(); defer j.mu.Unlock(); return j.deleted }

// IsReleased reports whether the job was released.
func (j *Job) IsReleased() bool { j.mu.Lock(); defer j.mu.Unlock(); return j.released }

// IsDeletedOrReleased reports whether the job was deleted or released.
func (j *Job) IsDeletedOrReleased() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.deleted || j.released
}

// HasFailed reports whether the job failed.
func (j *Job) HasFailed() bool { j.mu.Lock(); defer j.mu.Unlock(); return j.failed }

// MarkAsFailed marks the job failed without deleting it.
func (j *Job) MarkAsFailed() { j.mu.Lock(); j.failed = true; j.mu.Unlock() }

// ErrManuallyFailed is the error of a job failed without one.
var ErrManuallyFailed = errors.New("queue: this job was marked as failed")

// Fail marks the job failed for good: it is deleted, its Failed method
// runs and JobFailed is dispatched.
func (j *Job) Fail(ctx context.Context, cause error) error {
	if cause == nil {
		cause = ErrManuallyFailed
	}
	j.MarkAsFailed()
	if j.IsDeleted() {
		return nil
	}
	defer emit(ctx, j.conn.m, JobFailed{Connection: j.connection, Job: j, Err: cause})
	err := j.Delete(ctx)
	j.conn.m.jobFailed(ctx, j, cause)
	h, derr := j.handler()
	if derr != nil {
		j.releaseUniqueFromPayload(ctx)
		return err
	}
	if !isUniqueUntilProcessing(h) {
		j.releaseUnique(ctx, h, false)
	}
	if f, ok := h.(FailedHandler); ok {
		f.Failed(ctx, cause)
	}
	return err
}

// handler decodes the job once.
func (j *Job) handler() (Handler, error) {
	j.mu.Lock()
	h := j.instance
	j.mu.Unlock()
	if h != nil {
		return h, nil
	}
	p, err := j.Payload()
	if err != nil {
		return nil, err
	}
	h, err = decodeWith(j.conn.m, p)
	if err != nil {
		return nil, err
	}
	j.mu.Lock()
	j.instance = h
	j.mu.Unlock()
	return h, nil
}

// decodeHandler builds the job of a payload from its registration,
// without an encrypter.
func decodeHandler(p *Payload) (Handler, error) { return decodeWith(nil, p) }

// decodeWith builds the job of a payload from its registration; m
// decrypts encrypted commands.
func decodeWith(m *Manager, p *Payload) (Handler, error) {
	t, ok := typeByName(p.Data.CommandName)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrNotRegistered, p.Data.CommandName)
	}
	cmd, php, err := m.commandPlain(p)
	if err != nil {
		return nil, err
	}
	if php {
		if t.php == nil {
			return nil, fmt.Errorf("%w: %q was serialized by PHP (call queue.RegisterPHP)", ErrNotRegistered, p.Data.CommandName)
		}
		v, err := phpserial.Unmarshal(string(cmd))
		if err != nil {
			return nil, err
		}
		obj, ok := v.(*phpserial.Object)
		if !ok {
			return nil, fmt.Errorf("queue: PHP command of %q is not an object", p.Data.CommandName)
		}
		return t.php(obj)
	}
	if t.decode == nil {
		return nil, fmt.Errorf("%w: %q has only a PHP decoder", ErrNotRegistered, p.Data.CommandName)
	}
	h, err := t.decode(cmd)
	if err != nil {
		return nil, fmt.Errorf("queue: decoding %q: %w", p.Data.CommandName, err)
	}
	return h, nil
}

// fire runs the job, the source framework's CallQueuedHandler::call: a
// job that is neither released nor deleted by its handler is deleted. The
// lock of a unique job is released when the job is done, or before it
// runs for ShouldBeUniqueUntilProcessing.
func (j *Job) fire(ctx context.Context) error {
	ctx, cerr := j.restoreContext(ctx)
	if cerr != nil {
		return cerr
	}
	h, err := j.handler()
	if err == nil {
		err = loadModels(ctx, h)
	}
	if errors.Is(err, ErrModelMissing) {
		j.releaseUniqueFromPayload(ctx)
		if j.p().DeleteWhenMissingModels {
			j.conn.m.jobMissingModel(ctx, j)
			return j.Delete(ctx)
		}
		return j.Fail(ctx, err)
	}
	if err != nil {
		return err
	}
	ctx = context.WithValue(ctx, jobKey{}, j)
	untilProcessing := isUniqueUntilProcessing(h)
	lockReleased := false
	err = runMiddleware(ctx, j, h, func() {
		if untilProcessing {
			j.releaseUnique(ctx, h, true)
			lockReleased = true
		}
	})
	if !lockReleased && untilProcessing && !j.IsReleased() {
		j.releaseUnique(ctx, h, true)
	}
	if err != nil {
		return err
	}
	// The job is done: what follows (the unique lock, the chain or batch,
	// the delete that acknowledges the job) must not be cut short by the
	// job's timeout, which may expire right after the job returned. A
	// failed delete leaves the job reserved until retry_after.
	ctx = context.WithoutCancel(ctx)
	if !j.IsReleased() && !untilProcessing {
		j.releaseUnique(ctx, h, false)
	}
	if !j.HasFailed() && !j.IsReleased() {
		j.conn.m.jobSucceeded(ctx, j)
	}
	if !j.IsDeletedOrReleased() {
		return j.Delete(ctx)
	}
	return nil
}

// runMiddleware runs the job's middleware around its Handle; before runs
// just before Handle.
func runMiddleware(ctx context.Context, j *Job, h Handler, before func()) error {
	handle := func(ctx context.Context) error {
		before()
		return h.Handle(ctx)
	}
	m, ok := h.(HasMiddleware)
	if !ok {
		return handle(ctx)
	}
	mws := m.Middleware()
	var next func(i int) func(context.Context) error
	next = func(i int) func(context.Context) error {
		if i == len(mws) {
			return handle
		}
		return func(ctx context.Context) error { return mws[i].Handle(ctx, j, next(i+1)) }
	}
	return next(0)(ctx)
}

// Manager is the manager of the job's connection.
func (j *Job) Manager() *Manager { return j.conn.m }

// CommandName is the registered name of the job's type.
func (j *Job) CommandName() string { return j.p().Data.CommandName }

// syncRaw is the job of the sync driver: never stored.
type syncRaw struct{ body []byte }

func (*syncRaw) ID() string                                   { return "" }
func (r *syncRaw) Body() []byte                               { return r.body }
func (*syncRaw) Attempts() int                                { return 1 }
func (*syncRaw) Delete(context.Context) error                 { return nil }
func (*syncRaw) Release(context.Context, time.Duration) error { return nil }

func secondsInt(d time.Duration) int {
	s := int(d / time.Second)
	if d%time.Second > 0 {
		s++
	}
	return s
}
