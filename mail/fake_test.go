package mail

import (
	"context"
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/bus"
)

// recorder is a TB that records failures.
type recorder struct {
	failures []string
	cleanups []func()
}

func (r *recorder) Helper() {}
func (r *recorder) Errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}
func (r *recorder) Cleanup(fn func()) { r.cleanups = append(r.cleanups, fn) }
func (r *recorder) done() {
	for i := len(r.cleanups) - 1; i >= 0; i-- {
		r.cleanups[i]()
	}
}

// SupportTestingMailFakeTest.
func TestFake(t *testing.T) {
	m, tr, _ := queueSetup(t)
	f := Fake(t, nil)
	ctx := context.Background()
	f.AssertNothingOutgoing(t)
	if _, err := To("taylor@example.com").Send(ctx, OrderShipped{Name: "A"}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.To("b@example.com").Send(ctx, QueuedOrder{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Later(ctx, 0, QueuedOrder{}, bus.OnQueue("x")); err != nil {
		t.Fatal(err)
	}
	if len(tr.Messages()) != 0 {
		t.Fatal("the fake must not send")
	}
	AssertSent(t, f, func(o OrderShipped, m *Mail) bool { return o.Name == "A" && m.HasTo("taylor@example.com") })
	AssertSentTimes[OrderShipped](t, f, 1)
	AssertNotSent[WelcomeMail](t, f)
	AssertQueued(t, f, func(_ QueuedOrder, m *Mail) bool { return m.HasTo("b@example.com") })
	AssertQueuedTimes[QueuedOrder](t, f, 2)
	AssertNotQueued[OrderShipped](t, f)
	AssertNotOutgoing[WelcomeMail](t, f)
	f.AssertSentCount(t, 1)
	f.AssertQueuedCount(t, 2)
	f.AssertOutgoingCount(t, 3)
	if all := f.All(); all[0].Mailable().(OrderShipped).Name != "A" || all[2].Options == nil || all[0].Mailer != "array" {
		t.Error("All")
	}

	r := &recorder{}
	AssertSent[WelcomeMail](r, f)
	AssertSentTimes[OrderShipped](r, f, 2)
	AssertNotSent[OrderShipped](r, f)
	AssertQueued[WelcomeMail](r, f)
	AssertQueuedTimes[QueuedOrder](r, f, 1)
	AssertNotQueued[QueuedOrder](r, f)
	f.AssertNothingSent(r)
	f.AssertNothingQueued(r)
	f.AssertSentCount(r, 0)
	f.AssertQueuedCount(r, 0)
	f.AssertOutgoingCount(r, 0)
	if len(r.failures) != 11 {
		t.Errorf("failures = %d: %q", len(r.failures), r.failures)
	}
}

func TestFakeWithoutManager(t *testing.T) {
	prev := def.Swap(nil)
	t.Cleanup(func() { def.Store(prev) })
	r := &recorder{}
	f := Fake(r, nil)
	if _, err := To("a@example.com").Send(context.Background(), WelcomeMail{}); err != nil {
		t.Fatal(err)
	}
	AssertSent[WelcomeMail](t, f)
	r.done()
	if Default() != nil {
		t.Error("the fake's manager is removed")
	}
}
