package foundation

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/schedule"
	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func scheduleApp(t *testing.T, clock *chrono.Fake, define func(s *schedule.Schedule)) *App {
	t.Helper()
	return consoleApp(t, func(b *Builder) {
		b.WithClock(clock)
		if define != nil {
			b.WithSchedule(define)
		}
	})
}

func TestScheduleRunCommand(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/ScheduleRunCommandTest.
	clock := chrono.NewFake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	var runs atomic.Int32
	dir := t.TempDir()
	out := filepath.Join(dir, "env.log")
	app := scheduleApp(t, clock, func(s *schedule.Schedule) {
		s.Call(func(context.Context) error { runs.Add(1); return nil }).Name("count")
		s.Command("env").SendOutputTo(out)
		s.Call(func(context.Context) error { runs.Add(100); return nil }).Hourly().Weekdays().Saturdays()
	})
	got, code := call(t, app, "schedule:run")
	if code != 0 || runs.Load() != 1 {
		t.Fatalf("exit %d runs %d:\n%s", code, runs.Load(), got)
	}
	wantContains(t, got, "Running [count]", "Running [env]")
	b, err := os.ReadFile(out)
	if err != nil || !strings.Contains(string(b), "environment") {
		t.Errorf("command output = %q %v", b, err)
	}
	clock.Travel(time.Minute)
	app2 := scheduleApp(t, clock, func(s *schedule.Schedule) { s.Exec("x").Hourly() })
	got, _ = call(t, app2, "schedule:run")
	wantContains(t, got, "No scheduled commands are ready to run.")
	if got, _ := call(t, app2, "schedule:run --whisper"); strings.Contains(got, "No scheduled") {
		t.Error("--whisper")
	}
}

func TestScheduleListCommand(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/ScheduleListCommandTest.
	clock := chrono.NewFake(time.Date(2023, 4, 1, 0, 0, 0, 0, time.UTC))
	app := scheduleApp(t, clock, func(s *schedule.Schedule) {
		s.Command("inspire").EveryMinute()
		s.Exec("php foo").EveryTwoMinutes().Describe("Foo")
		s.Call(func(context.Context) error { return nil }).Weekly().Environments("staging")
		s.Call(func(context.Context) error { return nil }).Name("sub").EveryThirtySeconds()
		s.Exec("late").Cron("0 9,17 * * *")
	})
	out, code := call(t, app, "schedule:list")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	// Expressions are aligned field by field.
	wantContains(t, out, "  *   *    * * *     inspire ", "Next Due: 1 minute from now", "  */2 *    * * *     php foo ",
		"  0   0    * * 0     Callback ", "  *   *    * * * 30s sub ", "  0   9,17 * * *     late ")
	out, _ = call(t, app, "schedule:list -v")
	wantContains(t, out, "2023-04-01 00:01:00 +00:00", "⇁ Foo")
	out, _ = call(t, app, "schedule:list --next")
	if i, j := strings.Index(out, "late"), strings.Index(out, "inspire"); i < j {
		t.Errorf("--next order:\n%s", out)
	}
	out, _ = call(t, app, "schedule:list --environment=production")
	if strings.Contains(out, "0 0 * * 0") {
		t.Errorf("--environment:\n%s", out)
	}
	out, _ = call(t, app, "schedule:list --json --timezone=Asia/Tokyo")
	var rows []map[string]any
	if err := json.Unmarshal([]byte(out), &rows); err != nil {
		t.Fatalf("json: %v\n%s", err, out)
	}
	if len(rows) != 5 || rows[0]["expression"] != "* * * * *" || rows[0]["command"] != "inspire" ||
		rows[0]["timezone"] != "Asia/Tokyo" || rows[0]["next_due_date"] != "2023-04-01 09:01:00 +09:00" ||
		rows[0]["has_mutex"] != false || rows[0]["repeat_seconds"] != nil || rows[1]["description"] != "Foo" ||
		rows[3]["repeat_seconds"] != float64(30) {
		t.Errorf("json rows = %v", rows)
	}
	if _, code := call(t, app, "schedule:list --timezone=Nowhere/City"); code == 0 {
		t.Error("unknown timezone")
	}
	empty := scheduleApp(t, clock, nil)
	out, _ = call(t, empty, "schedule:list")
	wantContains(t, out, "No scheduled tasks have been defined.")
	if out, _ := call(t, empty, "schedule:list --json"); strings.TrimSpace(out) != "[]" {
		t.Errorf("empty json = %q", out)
	}
}

func TestScheduleTestCommand(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/ScheduleTestCommandTest.
	clock := chrono.NewFake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	var ran []string
	app := scheduleApp(t, clock, func(s *schedule.Schedule) {
		s.Call(func(context.Context) error { ran = append(ran, "a"); return nil }).Name("alpha").Weekly()
		s.Command("env").RunInBackground()
		s.Call(func(context.Context) error { ran = append(ran, "b"); return nil }).Name("beta")
		s.Call(func(context.Context) error { ran = append(ran, "dup"); return nil }).Name("beta")
	})
	out, _ := call(t, app, "schedule:test --name=alpha")
	wantContains(t, out, "Running [alpha]", "DONE")
	out, _ = call(t, app, "schedule:test --name=env")
	wantContains(t, out, "Running [env] normally in background")
	out, _ = call(t, app, "schedule:test --name=missing")
	wantContains(t, out, "No matching scheduled command found.")
	out, _ = call(t, app, "schedule:test --name=beta")
	wantContains(t, out, "No matching scheduled command found.")
	app.Console().SetPrompter(console.NewFakePrompter().ExpectChoice("Which command would you like to run?", "beta [3]"))
	if _, code := call(t, app, "schedule:test"); code != 0 {
		t.Error("choice failed")
	}
	if strings.Join(ran, ",") != "a,dup" {
		t.Errorf("ran %v", ran)
	}
	out, _ = call(t, scheduleApp(t, clock, nil), "schedule:test")
	wantContains(t, out, "No scheduled commands have been defined.")
}

func TestScheduleSignalCommands(t *testing.T) {
	// Source: SchedulePauseCommandTest, ScheduleResumeCommandTest and
	// ScheduleInterruptCommandTest.
	clock := chrono.NewFake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	app := scheduleApp(t, clock, nil)
	ctx := context.Background()
	s := app.Schedule()
	out, _ := call(t, app, "schedule:pause")
	wantContains(t, out, "Scheduled task processing has been paused.")
	if !s.IsPaused(ctx) {
		t.Error("not paused")
	}
	out, _ = call(t, app, "schedule:continue")
	wantContains(t, out, "Scheduled task processing has resumed.")
	if s.IsPaused(ctx) {
		t.Error("still paused")
	}
	out, _ = call(t, app, "schedule:interrupt")
	wantContains(t, out, "Broadcasting schedule interrupt signal.")
	if !s.HasBeenInterruptedSince(ctx, clock.Now()) {
		t.Error("not interrupted")
	}
	s.WithoutInterruptionPolling()
	for cmd, msg := range map[string]string{
		"schedule:pause":     "Schedule pausing is currently disabled.",
		"schedule:resume":    "Schedule pausing is currently disabled.",
		"schedule:interrupt": "Schedule interrupting is currently disabled.",
	} {
		out, code := call(t, app, cmd)
		if code != 1 || !strings.Contains(out, msg) {
			t.Errorf("%s: %d %s", cmd, code, out)
		}
	}
}

func TestScheduleClearCacheAndFinish(t *testing.T) {
	// Source: ScheduleClearCacheCommand and ScheduleFinishCommand.
	clock := chrono.NewFake(time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC))
	var finished atomic.Int32
	app := scheduleApp(t, clock, func(s *schedule.Schedule) {
		s.Exec("backup").WithoutOverlapping().Then(func(context.Context, *schedule.Execution) error {
			finished.Add(1)
			return nil
		})
	})
	ctx := context.Background()
	out, _ := call(t, app, "schedule:clear-cache")
	wantContains(t, out, "No mutex files were found.")
	e := app.Schedule().Events()[0]
	if ok, err := app.Schedule().EventMutex().Create(ctx, e); !ok || err != nil {
		t.Fatalf("Create = %v %v", ok, err)
	}
	out, _ = call(t, app, "schedule:list")
	wantContains(t, out, "Has Mutex › ")
	out, _ = call(t, app, "schedule:clear-cache")
	wantContains(t, out, "Deleting mutex for [backup]")
	if ok, _ := app.Schedule().EventMutex().Exists(ctx, e); ok {
		t.Error("mutex not cleared")
	}
	if _, code, _ := app.Console().Call(ctx, "schedule:finish", e.MutexName(), "1"); code != 0 || finished.Load() != 1 {
		t.Errorf("finish: %d %d", code, finished.Load())
	}
	if _, code := call(t, app, "schedule:finish x nope"); code == 0 {
		t.Error("invalid code accepted")
	}
	if c, err := app.Console().Find("schedule:finish"); err != nil || !c.(console.Hider).Hidden() {
		t.Error("schedule:finish is not hidden")
	}
}

func TestScheduleWorkCommand(t *testing.T) {
	// Source: tests/Console/Scheduling/ScheduleWorkCommandTest.
	clock := chrono.NewFake(time.Date(2026, 1, 1, 10, 0, 59, 0, time.UTC))
	fake := support.FakeSleep(t)
	var runs atomic.Int32
	app := scheduleApp(t, clock, func(s *schedule.Schedule) {
		s.Call(func(context.Context) error { runs.Add(1); return nil }).Name("tick")
	})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	fake.WhenSleeping(func(d time.Duration) {
		if clock.Travel(d).After(time.Date(2026, 1, 1, 10, 2, 30, 0, time.UTC)) {
			cancel()
		}
	})
	file := filepath.Join(t.TempDir(), "run.log")
	_, code, _ := app.Console().Call(ctx, "schedule:work", "--run-output-file="+file, "-v")
	if code != 0 || runs.Load() != 2 {
		t.Fatalf("exit %d runs %d", code, runs.Load())
	}
	b, _ := os.ReadFile(file)
	if strings.Count(string(b), "Running [tick]") != 2 {
		t.Errorf("run output = %q", b)
	}
}
