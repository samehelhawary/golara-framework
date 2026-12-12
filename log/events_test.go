package log

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
)

func TestMessageLogged(t *testing.T) {
	// Source: LogLoggerTest::testLoggerFiresEventsDispatcher
	m, out, _ := newTestManager(t, channels("out", map[string]any{
		"out": map[string]any{"driver": "stdout", "level": "info"},
	}))
	m.ShareContext(slog.String("app", "golara"))
	d := events.New()
	ctx := events.WithDispatcher(bg, d)
	var got []MessageLogged
	Listen(d, func(_ context.Context, e MessageLogged) error {
		got = append(got, e)
		return nil
	})
	m.Logger().ErrorContext(ctx, "foo")
	m.Logger().InfoContext(ctx, "bar", "id", 7, slog.Group("req", "path", "/x"))
	m.Logger().DebugContext(ctx, "below the level")
	if len(got) != 2 {
		t.Fatalf("got %d events: %+v", len(got), got)
	}
	if got[0].Level != "error" || got[0].Message != "foo" || len(got[0].Context) != 1 || got[0].Context["app"] != "golara" {
		t.Errorf("first = %+v", got[0])
	}
	req, _ := got[1].Context["req"].(map[string]any)
	if got[1].Level != "info" || got[1].Context["id"] != int64(7) || req["path"] != "/x" {
		t.Errorf("second = %+v", got[1])
	}
	if !strings.Contains(out.String(), "foo") {
		t.Errorf("not written: %q", out.String())
	}
}

func TestMessageLoggedOncePerStackCall(t *testing.T) {
	m, _, _ := newTestManager(t, channels("stack", map[string]any{
		"stack": map[string]any{"driver": "stack", "channels": "a, b"},
		"a":     map[string]any{"driver": "stdout"},
		"b":     map[string]any{"driver": "stderr"},
	}))
	d := events.New()
	n := 0
	Listen(d, func(context.Context, MessageLogged) error { n++; return nil })
	m.Logger().InfoContext(events.WithDispatcher(bg, d), "once")
	if n != 1 {
		t.Errorf("dispatched %d times", n)
	}
}

func TestMessageLoggedListenerLogging(t *testing.T) {
	// A listener that logs does not dispatch again.
	m, out, _ := newTestManager(t, channels("out", map[string]any{"out": map[string]any{"driver": "stdout"}}))
	d := events.New()
	n := 0
	Listen(d, func(ctx context.Context, e MessageLogged) error {
		n++
		m.Logger().InfoContext(ctx, "seen "+e.Message)
		return nil
	})
	m.Logger().InfoContext(events.WithDispatcher(bg, d), "first")
	if n != 1 || !strings.Contains(out.String(), "seen first") {
		t.Errorf("n = %d, out = %q", n, out.String())
	}
}

func TestMessageLoggedDefaultAndFake(t *testing.T) {
	// Source: LogLoggerTest::testListenShortcut
	d := events.New()
	prev := events.Default()
	events.SetDefault(d)
	t.Cleanup(func() { events.SetDefault(prev) })
	called := false
	Listen(nil, func(context.Context, MessageLogged) error { called = true; return nil })
	if !events.HasListeners[MessageLogged](d) {
		t.Fatal("no listener on the default dispatcher")
	}
	if err := events.Dispatch(bg, MessageLogged{Level: "info", Message: "foo"}); err != nil || !called {
		t.Fatalf("called = %v, err = %v", called, err)
	}

	m, _, _ := newTestManager(t, channels("out", map[string]any{"out": map[string]any{"driver": "stdout"}}))
	f := events.Fake(t, d)
	m.Logger().Warn("faked") // no ctx: the default dispatcher
	events.AssertDispatched(t, f, func(e MessageLogged) bool { return e.Level == "warning" && e.Message == "faked" })
}

func TestMessageLoggedListenerError(t *testing.T) {
	m, _, _ := newTestManager(t, channels("out", map[string]any{"out": map[string]any{"driver": "stdout"}}))
	d := events.New()
	Listen(d, func(context.Context, MessageLogged) error { return errors.New("listener failed") })
	h := m.Logger().Handler()
	r := slog.NewRecord(m.clock.Now(), LevelInfo, "x", 0)
	if err := h.Handle(events.WithDispatcher(bg, d), r); err == nil || !strings.Contains(err.Error(), "listener failed") {
		t.Errorf("err = %v", err)
	}
}
