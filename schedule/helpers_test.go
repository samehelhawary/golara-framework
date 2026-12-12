package schedule

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/console"
	"github.com/samehelhawary/golara-framework/events"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

type harness struct {
	s      *Schedule
	clock  *chrono.Fake
	store  *cache.Memory
	events *events.Dispatcher
	mu     sync.Mutex
	seen   []any
	errs   []error
	env    string
	down   bool
}

func newHarness(t *testing.T, now time.Time, opts ...Option) *harness {
	t.Helper()
	h := &harness{clock: chrono.NewFake(now), store: cache.NewMemory(), events: events.New(), env: "production"}
	record := func(_ context.Context, e any) {
		h.mu.Lock()
		h.seen = append(h.seen, e)
		h.mu.Unlock()
	}
	events.Listen(h.events, func(ctx context.Context, e TaskStarting) error { record(ctx, e); return nil })
	events.Listen(h.events, func(ctx context.Context, e TaskFinished) error { record(ctx, e); return nil })
	events.Listen(h.events, func(ctx context.Context, e TaskFailed) error { record(ctx, e); return nil })
	events.Listen(h.events, func(ctx context.Context, e TaskSkipped) error { record(ctx, e); return nil })
	events.Listen(h.events, func(ctx context.Context, e BackgroundTaskFinished) error { record(ctx, e); return nil })
	events.Listen(h.events, func(ctx context.Context, e Paused) error { record(ctx, e); return nil })
	events.Listen(h.events, func(ctx context.Context, e Resumed) error { record(ctx, e); return nil })
	base := []Option{
		WithClock(h.clock),
		WithLocation(time.UTC),
		WithEnvironment(func() string { return h.env }),
		WithMaintenance(func(context.Context) bool { return h.down }),
		WithCache(func(string) (cache.LockStore, error) { return h.store, nil }),
		WithEventsResolver(func() *events.Dispatcher { return h.events }),
		WithReporter(func(_ context.Context, err error) {
			h.mu.Lock()
			h.errs = append(h.errs, err)
			h.mu.Unlock()
		}),
	}
	h.s = New(append(base, opts...)...)
	return h
}

func (h *harness) ctx() context.Context { return chrono.WithClock(context.Background(), h.clock) }

func (h *harness) seenOf(f func(any) bool) int {
	h.mu.Lock()
	defer h.mu.Unlock()
	n := 0
	for _, e := range h.seen {
		if f(e) {
			n++
		}
	}
	return n
}

func (h *harness) skipped(reason SkipReason) int {
	return h.seenOf(func(e any) bool { s, ok := e.(TaskSkipped); return ok && s.Reason == reason })
}

// withIO runs fn as a console command and returns its output.
func withIO(ctx context.Context, t *testing.T, fn func(ctx context.Context, io *console.IO) error) (string, error) {
	t.Helper()
	app := console.New("test", "1")
	if err := app.Register(console.NewClosure("x", fn)); err != nil {
		t.Fatal(err)
	}
	out, _, err := app.Call(ctx, "x")
	return out, err
}

func date(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, time.UTC)
}
