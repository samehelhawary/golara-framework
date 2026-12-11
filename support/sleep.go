package support

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// Sleeper pauses the calling goroutine.
type Sleeper interface {
	// Sleep pauses for d or until ctx is done, returning ctx.Err() in the
	// latter case.
	Sleep(ctx context.Context, d time.Duration) error
}

type realSleeper struct{}

func (realSleeper) Sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type sleeperBox struct{ s Sleeper }

var sleeper atomic.Pointer[sleeperBox]

func init() { sleeper.Store(&sleeperBox{realSleeper{}}) }

// Sleep pauses for d (negative durations count as zero) or until ctx is
// done. It goes through the package sleeper, which [FakeSleep] replaces.
func Sleep(ctx context.Context, d time.Duration) error {
	if contextSleepers.Load() {
		if s, ok := ctx.Value(sleeperKey{}).(Sleeper); ok && s != nil {
			return s.Sleep(ctx, max(d, 0))
		}
	}
	return sleeper.Load().s.Sleep(ctx, max(d, 0))
}

type sleeperKey struct{}

// contextSleepers is set once any context carries a sleeper, so Sleep
// looks in its context only after WithSleeper was ever called.
var contextSleepers atomic.Bool

// WithSleeper returns a copy of ctx in which Sleep uses s instead of the
// package sleeper. Tests use it to fake sleeping for one application
// without touching the process-wide default.
func WithSleeper(ctx context.Context, s Sleeper) context.Context {
	contextSleepers.Store(true)
	return context.WithValue(ctx, sleeperKey{}, s)
}

// FakeSleepContext returns a recorder and a copy of ctx in which Sleep
// records through it, for one test.
func FakeSleepContext(ctx context.Context) (context.Context, *SleepFake) {
	f := &SleepFake{}
	return WithSleeper(ctx, f), f
}

// SleepUntil sleeps until t on the clock in ctx (see chrono.Now). A time in
// the past sleeps for zero.
func SleepUntil(ctx context.Context, t time.Time) error {
	return Sleep(ctx, t.Sub(chrono.Now(ctx)))
}

// SleepFake records sleeps instead of pausing. Create one with [FakeSleep].
type SleepFake struct {
	mu    sync.Mutex
	slept []time.Duration
	clock *chrono.Fake
	hooks []func(time.Duration)
}

// FakeSleep replaces the package sleeper with a recorder until the test ends.
func FakeSleep(t TB) *SleepFake {
	t.Helper()
	f := &SleepFake{}
	prev := sleeper.Swap(&sleeperBox{f})
	t.Cleanup(func() { sleeper.Store(prev) })
	return f
}

// Sleep records d and returns at once, or returns ctx.Err() if ctx is done.
func (f *SleepFake) Sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.slept = append(f.slept, d)
	clock, hooks := f.clock, slices.Clone(f.hooks)
	f.mu.Unlock()
	if clock != nil {
		clock.Travel(d)
	}
	for _, h := range hooks {
		h(d)
	}
	return nil
}

// SyncClock makes every recorded sleep move clock forward by its duration,
// so time appears to pass for code that reads the fake clock.
func (f *SleepFake) SyncClock(clock *chrono.Fake) *SleepFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.clock = clock
	return f
}

// WhenSleeping registers fn to run after each recorded sleep.
func (f *SleepFake) WhenSleeping(fn func(time.Duration)) *SleepFake {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hooks = append(f.hooks, fn)
	return f
}

// Slept returns the recorded durations in order.
func (f *SleepFake) Slept() []time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.slept)
}

// AssertSlept checks that d was slept exactly times times.
func (f *SleepFake) AssertSlept(t TB, d time.Duration, times int) {
	t.Helper()
	n := 0
	for _, s := range f.Slept() {
		if s == d {
			n++
		}
	}
	if n != times {
		t.Errorf("expected to sleep %v %d time(s), slept %d time(s)", d, times, n)
	}
}

// AssertSleptTimes checks the total number of sleeps.
func (f *SleepFake) AssertSleptTimes(t TB, n int) {
	t.Helper()
	if got := len(f.Slept()); got != n {
		t.Errorf("expected %d sleep(s), found %d", n, got)
	}
}

// AssertSequence checks that the sleeps happened in exactly this order.
func (f *SleepFake) AssertSequence(t TB, seq ...time.Duration) {
	t.Helper()
	if got := f.Slept(); !slices.Equal(got, seq) {
		t.Errorf("expected sleep sequence %v, got %v", seq, got)
	}
}

// AssertNeverSlept checks that Sleep was never called.
func (f *SleepFake) AssertNeverSlept(t TB) {
	t.Helper()
	if got := f.Slept(); len(got) > 0 {
		t.Errorf("expected no sleeping, found %d sleep(s): %v", len(got), got)
	}
}

// AssertInsomniac checks that every sleep, if any, was for zero.
func (f *SleepFake) AssertInsomniac(t TB) {
	t.Helper()
	for _, d := range f.Slept() {
		if d != 0 {
			t.Errorf("unexpected sleep of %v", d)
		}
	}
}
