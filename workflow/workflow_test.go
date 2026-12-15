package workflow_test

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
	"github.com/samehelhawary/golara-framework/workflow"
)

// queued is an advance waiting in the fake queue.
type queued struct {
	id   string
	at   time.Time
	wake time.Time
}

// env is a manager on a memory store, a fake clock and a fake queue.
type env struct {
	t     *testing.T
	m     *workflow.Manager
	clock *chrono.Fake
	mu    sync.Mutex
	queue []queued
	ctx   context.Context
}

func newEnv(t *testing.T, opts ...workflow.Option) *env {
	t.Helper()
	return newEnvWith(t, workflow.NewMemory(), opts...)
}

func newEnvWith(t *testing.T, store workflow.Store, opts ...workflow.Option) *env {
	t.Helper()
	e := &env{t: t, clock: chrono.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))}
	opts = append([]workflow.Option{
		workflow.WithClock(e.clock),
		workflow.WithDispatcher(func(_ context.Context, d workflow.Dispatch) error {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.queue = append(e.queue, queued{d.RunID, e.clock.Now().Add(d.Delay), d.Wake})
			return nil
		}),
	}, opts...)
	e.m = workflow.New(store, opts...)
	e.ctx = workflow.WithManager(context.Background(), e.m)
	return e
}

// run advances every due run, as workers would, until none is due.
func (e *env) run() {
	e.t.Helper()
	for i := 0; ; i++ {
		if i > 1000 {
			e.t.Fatal("advances never stop")
		}
		e.mu.Lock()
		sort.SliceStable(e.queue, func(a, b int) bool { return e.queue[a].at.Before(e.queue[b].at) })
		if len(e.queue) == 0 || e.queue[0].at.After(e.clock.Now()) {
			e.mu.Unlock()
			return
		}
		next := e.queue[0]
		e.queue = e.queue[1:]
		e.mu.Unlock()
		job := &workflow.Advance{RunID: next.id}
		if !next.wake.IsZero() {
			job.Wake = next.wake.UnixMilli()
		}
		if err := job.Handle(e.ctx); err != nil {
			e.t.Fatalf("advance: %v", err)
		}
	}
}

func (e *env) travel(d time.Duration) {
	e.clock.Set(e.clock.Now().Add(d))
	e.run()
}

func (e *env) find(id string) workflow.RunInfo {
	e.t.Helper()
	info, err := workflow.Find(e.ctx, id)
	if err != nil {
		e.t.Fatal(err)
	}
	return info
}

// calls counts the real executions of steps, by name.
var (
	callsMu sync.Mutex
	calls   = map[string]int{}
)

func called(name string) {
	callsMu.Lock()
	calls[name]++
	callsMu.Unlock()
}

func count(name string) int {
	callsMu.Lock()
	defer callsMu.Unlock()
	return calls[name]
}

func reset() {
	callsMu.Lock()
	calls = map[string]int{}
	callsMu.Unlock()
}

// Onboard sleeps between two steps and returns an output.
type Onboard struct {
	UserID int `json:"user_id"`
}

func (w Onboard) Handle(run *workflow.Run) error {
	name, err := workflow.Step(run, "load user", func(context.Context) (string, error) {
		called("load user")
		return fmt.Sprintf("user-%d", w.UserID), nil
	})
	if err != nil {
		return err
	}
	if err := run.Sleep(72 * time.Hour); err != nil {
		return err
	}
	if err := run.Do("welcome", func(context.Context) error { called("welcome"); return nil }); err != nil {
		return err
	}
	return run.SetOutput(map[string]any{"welcomed": name})
}

func init() { workflow.Register[Onboard]("test.onboard") }

func TestRunSleepsAndResumes(t *testing.T) {
	reset()
	e := newEnv(t)
	id, err := workflow.Start(e.ctx, Onboard{UserID: 42})
	if err != nil {
		t.Fatal(err)
	}
	if got := e.find(id); got.Status != workflow.StatusPending || got.Name != "test.onboard" || string(got.Input) != `{"user_id":42}` {
		t.Fatalf("after start: %+v", got.RunRecord)
	}

	e.run()
	info := e.find(id)
	if info.Status != workflow.StatusSleeping || !info.WakeAt.Equal(e.clock.Now().Add(72*time.Hour)) {
		t.Fatalf("after the first advance: %s until %s", info.Status, info.WakeAt)
	}
	if count("load user") != 1 || count("welcome") != 0 {
		t.Fatalf("calls %v", calls)
	}

	e.travel(71 * time.Hour)
	if e.find(id).Status != workflow.StatusSleeping || count("welcome") != 0 {
		t.Fatal("woke up early")
	}
	e.travel(time.Hour)
	info = e.find(id)
	if info.Status != workflow.StatusCompleted || info.FinishedAt.IsZero() {
		t.Fatalf("after the sleep: %+v", info.RunRecord)
	}
	var out map[string]string
	if err := info.DecodeOutput(&out); err != nil || out["welcomed"] != "user-42" {
		t.Errorf("output %s, %v", info.Output, err)
	}
	// The replay returned the recorded result: the step ran once.
	if count("load user") != 1 || count("welcome") != 1 {
		t.Errorf("calls %v", calls)
	}
	kinds := []string{}
	for _, s := range info.Steps {
		kinds = append(kinds, s.Kind+":"+s.Name+":"+s.Status)
	}
	if got := strings.Join(kinds, ","); got != "step:load user:completed,sleep::completed,step:welcome:completed" {
		t.Errorf("history %s", got)
	}

	// A late duplicate advance does nothing.
	if err := e.m.Advance(e.ctx, id); err != nil || count("welcome") != 1 {
		t.Errorf("a duplicate advance: %v, %v", err, calls)
	}
}

// Flaky fails its step twice.
type Flaky struct{ Fatal bool }

func (w Flaky) Handle(run *workflow.Run) error {
	err := run.Do("charge", func(ctx context.Context) error {
		called("charge")
		s, _ := workflow.CurrentStep(ctx)
		if w.Fatal {
			return workflow.Fatal(errors.New("card declined"))
		}
		if s.Try < 3 {
			return fmt.Errorf("try %d failed", s.Try)
		}
		return nil
	})
	var se *workflow.StepError
	if errors.As(err, &se) {
		return run.Do("refund", func(context.Context) error { called("refund"); return nil })
	}
	return err
}

func init() { workflow.Register[Flaky]("test.flaky") }

func TestStepRetriesWithBackoff(t *testing.T) {
	reset()
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Flaky{})
	e.run()
	if info := e.find(id); info.Status != workflow.StatusSleeping || count("charge") != 1 {
		t.Fatalf("after try 1: %s, %v", info.Status, calls)
	}
	e.travel(10 * time.Second)
	if count("charge") != 2 {
		t.Fatalf("try 2 after 10s: %v", calls)
	}
	e.travel(59 * time.Second)
	if count("charge") != 2 {
		t.Fatal("try 3 before a minute")
	}
	e.travel(time.Second)
	info := e.find(id)
	if info.Status != workflow.StatusCompleted || count("charge") != 3 || count("refund") != 0 {
		t.Fatalf("after try 3: %s, %v", info.Status, calls)
	}
	if s := info.Steps[0]; s.Tries != 3 || s.Status != workflow.StepCompleted {
		t.Errorf("step %+v", s)
	}
}

func TestFatalStepErrorCanBeHandled(t *testing.T) {
	reset()
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Flaky{Fatal: true})
	e.run()
	info := e.find(id)
	if info.Status != workflow.StatusCompleted || count("charge") != 1 || count("refund") != 1 {
		t.Fatalf("%s, %v", info.Status, calls)
	}
	if s := info.Steps[0]; s.Status != workflow.StepFailed || s.Error != "card declined" {
		t.Errorf("step %+v", s)
	}
}

// Failing returns its step's error, which fails the run.
type Failing struct{}

func (Failing) Handle(run *workflow.Run) error {
	return run.Do("boom", func(context.Context) error { panic("kaboom") }, workflow.Tries(1))
}

func init() { workflow.Register[Failing]("test.failing") }

func TestFailedRun(t *testing.T) {
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Failing{})
	e.run()
	info := e.find(id)
	if info.Status != workflow.StatusFailed || !strings.Contains(info.Error, "kaboom") || !strings.Contains(info.Error, `step "boom" failed after 1 try`) {
		t.Errorf("%s: %s", info.Status, info.Error)
	}
}

// Changing changes its steps between advances.
type Changing struct{}

var changed bool

func (Changing) Handle(run *workflow.Run) error {
	name := "a"
	if changed {
		name = "b"
	}
	if err := run.Do(name, func(context.Context) error { return nil }); err != nil {
		return err
	}
	return run.Sleep(time.Hour)
}

func init() { workflow.Register[Changing]("test.changing") }

func TestNondeterminismFailsTheRun(t *testing.T) {
	e := newEnv(t)
	changed = false
	t.Cleanup(func() { changed = false })
	id, _ := workflow.Start(e.ctx, Changing{})
	e.run()
	changed = true
	e.travel(time.Hour)
	info := e.find(id)
	if info.Status != workflow.StatusFailed || !strings.Contains(info.Error, `at durable call 1 the run recorded step "a", but Handle asked for step "b"`) {
		t.Errorf("%s: %s", info.Status, info.Error)
	}
}

// Dup names two steps the same.
type Dup struct{}

func (Dup) Handle(run *workflow.Run) error {
	for range 2 {
		if err := run.Do("same", func(context.Context) error { return nil }); err != nil {
			return err
		}
	}
	return nil
}

func init() { workflow.Register[Dup]("test.dup") }

func TestDuplicateStepNames(t *testing.T) {
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Dup{})
	e.run()
	if info := e.find(id); info.Status != workflow.StatusFailed || !strings.Contains(info.Error, "same name") {
		t.Errorf("%s: %s", info.Status, info.Error)
	}
}

// Swallow ignores the suspension of its sleep.
type Swallow struct{}

func (Swallow) Handle(run *workflow.Run) error {
	_ = run.Sleep(time.Minute)
	return run.Do("after", func(context.Context) error { called("after"); return nil })
}

func init() { workflow.Register[Swallow]("test.swallow") }

func TestSwallowedSuspensionStillSuspends(t *testing.T) {
	reset()
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Swallow{})
	e.run()
	if info := e.find(id); info.Status != workflow.StatusSleeping || count("after") != 0 {
		t.Fatalf("%s, %v", info.Status, calls)
	}
	e.travel(time.Minute)
	if info := e.find(id); info.Status != workflow.StatusCompleted || count("after") != 1 {
		t.Fatalf("%s, %v", info.Status, calls)
	}
}

// Long has more steps than one advance's budget allows.
type Long struct{ Steps int }

func (w Long) Handle(run *workflow.Run) error {
	for i := range w.Steps {
		if err := run.Do(fmt.Sprintf("step %d", i), func(context.Context) error {
			called("long")
			return nil
		}); err != nil {
			return err
		}
	}
	at := run.Now()
	return run.SetOutput(at.UnixMilli())
}

func init() { workflow.Register[Long]("test.long") }

func TestBudgetHandsOverToTheNextAdvance(t *testing.T) {
	reset()
	// A zero budget: each advance runs one step, then hands over.
	e := newEnv(t, workflow.WithBudget(0))
	id, _ := workflow.Start(e.ctx, Long{Steps: 3})
	e.run()
	info := e.find(id)
	if info.Status != workflow.StatusCompleted || count("long") != 3 {
		t.Fatalf("%s, %v", info.Status, calls)
	}
	var ms int64
	if err := info.DecodeOutput(&ms); err != nil || ms != e.clock.Now().UnixMilli() {
		t.Errorf("Now: %d, %v", ms, err)
	}
}

func TestStartOnce(t *testing.T) {
	e := newEnv(t)
	a, err := workflow.StartOnce(e.ctx, "onboard:1", Onboard{UserID: 1})
	if err != nil || a.Outcome != workflow.StartedNew {
		t.Fatal(a, err)
	}
	b, _ := workflow.StartOnce(e.ctx, "onboard:1", Onboard{UserID: 1})
	if b.Outcome != workflow.StartedExisting || b.ID != a.ID {
		t.Errorf("second start: %+v", b)
	}
	e.run()
	e.travel(72 * time.Hour)
	// The key is released when the run finishes.
	c, _ := workflow.StartOnce(e.ctx, "onboard:1", Onboard{UserID: 1})
	if c.Outcome != workflow.StartedNew || c.ID == a.ID {
		t.Errorf("after the run finished: %+v", c)
	}
}

func TestLeaseKeepsAdvancesApart(t *testing.T) {
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Onboard{UserID: 7})
	now := e.clock.Now()
	ok, err := e.m.Store().Claim(e.ctx, id, "other worker", now, now.Add(time.Hour))
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	e.run()
	if info := e.find(id); info.Status != workflow.StatusRunning || len(info.Steps) != 0 {
		t.Fatalf("an advance ran a run another holds: %+v", info.RunRecord)
	}
	// The other worker died: after its lease, a new advance takes over.
	e.clock.Set(now.Add(time.Hour + time.Second))
	if err := e.m.Advance(e.ctx, id); err != nil {
		t.Fatal(err)
	}
	if info := e.find(id); info.Status != workflow.StatusSleeping {
		t.Fatalf("after the lease: %s", info.Status)
	}
}

type Unregistered struct{}

func (Unregistered) Handle(*workflow.Run) error { return nil }

func TestStartNeedsRegistration(t *testing.T) {
	e := newEnv(t)
	if _, err := workflow.Start(e.ctx, Unregistered{}); !errors.Is(err, workflow.ErrNotRegistered) {
		t.Errorf("err = %v", err)
	}
	if _, err := workflow.Find(e.ctx, "nope"); !errors.Is(err, workflow.ErrNotFound) {
		t.Errorf("Find: %v", err)
	}
}

// Tried records the try its step ran with.
type Tried struct{}

var lastTry int

func (Tried) Handle(run *workflow.Run) error {
	return run.Do("send", func(ctx context.Context) error {
		s, _ := workflow.CurrentStep(ctx)
		lastTry = s.Try
		if s.Key != run.ID()+":send" {
			return fmt.Errorf("key %q", s.Key)
		}
		return nil
	})
}

func init() { workflow.Register[Tried]("test.tried") }

func TestAStepCutShortRunsAgain(t *testing.T) {
	e := newEnv(t)
	id, _ := workflow.Start(e.ctx, Tried{})
	now := e.clock.Now()
	// A worker took the run, started the step, and died.
	store := e.m.Store()
	if ok, _ := store.Claim(e.ctx, id, "dead", now, now.Add(time.Minute)); !ok {
		t.Fatal("claim")
	}
	if err := store.SaveStep(e.ctx, id, workflow.StepRecord{Seq: 1, Name: "send", Kind: workflow.KindStep, Status: workflow.StepRunning, Tries: 1, StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	e.clock.Set(now.Add(2 * time.Minute))
	if err := e.m.Advance(e.ctx, id); err != nil {
		t.Fatal(err)
	}
	info := e.find(id)
	if info.Status != workflow.StatusCompleted || lastTry != 2 || info.Steps[0].Tries != 2 {
		t.Errorf("%s: try %d, %+v", info.Status, lastTry, info.Steps)
	}
}
