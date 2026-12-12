package redis

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// fakeNow returns a ctx whose clock starts now and the clock: the
// DurationLimiter passes the time to its scripts, so windows decay
// without sleeping (Redis still expires keys in real time).
func fakeNow() (context.Context, *chrono.Fake) {
	f := chrono.NewFake(time.Now().Truncate(time.Second))
	return chrono.WithClock(context.Background(), f), f
}

// Source: DurationLimiterTest::testItLocksTasksWhenNoSlotAvailable,
// testItFailsImmediatelyOrRetriesForAWhileBasedOnAGivenTimeout,
// testItReturnsTheCallbackResult, testBlockReturnsTrueWithoutCallback.
func TestDurationLimiterBlock(t *testing.T) {
	_, c := integration(t)
	ctx, clock := fakeNow()
	var store []int
	run := func(n int) error {
		return NewDurationLimiter(c, "key", 2, 2*time.Second).Block(ctx, 0, time.Millisecond, func(context.Context) error {
			store = append(store, n)
			return nil
		})
	}
	if err := run(1); err != nil {
		t.Fatal(err)
	}
	if err := run(2); err != nil {
		t.Fatal(err)
	}
	if err := run(3); !errors.Is(err, ErrLimiterTimeout) {
		t.Fatalf("third run: %v", err)
	}
	clock.Travel(2*time.Second + time.Millisecond)
	if err := run(3); err != nil {
		t.Fatal(err)
	}
	if len(store) != 3 || store[2] != 3 {
		t.Errorf("store = %v", store)
	}

	boom := errors.New("foo")
	if err := NewDurationLimiter(c, "result", 1, time.Second).Block(ctx, time.Second, time.Millisecond, func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("callback result = %v", err)
	}
	if err := NewDurationLimiter(c, "nocb", 1, time.Second).Block(ctx, time.Second, time.Millisecond, nil); err != nil {
		t.Errorf("block without callback = %v", err)
	}

	// Retrying for a while: the window ends while blocking.
	bg := context.Background()
	l := NewDurationLimiter(c, "retry", 1, time.Second)
	if err := l.Block(bg, 2*time.Second, 10*time.Millisecond, nil); err != nil {
		t.Fatal(err)
	}
	if err := l.Block(bg, 0, time.Millisecond, nil); !errors.Is(err, ErrLimiterTimeout) {
		t.Errorf("immediate: %v", err)
	}
	if err := l.Block(bg, 2*time.Second, 50*time.Millisecond, nil); err != nil {
		t.Errorf("retried: %v", err)
	}
	// A canceled ctx stops blocking.
	cctx, cancel := context.WithCancel(bg)
	cancel()
	if err := l.Block(cctx, 5*time.Second, time.Second, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("canceled: %v", err)
	}
}

// Source: DurationLimiterTest::testAcquireSetsDecaysAtAndRemaining,
// testTooManyAttemptsReportsCorrectly, testClearResetsLimiter,
// testAcquireResetsAfterDecay.
func TestDurationLimiterAcquire(t *testing.T) {
	_, c := integration(t)
	ctx, clock := fakeNow()
	l := NewDurationLimiter(c, "acquire-key", 2, 2*time.Second)
	w, err := l.Acquire(ctx)
	if err != nil || !w.Acquired || w.Remaining != 1 || w.DecaysAt.Before(clock.Now()) {
		t.Fatalf("first acquire = %+v %v", w, err)
	}
	if w, _ = l.Acquire(ctx); !w.Acquired || w.Remaining != 0 {
		t.Errorf("second acquire = %+v", w)
	}
	if w, _ = l.Acquire(ctx); w.Acquired || w.Remaining != 0 {
		t.Errorf("third acquire = %+v", w)
	}

	tm := NewDurationLimiter(c, "too-many-key", 2, time.Second)
	over, w, err := tm.TooManyAttempts(ctx)
	if err != nil || over || w.Remaining != 2 || w.DecaysAt.Unix() < clock.Now().Unix()+1 {
		t.Fatalf("fresh = %v %+v %v", over, w, err)
	}
	_, _ = tm.Acquire(ctx)
	_, _ = tm.Acquire(ctx)
	if over, w, _ = tm.TooManyAttempts(ctx); !over || w.Remaining != 0 {
		t.Errorf("used up = %v %+v", over, w)
	}
	later := chrono.WithClock(context.Background(), chrono.NewFake(clock.Now().Add(1100*time.Millisecond)))
	if over, _, _ = tm.TooManyAttempts(later); over {
		t.Error("still too many after the window")
	}

	cl := NewDurationLimiter(c, "clear-key", 1, 2*time.Second)
	if w, _ := cl.Acquire(ctx); !w.Acquired {
		t.Error("clear: first")
	}
	if w, _ := cl.Acquire(ctx); w.Acquired {
		t.Error("clear: second acquired")
	}
	if err := cl.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if w, _ := cl.Acquire(ctx); !w.Acquired {
		t.Error("clear: not reset")
	}

	rd := NewDurationLimiter(c, "reset-after-decay-key", 1, time.Second)
	_, _ = rd.Acquire(ctx)
	if w, _ := rd.Acquire(ctx); w.Acquired {
		t.Error("decay: second acquired")
	}
	if w, _ := rd.Acquire(later); !w.Acquired || w.Remaining != 0 {
		t.Errorf("decay: after window = %+v", w)
	}

	// The key layout is the source's: a hash under the prefixed name.
	if v, err := c.HGetAll(ctx, c.Key("acquire-key")).Result(); err != nil || v["count"] != "3" || v["start"] == "" || v["end"] == "" {
		t.Errorf("hash = %v %v", v, err)
	}
	if ttl := c.TTL(ctx, c.Key("acquire-key")).Val(); ttl <= 2*time.Second || ttl > 4*time.Second {
		t.Errorf("ttl = %v, want twice the decay", ttl)
	}
}

// Source: DurationLimiterBuilder and ConcurrencyLimiterBuilder through
// Connection::throttle and Connection::funnel; the failure callback gets
// the timeout.
func TestLimiterBuilders(t *testing.T) {
	_, c := integration(t)
	ctx := context.Background()
	ran := 0
	inc := func(context.Context) error { ran++; return nil }
	th := func() error {
		return c.Throttle("t").Allow(1).Every(time.Minute).Block(0).Sleep(time.Millisecond).Then(ctx, inc)
	}
	if err := th(); err != nil {
		t.Fatal(err)
	}
	if err := th(); !errors.Is(err, ErrLimiterTimeout) {
		t.Errorf("second throttle = %v", err)
	}
	handled := errors.New("handled")
	err := Throttle(c, "t").Allow(1).Every(time.Minute).Block(0).Then(ctx, inc, func(err error) error {
		if !errors.Is(err, ErrLimiterTimeout) {
			t.Errorf("failure got %v", err)
		}
		return handled
	})
	if !errors.Is(err, handled) || ran != 1 {
		t.Errorf("failure callback: %v, ran %d", err, ran)
	}

	hold := make(chan struct{})
	inSlot := make(chan struct{})
	go func() {
		_ = c.Funnel("f").Limit(1).ReleaseAfter(time.Minute).Then(ctx, func(context.Context) error {
			close(inSlot)
			<-hold
			return nil
		})
	}()
	<-inSlot
	if err := Funnel(c, "f").Limit(1).Block(0).Sleep(time.Millisecond).Then(ctx, inc); !errors.Is(err, ErrLimiterTimeout) {
		t.Errorf("funnel while held = %v", err)
	}
	close(hold)
	if err := Funnel(c, "f").Limit(1).Block(2*time.Second).Sleep(10*time.Millisecond).Then(ctx, inc); err != nil || ran != 2 {
		t.Errorf("funnel after release = %v, ran %d", err, ran)
	}
}

// Source: ConcurrentLimiterTest::testItLocksTasksWhenNoSlotAvailable,
// testItReleasesLockAfterTaskFinishes, testItReleasesLockIfTaskTookTooLong,
// testItFailsImmediatelyOrRetriesForAWhileBasedOnAGivenTimeout,
// testItFailsAfterRetryTimeout, testItReleasesIfErrorIsThrown.
func TestConcurrencyLimiter(t *testing.T) {
	_, c := integration(t)
	ctx := context.Background()

	// Two slots: two holders run, a third times out.
	l := NewConcurrencyLimiter(c, "key", 2, 5*time.Second)
	var running atomic.Int32
	hold := make(chan struct{})
	var wg sync.WaitGroup
	started := make(chan struct{}, 2)
	for range 2 {
		wg.Go(func() {
			_ = l.Block(ctx, 2*time.Second, 10*time.Millisecond, func(context.Context) error {
				running.Add(1)
				started <- struct{}{}
				<-hold
				return nil
			})
		})
	}
	<-started
	<-started
	if err := l.Block(ctx, 0, time.Millisecond, func(context.Context) error { return nil }); !errors.Is(err, ErrLimiterTimeout) {
		t.Errorf("third holder = %v", err)
	}
	close(hold)
	wg.Wait()
	// Released after the task: slots are free again.
	for range 2 {
		if err := l.Block(ctx, 0, time.Millisecond, func(context.Context) error { return nil }); err != nil {
			t.Errorf("after release = %v", err)
		}
	}

	// A holder that never releases (no callback) frees its slot after
	// releaseAfter.
	short := NewConcurrencyLimiter(c, "short", 1, time.Second)
	if err := short.Block(ctx, 0, time.Millisecond, nil); err != nil {
		t.Fatal(err)
	}
	if err := short.Block(ctx, 0, time.Millisecond, nil); !errors.Is(err, ErrLimiterTimeout) {
		t.Errorf("held slot taken: %v", err)
	}
	if err := short.Block(ctx, 3*time.Second, 100*time.Millisecond, nil); err != nil {
		t.Errorf("expired slot not freed: %v", err)
	}

	// An error releases the slot and is returned.
	boom := errors.New("boom")
	one := NewConcurrencyLimiter(c, "err", 1, time.Minute)
	if err := one.Block(ctx, 0, time.Millisecond, func(context.Context) error { return boom }); !errors.Is(err, boom) {
		t.Errorf("error = %v", err)
	}
	if err := one.Block(ctx, 0, time.Millisecond, func(context.Context) error { return nil }); err != nil {
		t.Errorf("slot kept after error: %v", err)
	}

	// Release only frees the holder's own slot.
	slot, err := one.Acquire(ctx, "owner")
	if err != nil || slot != "err1" {
		t.Fatalf("acquire = %q %v", slot, err)
	}
	_ = one.Release(ctx, slot, "other")
	if s, _ := one.Acquire(ctx, "x"); s != "" {
		t.Error("foreign release freed the slot")
	}
	_ = one.Release(ctx, slot, "owner")
	if s, _ := one.Acquire(ctx, "x"); s != "err1" {
		t.Error("owner release did not free the slot")
	}
}

func TestLuaInt(t *testing.T) {
	for in, want := range map[any]int64{int64(3): 3, "4": 4, "5.9": 5, nil: 0, "x": 0} {
		if got := luaInt(in); got != want {
			t.Errorf("luaInt(%v) = %d", in, got)
		}
	}
	if !hasHashTag("a{b}c") || hasHashTag("a{}b") || hasHashTag("a{b") || hasHashTag("ab") {
		t.Error("HasHashTag")
	}
	if id := randomID(); len(id) != 20 {
		t.Errorf("random id %q", id)
	}
}
