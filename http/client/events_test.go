package client

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/samehelhawary/golara-framework/events"
)

func TestRequestEvents(t *testing.T) {
	// Source: HttpClientTest::testTheRequestSendingAndResponseReceivedEventsAreFiredWhenARequestIsSent
	ctx := t.Context()
	d := events.New()
	ev := events.Fake(t, d)
	f := NewFactory(WithEvents(d)).Fake(FakeMap{"*": "ok"})
	_, _ = f.New().Get(ctx, "https://example.com")
	_, _ = f.New().Head(ctx, "https://example.com")
	_, _ = f.New().Post(ctx, "https://example.com")
	_, _ = f.New().Patch(ctx, "https://example.com")
	_, _ = f.New().Delete(ctx, "https://example.com")
	events.AssertDispatchedTimes[RequestSending](t, ev, 5)
	events.AssertDispatchedTimes[ResponseReceived](t, ev, 5)
	events.AssertDispatched(t, ev, func(e ResponseReceived) bool {
		return e.Request.Method() == "DELETE" && e.Response.Body() == "ok"
	})
}

func TestRequestEventsPool(t *testing.T) {
	// Source: HttpClientTest::testTheRequestSendingAndResponseReceivedEventsAreFiredWhenARequestIsSentAsync
	d := events.New()
	ev := events.Fake(t, d)
	f := NewFactory(WithEvents(d)).Fake(FakeMap{"*": "ok"})
	f.Pool(t.Context(), func(p *Pool) {
		_, _ = p.Request().Get(t.Context(), "https://example.com")
		_, _ = p.Request().Head(t.Context(), "https://example.com")
		_, _ = p.Request().Post(t.Context(), "https://example.com")
		_, _ = p.Request().Patch(t.Context(), "https://example.com")
		_, _ = p.Request().Delete(t.Context(), "https://example.com")
	})
	events.AssertDispatchedTimes[RequestSending](t, ev, 5)
	events.AssertDispatchedTimes[ResponseReceived](t, ev, 5)
}

func TestRequestEventsEveryRetry(t *testing.T) {
	// Source: HttpClientTest::testTheRequestSendingAndResponseReceivedEventsAreFiredForEveryRetry,
	// testClonedClientsWorkSuccessfullyWithTheRequestObject
	d := events.New()
	ev := events.Fake(t, d)
	f := NewFactory(WithEvents(d)).Fake(FakeMap{"*": 403})
	_, _ = f.New().Retry(2, 0).Get(t.Context(), "http://foo.com/get")
	events.AssertDispatchedTimes[RequestSending](t, ev, 2)
	events.AssertDispatchedTimes[ResponseReceived](t, ev, 2)
}

// Without WithEvents the events go to the dispatcher in ctx, else the
// default one.
func TestRequestEventsFromContext(t *testing.T) {
	d := events.New()
	ev := events.Fake(t, d)
	f := NewFactory().Fake(FakeMap{"*": FailedConnection()})
	_, _ = f.New().Get(events.WithDispatcher(t.Context(), d), "https://example.com")
	events.AssertDispatchedOnce[RequestSending](t, ev)
	events.AssertDispatched(t, ev, func(e ConnectionFailed) bool { return e.Err != nil && e.Request.URL() == "https://example.com" })
	events.AssertNotDispatched[ResponseReceived](t, ev)

	def := events.Fake(t, events.Default())
	_, _ = f.New().Get(t.Context(), "https://example.com")
	events.AssertDispatchedOnce[ConnectionFailed](t, def)
}

func TestRequestEventListenerErrors(t *testing.T) {
	ctx := t.Context()
	boom := errors.New("boom")
	cases := []struct {
		name   string
		answer any
		listen func(d *events.Dispatcher)
		sent   int
	}{
		{"sending", "ok", func(d *events.Dispatcher) {
			events.Listen(d, func(context.Context, RequestSending) error { return boom })
		}, 0},
		{"received", "ok", func(d *events.Dispatcher) {
			events.Listen(d, func(context.Context, ResponseReceived) error { return boom })
		}, 1},
		{"failed", FailedConnection(), func(d *events.Dispatcher) {
			events.Listen(d, func(context.Context, ConnectionFailed) error { return boom })
		}, 0}, // failed connections are not recorded

	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d := events.New()
			var attempts atomic.Int32
			events.Listen(d, func(context.Context, RequestSending) error { attempts.Add(1); return nil })
			c.listen(d)
			f := NewFactory(WithEvents(d)).Fake(FakeMap{"*": c.answer})
			resp, err := f.New().Retry(3, 0).Get(ctx, "https://example.com")
			if !errors.Is(err, boom) || resp != nil {
				t.Fatalf("resp %v, err %v", resp, err)
			}
			f.AssertSentCount(t, c.sent)
			if n := attempts.Load(); n != 1 {
				t.Errorf("%d attempts: a listener error stops retrying", n)
			}
		})
	}
}
