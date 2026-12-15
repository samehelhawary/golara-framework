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
	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/support/str"
)

// Dispatcher queues the next advance of a run after delay, on the run's
// queue connection and queue.
type Dispatcher func(ctx context.Context, runID string, delay time.Duration, connection, queue string) error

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

func busDispatch(ctx context.Context, runID string, delay time.Duration, connection, queue string) error {
	d := bus.From(ctx)
	if d == nil {
		return bus.ErrNoDispatcher
	}
	if delay > 0 {
		var name []string
		if connection != "" {
			name = []string{connection}
		}
		if c, err := d.Queues().Connection(name...); err == nil && c.RunsAtOnce() {
			return fmt.Errorf("%w (run %s, connection %s)", ErrQueueCannotDelay, runID, c.Name())
		}
	}
	opts := []bus.Option{bus.Delay(delay), bus.BeforeCommit()}
	if connection != "" {
		opts = append(opts, bus.OnConnection(connection))
	}
	if queue != "" {
		opts = append(opts, bus.OnQueue(queue))
	}
	return d.Dispatch(ctx, &Advance{RunID: runID}, opts...)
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
	rec := RunRecord{
		ID:         str.UUID7().String(),
		Name:       name,
		Status:     StatusPending,
		Input:      input,
		Connection: first(so.connection, wo.Connection, m.connection),
		Queue:      first(so.queue, wo.Queue, m.queue),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	id, created, err := m.store.CreateRun(ctx, rec, key)
	if err != nil {
		return StartResult{}, err
	}
	if !created {
		return StartResult{ID: id, Outcome: StartedExisting}, nil
	}
	delay := so.delay
	if !so.at.IsZero() {
		delay = so.at.Sub(now)
	}

	// Queue the first advance now, or when the transaction in ctx
	// commits; a failure then can only be reported.
	var ran, deferred atomic.Bool
	var dispatchErr error
	database.AfterCommit(ctx, func(ctx context.Context) {
		ran.Store(true)
		err := m.dispatch(ctx, rec.ID, max(delay, 0), rec.Connection, rec.Queue)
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
// The queued Advance job calls it. An advance that finds the run taken
// by another, or finished, does nothing.
func (m *Manager) Advance(ctx context.Context, id string) error {
	rec, ok, err := m.store.Run(ctx, id)
	if err != nil || !ok || Finished(rec.Status) {
		return err
	}
	now := m.now(ctx)
	if rec.Status == StatusSleeping && rec.WakeAt.After(now) {
		// Early, as a queue that rounds its delays to seconds may be:
		// queue it again for the rest of the wait.
		return m.dispatch(ctx, id, rec.WakeAt.Sub(now), rec.Connection, rec.Queue)
	}
	owner := str.UUID().String()
	claimed, err := m.store.Claim(ctx, id, owner, now, now.Add(m.lease))
	if err != nil || !claimed {
		return err
	}
	release := func(u RunUpdate) error {
		u.Now = m.now(ctx)
		return m.store.Release(ctx, id, owner, u)
	}
	def, ok := lookup(rec.Name)
	if !ok {
		// Not registered in this process, perhaps one of an older
		// deploy: give the run back and let the queue retry.
		_ = release(RunUpdate{Status: rec.Status, WakeAt: rec.WakeAt})
		return fmt.Errorf("%w: %s (run %s)", ErrNotRegistered, rec.Name, id)
	}
	wf, err := def.decode(rec.Input)
	if err != nil {
		return release(RunUpdate{Status: StatusFailed, Error: err.Error()})
	}
	steps, err := m.store.Steps(ctx, id)
	if err != nil {
		_ = release(RunUpdate{Status: rec.Status, WakeAt: rec.WakeAt})
		return err
	}
	run := &Run{
		ctx: ctx, m: m, rec: rec, owner: owner, opts: optionsOf(wf),
		steps: make(map[int]StepRecord, len(steps)), names: map[string]int{},
		started: now, renewed: now,
	}
	for _, s := range steps {
		run.steps[s.Seq] = s
	}

	herr := call(wf, run)
	switch {
	case run.lost.Load():
		return nil // another advance has the run
	case run.abort != nil:
		_ = release(RunUpdate{Status: StatusRunning})
		return run.abort
	case run.fault != nil:
		return release(RunUpdate{Status: StatusFailed, Error: run.fault.Error()})
	case run.suspended:
		if err := release(RunUpdate{Status: run.status, WakeAt: run.wake}); err != nil {
			return err
		}
		delay := time.Duration(0)
		if !run.wake.IsZero() {
			delay = max(run.wake.Sub(m.now(ctx)), 0)
		}
		return m.dispatch(ctx, id, delay, rec.Connection, rec.Queue)
	case herr == nil:
		out := run.output
		if !run.setOut {
			out = nil
		}
		return release(RunUpdate{Status: StatusCompleted, Output: out})
	default:
		return release(RunUpdate{Status: StatusFailed, Error: herr.Error()})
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
	Steps []StepRecord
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
	return RunInfo{RunRecord: rec, Steps: steps}, nil
}

// DecodeOutput decodes the run's output into v.
func (i RunInfo) DecodeOutput(v any) error {
	if len(i.Output) == 0 {
		return fmt.Errorf("workflow: run %s has no output", i.ID)
	}
	return json.Unmarshal(i.Output, v)
}
