package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/database"
	gerrors "github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Dispatch is an advance to queue.
type Dispatch struct {
	RunID string
	// Wake is the wake time the advance is for, zero for an advance
	// that is due now. An advance for a wake the run no longer has is
	// dropped, so a run has one timer at a time.
	Wake       time.Time
	Delay      time.Duration
	Connection string
	Queue      string
}

// Dispatcher queues an advance of a run.
type Dispatcher func(ctx context.Context, d Dispatch) error

// Manager starts and advances runs with a Store. The package functions
// use the default manager, which SetDefault replaces; the application
// sets one built from its configuration.
type Manager struct {
	store      Store
	dispatch   Dispatcher
	clock      chrono.Clock
	connection string
	queue      string
	lease      time.Duration
	budget     time.Duration
	report     func(ctx context.Context, err error)
	router     *routing.Router
	events     *events.Dispatcher
	intercept  StepInterceptor
	starts     StartInterceptor
}

// Option configures a Manager.
type Option func(*Manager)

// WithDispatcher sets how advances are queued; the bus by default.
func WithDispatcher(d Dispatcher) Option { return func(m *Manager) { m.dispatch = d } }

// WithClock sets the clock; the context's clock by default.
func WithClock(c chrono.Clock) Option { return func(m *Manager) { m.clock = c } }

// WithQueue sets the queue connection and queue of runs whose workflow
// does not set its own; the defaults of the queue when empty.
func WithQueue(connection, queue string) Option {
	return func(m *Manager) { m.connection, m.queue = connection, queue }
}

// WithLease sets how long an advance holds a run before another may
// take it over (15 minutes); it is renewed while steps run.
func WithLease(d time.Duration) Option { return func(m *Manager) { m.lease = d } }

// WithBudget sets how long an advance runs steps before it hands the run
// to the next advance (1 minute), so a long run does not hold a worker.
func WithBudget(d time.Duration) Option { return func(m *Manager) { m.budget = d } }

// ReportErrorsUsing sets where errors that cannot be returned go, such
// as a failed dispatch after a transaction committed.
func ReportErrorsUsing(fn func(ctx context.Context, err error)) Option {
	return func(m *Manager) { m.report = fn }
}

// New returns a manager of the runs in store.
func New(store Store, opts ...Option) *Manager {
	m := &Manager{store: store, lease: 15 * time.Minute, budget: time.Minute}
	for _, o := range opts {
		o(m)
	}
	if m.dispatch == nil {
		m.dispatch = busDispatch
	}
	return m
}

// Store returns the manager's store.
func (m *Manager) Store() Store { return m.store }

// ErrQueueCannotDelay is returned when a run must wait on a queue
// connection that runs jobs at once, such as sync: workflows need a
// queue that delays jobs (database, Redis, SQS).
var ErrQueueCannotDelay = errors.New("workflow: the queue connection runs jobs at once and cannot delay them; use a database, Redis or SQS connection")

func busDispatch(ctx context.Context, a Dispatch) error {
	d := bus.From(ctx)
	if d == nil {
		return bus.ErrNoDispatcher
	}
	if a.Delay > 0 {
		var name []string
		if a.Connection != "" {
			name = []string{a.Connection}
		}
		if c, err := d.Queues().Connection(name...); err == nil && c.RunsAtOnce() {
			return fmt.Errorf("%w (run %s, connection %s)", ErrQueueCannotDelay, a.RunID, c.Name())
		}
	}
	opts := []bus.Option{bus.Delay(a.Delay), bus.BeforeCommit()}
	if a.Connection != "" {
		opts = append(opts, bus.OnConnection(a.Connection))
	}
	if a.Queue != "" {
		opts = append(opts, bus.OnQueue(a.Queue))
	}
	job := &Advance{RunID: a.RunID}
	if !a.Wake.IsZero() {
		job.Wake = a.Wake.UnixMilli()
	}
	return d.Dispatch(ctx, job, opts...)
}

func (m *Manager) now(ctx context.Context) time.Time {
	if m.clock != nil {
		return m.clock.Now()
	}
	return chrono.Now(ctx)
}

func (m *Manager) reportErr(ctx context.Context, err error) {
	if m.report != nil {
		m.report(ctx, err)
	}
}

var def atomic.Pointer[Manager]

func init() { def.Store(New(NewMemory())) }

// Default returns the default manager: until SetDefault, one with a
// memory store.
func Default() *Manager { return def.Load() }

// SetDefault replaces the default manager.
func SetDefault(m *Manager) { def.Store(m) }

type managerKey struct{}

// WithManager returns ctx with m, which the package functions use
// instead of the default manager.
func WithManager(ctx context.Context, m *Manager) context.Context {
	return context.WithValue(ctx, managerKey{}, m)
}

func managerFrom(ctx context.Context) *Manager {
	if m, ok := ctx.Value(managerKey{}).(*Manager); ok && m != nil {
		return m
	}
	return Default()
}

// Outcome is what StartOnce did.
type Outcome int

const (
	// StartedNew started a run.
	StartedNew Outcome = iota
	// StartedExisting found an unfinished run holding the key, and
	// started nothing.
	StartedExisting
	// StartedOnCommit saved a run in the transaction of ctx: it starts
	// when the transaction commits, and never if it rolls back.
	StartedOnCommit
)

// StartResult is the result of StartOnce.
type StartResult struct {
	ID      string
	Outcome Outcome
}

type startOptions struct {
	connection, queue string
	delay             time.Duration
	at                time.Time
	attrs             map[string]string
	purge             bool
}

// StartOption configures a start.
type StartOption func(*startOptions)

// OnConnection queues the run's advances on connection, for its whole
// life.
func OnConnection(name string) StartOption { return func(o *startOptions) { o.connection = name } }

// OnQueue queues the run's advances on queue, for its whole life.
func OnQueue(name string) StartOption { return func(o *startOptions) { o.queue = name } }

// Delay starts the run after d.
func Delay(d time.Duration) StartOption { return func(o *startOptions) { o.delay = d } }

// DelayUntil starts the run at t.
func DelayUntil(t time.Time) StartOption { return func(o *startOptions) { o.at = t } }

// Start starts a run of wf, registered with Register, and returns its
// ID. The run is saved, and its first advance queued; in a database
// transaction, it is queued when the transaction commits.
func Start[W Workflow](ctx context.Context, wf W, opts ...StartOption) (string, error) {
	name, err := NameFor[W]()
	if err != nil {
		return "", err
	}
	r, err := managerFrom(ctx).StartNamed(ctx, name, wf, "", opts...)
	return r.ID, err
}

// StartOnce starts a run of wf unless an unfinished run holds key, as
// for "the onboarding of user 42". The key is released when its run
// completes, fails or is cancelled.
func StartOnce[W Workflow](ctx context.Context, key string, wf W, opts ...StartOption) (StartResult, error) {
	if key == "" {
		return StartResult{}, errors.New("workflow: StartOnce with an empty key")
	}
	name, err := NameFor[W]()
	if err != nil {
		return StartResult{}, err
	}
	return managerFrom(ctx).StartNamed(ctx, name, wf, key, opts...)
}

// StartNamed starts a run of wf, registered under name; with a key, as
// StartOnce.
func (m *Manager) StartNamed(ctx context.Context, name string, wf Workflow, key string, opts ...StartOption) (StartResult, error) {
	if _, ok := lookup(name); !ok {
		return StartResult{}, fmt.Errorf("%w: %s", ErrNotRegistered, name)
	}
	if m.starts != nil {
		return m.starts(ctx, StartRequest{Name: name, Workflow: wf, Key: key})
	}
	var so startOptions
	for _, o := range opts {
		o(&so)
	}
	input, err := json.Marshal(wf)
	if err != nil {
		return StartResult{}, fmt.Errorf("workflow: encoding the input of %s: %w", name, err)
	}
	wo := optionsOf(wf)
	now := m.now(ctx)
	delay := so.delay
	if !so.at.IsZero() {
		delay = so.at.Sub(now)
	}
	delay = max(delay, 0)
	rec := RunRecord{
		ID:         str.UUID7().String(),
		Name:       name,
		Status:     StatusPending,
		Input:      input,
		Connection: first(so.connection, wo.Connection, m.connection),
		Queue:      first(so.queue, wo.Queue, m.queue),
		Key:        key,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	rec.PurgeWhenCompleted = so.purge
	if delay > 0 {
		rec.WakeAt = now.Add(delay)
	}
	id, created, err := m.store.CreateRun(ctx, rec, key)
	if err != nil {
		return StartResult{}, err
	}
	if !created {
		return StartResult{ID: id, Outcome: StartedExisting}, nil
	}
	if err := m.store.SetAttributes(ctx, rec.ID, so.attrs); err != nil {
		return StartResult{}, err
	}
	emit(ctx, m, RunStarted{RunID: rec.ID, Name: name})
	// Queue the first advance now, or when the transaction in ctx
	// commits; a failure then can only be reported.
	var ran, deferred atomic.Bool
	var dispatchErr error
	database.AfterCommit(ctx, func(ctx context.Context) {
		ran.Store(true)
		err := m.dispatch(ctx, Dispatch{RunID: rec.ID, Wake: rec.WakeAt, Delay: delay, Connection: rec.Connection, Queue: rec.Queue})
		if deferred.Load() && err != nil {
			m.reportErr(ctx, fmt.Errorf("workflow: queueing run %s: %w", rec.ID, err))
		}
		dispatchErr = err
	})
	deferred.Store(true)
	if !ran.Load() {
		return StartResult{ID: rec.ID, Outcome: StartedOnCommit}, nil
	}
	if dispatchErr != nil {
		return StartResult{ID: rec.ID}, fmt.Errorf("workflow: queueing run %s: %w", rec.ID, dispatchErr)
	}
	return StartResult{ID: rec.ID, Outcome: StartedNew}, nil
}

func first(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// Advance runs the run with id: it replays Handle with the recorded
// results and runs what comes next, until the run suspends, finishes or
// spends the time budget, then queues the next advance if it has one.
// An advance that finds the run finished, or sleeping until later, does
// nothing; one that finds it taken by another advance comes back when
// that advance's lease ends.
func (m *Manager) Advance(ctx context.Context, id string) error {
	return m.advance(ctx, id, time.Time{})
}

// advance is Advance for the advance queued for wake (zero: due now).
func (m *Manager) advance(ctx context.Context, id string, wake time.Time) error {
	rec, ok, err := m.store.Run(ctx, id)
	if err != nil || !ok || Finished(rec.Status) {
		return err
	}
	now := m.now(ctx)
	again := func(at time.Time) error {
		return m.dispatch(ctx, Dispatch{RunID: id, Wake: wake, Delay: max(at.Sub(now), 0), Connection: rec.Connection, Queue: rec.Queue})
	}
	if rec.WakeAt.After(now) && rec.Status != StatusRunning {
		switch {
		case wake.Equal(rec.WakeAt):
			// The run's timer, early, as a queue that rounds its delays
			// to seconds may be: queue it again for the rest.
			return again(rec.WakeAt)
		case rec.Status != StatusWaiting:
			// An old timer, or an advance the run does not need yet.
			return nil
		}
		// A waiting run: a resume may have come.
	}
	owner := str.UUID().String()
	claimed, err := m.store.Claim(ctx, id, owner, now, now.Add(m.lease))
	if err != nil {
		return err
	}
	if !claimed {
		// Another advance holds the run; if its worker died, its lease
		// runs out and this advance takes over then.
		cur, ok, err := m.store.Run(ctx, id)
		if err != nil || !ok || Finished(cur.Status) || cur.LeaseUntil.IsZero() {
			return err
		}
		return again(cur.LeaseUntil.Add(time.Second))
	}
	release := func(u RunUpdate) (bool, error) {
		u.Now = m.now(ctx)
		return m.store.Release(ctx, id, owner, u)
	}
	def, ok := lookup(rec.Name)
	if !ok {
		// Not registered in this process, perhaps one of an older
		// deploy: give the run back and let the queue retry.
		_, _ = release(RunUpdate{Status: rec.Status, WakeAt: rec.WakeAt})
		return fmt.Errorf("%w: %s (run %s)", ErrNotRegistered, rec.Name, id)
	}
	wf, err := def.decode(rec.Input)
	if err != nil {
		return m.fail(ctx, rec, nil, err, release)
	}
	steps, err := m.store.Steps(ctx, id)
	if err != nil {
		_, _ = release(RunUpdate{Status: rec.Status, WakeAt: rec.WakeAt})
		return err
	}
	run := &Run{
		ctx: ctx, m: m, rec: rec, owner: owner, opts: optionsOf(wf),
		steps: make(map[int]StepRecord, len(steps)), names: map[string]int{},
		started: now,
	}
	for _, s := range steps {
		run.steps[s.Seq] = s
	}

	herr := call(wf, run)
	// Futures that Handle did not wait for still finish in this advance.
	run.wg.Wait()
	if herr == nil && run.unwaited > 0 && run.fault == nil && !run.suspended {
		run.fault = fmt.Errorf("%w: %d when Handle returned", ErrUnwaited, run.unwaited)
	}
	switch {
	case run.lost.Load():
		return nil // cancelled, or another advance has the run
	case run.abort != nil:
		_, _ = release(RunUpdate{Status: StatusRunning})
		return run.abort
	case run.fault != nil:
		return m.fail(ctx, rec, wf, run.fault, release)
	case run.suspended:
		return m.suspended(ctx, run, release)
	case herr == nil:
		out := run.output
		if !run.setOut {
			out = nil
		}
		ok, err := release(RunUpdate{Status: StatusCompleted, Output: out})
		if err != nil || !ok {
			return err
		}
		emit(ctx, m, RunCompleted{RunID: id, Name: rec.Name})
		if rec.PurgeWhenCompleted {
			return m.store.Delete(ctx, id)
		}
		return nil
	default:
		return m.fail(ctx, rec, wf, herr, release)
	}
}

// fail saves the run failed, dispatches RunFailed and calls the
// workflow's Failed hook (wf is nil when its input did not decode).
func (m *Manager) fail(ctx context.Context, rec RunRecord, wf Workflow, cause error, release func(RunUpdate) (bool, error)) error {
	ok, err := release(RunUpdate{Status: StatusFailed, Error: cause.Error()})
	if err != nil || !ok {
		return err
	}
	emit(ctx, m, RunFailed{RunID: rec.ID, Name: rec.Name, Err: cause})
	if f, isFailer := wf.(Failer); isFailer {
		info, err := m.Find(ctx, rec.ID)
		if err == nil {
			err = callFailed(ctx, f, info, cause)
		}
		if err != nil {
			m.reportErr(ctx, fmt.Errorf("workflow: the Failed hook of run %s: %w", rec.ID, err))
		}
	}
	return nil
}

func callFailed(ctx context.Context, f Failer, info RunInfo, cause error) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = gerrors.NewPanicError(p)
		}
	}()
	return f.Failed(ctx, info, cause)
}

// suspended saves a suspended run and queues what wakes it: an advance
// now, or a timer for its wake time unless the run has that timer
// already.
func (m *Manager) suspended(ctx context.Context, run *Run, release func(RunUpdate) (bool, error)) error {
	rec := run.rec
	ok, err := release(RunUpdate{Status: run.status, WakeAt: run.wake})
	if err != nil || !ok {
		return err
	}
	emit(ctx, m, RunSuspended{RunID: rec.ID, Name: rec.Name, Status: run.status, WakeAt: run.wake})
	d := Dispatch{RunID: rec.ID, Connection: rec.Connection, Queue: rec.Queue}
	switch {
	case run.wake.IsZero() && run.status == StatusWaiting:
		d.RunID = "" // no timeout: only a resume wakes it
	case run.wake.IsZero():
		// due now
	case run.wake.Equal(rec.WakeAt) && rec.Status != StatusRunning:
		d.RunID = "" // its timer is queued
	default:
		d.Wake, d.Delay = run.wake, max(run.wake.Sub(m.now(ctx)), 0)
	}
	if d.RunID != "" {
		if err := m.dispatch(ctx, d); err != nil {
			// Leave the run due now, so the queue's retry of this
			// advance finds it, and queues the timer again.
			m.reopen(ctx, rec.ID)
			return err
		}
	}
	if run.status == StatusWaiting {
		// A resume that came while the run advanced found it running
		// and did not wake it: look again.
		if _, ok, err := m.store.Resume(ctx, rec.ID, run.waiting); err != nil || ok {
			if err != nil {
				return err
			}
			return m.dispatch(ctx, Dispatch{RunID: rec.ID, Connection: rec.Connection, Queue: rec.Queue})
		}
	}
	return nil
}

// reopen makes a run due now.
func (m *Manager) reopen(ctx context.Context, id string) {
	owner := str.UUID().String()
	now := m.now(ctx)
	if ok, err := m.store.Claim(ctx, id, owner, now, now.Add(m.lease)); err == nil && ok {
		_, _ = m.store.Release(ctx, id, owner, RunUpdate{Status: StatusRunning, Now: now})
	}
}

// call runs Handle, turning a panic into an error.
func call(wf Workflow, run *Run) (err error) {
	defer func() {
		if p := recover(); p != nil {
			err = gerrors.NewPanicError(p)
		}
	}()
	return wf.Handle(run)
}

// RunInfo is a run and its history, as Find returns it.
type RunInfo struct {
	RunRecord
	Steps      []StepRecord
	Attributes map[string]string
}

// Find returns the run with id and its history.
func Find(ctx context.Context, id string) (RunInfo, error) { return managerFrom(ctx).Find(ctx, id) }

// Find returns the run with id and its history.
func (m *Manager) Find(ctx context.Context, id string) (RunInfo, error) {
	rec, ok, err := m.store.Run(ctx, id)
	if err != nil {
		return RunInfo{}, err
	}
	if !ok {
		return RunInfo{}, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	steps, err := m.store.Steps(ctx, id)
	if err != nil {
		return RunInfo{}, err
	}
	attrs, err := m.store.Attributes(ctx, id)
	if err != nil {
		return RunInfo{}, err
	}
	return RunInfo{RunRecord: rec, Steps: steps, Attributes: attrs}, nil
}

// DecodeOutput decodes the run's output into v.
func (i RunInfo) DecodeOutput(v any) error {
	if len(i.Output) == 0 {
		return fmt.Errorf("workflow: run %s has no output", i.ID)
	}
	return json.Unmarshal(i.Output, v)
}
