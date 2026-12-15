// Package workflowtest tests durable workflows without a queue or a
// database. Start runs a workflow on a memory store and a fake clock:
// every advance replays Handle from the top, as on the queue workers, so
// a Handle that is not deterministic fails in tests too. Travel moves
// the clock and runs what became due; Resume, Cancel and Retry act on
// the run; MockStep answers a step instead of its function.
//
//	func TestOnboard(t *testing.T) {
//		r := workflowtest.Start(t, workflows.Onboard{UserID: 42},
//			workflowtest.MockStep("welcome mail", nil))
//		r.AssertStepRan("load user").AssertSleeping()
//		r.Travel(3 * 24 * time.Hour)
//		r.AssertWaiting("manager approval")
//		r.Resume("manager approval", workflows.Approval{By: "ana"})
//		r.AssertCompleted().AssertOutput(map[string]any{"approved_by": "ana"})
//	}
//
// Fake records the starts of code under test instead of running them.
package workflowtest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/workflow"
)

type options struct {
	mocks map[string]any
	at    time.Time
	start []workflow.StartOption
	ctx   context.Context
	extra []workflow.Option
}

// Option configures Start.
type Option func(*options)

// MockStep answers every try of the step name with result, without
// running its function; a result that is an error fails the try (wrap it
// in workflow.Fatal to fail the step at once). nil succeeds with no
// result.
func MockStep(name string, result any) Option {
	return func(o *options) { o.mocks[name] = result }
}

// At starts the run, and the fake clock, at t (2026-01-01 UTC by
// default).
func At(t time.Time) Option { return func(o *options) { o.at = t } }

// StartOptions passes options to workflow.Start, such as
// workflow.Attribute.
func StartOptions(opts ...workflow.StartOption) Option {
	return func(o *options) { o.start = append(o.start, opts...) }
}

// Context sets the context the run's advances get (and so its steps):
// one with the values the workflow's steps need.
func Context(ctx context.Context) Option { return func(o *options) { o.ctx = ctx } }

// ManagerOptions adds options to the run's manager, such as
// workflow.WithEvents.
func ManagerOptions(opts ...workflow.Option) Option {
	return func(o *options) { o.extra = append(o.extra, opts...) }
}

type queued struct {
	at, wake time.Time
}

// Run is a run under test.
type Run struct {
	t     testing.TB
	m     *workflow.Manager
	clock *chrono.Fake
	ctx   context.Context
	id    string

	mu    sync.Mutex
	queue []queued
}

// Start starts a run of wf, registered with workflow.Register, and runs
// its advances until it finishes, sleeps or waits.
func Start[W workflow.Workflow](t testing.TB, wf W, opts ...Option) *Run {
	t.Helper()
	o := options{mocks: map[string]any{}, at: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), ctx: context.Background()}
	for _, f := range opts {
		f(&o)
	}
	r := &Run{t: t, clock: chrono.NewFake(o.at)}
	mopts := append([]workflow.Option{
		workflow.WithClock(r.clock),
		workflow.WithDispatcher(r.enqueue),
		workflow.ReportErrorsUsing(func(_ context.Context, err error) { t.Errorf("workflow: %v", err) }),
		workflow.InterceptSteps(func(_ context.Context, s workflow.StepInfo) (any, error, bool) {
			v, ok := o.mocks[s.Name]
			if !ok {
				return nil, nil, false
			}
			if err, isErr := v.(error); isErr {
				return nil, err, true
			}
			return v, nil, true
		}),
	}, o.extra...)
	r.m = workflow.New(workflow.NewMemory(), mopts...)
	r.ctx = chrono.WithClock(workflow.WithManager(o.ctx, r.m), r.clock)
	id, err := workflow.Start(r.ctx, wf, o.start...)
	if err != nil {
		t.Fatalf("workflowtest: starting %T: %v", wf, err)
	}
	r.id = id
	r.runDue()
	return r
}

func (r *Run) enqueue(_ context.Context, d workflow.Dispatch) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.queue = append(r.queue, queued{at: r.clock.Now().Add(d.Delay), wake: d.Wake})
	return nil
}

// runDue runs the advances that are due, as workers would.
func (r *Run) runDue() {
	r.t.Helper()
	for i := 0; ; i++ {
		if i > 10000 {
			r.t.Fatalf("workflowtest: run %s advances without end", r.id)
		}
		r.mu.Lock()
		slices.SortStableFunc(r.queue, func(a, b queued) int { return a.at.Compare(b.at) })
		if len(r.queue) == 0 || r.queue[0].at.After(r.clock.Now()) {
			r.mu.Unlock()
			return
		}
		next := r.queue[0]
		r.queue = r.queue[1:]
		r.mu.Unlock()
		job := &workflow.Advance{RunID: r.id}
		if !next.wake.IsZero() {
			job.Wake = next.wake.UnixMilli()
		}
		if err := job.Handle(r.ctx); err != nil {
			r.t.Fatalf("workflowtest: advancing run %s: %v", r.id, err)
		}
	}
}

// ID returns the run's ID.
func (r *Run) ID() string { return r.id }

// Context returns a context with the run's manager and clock, for
// workflow.Find and the other package functions.
func (r *Run) Context() context.Context { return r.ctx }

// Clock returns the fake clock.
func (r *Run) Clock() *chrono.Fake { return r.clock }

// Info returns the run and its history.
func (r *Run) Info() workflow.RunInfo {
	r.t.Helper()
	info, err := r.m.Find(r.ctx, r.id)
	if err != nil {
		r.t.Fatalf("workflowtest: %v", err)
	}
	return info
}

// Travel moves the clock by d, running each advance when it comes due.
func (r *Run) Travel(d time.Duration) *Run {
	r.t.Helper()
	return r.TravelTo(r.clock.Now().Add(d))
}

// TravelTo moves the clock to t, running each advance when it comes due.
func (r *Run) TravelTo(t time.Time) *Run {
	r.t.Helper()
	for {
		r.mu.Lock()
		next := time.Time{}
		for _, q := range r.queue {
			if !q.at.After(t) && (next.IsZero() || q.at.Before(next)) {
				next = q.at
			}
		}
		r.mu.Unlock()
		if next.IsZero() {
			break
		}
		if next.After(r.clock.Now()) {
			r.clock.Set(next)
		}
		r.runDue()
	}
	if t.After(r.clock.Now()) {
		r.clock.Set(t)
	}
	return r
}

// Resume resumes the wait name with payload, then runs what is due.
func (r *Run) Resume(name string, payload any) *Run {
	r.t.Helper()
	if err := r.m.Resume(r.ctx, r.id, name, payload); err != nil {
		r.t.Fatalf("workflowtest: resuming %q: %v", name, err)
	}
	r.runDue()
	return r
}

// ResumeToken resumes a wait with a token, then runs what is due.
func (r *Run) ResumeToken(token string, payload any) *Run {
	r.t.Helper()
	if err := r.m.ResumeToken(r.ctx, token, payload); err != nil {
		r.t.Fatalf("workflowtest: resuming with a token: %v", err)
	}
	r.runDue()
	return r
}

// Token returns the token the run made for the wait name.
func (r *Run) Token(name string) string {
	r.t.Helper()
	for _, s := range r.Info().Steps {
		var tok string
		if s.Kind == workflow.KindToken && s.Name == name && json.Unmarshal(s.Result, &tok) == nil {
			return tok
		}
	}
	r.t.Fatalf("workflowtest: run %s made no token for %q", r.id, name)
	return ""
}

// Cancel cancels the run.
func (r *Run) Cancel() *Run {
	r.t.Helper()
	if err := r.m.Cancel(r.ctx, r.id); err != nil {
		r.t.Fatalf("workflowtest: %v", err)
	}
	return r
}

// Retry retries the failed run, then runs what is due.
func (r *Run) Retry() *Run {
	r.t.Helper()
	if err := r.m.Retry(r.ctx, r.id); err != nil {
		r.t.Fatalf("workflowtest: %v", err)
	}
	r.runDue()
	return r
}

// Output decodes the run's output into v.
func (r *Run) Output(v any) {
	r.t.Helper()
	if err := r.Info().DecodeOutput(v); err != nil {
		r.t.Fatalf("workflowtest: %v", err)
	}
}

// AssertStatus checks the run's status.
func (r *Run) AssertStatus(status string) *Run {
	r.t.Helper()
	if info := r.Info(); info.Status != status {
		r.t.Errorf("workflowtest: run %s is %s, want %s%s", r.id, info.Status, status, describe(info))
	}
	return r
}

// AssertCompleted checks that Handle returned nil.
func (r *Run) AssertCompleted() *Run {
	r.t.Helper()
	return r.AssertStatus(workflow.StatusCompleted)
}

// AssertCancelled checks that the run was cancelled.
func (r *Run) AssertCancelled() *Run {
	r.t.Helper()
	return r.AssertStatus(workflow.StatusCancelled)
}

// AssertFailed checks that the run failed, with an error containing
// each of contains.
func (r *Run) AssertFailed(contains ...string) *Run {
	r.t.Helper()
	info := r.Info()
	if info.Status != workflow.StatusFailed {
		r.t.Errorf("workflowtest: run %s is %s, want failed%s", r.id, info.Status, describe(info))
		return r
	}
	for _, c := range contains {
		if !strings.Contains(info.Error, c) {
			r.t.Errorf("workflowtest: the error %q does not contain %q", info.Error, c)
		}
	}
	return r
}

// AssertSleeping checks that the run sleeps: in a Sleep, or between the
// tries of a step.
func (r *Run) AssertSleeping() *Run {
	r.t.Helper()
	return r.AssertStatus(workflow.StatusSleeping)
}

// AssertSleepingUntil checks that the run sleeps until t.
func (r *Run) AssertSleepingUntil(t time.Time) *Run {
	r.t.Helper()
	info := r.Info()
	if info.Status != workflow.StatusSleeping || !info.WakeAt.Equal(t) {
		r.t.Errorf("workflowtest: run %s is %s until %v, want sleeping until %v", r.id, info.Status, info.WakeAt, t)
	}
	return r
}

// AssertWaiting checks that the run waits on the wait name.
func (r *Run) AssertWaiting(name string) *Run {
	r.t.Helper()
	info := r.Info()
	waiting := ""
	for _, s := range info.Steps {
		if s.Kind == workflow.KindWait && s.Status == workflow.StepWaiting {
			waiting = s.Name
		}
	}
	if info.Status != workflow.StatusWaiting || waiting != name {
		r.t.Errorf("workflowtest: run %s is %s (waiting on %q), want waiting on %q%s", r.id, info.Status, waiting, name, describe(info))
	}
	return r
}

// AssertOutput checks the run's output against want, compared as JSON.
func (r *Run) AssertOutput(want any) *Run {
	r.t.Helper()
	info := r.Info()
	b, err := json.Marshal(want)
	if err != nil {
		r.t.Fatalf("workflowtest: encoding want: %v", err)
	}
	switch {
	case len(info.Output) == 0:
		r.t.Errorf("workflowtest: run %s (%s) has no output, want %s", r.id, info.Status, b)
	case !jsonEqual(info.Output, b):
		r.t.Errorf("workflowtest: run %s output %s, want %s", r.id, info.Output, b)
	}
	return r
}

func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return bytes.Equal(ja, jb)
}

func (r *Run) step(name string) (workflow.StepRecord, bool) {
	for _, s := range r.Info().Steps {
		if s.Kind == workflow.KindStep && s.Name == name {
			return s, true
		}
	}
	return workflow.StepRecord{}, false
}

// AssertStepRan checks that the step name completed.
func (r *Run) AssertStepRan(name string) *Run {
	r.t.Helper()
	s, ok := r.step(name)
	switch {
	case !ok:
		r.t.Errorf("workflowtest: step %q never ran%s", name, describe(r.Info()))
	case s.Status != workflow.StepCompleted:
		r.t.Errorf("workflowtest: step %q is %s after %d tries%s", name, s.Status, s.Tries, describe(r.Info()))
	}
	return r
}

// AssertStepNotRan checks that the run never got to the step name.
func (r *Run) AssertStepNotRan(name string) *Run {
	r.t.Helper()
	if s, ok := r.step(name); ok {
		r.t.Errorf("workflowtest: step %q ran: %s after %d tries", name, s.Status, s.Tries)
	}
	return r
}

// AssertStepTries checks how many tries the step name took.
func (r *Run) AssertStepTries(name string, tries int) *Run {
	r.t.Helper()
	if s, ok := r.step(name); !ok || s.Tries != tries {
		r.t.Errorf("workflowtest: step %q took %d tries, want %d", name, s.Tries, tries)
	}
	return r
}

// AssertAttribute checks an attribute of the run.
func (r *Run) AssertAttribute(key, value string) *Run {
	r.t.Helper()
	if got, ok := r.Info().Attributes[key]; !ok || got != value {
		r.t.Errorf("workflowtest: attribute %q is %q, want %q", key, got, value)
	}
	return r
}

// describe lists a run's history for failure messages.
func describe(info workflow.RunInfo) string {
	var b strings.Builder
	if info.Error != "" {
		fmt.Fprintf(&b, "\n  error: %s", info.Error)
	}
	for _, s := range info.Steps {
		fmt.Fprintf(&b, "\n  %d %s %q %s", s.Seq, s.Kind, s.Name, s.Status)
		if s.Error != "" {
			fmt.Fprintf(&b, ": %s", s.Error)
		}
	}
	return b.String()
}
