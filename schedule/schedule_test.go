package schedule

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/bus"
	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/process"
	"github.com/samehelhawary/golara-framework/queue"
)

var scheduledJobRuns atomic.Int32

type scheduledJob struct{ N int }

func (scheduledJob) Handle(context.Context) error { scheduledJobRuns.Add(1); return nil }

type namedJob struct{}

func (namedJob) Handle(context.Context) error { return nil }
func (namedJob) DisplayName() string          { return "Nightly report" }

func init() {
	queue.Register[scheduledJob]("ScheduleTests.Job")
	queue.Register[namedJob]("ScheduleTests.Named")
}

func TestJobEvents(t *testing.T) {
	// Source: ScheduleTest testJobIsNotInstantiatedIfSuppliedAsClassname
	// and the job() method: the event is named after the job.
	scheduledJobRuns.Store(0)
	m := queue.NewManager(queue.Config{Default: "sync", Connections: map[string]map[string]any{
		"sync": {"driver": "sync"},
	}})
	t.Cleanup(func() { _ = m.Close() })
	d := bus.New(m)
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0), WithBus(func(context.Context) *bus.Dispatcher { return d }))
	ctx := h.ctx()
	e := h.s.Job(scheduledJob{N: 1}, "", "sync")
	if e.Description() != "ScheduleTests.Job" || e.Kind() != KindJob || e.Summary() != "ScheduleTests.Job" {
		t.Errorf("job event = %q", e.Description())
	}
	if _, err := e.Run(ctx); err != nil || scheduledJobRuns.Load() != 1 {
		t.Errorf("Run = %v, runs %d", err, scheduledJobRuns.Load())
	}
	if _, err := h.s.Job(scheduledJob{}, "high").Run(ctx); err != nil {
		t.Error(err)
	}
	if h.s.Job(namedJob{}).Description() != "Nightly report" {
		t.Error("DisplayName")
	}
	// A job event may prevent overlapping without a Name: it has one.
	h.s.Job(namedJob{}).WithoutOverlapping()
	// Without a bus, dispatching fails.
	if _, err := New().Job(scheduledJob{}).Run(context.Background()); !errors.Is(err, bus.ErrNoDispatcher) {
		t.Errorf("no bus = %v", err)
	}
}

func TestEventsAndEnvironments(t *testing.T) {
	// Source: ScheduleTest testEventsForEnvironments (eventsForEnvironments).
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	a := h.s.Exec("a")
	b := h.s.Exec("b").Environments("staging")
	c := h.s.Exec("c").Environments("production", "local")
	if got := h.s.EventsForEnvironments("staging"); len(got) != 2 || got[0] != a || got[1] != b {
		t.Errorf("staging = %v", got)
	}
	if got := h.s.EventsForEnvironments("local", "testing"); len(got) != 2 || got[1] != c {
		t.Errorf("local = %v", got)
	}
	if len(h.s.Events()) != 3 || len(c.EnvironmentNames()) != 2 {
		t.Error("Events")
	}
	h.env = "staging"
	if got := h.s.DueEvents(h.ctx(), h.clock.Now()); len(got) != 2 {
		t.Errorf("due = %d", len(got))
	}
}

func TestGroups(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/ScheduleGroupTest.
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	tokyo, _ := time.LoadLocation("Asia/Tokyo")
	before := func(context.Context, *Execution) error { return nil }
	h.s.With().Daily().Timezone("Asia/Tokyo").Environments("production").EvenInMaintenanceMode().
		EvenWhenPaused().OnOneServer().WithoutOverlapping(time.Hour).RunInBackground().User("app").
		Name("grouped").WithAttributes(map[string]any{"team": "ops"}).AppendOutputTo("g.log").StoreOutput().
		When(func(context.Context) bool { return true }).Skip(func(context.Context) bool { return false }).
		Before(before).Then(before).EveryFifteenSeconds().
		Group(func(s *Schedule) {
			s.Exec("one")
			s.Command("two").Hourly()
			s.With().Weekly().Group(func(s *Schedule) {
				s.Exec("nested")
			})
			s.Exec("three")
		})
	h.s.Exec("outside")
	ev := h.s.Events()
	if len(ev) != 5 {
		t.Fatalf("events = %d", len(ev))
	}
	one, two, nested, three, outside := ev[0], ev[1], ev[2], ev[3], ev[4]
	if one.Expression() != "* 0 * * *" || one.RepeatSeconds() != 15 {
		t.Errorf("one = %q %d", one.Expression(), one.RepeatSeconds())
	}
	if two.Expression() != "0 0 * * *" {
		t.Errorf("two = %q", two.Expression())
	}
	if nested.Expression() != "0 0 * * 0" || nested.TimezoneLocation().String() != tokyo.String() || nested.Description() != "grouped" {
		t.Errorf("nested = %q", nested.Expression())
	}
	if three.Expression() != one.Expression() {
		t.Errorf("three = %q (the inner group must not leak)", three.Expression())
	}
	if outside.Expression() != "* * * * *" || outside.Description() != "" {
		t.Errorf("outside = %q", outside.Expression())
	}
	if !one.RunsInMaintenanceMode() || !one.RunsWhenPaused() || !one.IsOnOneServer() || !one.IsWithoutOverlapping() ||
		one.ExpiresAt() != time.Hour || !one.IsRunInBackground() || one.UserName() != "app" ||
		one.Attributes()["team"] != "ops" || len(one.EnvironmentNames()) != 1 {
		t.Error("group attributes not merged")
	}
	if p, app := one.Output(); p != "g.log" || !app {
		t.Error("group output")
	}
	if len(one.a.filters) != 1 || len(one.a.rejects) != 1 || len(one.a.befores) != 1 || len(one.a.afters) != 1 {
		t.Error("group hooks")
	}
	// Pending attributes apply to the next event only.
	h.s.With().Hourly().Exec("once")
	h.s.With().Hourly().Call(func(context.Context) error { return nil })
	h.s.With().Hourly().Command("cmd")
	h.s.With().Hourly().Job(namedJob{})
	after := h.s.Exec("after")
	for _, e := range h.s.Events()[5:9] {
		if e.Expression() != "0 * * * *" {
			t.Errorf("pending = %q", e.Expression())
		}
	}
	if after.Expression() != "* * * * *" {
		t.Error("pending attributes leaked")
	}
}

func TestAlwaysOnOneServer(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	h.s.AlwaysOnOneServer()
	if !h.s.Exec("x").OnOneServerEnabled() || h.s.Call(nil).OnOneServerEnabled() || !h.s.Call(nil).Name("n").OnOneServerEnabled() {
		t.Error("AlwaysOnOneServer")
	}
	h.s.AlwaysOnOneServer(false)
	if h.s.Exec("x").OnOneServerEnabled() {
		t.Error("AlwaysOnOneServer(false)")
	}
}

func TestPauseAndInterrupt(t *testing.T) {
	// Source: SchedulePauseCommandTest, ScheduleResumeCommandTest and
	// ScheduleInterruptCommandTest.
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	ctx := h.ctx()
	if h.s.IsPaused(ctx) {
		t.Fatal("paused at start")
	}
	if err := h.s.Pause(ctx); err != nil || !h.s.IsPaused(ctx) {
		t.Fatalf("Pause = %v", err)
	}
	if v, _, _ := h.store.Get(ctx, PausedKey); string(v) != "1" {
		t.Errorf("paused value = %q", v)
	}
	if err := h.s.Resume(ctx); err != nil || h.s.IsPaused(ctx) {
		t.Fatalf("Resume = %v", err)
	}
	if h.seenOf(func(e any) bool { _, ok := e.(Paused); return ok }) != 1 || h.seenOf(func(e any) bool { _, ok := e.(Resumed); return ok }) != 1 {
		t.Error("pause events")
	}
	// A flag stored by PHP reads as paused.
	_ = h.store.Put(ctx, PausedKey, []byte("b:1;"), 0)
	if !h.s.IsPaused(ctx) {
		t.Error("b:1; not paused")
	}
	_ = h.store.Put(ctx, PausedKey, []byte("b:0;"), 0)
	if h.s.IsPaused(ctx) {
		t.Error("b:0; paused")
	}
	start := h.clock.Now()
	if h.s.HasBeenInterruptedSince(ctx, start) {
		t.Error("interrupted at start")
	}
	h.clock.Travel(time.Second)
	if err := h.s.Interrupt(ctx); err != nil || !h.s.HasBeenInterruptedSince(ctx, start) {
		t.Fatalf("Interrupt = %v", err)
	}
	if h.s.HasBeenInterruptedSince(ctx, h.clock.Now().Add(time.Millisecond)) {
		t.Error("interrupt before the start counts")
	}
	_ = h.store.Put(ctx, InterruptKey, []byte("i:"+strconv.FormatInt(h.clock.Now().UnixMilli(), 10)+";"), 0)
	if !h.s.HasBeenInterruptedSince(ctx, start) {
		t.Error("PHP integer not read")
	}
	_ = h.s.Pause(ctx)
	h.s.WithoutInterruptionPolling()
	if h.s.Pausable() || h.s.Interruptible() || h.s.IsPaused(ctx) || h.s.HasBeenInterruptedSince(ctx, start) {
		t.Error("WithoutInterruptionPolling")
	}
}

type stubMutex struct{ created int }

func (m *stubMutex) Create(context.Context, *Event) (bool, error) { m.created++; return true, nil }
func (m *stubMutex) Exists(context.Context, *Event) (bool, error) { return false, nil }
func (m *stubMutex) Forget(context.Context, *Event) error         { return nil }

type stubSchedulingMutex struct{ created int }

func (m *stubSchedulingMutex) Create(context.Context, *Event, time.Time) (bool, error) {
	m.created++
	return true, nil
}
func (m *stubSchedulingMutex) Exists(context.Context, *Event, time.Time) (bool, error) {
	return false, nil
}

func TestOptions(t *testing.T) {
	ev, sched := &stubMutex{}, &stubSchedulingMutex{}
	var stores []string
	s := New(WithMutexes(ev, sched), WithProcesses(process.Default), WithCache(func(name string) (cache.LockStore, error) {
		stores = append(stores, name)
		return cache.NewMemory(), nil
	}))
	ctx := context.Background()
	e := s.Call(func(context.Context) error { return nil }).Name("n").WithoutOverlapping()
	if _, err := e.Run(ctx); err != nil || ev.created != 1 {
		t.Errorf("custom event mutex: %v %d", err, ev.created)
	}
	if ok, _ := s.ServerShouldRun(ctx, e, time.Now()); !ok || sched.created != 1 {
		t.Error("custom scheduling mutex")
	}
	s2 := New(WithCache(func(name string) (cache.LockStore, error) {
		stores = append(stores, name)
		return cache.NewMemory(), nil
	})).UseCache("redis")
	_, _ = s2.EventMutex().Exists(ctx, s2.Exec("x"))
	if len(stores) != 1 || stores[0] != "redis" {
		t.Errorf("UseCache stores = %v", stores)
	}
	if EscapeArgument("it's") == "" || EscapeArgument("") == "" {
		t.Error("EscapeArgument")
	}
}
