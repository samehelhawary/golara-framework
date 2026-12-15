package workflow_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/workflow"
)

// eachStore runs fn with an environment on the memory store and on the
// SQLite one.
func eachStore(t *testing.T, fn func(t *testing.T, e *env), opts ...workflow.Option) {
	t.Run("memory", func(t *testing.T) { fn(t, newEnv(t, opts...)) })
	t.Run("database", func(t *testing.T) {
		store, _ := sqliteStore(t)
		fn(t, newEnvWith(t, store, opts...))
	})
}

// Fragile fails its "charge" step until chargeWorks, then completes.
type Fragile struct{}

var (
	chargeWorks atomic.Bool
	failedCalls atomic.Int32
	failedCause atomic.Value
)

func (Fragile) Handle(run *workflow.Run) error {
	if err := run.Do("reserve", func(context.Context) error { called("reserve"); return nil }); err != nil {
		return err
	}
	if err := run.SetAttribute("stage", "charging"); err != nil {
		return err
	}
	return run.Do("charge", func(context.Context) error {
		called("charge")
		if !chargeWorks.Load() {
			return errors.New("card declined")
		}
		return nil
	}, workflow.Tries(2), workflow.Backoff(time.Minute))
}

func (Fragile) Failed(_ context.Context, info workflow.RunInfo, err error) error {
	failedCalls.Add(1)
	failedCause.Store(err.Error() + " | " + info.Status)
	return nil
}

// SelfCancel cancels itself in its first step.
type SelfCancel struct{}

func (SelfCancel) Handle(run *workflow.Run) error {
	if err := run.Do("first", func(ctx context.Context) error {
		called("first")
		return workflow.Cancel(ctx, run.ID())
	}); err != nil {
		return err
	}
	return run.Do("second", func(context.Context) error { called("second"); return nil })
}

func init() {
	workflow.Register[Fragile]("test.fragile")
	workflow.Register[SelfCancel]("test.selfcancel")
}

func TestRetryAFailedRun(t *testing.T) {
	eachStore(t, func(t *testing.T, e *env) {
		reset()
		chargeWorks.Store(false)
		failedCalls.Store(0)
		id, _ := workflow.Start(e.ctx, Fragile{})
		e.run()
		e.travel(time.Minute)
		info := e.find(id)
		if info.Status != workflow.StatusFailed || count("charge") != 2 || failedCalls.Load() != 1 {
			t.Fatalf("not failed: %+v, %v, Failed called %d", info.RunRecord, calls, failedCalls.Load())
		}
		if got := failedCause.Load(); got != `workflow: step "charge" failed after 2 tries: card declined | failed` {
			t.Errorf("Failed got %v", got)
		}
		if err := workflow.Retry(e.ctx, "nope"); !errors.Is(err, workflow.ErrNotFound) {
			t.Errorf("retry of no run: %v", err)
		}

		chargeWorks.Store(true)
		if err := workflow.Retry(e.ctx, id); err != nil {
			t.Fatal(err)
		}
		e.run()
		info = e.find(id)
		if info.Status != workflow.StatusCompleted || count("reserve") != 1 || count("charge") != 3 || info.Error != "" || !info.FinishedAt.After(time.Time{}) {
			t.Fatalf("after the retry: %+v, %v", info.RunRecord, calls)
		}
		if s := info.Steps[1]; s.Name != "charge" || s.Tries != 1 || s.Status != workflow.StepCompleted {
			t.Errorf("charge after the retry: %+v", s)
		}
		if err := workflow.Retry(e.ctx, id); !errors.Is(err, workflow.ErrNotFailed) {
			t.Errorf("retry of a completed run: %v", err)
		}
		if failedCalls.Load() != 1 {
			t.Error("Failed called again")
		}
	})
}

func TestRetryTakesTheKeyAgain(t *testing.T) {
	eachStore(t, func(t *testing.T, e *env) {
		chargeWorks.Store(false)
		a, _ := workflow.StartOnce(e.ctx, "order-1", Fragile{})
		e.run()
		e.travel(time.Minute)
		if e.find(a.ID).Status != workflow.StatusFailed {
			t.Fatal("not failed")
		}
		b, _ := workflow.StartOnce(e.ctx, "order-1", Fragile{})
		if b.Outcome != workflow.StartedNew {
			t.Fatal("the failed run kept its key")
		}
		if err := workflow.Retry(e.ctx, a.ID); !errors.Is(err, workflow.ErrKeyTaken) {
			t.Fatalf("retry while another run holds the key: %v", err)
		}
		if err := workflow.Cancel(e.ctx, b.ID); err != nil {
			t.Fatal(err)
		}
		if err := workflow.Retry(e.ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		if c, _ := workflow.StartOnce(e.ctx, "order-1", Fragile{}); c.Outcome != workflow.StartedExisting || c.ID != a.ID {
			t.Errorf("the retried run does not hold the key: %+v", c)
		}
	})
}

func TestCancel(t *testing.T) {
	eachStore(t, func(t *testing.T, e *env) {
		reset()
		res, _ := workflow.StartOnce(e.ctx, "approval-9", Approval{Doc: "c"})
		id := res.ID
		e.run()
		if err := workflow.Cancel(e.ctx, id); err != nil {
			t.Fatal(err)
		}
		if info := e.find(id); info.Status != workflow.StatusCancelled || info.FinishedAt.IsZero() {
			t.Fatalf("%+v", info.RunRecord)
		}
		if err := workflow.Cancel(e.ctx, id); !errors.Is(err, workflow.ErrRunFinished) {
			t.Errorf("a second cancel: %v", err)
		}
		if err := workflow.Cancel(e.ctx, "nope"); !errors.Is(err, workflow.ErrNotFound) {
			t.Errorf("cancel of no run: %v", err)
		}
		if err := workflow.Resume(e.ctx, id, "approval", Decision{}); !errors.Is(err, workflow.ErrRunFinished) {
			t.Errorf("resume of a cancelled run: %v", err)
		}
		e.travel(8 * 24 * time.Hour)
		if count("escalate") != 0 {
			t.Error("the cancelled run timed out and went on")
		}
		if r, _ := workflow.StartOnce(e.ctx, "approval-9", Approval{}); r.Outcome != workflow.StartedNew {
			t.Error("the key was not released")
		}

		// A run cancelled during a step stops before its next one.
		sid, _ := workflow.Start(e.ctx, SelfCancel{})
		e.run()
		if info := e.find(sid); info.Status != workflow.StatusCancelled || count("first") != 1 || count("second") != 0 {
			t.Fatalf("self cancel: %+v %v", info.RunRecord, calls)
		}
	})
}

func TestEvents(t *testing.T) {
	d := events.New()
	var mu sync.Mutex
	var got []string
	record := func(s string) {
		mu.Lock()
		got = append(got, s)
		mu.Unlock()
	}
	events.Listen(d, func(_ context.Context, e workflow.RunStarted) error { record("started"); return nil })
	events.Listen(d, func(_ context.Context, e workflow.StepTrySucceeded) error { record("ok " + e.Step); return nil })
	events.Listen(d, func(_ context.Context, e workflow.StepTryFailed) error {
		record("failed " + e.Step + map[bool]string{true: " final", false: ""}[e.Final])
		return nil
	})
	events.Listen(d, func(_ context.Context, e workflow.RunSuspended) error { record("suspended " + e.Status); return nil })
	events.Listen(d, func(_ context.Context, e workflow.RunCompleted) error { record("completed"); return nil })
	events.Listen(d, func(_ context.Context, e workflow.RunFailed) error { record("failed run"); return nil })
	events.Listen(d, func(_ context.Context, e workflow.RunCancelled) error { record("cancelled"); return nil })

	e := newEnv(t, workflow.WithEvents(d))
	id, _ := workflow.Start(e.ctx, Onboard{UserID: 1})
	e.run()
	e.travel(72 * time.Hour)
	chargeWorks.Store(false)
	_, _ = workflow.Start(e.ctx, Fragile{})
	e.run()
	e.travel(time.Minute)
	aid, _ := workflow.Start(e.ctx, Approval{})
	e.run()
	_ = workflow.Cancel(e.ctx, aid)
	want := []string{
		"started", "ok load user", "suspended sleeping", "ok welcome", "completed",
		"started", "ok reserve", "failed charge", "suspended sleeping", "failed charge final", "failed run",
		"started", "ok ask", "suspended waiting", "cancelled",
	}
	if len(got) != len(want) {
		t.Fatalf("events:\n%q\nwant\n%q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("events:\n%q\nwant\n%q", got, want)
		}
	}
	_ = id
}

func TestAttributesAndList(t *testing.T) {
	eachStore(t, func(t *testing.T, e *env) {
		chargeWorks.Store(true)
		a, _ := workflow.Start(e.ctx, Fragile{}, workflow.Attribute("order", "7"), workflow.Attribute("shop", "eu"))
		b, _ := workflow.Start(e.ctx, Fragile{}, workflow.Attribute("order", "8"), workflow.Attribute("shop", "eu"))
		c, _ := workflow.Start(e.ctx, Onboard{UserID: 2}, workflow.Attribute("shop", "eu"))
		e.run()
		info := e.find(a)
		if info.Attributes["order"] != "7" || info.Attributes["stage"] != "charging" {
			t.Errorf("attributes %v", info.Attributes)
		}
		ids := func(q workflow.Query) []string {
			runs, err := workflow.List(e.ctx, q)
			if err != nil {
				t.Fatal(err)
			}
			out := []string{}
			for _, r := range runs {
				out = append(out, r.ID)
			}
			return out
		}
		eq := func(got []string, want ...string) {
			t.Helper()
			if len(got) != len(want) {
				t.Errorf("got %v, want %v", got, want)
				return
			}
			for i := range want {
				if got[i] != want[i] {
					t.Errorf("got %v, want %v", got, want)
				}
			}
		}
		eq(ids(workflow.Query{}), c, b, a)
		eq(ids(workflow.Query{Limit: 2}), c, b)
		eq(ids(workflow.Query{Name: "test.fragile"}), b, a)
		eq(ids(workflow.Query{Status: workflow.StatusSleeping}), c)
		eq(ids(workflow.Query{Attributes: map[string]string{"shop": "eu", "order": "8"}}), b)
		eq(ids(workflow.Query{Attributes: map[string]string{"stage": "charging"}}), b, a)
		eq(ids(workflow.Query{Attributes: map[string]string{"shop": "us"}}))
	})
}

func TestPurgeAndPrune(t *testing.T) {
	eachStore(t, func(t *testing.T, e *env) {
		chargeWorks.Store(true)
		p, _ := workflow.Start(e.ctx, Fragile{}, workflow.PurgeWhenCompleted(), workflow.Attribute("x", "1"))
		k, _ := workflow.Start(e.ctx, Fragile{})
		e.run()
		if _, err := workflow.Find(e.ctx, p); !errors.Is(err, workflow.ErrNotFound) {
			t.Errorf("the purged run: %v", err)
		}
		if runs, _ := workflow.List(e.ctx, workflow.Query{Attributes: map[string]string{"x": "1"}}); len(runs) != 0 {
			t.Error("the purged run's attributes are listed")
		}
		w, _ := workflow.Start(e.ctx, Approval{})
		e.run()
		e.clock.Set(e.clock.Now().Add(31 * 24 * time.Hour))
		n, err := e.m.Prune(e.ctx, e.clock.Now().Add(-30*24*time.Hour))
		if err != nil || n != 1 {
			t.Fatalf("pruned %d, %v", n, err)
		}
		if _, err := workflow.Find(e.ctx, k); !errors.Is(err, workflow.ErrNotFound) {
			t.Error("the old run was kept")
		}
		if _, err := workflow.Find(e.ctx, w); err != nil {
			t.Error("the unfinished run was pruned")
		}
	})
}

func TestResumeStalled(t *testing.T) {
	eachStore(t, func(t *testing.T, e *env) {
		reset()
		b, _ := workflow.Start(e.ctx, Onboard{UserID: 4})
		e.run()
		e.queue = nil // its timer was lost
		w, _ := workflow.Start(e.ctx, Later{})
		e.run()
		e.travel(time.Hour)
		if e.find(w).Status != workflow.StatusWaiting {
			t.Fatal("not waiting")
		}
		a, _ := workflow.Start(e.ctx, Onboard{UserID: 3})
		e.queue = nil // its first advance was lost

		e.clock.Set(e.clock.Now().Add(4 * time.Minute))
		if n, err := e.m.ResumeStalled(e.ctx, 5*time.Minute); err != nil || n != 0 {
			t.Fatalf("too early: %d, %v", n, err)
		}
		e.clock.Set(e.clock.Now().Add(2 * time.Minute))
		if n, err := e.m.ResumeStalled(e.ctx, 5*time.Minute); err != nil || n != 1 {
			t.Fatalf("the lost start: %d, %v", n, err)
		}
		e.run()
		if e.find(a).Status != workflow.StatusSleeping {
			t.Fatal("the lost start did not run")
		}
		e.queue = nil // and its timer
		e.clock.Set(e.clock.Now().Add(72*time.Hour + 6*time.Minute))
		n, err := e.m.ResumeStalled(e.ctx, 5*time.Minute)
		if err != nil || n != 2 {
			t.Fatalf("the lost timers: %d, %v", n, err)
		}
		e.run()
		if e.find(a).Status != workflow.StatusCompleted || e.find(b).Status != workflow.StatusCompleted {
			t.Fatal("the lost timers did not run")
		}
		if e.find(w).Status != workflow.StatusWaiting {
			t.Error("a wait with no timeout is not stalled")
		}
	})
}
