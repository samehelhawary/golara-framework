package mail

import (
	"slices"
	"sync"

	"github.com/samehelhawary/golara-framework/bus"
)

// TB is the part of testing.TB the fake and the assertions use.
type TB interface {
	Helper()
	Errorf(format string, args ...any)
	Cleanup(func())
}

// MailFake records the mail sent and queued through a manager instead of
// sending it (the source framework's MailFake).
type MailFake struct { //nolint:revive // the source framework's name, beside queue.QueueFake
	mu      sync.Mutex
	entries []*FakeMail
}

// FakeMail is a mail the fake recorded.
type FakeMail struct {
	// Mail is the prepared mailable, with the recipients it was sent to.
	Mail *Mail
	// Mailer names the mailer it went through.
	Mailer string
	// Queued is true for queued mail.
	Queued bool
	// Options are the bus options it was queued with.
	Options []bus.Option
}

// Mailable returns the mailable that was sent.
func (f *FakeMail) Mailable() Mailable { return f.Mail.Source() }

// Fake makes m record mail instead of sending them until the test ends,
// like bus.Fake, events.Fake and queue.Fake. NewFake does the same for
// the default manager.
func Fake(t TB, m *Manager) *MailFake {
	f := &MailFake{}
	prev := m.fake.Swap(f)
	t.Cleanup(func() { m.fake.Store(prev) })
	return f
}

// NewFake fakes the default manager (a new one with an array transport
// when there is none) until the test ends (Mail::fake()).
func NewFake(t TB) *MailFake {
	m := Default()
	if m == nil {
		m = NewManager(nil)
		SetDefault(m)
		t.Cleanup(func() { def.CompareAndSwap(m, nil) })
	}
	return Fake(t, m)
}

func (f *MailFake) record(p *Mail, mailer string, queued bool, opts []bus.Option) {
	f.mu.Lock()
	f.entries = append(f.entries, &FakeMail{Mail: p, Mailer: mailer, Queued: queued, Options: opts})
	f.mu.Unlock()
}

// All returns every recorded mail.
func (f *MailFake) All() []*FakeMail {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.entries)
}

func (f *MailFake) filter(queued bool) []*FakeMail {
	var out []*FakeMail
	for _, e := range f.All() {
		if e.Queued == queued {
			out = append(out, e)
		}
	}
	return out
}

// Sent returns the mail sent (not queued).
func (f *MailFake) Sent() []*FakeMail { return f.filter(false) }

// Queued returns the mail queued.
func (f *MailFake) Queued() []*FakeMail { return f.filter(true) }

// AssertNothingSent fails the test when mail was sent.
func (f *MailFake) AssertNothingSent(t TB) {
	t.Helper()
	if n := len(f.Sent()); n > 0 {
		t.Errorf("mail: %d unexpected mailables were sent", n)
	}
}

// AssertNothingQueued fails the test when mail was queued.
func (f *MailFake) AssertNothingQueued(t TB) {
	t.Helper()
	if n := len(f.Queued()); n > 0 {
		t.Errorf("mail: %d unexpected mailables were queued", n)
	}
}

// AssertNothingOutgoing fails the test when mail was sent or queued.
func (f *MailFake) AssertNothingOutgoing(t TB) {
	t.Helper()
	f.AssertNothingSent(t)
	f.AssertNothingQueued(t)
}

// AssertSentCount fails the test unless n mailables were sent.
func (f *MailFake) AssertSentCount(t TB, n int) {
	t.Helper()
	if got := len(f.Sent()); got != n {
		t.Errorf("mail: %d mailables were sent, want %d", got, n)
	}
}

// AssertQueuedCount fails the test unless n mailables were queued.
func (f *MailFake) AssertQueuedCount(t TB, n int) {
	t.Helper()
	if got := len(f.Queued()); got != n {
		t.Errorf("mail: %d mailables were queued, want %d", got, n)
	}
}

// AssertOutgoingCount fails the test unless n mailables were sent or
// queued.
func (f *MailFake) AssertOutgoingCount(t TB, n int) {
	t.Helper()
	if got := len(f.All()); got != n {
		t.Errorf("mail: %d mailables were sent or queued, want %d", got, n)
	}
}

// Sent returns the mailables of type T that were sent, those for which
// pred returns true when it is given (the source framework's sent()).
func Sent[T Mailable](f *MailFake, pred ...func(T, *Mail) bool) []T {
	return matching(f, sentOnly, pred...)
}

// Queued returns the mailables of type T that were queued, those for
// which pred returns true when it is given (the source framework's
// queued()).
func Queued[T Mailable](f *MailFake, pred ...func(T, *Mail) bool) []T {
	return matching(f, queuedOnly, pred...)
}

// matching returns the mailables of type T recorded (sent and queued
// when queued is nil) for which pred, when given, returns true.
func matching[T Mailable](f *MailFake, queued *bool, pred ...func(T, *Mail) bool) []T {
	var out []T
	for _, e := range f.All() {
		if queued != nil && e.Queued != *queued {
			continue
		}
		v, ok := e.Mail.Source().(T)
		if !ok {
			continue
		}
		if len(pred) > 0 && !pred[0](v, e.Mail) {
			continue
		}
		out = append(out, v)
	}
	return out
}

var (
	sentOnly   = new(bool)
	queuedOnly = func() *bool { b := true; return &b }()
)

func name[T Mailable]() string {
	var zero T
	return typeName(zero)
}

// AssertSent fails the test unless a mailable of type T was sent (for
// which pred returns true). pred gets the mailable and its prepared mail
// (recipients included: m.HasTo(…)).
func AssertSent[T Mailable](t TB, f *MailFake, pred ...func(T, *Mail) bool) {
	t.Helper()
	if len(Sent(f, pred...)) == 0 {
		t.Errorf("mail: the expected [%s] mailable was not sent", name[T]())
	}
}

// AssertSentTimes fails the test unless a mailable of type T was sent n
// times.
func AssertSentTimes[T Mailable](t TB, f *MailFake, n int) {
	t.Helper()
	if got := len(Sent[T](f)); got != n {
		t.Errorf("mail: the expected [%s] mailable was sent %d times instead of %d times", name[T](), got, n)
	}
}

// AssertNotSent fails the test when a mailable of type T was sent (for
// which pred returns true).
func AssertNotSent[T Mailable](t TB, f *MailFake, pred ...func(T, *Mail) bool) {
	t.Helper()
	if len(Sent(f, pred...)) > 0 {
		t.Errorf("mail: the unexpected [%s] mailable was sent", name[T]())
	}
}

// AssertQueued fails the test unless a mailable of type T was queued
// (for which pred returns true).
func AssertQueued[T Mailable](t TB, f *MailFake, pred ...func(T, *Mail) bool) {
	t.Helper()
	if len(Queued(f, pred...)) == 0 {
		t.Errorf("mail: the expected [%s] mailable was not queued", name[T]())
	}
}

// AssertQueuedTimes fails the test unless a mailable of type T was
// queued n times.
func AssertQueuedTimes[T Mailable](t TB, f *MailFake, n int) {
	t.Helper()
	if got := len(Queued[T](f)); got != n {
		t.Errorf("mail: the expected [%s] mailable was queued %d times instead of %d times", name[T](), got, n)
	}
}

// AssertNotQueued fails the test when a mailable of type T was queued
// (for which pred returns true).
func AssertNotQueued[T Mailable](t TB, f *MailFake, pred ...func(T, *Mail) bool) {
	t.Helper()
	if len(Queued(f, pred...)) > 0 {
		t.Errorf("mail: the unexpected [%s] mailable was queued", name[T]())
	}
}

// AssertNotOutgoing fails the test when a mailable of type T was sent
// or queued.
func AssertNotOutgoing[T Mailable](t TB, f *MailFake, pred ...func(T, *Mail) bool) {
	t.Helper()
	AssertNotSent(t, f, pred...)
	AssertNotQueued(t, f, pred...)
}
