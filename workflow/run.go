package workflow

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	gerrors "github.com/samehelhawary/golara-framework/errors"
)

// Run is a run of a workflow during one advance: Handle's way to make
// durable calls. Each durable call (Step, Do, Sleep, Now) takes the next
// position of the run's history; a call already recorded there returns
// its recorded result without running again.
type Run struct {
	// mu guards the state below that parallel steps (Go) share.
	mu    sync.Mutex
	wg    sync.WaitGroup // the futures' goroutines
	ctx   context.Context
	m     *Manager
	rec   RunRecord
	owner string
	opts  Options
	steps map[int]StepRecord
	names map[string]int
	seq   int

	started   time.Time // when the advance started, for the time budget
	executed  int       // the steps the advance ran
	output    json.RawMessage
	setOut    bool
	suspended bool
	status    string    // the run's status while suspended
	wake      time.Time // when a suspended run is due; zero for now
	waiting   string    // the wait a waiting run is suspended on
	attrs     map[string]string
	unwaited  int   // futures that Handle has not waited for
	fault     error // fails the run: nondeterminism, duplicate names
	abort     error // a store error: the advance gives up and is retried
	lost      atomic.Bool
}

// ID returns the run's ID.
func (r *Run) ID() string { return r.rec.ID }

// Name returns the workflow's registered name.
func (r *Run) Name() string { return r.rec.Name }

// Context returns the advance's context, for logging. Do side effects in
// steps, with the step's context.
func (r *Run) Context() context.Context { return r.ctx }

// SetOutput sets the run's output, stored as JSON when Handle returns
// nil, and shown by Find and workflow:show.
func (r *Run) SetOutput(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("workflow: encoding the output: %w", err)
	}
	r.output, r.setOut = b, true
	return nil
}

// now is the manager's clock.
func (r *Run) now() time.Time { return r.m.now(r.ctx) }

// next takes the next position for a durable call of kind and name, and
// returns its record when there is one.
func (r *Run) next(kind, name string) (int, StepRecord, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case r.abort != nil:
		return 0, StepRecord{}, false, r.abort
	case r.fault != nil:
		return 0, StepRecord{}, false, r.fault
	case r.suspended || r.lost.Load():
		return 0, StepRecord{}, false, ErrSuspended
	}
	r.seq++
	// A marker of Changed that the code no longer asks for (the call
	// was removed once no old run needed it) is passed over.
	for kind != KindChanged {
		if rec, ok := r.steps[r.seq]; ok && rec.Kind == KindChanged {
			r.seq++
			continue
		}
		break
	}
	seq := r.seq
	if name != "" {
		// Steps, waits and tokens name themselves apart: a token and
		// its wait may share a name.
		if _, dup := r.names[kind+"\x00"+name]; dup {
			r.fault = fmt.Errorf("%w: %s", ErrDuplicateStep, describe(kind, name))
			return 0, StepRecord{}, false, r.fault
		}
		r.names[kind+"\x00"+name] = seq
	}
	rec, ok := r.steps[seq]
	if ok && (rec.Kind != kind || rec.Name != name) {
		r.fault = &NondeterminismError{Seq: seq, Recorded: describe(rec.Kind, rec.Name), Code: describe(kind, name)}
		return 0, StepRecord{}, false, r.fault
	}
	return seq, rec, ok, nil
}

func describe(kind, name string) string {
	if name == "" {
		return "a " + kind
	}
	return fmt.Sprintf("%s %q", kind, name)
}

// save records a durable call; a store error aborts the advance.
func (r *Run) save(rec StepRecord) error {
	if err := r.m.store.SaveStep(r.ctx, r.rec.ID, rec); err != nil {
		return r.abortWith(fmt.Errorf("workflow: saving %s of run %s: %w", describe(rec.Kind, rec.Name), r.rec.ID, err))
	}
	r.mu.Lock()
	r.steps[rec.Seq] = rec
	r.mu.Unlock()
	return nil
}

// abortWith ends the advance on a store error; it is retried.
func (r *Run) abortWith(err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.abort == nil {
		r.abort = err
	}
	return r.abort
}

// failWith fails the run.
func (r *Run) failWith(err error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.fault == nil {
		r.fault = err
	}
	return r.fault
}

// suspend ends the advance: the run goes on at wake (zero for now).
//
// Parallel steps may suspend it more than once: it goes on at the
// earliest of their wake times.
func (r *Run) suspend(status string, wake time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch {
	case !r.suspended:
		r.suspended, r.status, r.wake = true, status, wake
	case r.status == StatusRunning && r.wake.IsZero():
		// due now already
	case wake.IsZero() && status == StatusRunning:
		r.status, r.wake = status, wake
	case !wake.IsZero() && (r.wake.IsZero() || wake.Before(r.wake)):
		r.status, r.wake = status, wake
	}
	return ErrSuspended
}

// keepLease renews the lease before a step runs; a run that was
// cancelled, or taken over, stops there.
func (r *Run) keepLease() error {
	now := r.now()
	ok, err := r.m.store.Renew(r.ctx, r.rec.ID, r.owner, now.Add(r.m.lease))
	switch {
	case err != nil:
		return r.abortWith(fmt.Errorf("workflow: renewing the lease of run %s: %w", r.rec.ID, err))
	case !ok:
		r.lost.Store(true)
		return ErrSuspended
	}
	return nil
}

// Sleep suspends the run for d: the advance ends, and the run goes on
// in an advance queued for when d has passed, whatever happens to the
// workers in between.
func (r *Run) Sleep(d time.Duration) error {
	return r.sleep(func(now time.Time) time.Time { return now.Add(d) })
}

// SleepUntil suspends the run until t.
func (r *Run) SleepUntil(t time.Time) error {
	return r.sleep(func(time.Time) time.Time { return t })
}

func (r *Run) sleep(wakeAt func(now time.Time) time.Time) error {
	if err := r.checkWaited("a sleep"); err != nil {
		return err
	}
	seq, rec, recorded, err := r.next(KindSleep, "")
	if err != nil {
		return err
	}
	now := r.now()
	if !recorded {
		rec = StepRecord{Seq: seq, Kind: KindSleep, Status: StepSleeping, WakeAt: wakeAt(now), StartedAt: now}
		if err := r.save(rec); err != nil {
			return err
		}
	}
	if rec.Status == StepCompleted {
		return nil
	}
	if rec.WakeAt.After(now) {
		return r.suspend(StatusSleeping, rec.WakeAt)
	}
	rec.Status, rec.FinishedAt = StepCompleted, now
	return r.save(rec)
}

// Now returns the current time, recorded the first time Handle gets
// there, so a replay gets the same time. Use it instead of time.Now in
// Handle.
func (r *Run) Now() time.Time {
	seq, rec, recorded, err := r.next(KindNow, "")
	if err != nil {
		return r.now()
	}
	if recorded {
		var ms int64
		if json.Unmarshal(rec.Result, &ms) == nil {
			return time.UnixMilli(ms)
		}
	}
	now := r.now()
	b, _ := json.Marshal(now.UnixMilli())
	_ = r.save(StepRecord{Seq: seq, Kind: KindNow, Status: StepCompleted, Result: b, StartedAt: now, FinishedAt: now})
	return time.UnixMilli(now.UnixMilli())
}

// Step runs fn once in the run's life and returns its result, encoded as
// JSON and decoded on every advance. A failed try is retried after the
// policy's backoff, without holding a worker; a step whose tries are
// spent returns a *StepError. name identifies the step in the run's
// history: it must be unique in the run.
func Step[T any](run *Run, name string, fn func(ctx context.Context) (T, error), opts ...StepOption) (T, error) {
	var zero T
	raw, err := run.step(name, func(ctx context.Context) (json.RawMessage, error) {
		v, err := fn(ctx)
		if err != nil {
			return nil, err
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, Fatal(fmt.Errorf("encoding the result: %w", err))
		}
		return b, nil
	}, opts)
	if err != nil {
		return zero, err
	}
	var out T
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &out); err != nil {
			return zero, fmt.Errorf("workflow: decoding the result of step %q: %w", name, err)
		}
	}
	return out, nil
}

// Do runs fn once in the run's life, as Step, for a step with no result.
func (r *Run) Do(name string, fn func(ctx context.Context) error, opts ...StepOption) error {
	_, err := r.step(name, func(ctx context.Context) (json.RawMessage, error) { return nil, fn(ctx) }, opts)
	return err
}

func (r *Run) step(name string, fn func(ctx context.Context) (json.RawMessage, error), opts []StepOption) (json.RawMessage, error) {
	rec, run, raw, err := r.prepare(name)
	if !run {
		return raw, err
	}
	return r.try(rec, fn, opts)
}

// prepare takes a step's position in the run's history. It returns
// the step's outcome when the history settles it (run false): its
// recorded result or failure, or a suspension until its next try.
// Otherwise the step must run a try, from rec.
func (r *Run) prepare(name string) (rec StepRecord, run bool, result json.RawMessage, err error) {
	if name == "" {
		return rec, false, nil, r.failWith(errors.New("workflow: a step needs a name"))
	}
	seq, rec, recorded, err := r.next(KindStep, name)
	if err != nil {
		return rec, false, nil, err
	}
	if !recorded {
		return StepRecord{Seq: seq, Name: name, Kind: KindStep}, true, nil, nil
	}
	switch rec.Status {
	case StepCompleted:
		return rec, false, rec.Result, nil
	case StepFailed:
		return rec, false, nil, &StepError{Name: name, Tries: rec.Tries, Err: &recordedError{rec.Error}}
	case StepRetrying:
		if rec.WakeAt.After(r.now()) {
			return rec, false, nil, r.suspend(StatusSleeping, rec.WakeAt)
		}
	}
	return rec, true, nil, nil
}

// try runs a try of the step rec and saves its outcome: a result, a
// failure for good, or a retry, which suspends the run.
func (r *Run) try(rec StepRecord, fn func(ctx context.Context) (json.RawMessage, error), opts []StepOption) (json.RawMessage, error) {
	name := rec.Name
	now := r.now()
	// After the first step of the advance, a spent budget hands the run
	// to the next advance.
	r.mu.Lock()
	spent := r.executed > 0 && now.Sub(r.started) >= r.m.budget
	r.mu.Unlock()
	if spent {
		return nil, r.suspend(StatusRunning, time.Time{})
	}
	if err := r.keepLease(); err != nil {
		return nil, err
	}
	pol := r.policy(opts)
	rec.Tries++
	rec.Status, rec.Error, rec.WakeAt = StepRunning, "", time.Time{}
	if rec.StartedAt.IsZero() {
		rec.StartedAt = now
	}
	if err := r.save(rec); err != nil {
		return nil, err
	}

	r.mu.Lock()
	r.executed++
	r.mu.Unlock()
	began := time.Now()
	result, err := r.exec(name, rec.Tries, pol, r.intercepted(fn))
	if r.lost.Load() {
		return nil, ErrSuspended
	}
	now = r.now()
	if err == nil {
		emit(r.ctx, r.m, StepTrySucceeded{RunID: r.rec.ID, Name: r.rec.Name, Step: name, Try: rec.Tries, Duration: time.Since(began)})
		rec.Status, rec.Result, rec.FinishedAt = StepCompleted, result, now
		if err := r.save(rec); err != nil {
			return nil, err
		}
		return result, nil
	}
	rec.Error = err.Error()
	var fatal *fatalError
	final := errors.As(err, &fatal) || (pol.tries > 0 && rec.Tries >= pol.tries)
	emit(r.ctx, r.m, StepTryFailed{RunID: r.rec.ID, Name: r.rec.Name, Step: name, Try: rec.Tries, Err: err, Final: final})
	if final {
		rec.Status, rec.FinishedAt = StepFailed, now
		if serr := r.save(rec); serr != nil {
			return nil, serr
		}
		return nil, &StepError{Name: name, Tries: rec.Tries, Err: err}
	}
	rec.Status, rec.WakeAt = StepRetrying, now.Add(pol.wait(rec.Tries))
	var retry *retryError
	if errors.As(err, &retry) {
		if !retry.at.IsZero() {
			rec.WakeAt = retry.at
		} else {
			rec.WakeAt = now.Add(retry.after)
		}
	}
	if err := r.save(rec); err != nil {
		return nil, err
	}
	if !rec.WakeAt.After(now) {
		return nil, r.suspend(StatusRunning, time.Time{})
	}
	return nil, r.suspend(StatusSleeping, rec.WakeAt)
}

// exec runs a try of a step: with its timeout, the step's information in
// ctx, a lease heartbeat, and a panic turned into an error.
func (r *Run) exec(name string, try int, pol policy, fn func(ctx context.Context) (json.RawMessage, error)) (result json.RawMessage, err error) {
	ctx, cancel := context.WithCancel(r.ctx)
	if pol.timeout > 0 {
		ctx, cancel = context.WithTimeout(r.ctx, pol.timeout)
	}
	defer cancel()
	ctx = context.WithValue(ctx, stepKey{}, StepInfo{Key: r.rec.ID + ":" + name, Name: name, Try: try, RunID: r.rec.ID})
	stop := r.heartbeat(cancel)
	defer stop()
	defer func() {
		if p := recover(); p != nil {
			result, err = nil, gerrors.NewPanicError(p)
		}
	}()
	return fn(ctx)
}

// heartbeat renews the lease while a step runs; when the lease is lost,
// it cancels the step.
func (r *Run) heartbeat(cancel context.CancelFunc) (stop func()) {
	done := make(chan struct{})
	every := r.m.lease / 3
	go func() {
		t := time.NewTicker(every)
		defer t.Stop()
		for {
			select {
			case <-done:
				return
			case <-t.C:
				ok, err := r.m.store.Renew(context.WithoutCancel(r.ctx), r.rec.ID, r.owner, r.now().Add(r.m.lease))
				if err == nil && !ok {
					r.lost.Store(true)
					cancel()
					return
				}
			}
		}
	}()
	return func() { close(done) }
}

type stepKey struct{}

// StepInfo describes the step a context belongs to.
type StepInfo struct {
	RunID string
	Name  string
	// Key is the run's ID and the step's name: the same for every try,
	// an idempotency key for the services the step calls.
	Key string
	// Try is the try's number, from 1.
	Try int
}

// CurrentStep returns the step of ctx, the context a step's function
// gets; false outside a step.
func CurrentStep(ctx context.Context) (StepInfo, bool) {
	s, ok := ctx.Value(stepKey{}).(StepInfo)
	return s, ok
}
