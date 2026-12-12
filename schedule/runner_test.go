package schedule

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/support"
)

func (h *harness) run(t *testing.T, whisper bool) string {
	t.Helper()
	out, err := withIO(h.ctx(), t, func(ctx context.Context, io *console.IO) error {
		return h.s.RunDue(ctx, io, RunDueOptions{Whisper: whisper})
	})
	if err != nil {
		t.Fatalf("RunDue: %v", err)
	}
	return out
}

func TestRunDue(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/ScheduleRunCommandTest.
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0))
	var ran []string
	h.s.Call(func(context.Context) error { ran = append(ran, "a"); return nil }).Name("first")
	h.s.Call(func(context.Context) error { ran = append(ran, "b"); return nil }).Hourly().Skip(func(context.Context) bool { return true })
	h.s.Call(func(context.Context) error { ran = append(ran, "c"); return nil }).Daily()
	h.s.Call(func(context.Context) error { return errors.New("broken") }).Name("failing")
	h.s.Call(func(context.Context) error { ran = append(ran, "never"); return nil }).Weekly()
	out := h.run(t, false)
	if strings.Join(ran, ",") != "a" {
		t.Errorf("ran %v", ran)
	}
	for _, want := range []string{"2026-01-01 10:00:00", "Running [first]", "Running [failing]", "DONE", "FAIL"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
	if h.skipped(ConditionNotMet) != 1 {
		t.Errorf("skipped events = %d", h.skipped(ConditionNotMet))
	}
	if n := h.seenOf(func(e any) bool { _, ok := e.(TaskStarting); return ok }); n != 2 {
		t.Errorf("starting = %d", n)
	}
	if n := h.seenOf(func(e any) bool { f, ok := e.(TaskFailed); return ok && f.Err.Error() == "broken" }); n != 1 {
		t.Errorf("failed = %d", n)
	}
	if len(h.errs) != 1 {
		t.Errorf("reported = %v", h.errs)
	}
	// Nothing due.
	h2 := newHarness(t, date(2026, 1, 1, 10, 1, 0))
	h2.s.Exec("x").Hourly()
	if out := h2.run(t, false); !strings.Contains(out, "No scheduled commands are ready to run.") {
		t.Errorf("nothing due output:\n%s", out)
	}
	if out := h2.run(t, true); strings.Contains(out, "No scheduled") {
		t.Error("--whisper")
	}
}

func TestRunDueExitCodes(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0), WithCommands(func(_ context.Context, args []string) (string, int, error) {
		if args[0] == "bad" {
			return "nope", 2, nil
		}
		return "fine", 0, nil
	}))
	h.s.Command("good")
	h.s.Command("bad")
	out := h.run(t, false)
	if !strings.Contains(out, "⇂ good") && !strings.Contains(out, "good") {
		t.Errorf("bullet list missing:\n%s", out)
	}
	if len(h.errs) != 1 || !strings.Contains(h.errs[0].Error(), "scheduled command [bad] failed with exit code [2]") {
		t.Errorf("errors = %v", h.errs)
	}
	var long []string
	h.s.WhenTaskRunsLongerThan(-1, func(e *Event, _ time.Duration) { long = append(long, e.Summary()) })
	h.run(t, true)
	if strings.Join(long, ",") != "good,bad" {
		t.Errorf("long running = %v", long)
	}
}

func TestRunDuePausedAndOneServer(t *testing.T) {
	// Source: ScheduleRunCommandTest pause cases and
	// CacheSchedulingMutexTest / onOneServer.
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0))
	ctx := h.ctx()
	var runs atomic.Int32
	h.s.Call(func(context.Context) error { runs.Add(1); return nil }).Name("normal")
	h.s.Call(func(context.Context) error { runs.Add(10); return nil }).Name("always").EvenWhenPaused()
	_ = h.s.Pause(ctx)
	h.run(t, true)
	if runs.Load() != 10 || h.skipped(SkipPaused) != 1 {
		t.Errorf("paused: runs %d skipped %d", runs.Load(), h.skipped(SkipPaused))
	}
	_ = h.s.Resume(ctx)

	one := newHarness(t, date(2026, 1, 1, 10, 0, 0))
	one.s.Call(func(context.Context) error { runs.Add(100); return nil }).Name("single").OnOneServer()
	runs.Store(0)
	one.run(t, true)
	// A second server sharing the cache in the same minute skips it.
	other := New(WithClock(one.clock), WithLocation(time.UTC), WithCache(one.s.caches), WithEventsResolver(one.s.dispatcher))
	other.Call(func(context.Context) error { runs.Add(100); return nil }).Name("single").OnOneServer()
	out, _ := withIO(one.ctx(), t, func(ctx context.Context, io *console.IO) error {
		return other.RunDue(ctx, io, RunDueOptions{Whisper: true})
	})
	if runs.Load() != 100 || !strings.Contains(out, "Skipping [single] because the command already ran on another server.") {
		t.Errorf("one server: runs %d\n%s", runs.Load(), out)
	}
	if one.skipped(RanOnAnotherServer) != 1 {
		t.Error("RanOnAnotherServer not dispatched")
	}
	if ok, _ := (&CacheSchedulingMutex{s: one.s}).Exists(ctx, one.s.Events()[0], one.clock.Now()); !ok {
		t.Error("scheduling mutex not held")
	}
}

func TestSubMinuteScheduling(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/SubMinuteSchedulingTest.
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0))
	support.FakeSleep(t).SyncClock(h.clock)
	var every, fifteen, daily atomic.Int32
	h.s.Call(func(context.Context) error { every.Add(1); return nil }).EverySecond()
	h.s.Call(func(context.Context) error { fifteen.Add(1); return nil }).EveryFifteenSeconds()
	h.s.Call(func(context.Context) error { daily.Add(1); return nil }).Daily().EveryThirtySeconds()
	h.run(t, true)
	if every.Load() != 60 || fifteen.Load() != 4 {
		t.Errorf("every second ran %d, every fifteen %d", every.Load(), fifteen.Load())
	}
	if daily.Load() != 0 {
		t.Error("a repeatable event not due ran")
	}
	if !h.clock.Now().Equal(date(2026, 1, 1, 10, 1, 0)) {
		t.Errorf("stopped at %v", h.clock.Now())
	}
}

func TestSubMinuteInterruptAndMaintenance(t *testing.T) {
	// Source: SubMinuteSchedulingTest interrupt and maintenance cases.
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0))
	fake := support.FakeSleep(t).SyncClock(h.clock)
	var runs, kept atomic.Int32
	h.s.Call(func(context.Context) error { runs.Add(1); return nil }).EverySecond()
	h.s.Call(func(context.Context) error { kept.Add(1); return nil }).EveryTenSeconds().EvenInMaintenanceMode()
	fake.WhenSleeping(func(time.Duration) {
		if h.clock.Now().Equal(date(2026, 1, 1, 10, 0, 20)) {
			h.down = true
		}
		if h.clock.Now().Equal(date(2026, 1, 1, 10, 0, 40)) {
			_ = h.s.Interrupt(context.Background())
		}
	})
	h.run(t, true)
	if runs.Load() != 20 {
		t.Errorf("every second ran %d; want 20 (until maintenance)", runs.Load())
	}
	if kept.Load() != 4 {
		t.Errorf("maintenance-mode event ran %d; want 4 (until the interrupt)", kept.Load())
	}
}

func TestSubMinutePausedAndFiltered(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0))
	fake := support.FakeSleep(t).SyncClock(h.clock)
	var runs atomic.Int32
	allow := atomic.Bool{}
	allow.Store(true)
	h.s.Call(func(context.Context) error { runs.Add(1); return nil }).EveryThirtySeconds().When(func(context.Context) bool { return allow.Load() })
	h.s.Call(func(context.Context) error { return nil }).EveryThirtySeconds()
	fake.WhenSleeping(func(time.Duration) {
		if h.clock.Now().Equal(date(2026, 1, 1, 10, 0, 10)) {
			allow.Store(false)
			_ = h.s.Pause(context.Background())
		}
	})
	h.run(t, true)
	if runs.Load() != 1 || h.skipped(SkipPaused) != 2 {
		t.Errorf("runs %d paused skips %d", runs.Load(), h.skipped(SkipPaused))
	}
}

func TestBackgroundEvents(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 10, 0, 0), WithCommands(func(context.Context, []string) (string, int, error) {
		return "", 3, nil
	}))
	var after atomic.Int32
	h.s.Command("slow").RunInBackground().WithoutOverlapping().Then(func(context.Context, *Execution) error {
		after.Add(1)
		return errors.New("after failed")
	})
	out := h.run(t, true)
	if !strings.Contains(out, "Running [slow] in background") || after.Load() != 1 {
		t.Errorf("background:\n%s", out)
	}
	if n := h.seenOf(func(e any) bool { _, ok := e.(BackgroundTaskFinished); return ok }); n != 1 {
		t.Errorf("BackgroundTaskFinished = %d", n)
	}
	if ok, _ := h.s.EventMutex().Exists(h.ctx(), h.s.Events()[0]); ok {
		t.Error("background lock not released")
	}
	if len(h.errs) != 1 { // the after hook's error; a non-zero exit in the background is not a failure
		t.Errorf("errors = %v", h.errs)
	}
	// RunNow ignores the background setting.
	x, _ := h.s.Events()[0].RunNow(h.ctx())
	if x.ExitCode != 3 {
		t.Errorf("RunNow exit = %d", x.ExitCode)
	}
}

func TestWork(t *testing.T) {
	// Source: tests/Console/Scheduling/ScheduleWorkCommandTest: a run
	// starts at second 0 of each minute.
	h := newHarness(t, date(2026, 1, 1, 10, 0, 30))
	fake := support.FakeSleep(t).SyncClock(h.clock)
	ctx, cancel := context.WithCancel(h.ctx())
	fake.WhenSleeping(func(time.Duration) {
		if !h.clock.Now().Before(date(2026, 1, 1, 10, 3, 30)) {
			cancel()
		}
	})
	var mu sync.Mutex
	var starts []string
	h.s.Work(ctx, func(_ context.Context, minute time.Time) {
		mu.Lock()
		starts = append(starts, minute.Format("15:04:05"))
		mu.Unlock()
	})
	// Each minute's run starts in its own goroutine: the order in which
	// they record themselves is not fixed, the minutes are.
	mu.Lock()
	defer mu.Unlock()
	slices.Sort(starts)
	if strings.Join(starts, ",") != "10:01:00,10:02:00,10:03:00" {
		t.Errorf("runs started at %v", starts)
	}
}
