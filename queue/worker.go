package queue

import (
	"context"
	"errors"
	"fmt"
	"runtime/metrics"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/database"
	"github.com/samehelhawary/golara-framework/events"
)

// WorkerOptions configure a worker, the source framework's WorkerOptions
// and queue:work flags.
type WorkerOptions struct {
	// Name is the worker's name ("default").
	Name string
	// Connection is the queue connection ("" for the default).
	Connection string
	// Queues are popped in order: earlier queues have priority.
	Queues []string
	// Concurrency is the number of jobs run at once (1).
	Concurrency int
	// Backoff is the delay before retrying a failed job without its own
	// backoff; the last value repeats.
	Backoff []time.Duration
	// Timeout bounds a job without its own timeout (60s; negative for
	// none). A job that ignores its ctx past the timeout and TimeoutGrace
	// is failed and left running, since Go cannot stop a goroutine.
	Timeout      time.Duration
	TimeoutGrace time.Duration
	// Sleep is the pause when no job is available (3s).
	Sleep time.Duration
	// MaxTries is the maximum attempts of a job without its own (1;
	// Unlimited for none).
	MaxTries int
	// Force runs jobs in maintenance mode.
	Force bool
	// StopWhenEmpty stops the worker on the first pop that finds no
	// available job, as in the source framework. Jobs that are not
	// available yet (pushed with a delay, or released with a backoff
	// after a failed attempt) stay queued for a later run.
	StopWhenEmpty bool
	// StopWhenEmptyFor stops the worker after the queues stayed empty
	// that long.
	StopWhenEmptyFor time.Duration
	// MaxJobs stops the worker after that many jobs (0: no limit).
	MaxJobs int
	// MaxTime stops the worker after running that long (0: no limit).
	MaxTime time.Duration
	// Rest is the pause after each job.
	Rest time.Duration
	// MemoryMB stops the worker when the heap exceeds it (0: no limit).
	MemoryMB int
	// KeepRunningOnLostConnection keeps the worker running when a pop
	// fails because the database connection was lost.
	KeepRunningOnLostConnection bool
}

func (o WorkerOptions) withDefaults() WorkerOptions {
	if o.Name == "" {
		o.Name = "default"
	}
	if o.Concurrency < 1 {
		o.Concurrency = 1
	}
	if o.Timeout == 0 {
		o.Timeout = 60 * time.Second
	}
	if o.TimeoutGrace <= 0 {
		o.TimeoutGrace = 5 * time.Second
	}
	if o.Sleep == 0 {
		o.Sleep = 3 * time.Second
	}
	if o.MaxTries == 0 {
		o.MaxTries = 1
	}
	if len(o.Queues) == 0 {
		o.Queues = []string{""}
	}
	return o
}

// StopReason says why a worker stopped.
type StopReason string

// The reasons a worker stops.
const (
	StopInterrupted     StopReason = "interrupted"
	StopQueueEmpty      StopReason = "queue_empty"
	StopQueueEmptyFor   StopReason = "queue_empty_for"
	StopMaxJobs         StopReason = "max_jobs"
	StopMaxTime         StopReason = "max_time"
	StopMemory          StopReason = "max_memory"
	StopLostConnection  StopReason = "lost_connection"
	StopReceivedRestart StopReason = "restart"
)

// MaxAttemptsExceededError fails a job that ran out of attempts.
type MaxAttemptsExceededError struct{ Job string }

func (e *MaxAttemptsExceededError) Error() string {
	return e.Job + " has been attempted too many times."
}

// TimeoutExceededError is the error of a job that ran past its timeout.
type TimeoutExceededError struct {
	Job   string
	After time.Duration
}

func (e *TimeoutExceededError) Error() string {
	return e.Job + " has timed out."
}

// Timeout reports true.
func (*TimeoutExceededError) Timeout() bool { return true }

// RetryStopper is an error that tells the worker not to retry the job
// (the source framework's exception handler shouldStopRetries).
type RetryStopper interface {
	error
	StopRetries() bool
}

// Worker runs the jobs of a connection's queues.
type Worker struct {
	m    *Manager
	opts WorkerOptions

	// IsDownForMaintenance pauses the worker unless Force is set.
	IsDownForMaintenance func() bool
	// Pop replaces the popping of the next job, the source framework's
	// Worker::popUsing; pop pops one queue.
	Pop func(ctx context.Context, pop func(ctx context.Context, queue string) (*Job, error), queues []string) (*Job, error)
	// Sleep pauses the worker; tests replace it.
	Sleep func(ctx context.Context, d time.Duration)

	processed  atomic.Int64
	lastJobAt  atomic.Int64
	draining   atomic.Bool // set by drainWith
	started    time.Time
	stopMu     sync.Mutex
	stopReason StopReason
	stop       context.CancelFunc

	// lastRestartStamp is the restart signal when the worker started.
	lastRestartStamp string
	pausedMu         sync.Mutex
	lastPaused       []string
}

// NewWorker returns a worker for opts.
func NewWorker(m *Manager, opts WorkerOptions) *Worker {
	return &Worker{m: m, opts: opts.withDefaults(), Sleep: sleepCtx}
}

// Options returns the worker's options, with defaults applied.
func (w *Worker) Options() WorkerOptions { return w.opts }

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
	case <-t.C:
	}
}

func (w *Worker) queueList() string { return strings.Join(w.opts.Queues, ",") }

// Run works until ctx is cancelled or a stop condition is met, then
// waits for the running jobs; it returns why it stopped.
func (w *Worker) Run(ctx context.Context) (StopReason, error) {
	conn, err := w.m.Connection(w.opts.Connection)
	if err != nil {
		return "", err
	}
	w.draining.Store(false)
	w.started = w.m.clock()
	w.lastJobAt.Store(w.started.UnixNano())
	w.lastRestartStamp = w.m.lastRestart(ctx)
	emit(ctx, w.m, WorkerStarting{Connection: conn.name, Queue: w.queueList(), Options: w.opts})
	loopCtx, cancel := context.WithCancel(ctx)
	w.stop = cancel
	defer cancel()
	var wg sync.WaitGroup
	for range w.opts.Concurrency {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.loop(loopCtx, ctx, conn)
		}()
	}
	wg.Wait()
	reason := w.reason()
	if reason == "" {
		reason = StopInterrupted
	}
	emit(ctx, w.m, WorkerStopping{Connection: conn.name, Queue: w.queueList(), Options: w.opts, Reason: reason})
	return reason, nil
}

func (w *Worker) reason() StopReason {
	w.stopMu.Lock()
	defer w.stopMu.Unlock()
	return w.stopReason
}

// drainWith stops the worker without cancelling the other goroutines'
// pops: they finish the pop and the job in hand, then exit. A queue that
// one goroutine finds empty may still hold jobs the others are popping,
// and cancelling a database pop rolls its reservation back, leaving the
// job queued after --stop-when-empty.
func (w *Worker) drainWith(r StopReason) {
	w.stopMu.Lock()
	if w.stopReason == "" {
		w.stopReason = r
	}
	w.stopMu.Unlock()
	w.draining.Store(true)
}

func (w *Worker) stopWith(r StopReason) {
	w.stopMu.Lock()
	if w.stopReason == "" {
		w.stopReason = r
	}
	w.stopMu.Unlock()
	if w.stop != nil {
		w.stop()
	}
}

// loop pops and runs jobs; jobs get jobCtx, which outlives a stop, so
// that a running job finishes.
func (w *Worker) loop(ctx, jobCtx context.Context, conn *Connection) {
	for ctx.Err() == nil && !w.draining.Load() {
		if !w.shouldRun(ctx, conn) {
			w.Sleep(ctx, max(w.opts.Sleep, time.Second))
			if r := w.stopCondition(ctx); r != "" {
				w.stopWith(r)
				return
			}
			continue
		}
		job, err := w.next(ctx, conn)
		if err != nil {
			if ctx.Err() != nil {
				return // stopped during the pop
			}
			w.m.report(ctx, err)
			if !w.opts.KeepRunningOnLostConnection && database.IsLostConnection(err) {
				w.stopWith(StopLostConnection)
				return
			}
			w.Sleep(ctx, time.Second)
			continue
		}
		if job != nil {
			n := w.processed.Add(1)
			_ = w.runJob(context.WithoutCancel(jobCtx), conn, job) // reported by runJob
			w.lastJobAt.Store(w.m.clock().UnixNano())
			if w.opts.MaxJobs > 0 && n >= int64(w.opts.MaxJobs) {
				w.stopWith(StopMaxJobs)
				return
			}
			w.Sleep(ctx, w.opts.Rest)
		} else {
			emit(ctx, w.m, WorkerIdle{Connection: conn.name, Queue: w.queueList(), Options: w.opts})
			if w.opts.StopWhenEmpty {
				w.drainWith(StopQueueEmpty)
				return
			}
			if f := w.opts.StopWhenEmptyFor; f > 0 && w.m.clock().Sub(time.Unix(0, w.lastJobAt.Load())) >= f {
				w.drainWith(StopQueueEmptyFor)
				return
			}
			w.Sleep(ctx, w.opts.Sleep)
		}
		if r := w.stopCondition(ctx); r != "" {
			w.stopWith(r)
			return
		}
	}
}

func (w *Worker) stopCondition(ctx context.Context) StopReason {
	switch {
	case w.MemoryExceeded(w.opts.MemoryMB):
		return StopMemory
	case w.queueShouldRestart(ctx):
		return StopReceivedRestart
	case w.opts.MaxTime > 0 && w.m.clock().Sub(w.started) >= w.opts.MaxTime:
		return StopMaxTime
	}
	return ""
}

func (w *Worker) shouldRun(ctx context.Context, conn *Connection) bool {
	if !w.opts.Force && w.IsDownForMaintenance != nil && w.IsDownForMaintenance() {
		return false
	}
	run, found, err := events.Until[bool](ctx, w.m.dispatcher(ctx), Looping{Connection: conn.name, Queue: w.queueList()})
	if err != nil {
		w.m.report(ctx, err)
	}
	return !found || run
}

// MemoryExceeded reports whether the heap is above limitMB (0: never).
func (w *Worker) MemoryExceeded(limitMB int) bool {
	if limitMB <= 0 {
		return false
	}
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return false
	}
	return s[0].Value.Uint64() >= uint64(limitMB)*1024*1024
}

// next pops the first available job of the worker's queues.
func (w *Worker) next(ctx context.Context, conn *Connection) (*Job, error) {
	emit(ctx, w.m, JobPopping{Connection: conn.name})
	var job *Job
	var err error
	if w.Pop != nil {
		job, err = w.Pop(ctx, conn.Pop, w.opts.Queues)
	} else {
		paused := w.pausedQueues(ctx, conn.name)
		for _, q := range w.opts.Queues {
			if paused[q] {
				continue
			}
			if job, err = conn.Pop(ctx, q); err != nil || job != nil {
				break
			}
		}
	}
	if err != nil {
		return nil, err
	}
	if job != nil {
		emit(ctx, w.m, JobPopped{Connection: conn.name, Job: job})
	}
	return job, nil
}

// RunNextJob pops and runs one job, or sleeps when there is none (queue:work --once).
func (w *Worker) RunNextJob(ctx context.Context) error {
	conn, err := w.m.Connection(w.opts.Connection)
	if err != nil {
		return err
	}
	job, err := w.next(ctx, conn)
	if err != nil {
		return err
	}
	if job == nil {
		w.Sleep(ctx, w.opts.Sleep)
		return nil
	}
	return w.runJob(ctx, conn, job)
}

// runJob processes job and reports its error.
func (w *Worker) runJob(ctx context.Context, conn *Connection, job *Job) error {
	err := w.Process(ctx, conn.name, job)
	if err != nil {
		w.m.report(ctx, err)
	}
	if job.HasFailed() {
		job.mu.Lock()
		logged := job.logged
		job.logged = true
		job.mu.Unlock()
		if !logged {
			cause := err
			if cause == nil {
				cause = ErrManuallyFailed
			}
			if _, lerr := w.m.failer.Log(ctx, conn.name, job.Queue(), job.Body(), cause); lerr != nil {
				w.m.report(ctx, lerr)
			}
		}
	}
	return err
}

// Process runs a reserved job, the source framework's Worker::process:
// it fails a job out of attempts, retries a failing one with backoff and
// returns the job's error.
func (w *Worker) Process(ctx context.Context, connection string, job *Job) error {
	return w.m.wrapJob(ctx, connection, job, func(ctx context.Context) error {
		return w.process(ctx, connection, job)
	})
}

func (w *Worker) process(ctx context.Context, connection string, job *Job) (err error) {
	if w.m.ctr != nil {
		scope := w.m.ctr.NewScope()
		defer func() {
			if cerr := scope.Close(); cerr != nil {
				w.m.report(ctx, cerr)
			}
		}()
		ctx = container.WithScope(ctx, scope)
	}
	start := time.Now()
	defer func() {
		emit(ctx, w.m, JobAttempted{Connection: connection, Job: job, Err: err, Duration: time.Since(start)})
	}()
	emit(ctx, w.m, JobProcessing{Connection: connection, Job: job})
	if job.countsCrashes() {
		defer w.m.forgetProcessing(ctx, job)
	}
	if err := w.failIfAlreadyExceedsMaxAttempts(ctx, job); err != nil {
		return err
	}
	if err := w.failIfAlreadyExceedsMaxExceptions(ctx, job); err != nil {
		return err
	}
	if job.IsDeleted() {
		emit(ctx, w.m, JobProcessed{Connection: connection, Job: job})
		return nil
	}
	err = w.fireWithTimeout(ctx, connection, job)
	if err == nil {
		emit(ctx, w.m, JobProcessed{Connection: connection, Job: job, Duration: time.Since(start)})
		return nil
	}
	return w.handleJobException(ctx, connection, job, err)
}

func (w *Worker) maxTries(job *Job) int {
	if n, ok := job.MaxTries(); ok {
		return n
	}
	if w.opts.MaxTries == Unlimited {
		return 0
	}
	return w.opts.MaxTries
}

func (w *Worker) failIfAlreadyExceedsMaxAttempts(ctx context.Context, job *Job) error {
	maxTries := w.maxTries(job)
	until := job.RetryUntil()
	now := w.m.clock()
	if !until.IsZero() && !now.After(until) {
		return nil
	}
	if until.IsZero() && (maxTries == 0 || job.Attempts() <= maxTries) {
		return nil
	}
	err := &MaxAttemptsExceededError{Job: job.ResolveName()}
	if ferr := job.Fail(ctx, err); ferr != nil {
		w.m.report(ctx, ferr)
	}
	return err
}

func (w *Worker) handleJobException(ctx context.Context, connection string, job *Job, err error) error {
	if !job.HasFailed() {
		maxTries := w.maxTries(job)
		until := job.RetryUntil()
		var stopper RetryStopper
		var timeout *TimeoutExceededError
		switch {
		case !until.IsZero() && !until.After(w.m.clock()),
			until.IsZero() && maxTries > 0 && job.Attempts() >= maxTries,
			errors.As(err, &stopper) && stopper.StopRetries(),
			errors.As(err, &timeout) && job.ShouldFailOnTimeout():
			if ferr := job.Fail(ctx, err); ferr != nil {
				w.m.report(ctx, ferr)
			}
		default:
			w.failIfWillExceedMaxExceptions(ctx, job, err)
		}
	}
	emit(ctx, w.m, JobExceptionOccurred{Connection: connection, Job: job, Err: err})
	if !job.IsDeleted() && !job.IsReleased() && !job.HasFailed() {
		b := job.Backoff()
		if len(b) == 0 {
			b = w.opts.Backoff
		}
		delay := backoffFor(b, job.Attempts())
		if rerr := job.Release(ctx, delay); rerr != nil {
			w.m.report(ctx, rerr)
		}
		emit(ctx, w.m, JobReleasedAfterError{Connection: connection, Job: job, Backoff: delay, Err: err})
	}
	return err
}

// fireWithTimeout runs the job with its timeout on its ctx. A job that
// does not return within the timeout and grace is abandoned and failed.
func (w *Worker) fireWithTimeout(ctx context.Context, connection string, job *Job) error {
	timeout := job.Timeout()
	if timeout == 0 {
		timeout = w.opts.Timeout
	}
	if timeout < 0 {
		return safeFire(ctx, job)
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- safeFire(tctx, job) }()
	timedOut := func() error {
		emit(ctx, w.m, JobTimedOut{Connection: connection, Job: job})
		return &TimeoutExceededError{Job: job.ResolveName(), After: timeout}
	}
	select {
	case err := <-done:
		if err != nil && errors.Is(tctx.Err(), context.DeadlineExceeded) && errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("%w: %w", timedOut(), err)
		}
		return err
	case <-tctx.Done():
	}
	grace := time.NewTimer(w.opts.TimeoutGrace)
	defer grace.Stop()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%w: %w", timedOut(), err)
		}
		return nil
	case <-grace.C:
	}
	err := timedOut()
	// The job ignored its ctx: it cannot run again, since it may still be
	// running.
	if ferr := job.Fail(ctx, err); ferr != nil {
		w.m.report(ctx, ferr)
	}
	return err
}

// failIfWillExceedMaxExceptions counts err toward the job's
// MaxExceptions and fails the job when it reaches the limit.
func (w *Worker) failIfWillExceedMaxExceptions(ctx context.Context, job *Job, err error) {
	reached, cerr := w.m.countException(ctx, job)
	if cerr != nil {
		w.m.report(ctx, cerr)
		return
	}
	if reached {
		if ferr := job.Fail(ctx, err); ferr != nil {
			w.m.report(ctx, ferr)
		}
	}
}

// failIfAlreadyExceedsMaxExceptions counts an attempt that never finished
// (its processing marker is still there) as an exception, for jobs that
// count crashes, and fails the job when that reaches MaxExceptions.
func (w *Worker) failIfAlreadyExceedsMaxExceptions(ctx context.Context, job *Job) error {
	if !job.countsCrashes() {
		return nil
	}
	fresh, err := w.m.markProcessing(ctx, job)
	if err != nil {
		w.m.report(ctx, err)
		return nil
	}
	if fresh {
		return nil
	}
	cause := &MaxAttemptsExceededError{Job: job.ResolveName()}
	w.failIfWillExceedMaxExceptions(ctx, job, cause)
	if job.HasFailed() {
		return cause
	}
	return nil
}

// queueShouldRestart reports whether the restart signal changed since
// the worker started.
func (w *Worker) queueShouldRestart(ctx context.Context) bool {
	if !Restartable() {
		return false
	}
	last := w.m.lastRestart(ctx)
	// A worker being stopped could not read the signal.
	return ctx.Err() == nil && last != w.lastRestartStamp
}

// pausedQueues returns the worker's paused queues and dispatches
// WorkerQueuePaused and WorkerQueueResumed for the changes since the last
// look.
func (w *Worker) pausedQueues(ctx context.Context, connection string) map[string]bool {
	if !Pausable() {
		return nil
	}
	if _, err := w.m.Cache(); err != nil {
		return nil
	}
	paused, err := w.m.PausedQueues(ctx, connection, w.opts.Queues)
	if err != nil {
		if ctx.Err() == nil { // not the worker being stopped
			w.m.report(ctx, err)
		}
		return nil
	}
	now := make(map[string]bool, len(paused))
	for _, q := range paused {
		now[q] = true
	}
	w.pausedMu.Lock()
	before := w.lastPaused
	w.lastPaused = paused
	w.pausedMu.Unlock()
	was := make(map[string]bool, len(before))
	for _, q := range before {
		was[q] = true
		if !now[q] {
			emit(ctx, w.m, WorkerQueueResumed{Connection: connection, Queue: q})
		}
	}
	for _, q := range paused {
		if !was[q] {
			emit(ctx, w.m, WorkerQueuePaused{Connection: connection, Queue: q})
		}
	}
	return now
}
