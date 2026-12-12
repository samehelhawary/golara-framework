package notify

import (
	"context"
	"fmt"
	"sync"

	"github.com/samehelhawary/golara-framework/support/str"
)

// TB is the part of testing.TB the assertions use.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Cleanup(func())
}

// NotificationFake records notifications instead of sending them (the source
// framework's NotificationFake, Notification::fake()).
type NotificationFake struct {
	mu   sync.Mutex
	sent []FakeNotification
}

// FakeNotification is one recorded notification to one notifiable.
type FakeNotification struct {
	Notifiable   any
	Notification Notification
	Channels     []string
	Locale       string
	ID           string
}

// NewFake makes the default manager record notifications until the test
// ends; it creates a default manager when none is installed.
func NewFake(t TB) *NotificationFake {
	m := Default()
	if m == nil {
		m = NewManager()
		SetDefault(m)
		t.Cleanup(func() { SetDefault(nil) })
	}
	return Fake(t, m)
}

// Fake makes m record notifications instead of sending them until the test ends,
// like bus.Fake, events.Fake and queue.Fake. NewFake does the same for
// the default manager.
func Fake(t TB, m *Manager) *NotificationFake {
	f := &NotificationFake{}
	prev := m.fake.Swap(f)
	t.Cleanup(func() { m.fake.Store(prev) })
	return f
}

// record keeps one notification per notifiable, with the channels its
// Via and Sendable give (the source framework's NotificationFake::sendNow).
func (f *NotificationFake) record(ctx context.Context, notifiable any, n Notification, channels []string, locale string) error {
	for _, to := range notifiables(notifiable) {
		via := channels
		if len(via) == 0 {
			via = n.Via(ctx, to)
		}
		if s, ok := n.(Sendable); ok {
			kept := via[:0:0]
			for _, ch := range via {
				if s.ShouldSend(ctx, to, ch) {
					kept = append(kept, ch)
				}
			}
			via = kept
		}
		if len(via) == 0 {
			continue
		}
		f.mu.Lock()
		f.sent = append(f.sent, FakeNotification{
			Notifiable: to, Notification: n, Channels: via,
			Locale: preferredLocale(n, locale, to), ID: str.UUIDFor(ctx).String(),
		})
		f.mu.Unlock()
	}
	return nil
}

// All returns the recorded notifications.
func (f *NotificationFake) All() []FakeNotification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]FakeNotification(nil), f.sent...)
}

// Count returns the number of recorded notifications (assertCount).
func (f *NotificationFake) Count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

// sameNotifiable compares notifiables: pointers and comparable values by
// ==, other values never match.
func sameNotifiable(a, b any) (same bool) {
	defer func() {
		if recover() != nil {
			same = false
		}
	}()
	return a == b
}

// Sent returns the notifications of type N recorded for notifiable (nil
// matches every notifiable) that match every predicate (the source
// framework's sent()).
func Sent[N Notification](f *NotificationFake, notifiable any, pred ...func(n N, channels []string) bool) []FakeNotification {
	var out []FakeNotification
	for _, s := range f.All() {
		n, ok := s.Notification.(N)
		if !ok || (notifiable != nil && !sameNotifiable(s.Notifiable, notifiable)) {
			continue
		}
		match := true
		for _, p := range pred {
			if !p(n, s.Channels) {
				match = false
				break
			}
		}
		if match {
			out = append(out, s)
		}
	}
	return out
}

func onDemand(f *NotificationFake, pred []func(n Notification, a *AnonymousNotifiable) bool) []FakeNotification {
	var out []FakeNotification
	for _, s := range f.All() {
		a, ok := s.Notifiable.(*AnonymousNotifiable)
		if !ok {
			continue
		}
		match := true
		for _, p := range pred {
			if !p(s.Notification, a) {
				match = false
				break
			}
		}
		if match {
			out = append(out, s)
		}
	}
	return out
}

// AssertSentTo asserts a notification of type N was sent to notifiable
// (assertSentTo).
func AssertSentTo[N Notification](t TB, f *NotificationFake, notifiable any, pred ...func(n N, channels []string) bool) {
	t.Helper()
	if len(Sent(f, notifiable, pred...)) == 0 {
		t.Errorf("The expected [%s] notification was not sent.", typeOf[N]())
	}
}

// AssertSentToTimes asserts a notification of type N was sent to
// notifiable times times (assertSentToTimes).
func AssertSentToTimes[N Notification](t TB, f *NotificationFake, notifiable any, times int) {
	t.Helper()
	if got := len(Sent[N](f, notifiable)); got != times {
		t.Errorf("Expected [%s] to be sent %d times, but was sent %d times.", typeOf[N](), times, got)
	}
}

// AssertNotSentTo asserts no matching notification of type N was sent to
// notifiable (assertNotSentTo).
func AssertNotSentTo[N Notification](t TB, f *NotificationFake, notifiable any, pred ...func(n N, channels []string) bool) {
	t.Helper()
	if len(Sent(f, notifiable, pred...)) > 0 {
		t.Errorf("The unexpected [%s] notification was sent.", typeOf[N]())
	}
}

// AssertSentTimes asserts notifications of type N were sent times times
// in all (assertSentTimes).
func AssertSentTimes[N Notification](t TB, f *NotificationFake, times int) {
	t.Helper()
	if got := len(Sent[N](f, nil)); got != times {
		t.Errorf("Expected [%s] to be sent %d times, but was sent %d times.", typeOf[N](), times, got)
	}
}

// AssertSentOnDemand asserts an on-demand notification matching every
// predicate was sent (assertSentOnDemand).
func AssertSentOnDemand(t TB, f *NotificationFake, pred ...func(n Notification, a *AnonymousNotifiable) bool) {
	t.Helper()
	if len(onDemand(f, pred)) == 0 {
		t.Errorf("The expected on-demand notification was not sent.")
	}
}

// AssertSentOnDemandTimes asserts on-demand notifications matching every
// predicate were sent times times (assertSentOnDemandTimes).
func AssertSentOnDemandTimes(t TB, f *NotificationFake, times int, pred ...func(n Notification, a *AnonymousNotifiable) bool) {
	t.Helper()
	if got := len(onDemand(f, pred)); got != times {
		t.Errorf("Expected the on-demand notification to be sent %d times, but was sent %d times.", times, got)
	}
}

// AssertNothingSent asserts no notification was sent (assertNothingSent).
func AssertNothingSent(t TB, f *NotificationFake) {
	t.Helper()
	if n := f.Count(); n > 0 {
		t.Errorf("Notifications were sent unexpectedly (%d).", n)
	}
}

// AssertNothingSentTo asserts no notification was sent to notifiable
// (assertNothingSentTo).
func AssertNothingSentTo(t TB, f *NotificationFake, notifiable any) {
	t.Helper()
	for _, s := range f.All() {
		if sameNotifiable(s.Notifiable, notifiable) {
			t.Errorf("Notifications were sent unexpectedly.")
			return
		}
	}
}

// AssertCount asserts the number of notifications sent (assertCount).
func AssertCount(t TB, f *NotificationFake, n int) {
	t.Helper()
	if got := f.Count(); got != n {
		t.Errorf("Expected %d notifications to be sent, but %d were sent.", n, got)
	}
}

func typeOf[N any]() string {
	var n N
	name := TypeName(n)
	if name == "<nil>" {
		name = fmt.Sprintf("%T", (*N)(nil))
	}
	return name
}

// FakeOn is Fake.
//
// Deprecated: use Fake. FakeOn will be removed in 1.0.
func FakeOn(t TB, m *Manager) *NotificationFake { return Fake(t, m) }
