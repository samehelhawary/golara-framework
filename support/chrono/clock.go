package chrono

import (
	"context"
	"sync"
	"sync/atomic"
	"time"
)

// Clock tells the current time.
type Clock interface {
	Now() time.Time
}

// System returns the real wall clock.
func System() Clock { return systemClock{} }

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

type clockBox struct{ c Clock }

var defaultClock atomic.Pointer[clockBox]

func init() { defaultClock.Store(&clockBox{System()}) }

// Default returns the process-wide default clock.
func Default() Clock { return defaultClock.Load().c }

// TB is the part of testing.TB that [SetDefault] needs.
type TB interface {
	Helper()
	Cleanup(func())
}

// SetDefault replaces the process-wide default clock until the test ends.
// Tests that call it must not run in parallel with tests that read the
// default clock.
func SetDefault(t TB, c Clock) {
	t.Helper()
	prev := defaultClock.Swap(&clockBox{c})
	t.Cleanup(func() { defaultClock.Store(prev) })
}

type clockKey struct{}

// WithClock returns a context carrying c, which [Now] prefers over the
// default clock.
func WithClock(ctx context.Context, c Clock) context.Context {
	return context.WithValue(ctx, clockKey{}, c)
}

// ClockFrom returns the clock carried by ctx, or the default clock.
func ClockFrom(ctx context.Context) Clock {
	if ctx != nil {
		if c, ok := ctx.Value(clockKey{}).(Clock); ok {
			return c
		}
	}
	return Default()
}

// HasClock reports whether ctx carries a clock set with [WithClock].
func HasClock(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	_, ok := ctx.Value(clockKey{}).(Clock)
	return ok
}

// Now returns the current time from the clock in ctx, or the default clock.
func Now(ctx context.Context) time.Time { return ClockFrom(ctx).Now() }

// Fake is a controllable clock for tests. It starts frozen; [Fake.Resume]
// lets it tick with real time from its current reading. It is safe for
// concurrent use.
type Fake struct {
	mu     sync.Mutex
	now    time.Time
	anchor time.Time // real time at which now was set, when ticking
	ticks  bool
}

// NewFake returns a frozen fake clock reading t.
func NewFake(t time.Time) *Fake { return &Fake{now: t} }

// Now returns the fake time.
func (f *Fake) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.read()
}

func (f *Fake) read() time.Time {
	if f.ticks {
		return f.now.Add(time.Since(f.anchor))
	}
	return f.now
}

// Set moves the clock to t.
func (f *Fake) Set(t time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now, f.anchor = t, time.Now()
}

// TravelTo is an alias of [Fake.Set].
func (f *Fake) TravelTo(t time.Time) { f.Set(t) }

// Travel moves the clock by d (backwards when negative) and returns the new
// reading.
func (f *Fake) Travel(d time.Duration) time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now, f.anchor = f.read().Add(d), time.Now()
	return f.now
}

// Freeze stops the clock at its current reading and returns it.
func (f *Fake) Freeze() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.now, f.ticks = f.read(), false
	return f.now
}

// Resume lets the clock tick with real time from its current reading.
func (f *Fake) Resume() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.ticks {
		f.anchor, f.ticks = time.Now(), true
	}
}
