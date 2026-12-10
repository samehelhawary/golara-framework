package schedule

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/http/client"
	"github.com/samehelhawary/golara-framework/process"
)

func TestIsDue(t *testing.T) {
	// Source: EventTest / ConsoleScheduledEventTest testBasicCronCompilation
	// and testEventIsDueCheck.
	h := newHarness(t, date(2026, 1, 5, 10, 0, 0)) // a Monday
	ctx := h.ctx()
	now := h.clock.Now()
	if !h.s.Exec("x").IsDue(ctx, now) {
		t.Error("every minute")
	}
	if !h.s.Exec("x").Mondays().IsDue(ctx, now) || h.s.Exec("x").Tuesdays().IsDue(ctx, now) {
		t.Error("weekday")
	}
	if h.s.Exec("x").Environments("local").IsDue(ctx, now) || !h.s.Exec("x").Environments("local", "production").IsDue(ctx, now) {
		t.Error("environments")
	}
	h.down = true
	if h.s.Exec("x").IsDue(ctx, now) || !h.s.Exec("x").EvenInMaintenanceMode().IsDue(ctx, now) {
		t.Error("maintenance")
	}
	h.down = false
	if !h.s.Exec("x").When(func(context.Context) bool { return true }).FiltersPass(ctx) ||
		h.s.Exec("x").When(func(context.Context) bool { return false }).FiltersPass(ctx) ||
		h.s.Exec("x").Skip(func(context.Context) bool { return true }).FiltersPass(ctx) {
		t.Error("filters")
	}
}

func TestTimezones(t *testing.T) {
	// Source: ConsoleScheduledEventTest testTimeBetweenChecks and the
	// timezone cases of EventTest.
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip(err)
	}
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0)) // 09:00 in Tokyo
	ctx := h.ctx()
	now := h.clock.Now()
	e := h.s.Exec("x").DailyAt("9:00").Timezone("Asia/Tokyo")
	if !e.IsDue(ctx, now) || h.s.Exec("x").DailyAt("9:00").IsDue(ctx, now) {
		t.Error("due in the event's zone only")
	}
	if e.TimezoneLocation().String() != tokyo.String() {
		t.Error("TimezoneLocation")
	}
	next := e.NextRunDate(now, 0, false)
	if want := time.Date(2026, 1, 2, 9, 0, 0, 0, tokyo); !next.Equal(want) {
		t.Errorf("NextRunDate = %v; want %v", next, want)
	}
	if got := e.NextRunDate(now, 1, false); !got.Equal(next.AddDate(0, 0, 1)) {
		t.Errorf("NextRunDate nth = %v", got)
	}
	// The schedule's default zone applies to events defined after it.
	s := newHarness(t, now, WithTimezone(tokyo)).s
	if !s.Exec("x").DailyAt("9:00").IsDue(ctx, now) {
		t.Error("schedule timezone")
	}
}

func TestNextDueDateRepeatable(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 10, 0, 12))
	e := h.s.Exec("x").EveryFifteenSeconds()
	if got := e.NextDueDate(h.clock.Now()); !got.Equal(date(2026, 1, 1, 10, 0, 15)) {
		t.Errorf("NextDueDate = %v", got)
	}
	d := h.s.Exec("x").Hourly()
	if got := d.NextDueDate(h.clock.Now()); !got.Equal(date(2026, 1, 1, 11, 0, 0)) {
		t.Errorf("NextDueDate hourly = %v", got)
	}
}

func TestMutexNames(t *testing.T) {
	// Source: EventTest testMutexName / CallbackEventTest; the hashes are
	// sha1 of the expression and the normalized command line.
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	sep := string(filepath.Separator)
	if got, want := h.s.Command("inspire").MutexName(), "framework"+sep+"schedule-"+sha1Hex("* * * * *php artisan inspire"); got != want {
		t.Errorf("command mutex = %q; want %q", got, want)
	}
	if got, want := h.s.Exec("ls -la").Daily().MutexName(), "framework"+sep+"schedule-"+sha1Hex("0 0 * * *ls -la"); got != want {
		t.Errorf("exec mutex = %q; want %q", got, want)
	}
	if got := h.s.Call(nil).Name("report").MutexName(); got != "framework/schedule-"+sha1Hex("report") {
		t.Errorf("callback mutex = %q", got)
	}
	if got := h.s.Exec("x").CreateMutexNameUsing("custom").MutexName(); got != "custom" {
		t.Errorf("custom mutex = %q", got)
	}
	if got := h.s.Exec("x").CreateMutexNameWith(func(e *Event) string { return "w-" + e.Command() }).MutexName(); got != "w-x" {
		t.Errorf("custom mutex fn = %q", got)
	}
	if got := SchedulingMutexName(h.s.Exec("x"), date(2026, 1, 1, 9, 5, 0)); !strings.HasSuffix(got, "0905") {
		t.Errorf("scheduling mutex = %q", got)
	}
}

func TestSummaryAndCommandLines(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	if got := h.s.Command("emails:send", "--force", "5", "Taylor Otwell").Command(); got != "emails:send --force 5 "+EscapeArgument("Taylor Otwell") {
		t.Errorf("command = %q", got)
	}
	if got := h.s.Call(nil).Summary(); got != "Callback" {
		t.Errorf("callback summary = %q", got)
	}
	if got := h.s.Exec("ls").Describe("List").Summary(); got != "List" {
		t.Errorf("summary = %q", got)
	}
	if got := h.s.Exec("ls").Summary(); got != "ls" {
		t.Errorf("summary = %q", got)
	}
	e := h.s.Exec("x").User("www").WithAttributes(map[string]any{"a": 1}).EvenWhenPaused().SendOutputTo("o.log")
	if e.UserName() != "www" || e.Attributes()["a"] != 1 || !e.RunsWhenPaused() || e.Kind() != KindExec || e.Schedule() != h.s {
		t.Error("attributes")
	}
	if p, app := e.Output(); p != "o.log" || app {
		t.Error("output")
	}
}

func TestCallbackRun(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/CallbackEventTest.
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	ctx := h.ctx()
	var log []string
	hook := func(name string) Hook {
		return func(_ context.Context, x *Execution) error {
			log = append(log, name)
			return nil
		}
	}
	ok := h.s.Call(func(context.Context) error { log = append(log, "run"); return nil }).
		Before(hook("before")).After(hook("after")).OnSuccess(hook("success")).OnFailure(hook("failure"))
	x, err := ok.Run(ctx)
	if err != nil || x.ExitCode != 0 || strings.Join(log, ",") != "before,run,after,success" {
		t.Errorf("success: %v %d %v", err, x.ExitCode, log)
	}
	log = nil
	boom := errors.New("boom")
	bad := h.s.Call(func(context.Context) error { return boom }).OnSuccess(hook("success")).OnFailure(hook("failure"))
	x, err = bad.Run(ctx)
	if !errors.Is(err, boom) || x.ExitCode != 1 || strings.Join(log, ",") != "failure" {
		t.Errorf("failure: %v %d %v", err, x.ExitCode, log)
	}
	panicking := h.s.Call(func(context.Context) error { panic("oops") })
	if _, err := panicking.Run(ctx); err == nil || !strings.Contains(err.Error(), "oops") {
		t.Errorf("panic = %v", err)
	}
	// A failing before hook stops the run.
	stopped := false
	_, err = h.s.Call(func(context.Context) error { stopped = true; return nil }).
		Before(func(context.Context, *Execution) error { return boom }).Run(ctx)
	if !errors.Is(err, boom) || stopped {
		t.Error("before hook error")
	}
	if err := ok.Finish(ctx, 0); err != nil {
		t.Error(err)
	}
}

func TestWithoutOverlapping(t *testing.T) {
	// Source: EventTest / CacheEventMutexTest.
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	ctx := h.ctx()
	var inner *Execution
	var e *Event
	e = h.s.Call(func(ctx context.Context) error {
		if e.FiltersPass(ctx) {
			t.Error("filters pass while the lock is held")
		}
		inner, _ = e.Run(ctx)
		return nil
	}).Name("job").WithoutOverlapping()
	if _, err := e.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if inner == nil || !inner.SkippedBecauseOverlapping {
		t.Error("the nested run was not skipped")
	}
	if ok, _ := h.s.EventMutex().Exists(ctx, e); ok {
		t.Error("the lock was not released")
	}
	// The lock is held for its expiry.
	ok, _ := h.s.EventMutex().Create(ctx, e)
	if !ok {
		t.Fatal("Create")
	}
	if ok, _ := h.s.EventMutex().Create(ctx, e); ok {
		t.Error("second Create acquired")
	}
	h.clock.Travel(25 * time.Hour)
	if ok, _ := h.s.EventMutex().Create(ctx, e); !ok {
		t.Error("expired lock not acquired")
	}
}

func TestNoCache(t *testing.T) {
	s := New()
	ctx := context.Background()
	e := s.Call(func(context.Context) error { return nil }).Name("n").WithoutOverlapping()
	if _, err := e.Run(ctx); !errors.Is(err, ErrNoCache) {
		t.Errorf("Run = %v", err)
	}
	if s.IsPaused(ctx) || s.HasBeenInterruptedSince(ctx, time.Time{}) {
		t.Error("no cache reads as not paused")
	}
	if !errors.Is(s.Pause(ctx), ErrNoCache) || !errors.Is(s.Resume(ctx), ErrNoCache) || !errors.Is(s.Interrupt(ctx), ErrNoCache) {
		t.Error("signals without a cache")
	}
	if _, err := s.ServerShouldRun(ctx, e, time.Now()); !errors.Is(err, ErrNoCache) {
		t.Error("ServerShouldRun")
	}
	if _, err := (&CacheSchedulingMutex{s: s}).Exists(ctx, e, time.Now()); !errors.Is(err, ErrNoCache) {
		t.Error("Exists")
	}
	if _, err := s.EventMutex().Exists(ctx, e); !errors.Is(err, ErrNoCache) {
		t.Error("event Exists")
	}
	if err := s.EventMutex().Forget(ctx, e); !errors.Is(err, ErrNoCache) {
		t.Error("event Forget")
	}
}

func TestExecEvent(t *testing.T) {
	f := process.Fake(t, process.FakeMap{"backup*": "done", "fail": 3, "quiet": ""})
	dir := t.TempDir()
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0), WithPaths(dir, dir))
	ctx := h.ctx()
	out := filepath.Join(dir, "out", "backup.log")
	x, err := h.s.Exec("backup", "--all").SendOutputTo(out).Run(ctx)
	if err != nil || x.ExitCode != 0 || !strings.Contains(x.Output, "done") {
		t.Fatalf("Run = %v %+v", err, x)
	}
	f.AssertRan(t, "backup --all")
	if _, err := h.s.Exec("backup", "--again").AppendOutputTo(out).Run(ctx); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(out)
	if strings.Count(string(b), "done") != 2 {
		t.Errorf("appended output = %q", b)
	}
	if _, err := h.s.Exec("backup", "--x").SendOutputTo(out).Run(ctx); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(out)
	if strings.Count(string(b), "done") != 1 {
		t.Errorf("replaced output = %q", b)
	}
	var got string
	x, _ = h.s.Exec("fail").StoreOutput().OnFailureWithOutput(func(_ context.Context, x *Execution) error {
		got = "failed"
		return nil
	}).Run(ctx)
	if x.ExitCode != 3 || got != "failed" {
		t.Errorf("exit %d hook %q", x.ExitCode, got)
	}
	logs, _ := filepath.Glob(filepath.Join(dir, "logs", "schedule-*.log"))
	if len(logs) != 1 {
		t.Errorf("stored output files = %v", logs)
	}
	// Output hooks skip empty output when asked.
	called := false
	_, _ = h.s.Exec("quiet").ThenWithOutput(func(context.Context, *Execution) error { called = true; return nil }, true).Run(ctx)
	if called {
		t.Error("ThenWithOutput ran without output")
	}
	_, _ = h.s.Exec("backup").OnSuccessWithOutput(func(context.Context, *Execution) error { called = true; return nil }).Run(ctx)
	if !called {
		t.Error("OnSuccessWithOutput did not run")
	}
}

func TestCommandEvent(t *testing.T) {
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	ctx := h.ctx()
	if x, _ := h.s.Command("inspire").Run(ctx); x.ExitCode != 1 || x.Err == nil {
		t.Errorf("without a console: %+v", x)
	}
	var gotArgs []string
	s := newHarness(t, date(2026, 1, 1, 0, 0, 0), WithCommands(func(_ context.Context, args []string) (string, int, error) {
		gotArgs = args
		if args[0] == "bad" {
			return "partial", 0, errors.New("broken")
		}
		return "ok\n", 0, nil
	})).s
	x, err := s.Command("emails:send --force", "x").Run(ctx)
	if err != nil || x.ExitCode != 0 || x.Output != "ok\n" || strings.Join(gotArgs, "|") != "emails:send|--force|x" {
		t.Errorf("Run = %v %+v %q", err, x, gotArgs)
	}
	x, _ = s.Command("bad").Run(ctx)
	if x.ExitCode != 1 || x.Output != "partial\nbroken\n" {
		t.Errorf("failed command = %+v", x)
	}
}

func TestPings(t *testing.T) {
	// Source: tests/Integration/Console/Scheduling/EventPingTest.
	f := client.Fake(t, client.FakeMap{"*": 200})
	h := newHarness(t, date(2026, 1, 1, 0, 0, 0))
	ctx := h.ctx()
	ok := func(context.Context) error { return nil }
	bad := func(context.Context) error { return errors.New("x") }
	_, _ = h.s.Call(ok).PingBefore("https://a.test/before").ThenPing("https://a.test/after").
		PingOnSuccess("https://a.test/success").PingOnFailure("https://a.test/failure").
		PingBeforeIf(false, "https://a.test/no").ThenPingIf(true, "https://a.test/yes").
		PingOnSuccessIf(false, "https://a.test/no").PingOnFailureIf(false, "https://a.test/no").Run(ctx)
	_, _ = h.s.Call(bad).PingOnFailureIf(true, "https://a.test/failed").PingOnSuccessIf(true, "https://a.test/no").
		ThenPingIf(false, "https://a.test/no").PingBeforeIf(true, "https://a.test/b2").Run(ctx)
	var urls []string
	for _, p := range f.Recorded(func(*client.Request, *client.Response) bool { return true }) {
		urls = append(urls, p.Request.URL())
	}
	want := "https://a.test/before,https://a.test/after,https://a.test/success,https://a.test/yes,https://a.test/b2,https://a.test/failed"
	if strings.Join(urls, ",") != want {
		t.Errorf("pinged %v", urls)
	}
	// A failed ping is reported, not returned.
	ws := newHarness(t, date(2026, 1, 1, 0, 0, 0), WithHTTP(func() *client.Factory {
		return client.NewFactory().Fake(client.FakeMap{"*": errors.New("down")})
	}))
	if _, err := ws.s.Call(ok).ThenPing("https://x.test").Run(ctx); err != nil || len(ws.errs) != 1 {
		t.Errorf("failed ping: %v %v", err, ws.errs)
	}
}
