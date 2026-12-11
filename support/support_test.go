package support

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/chrono"
)

// recTB records assertion failures so failing assertions can be tested.
type recTB struct {
	errs     []string
	cleanups []func()
}

func (r *recTB) Helper()                        {}
func (r *recTB) Cleanup(f func())               { r.cleanups = append(r.cleanups, f) }
func (r *recTB) Errorf(format string, a ...any) { r.errs = append(r.errs, fmt.Sprintf(format, a...)) }
func (r *recTB) done() {
	for _, f := range slices.Backward(r.cleanups) {
		f()
	}
}

var errBoom = errors.New("boom")

func failUntil(n int) func(int) (int, error) {
	return func(attempt int) (int, error) {
		if attempt > n {
			return attempt, nil
		}
		return 0, errBoom
	}
}

// Source: SupportHelpersTest::testRetry, SupportHelpersTest::testRetryWithCarbonIntervalSleep,
// SupportHelpersTest::testRetryWithAThrowableBase
func TestRetry(t *testing.T) {
	fake := FakeSleep(t)
	got, err := Retry(context.Background(), 2, failUntil(1), SleepFor(100*time.Millisecond))
	if err != nil || got != 2 {
		t.Fatalf("Retry = %d, %v", got, err)
	}
	fake.AssertSleptTimes(t, 1)
	fake.AssertSequence(t, 100*time.Millisecond)
}

// Source: SupportHelpersTest::testRetryWithPassingSleepCallback
func TestRetrySleepCallback(t *testing.T) {
	fake := FakeSleep(t)
	got, err := Retry(context.Background(), 3, failUntil(2), SleepWith(func(attempt int, err error) time.Duration {
		if !errors.Is(err, errBoom) {
			t.Errorf("callback err = %v", err)
		}
		return time.Duration(attempt) * 100 * time.Millisecond
	}))
	if err != nil || got != 3 {
		t.Fatalf("Retry = %d, %v", got, err)
	}
	fake.AssertSleptTimes(t, 2)
	fake.AssertSequence(t, 100*time.Millisecond, 200*time.Millisecond)
}

// Source: SupportHelpersTest::testRetryWithPassingWhenCallback, SupportHelpersTest::testRetryWithFailingWhenCallback
func TestRetryWhen(t *testing.T) {
	fake := FakeSleep(t)
	got, err := Retry(context.Background(), 2, failUntil(1), SleepFor(100*time.Millisecond),
		RetryWhen(func(error) bool { return true }))
	if err != nil || got != 2 {
		t.Fatalf("Retry = %d, %v", got, err)
	}
	fake.AssertSequence(t, 100*time.Millisecond)

	_, err = Retry(context.Background(), 2, failUntil(1), SleepFor(100*time.Millisecond),
		RetryWhen(func(error) bool { return false }))
	if !errors.Is(err, errBoom) {
		t.Fatalf("err = %v", err)
	}
	fake.AssertSleptTimes(t, 1)
}

// Source: SupportHelpersTest::testRetryWithBackoff
func TestRetryBackoff(t *testing.T) {
	fake := FakeSleep(t)
	got, err := Retry(context.Background(), 0, failUntil(3), Backoff(50*time.Millisecond, 100*time.Millisecond, 200*time.Millisecond))
	if err != nil || got != 4 {
		t.Fatalf("Retry = %d, %v", got, err)
	}
	fake.AssertSleptTimes(t, 3)
	fake.AssertSequence(t, 50*time.Millisecond, 100*time.Millisecond, 200*time.Millisecond)
}

func TestRetryExhaustedAndCancelled(t *testing.T) {
	fake := FakeSleep(t)
	calls := 0
	_, err := Retry(context.Background(), 3, func(int) (int, error) { calls++; return 0, errBoom })
	if !errors.Is(err, errBoom) || calls != 3 {
		t.Fatalf("err = %v, calls = %d", err, calls)
	}
	fake.AssertNeverSlept(t)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = Retry(ctx, 3, failUntil(5), SleepFor(time.Second))
	if !errors.Is(err, errBoom) || !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled with sleep: err = %v", err)
	}
	_, err = Retry(ctx, 3, failUntil(5))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled without sleep: err = %v", err)
	}
}

func TestRealSleep(t *testing.T) {
	start := time.Now()
	if err := Sleep(context.Background(), 5*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 5*time.Millisecond {
		t.Error("slept too little")
	}
	if err := Sleep(context.Background(), -time.Second); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if err := Sleep(ctx, time.Minute); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	if err := Sleep(ctx, 0); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("zero sleep on done ctx: err = %v", err)
	}
}

// Source: SleepTest::testItCanFakeSleeping, SleepTest::testItCanAssertSequence,
// SleepTest::testItFailsSequenceAssertion, SleepTest::testAssertSlept, SleepTest::testAssertNeverSlept,
// SleepTest::testItCanAssertNoSleepingOccurred, SleepTest::testItCanAssertSleepCount,
// SleepTest::testSilentlySetsDurationToZeroForNegativeValues
func TestSleepFakeAssertions(t *testing.T) {
	r := &recTB{}
	fake := FakeSleep(r)
	ctx := context.Background()
	fake.AssertNeverSlept(r)
	fake.AssertInsomniac(r)
	_ = Sleep(ctx, time.Second)
	_ = Sleep(ctx, time.Second)
	_ = Sleep(ctx, -time.Second)
	if len(r.errs) != 0 {
		t.Fatalf("unexpected failures: %v", r.errs)
	}
	fake.AssertSlept(r, time.Second, 2)
	fake.AssertSleptTimes(r, 3)
	fake.AssertSequence(r, time.Second, time.Second, 0)
	if len(r.errs) != 0 {
		t.Fatalf("unexpected failures: %v", r.errs)
	}
	fake.AssertSlept(r, time.Second, 1)
	fake.AssertSleptTimes(r, 2)
	fake.AssertSequence(r, time.Second)
	fake.AssertNeverSlept(r)
	fake.AssertInsomniac(r)
	if len(r.errs) != 6 {
		t.Fatalf("expected 6 failures, got %d: %v", len(r.errs), r.errs)
	}
	r.done()
	start := time.Now()
	_ = Sleep(ctx, 2*time.Millisecond)
	if time.Since(start) < 2*time.Millisecond {
		t.Error("fake not removed at cleanup")
	}
}

// Source: SleepTest::testItCanSleepTillGivenTime, SleepTest::testItSleepsForZeroTimeWithNegativeDateTime,
// SleepTest::testItCanSyncCarbon, SleepTest::testItCanRegisterCallbacksToRunInTests
func TestSleepUntilAndSync(t *testing.T) {
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := chrono.NewFake(base)
	ctx := chrono.WithClock(context.Background(), clock)
	var hooked []time.Duration
	fake := FakeSleep(t).SyncClock(clock).WhenSleeping(func(d time.Duration) { hooked = append(hooked, d) })
	_ = SleepUntil(ctx, base.Add(90*time.Second))
	_ = SleepUntil(ctx, base) // now in the past
	fake.AssertSequence(t, 90*time.Second, 0)
	if !clock.Now().Equal(base.Add(90 * time.Second)) {
		t.Errorf("clock = %v", clock.Now())
	}
	if !slices.Equal(hooked, []time.Duration{90 * time.Second, 0}) {
		t.Errorf("hooks saw %v", hooked)
	}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := Sleep(cctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Errorf("fake sleep on cancelled ctx: %v", err)
	}
}

type testCountable struct{ n int }

func (c testCountable) Len() int { return c.n }

type testStringer string

func (s testStringer) String() string { return string(s) }

type testBlanker bool

func (b testBlanker) IsBlank() bool { return bool(b) }

// Source: SupportHelpersTest::testBlank, SupportHelpersTest::testFilled
func TestBlankFilled(t *testing.T) {
	blank := []any{nil, "", "  ", testStringer(""), testStringer("  "), testCountable{}, []any{}, []string{},
		[]byte{}, map[string]any{}, map[string]string{}, testBlanker(true)}
	filled := []any{10, true, false, 0, 0.0, testStringer(" FooBar "), testCountable{1}, []any{1}, "x", testBlanker(false), struct{}{}}
	for _, v := range blank {
		if !Blank(v) || Filled(v) {
			t.Errorf("Blank(%#v) = false", v)
		}
	}
	for _, v := range filled {
		if Blank(v) || !Filled(v) {
			t.Errorf("Blank(%#v) = true", v)
		}
	}
}

// Source: SupportHelpersTest::testTap, SupportHelpersTest::testWith, SupportHelpersTest::testTransform,
// SupportHelpersTest::testTransformDefaultWhenBlank, SupportHelpersTest::testWhen
func TestValueHelpers(t *testing.T) {
	var seen string
	if got := Tap("foo", func(s string) { seen = s }); got != "foo" || seen != "foo" {
		t.Errorf("Tap = %q, seen %q", got, seen)
	}
	if got := With(5, func(n int) int { return n * 2 }); got != 10 {
		t.Errorf("With = %d", got)
	}
	double := func(n int) int { return n * 2 }
	if got := Transform(5, double, -1); got != 10 {
		t.Errorf("Transform = %d", got)
	}
	upper := func(s string) string { return strings.ToUpper(s) }
	if got := Transform("  ", upper, "default"); got != "default" {
		t.Errorf("Transform blank = %q", got)
	}
	if got := When(true, "yes", "no"); got != "yes" {
		t.Errorf("When = %q", got)
	}
	if got := When(false, "yes", "no"); got != "no" {
		t.Errorf("When false = %q", got)
	}
	if got := Unless(false, "yes", "no"); got != "yes" {
		t.Errorf("Unless = %q", got)
	}
}

func TestRescue(t *testing.T) {
	if got := Rescue(func() (int, error) { return 1, nil }, func(error) int { return 2 }); got != 1 {
		t.Errorf("ok = %d", got)
	}
	if got := Rescue(func() (int, error) { return 0, errBoom }, func(error) int { return 2 }); got != 2 {
		t.Errorf("err = %d", got)
	}
	if got := Rescue(func() (int, error) { return 0, errBoom }, nil); got != 0 {
		t.Errorf("nil rescue = %d", got)
	}
	var caught error
	got := Rescue(func() (int, error) { panic(errBoom) }, func(err error) int { caught = err; return 3 })
	var pe *PanicError
	if got != 3 || !errors.As(caught, &pe) || !errors.Is(caught, errBoom) || pe.Error() != "panic: boom" {
		t.Errorf("panic: got %d, caught %v", got, caught)
	}
	got = Rescue(func() (int, error) { panic("text") }, func(err error) int {
		if errors.Unwrap(err) != nil {
			t.Errorf("string panic unwraps to %v", errors.Unwrap(err))
		}
		return 4
	})
	if got != 4 {
		t.Errorf("string panic = %d", got)
	}
}

// Source: SupportOptionalTest::testGetExistItemOnObject, SupportOptionalTest::testIssetExistItemOnNull,
// SupportHelpersTest::testOptional, SupportHelpersTest::testOptionalWithCallback
func TestOption(t *testing.T) {
	s := Some(3)
	if v, ok := s.Get(); !ok || v != 3 || !s.IsSome() || s.IsNone() {
		t.Error("Some broken")
	}
	n := None[int]()
	if _, ok := n.Get(); ok || n.IsSome() || !n.IsNone() {
		t.Error("None broken")
	}
	if n.OrElse(7) != 7 || s.OrElse(7) != 3 {
		t.Error("OrElse broken")
	}
	if n.OrElseGet(func() int { return 8 }) != 8 || s.OrElseGet(func() int { return 8 }) != 3 {
		t.Error("OrElseGet broken")
	}
	if MapOption(s, func(v int) string { return fmt.Sprint(v * 2) }).OrElse("") != "6" {
		t.Error("MapOption Some broken")
	}
	if MapOption(n, func(v int) string { return "x" }).IsSome() {
		t.Error("MapOption None broken")
	}
	if !OptionOf(1, true).IsSome() || OptionOf(1, false).IsSome() {
		t.Error("OptionOf broken")
	}
	v := 9
	if FromPtr(&v).OrElse(0) != 9 || FromPtr[int](nil).IsSome() {
		t.Error("FromPtr broken")
	}
	var zero Option[string]
	if zero.IsSome() {
		t.Error("zero Option is Some")
	}
}

// Source: OnceTest::testResultMemoization, OnceTest::testCallableIsCalledOnce, OnceTest::testFlush,
// OnceTest::testDisable, OnceTest::testMemoizationNullValues
func TestOnce(t *testing.T) {
	var calls atomic.Int32
	f := Once(func() int { return int(calls.Add(1)) })
	first, second := f(), f()
	if first != 1 || second != 1 || calls.Load() != 1 {
		t.Errorf("Once called %d times", calls.Load())
	}
	g := OnceErr(func() (int, error) { calls.Add(1); return 0, errBoom })
	if _, err := g(); !errors.Is(err, errBoom) {
		t.Error("OnceErr lost error")
	}
	_, _ = g()
	if calls.Load() != 2 {
		t.Errorf("OnceErr called %d times", calls.Load()-1)
	}

	var m Memo[string, *int]
	calls.Store(0)
	compute := func() *int { calls.Add(1); return nil }
	first2, second2 := m.Get("a", compute), m.Get("a", compute)
	if first2 != nil || second2 != nil || calls.Load() != 1 {
		t.Errorf("nil value not memoized: %d calls", calls.Load())
	}
	m.Get("b", compute)
	m.Forget("a")
	m.Get("a", compute)
	if calls.Load() != 3 {
		t.Errorf("Forget: %d calls", calls.Load())
	}
	m.Flush()
	m.Get("a", compute)
	m.Disable()
	m.Get("a", compute)
	m.Get("a", compute)
	m.Enable()
	m.Get("a", compute)
	if calls.Load() != 6 {
		t.Errorf("Flush/Disable: %d calls", calls.Load())
	}
}

func TestMemoConcurrent(t *testing.T) {
	var m Memo[int, int]
	var calls atomic.Int32
	done := make(chan int)
	for range 16 {
		go func() {
			done <- m.Get(1, func() int { calls.Add(1); time.Sleep(time.Millisecond); return 42 })
		}()
	}
	for range 16 {
		if v := <-done; v != 42 {
			t.Errorf("got %d", v)
		}
	}
	if calls.Load() != 1 {
		t.Errorf("computed %d times", calls.Load())
	}
}

// Source: LotteryTest::testItCanWin, LotteryTest::testItCanLose, LotteryTest::testItCanReturnValues,
// LotteryTest::testItCanChooseSeveralTimes, LotteryTest::testWithoutSpecifiedClosuresBooleansAreReturned,
// LotteryTest::testItCanWinWithFloat, LotteryTest::testItCanLoseWithFloat
func TestLottery(t *testing.T) {
	win, _ := Odds[string](1, 1)
	win.Winner(func() string { return "win" }).Loser(func() string { return "lose" })
	if got := win.Choose(); got != "win" {
		t.Errorf("1/1 = %q", got)
	}
	lose, _ := Odds[string](0, 1)
	lose.Winner(func() string { return "win" }).Loser(func() string { return "lose" })
	if got := lose.ChooseN(3); !slices.Equal(got, []string{"lose", "lose", "lose"}) {
		t.Errorf("0/1 = %v", got)
	}
	b, _ := Odds[bool](1, 1)
	if !b.Choose() {
		t.Error("default winner is not true")
	}
	b2, _ := Odds[bool](0, 1)
	if b2.Choose() {
		t.Error("default loser is not false")
	}
	z, _ := Odds[int](1, 1)
	if z.Choose() != 0 {
		t.Error("non-bool default is not zero")
	}
	fw, _ := Chance[bool](1)
	fl, _ := Chance[bool](0)
	if !fw.Wins() {
		t.Error("chance 1 lost")
	}
	// rand.Float64 is in [0, 1), so a zero chance can only win on an exact 0.
	losses := 0
	for range 100 {
		if !fl.Wins() {
			losses++
		}
	}
	if losses < 99 {
		t.Errorf("chance 0 won %d times", 100-losses)
	}
}

// Source: LotteryTest::testItThrowsForFloatsOverOne, LotteryTest::testItThrowsForOutOfLessThanOne
func TestLotteryErrors(t *testing.T) {
	if _, err := Chance[bool](1.1); !errors.Is(err, ErrChanceRange) {
		t.Errorf("err = %v", err)
	}
	if _, err := Odds[bool](1, 0); !errors.Is(err, ErrOddsOutOf) {
		t.Errorf("err = %v", err)
	}
}

// Source: LotteryTest::testItCanForceWinningResultInTests, LotteryTest::testItCanForceLosingResultInTests,
// LotteryTest::testItCanForceTheResultViaSequence, LotteryTest::testItCanHandleMissingSequenceItems
func TestLotteryFakes(t *testing.T) {
	l, _ := Odds[bool](1, 1000000)
	t.Run("always win", func(t *testing.T) {
		AlwaysWin(t)
		if !slices.Equal(l.ChooseN(3), []bool{true, true, true}) {
			t.Error("AlwaysWin did not win")
		}
	})
	sure, _ := Odds[bool](1, 1)
	t.Run("always lose", func(t *testing.T) {
		AlwaysLose(t)
		if sure.Choose() {
			t.Error("AlwaysLose won")
		}
	})
	if !sure.Choose() {
		t.Error("fixture not removed")
	}
	t.Run("sequence", func(t *testing.T) {
		FixLottery(t, true, false, true)
		got := append(l.ChooseN(3), sure.Choose())
		if !slices.Equal(got, []bool{true, false, true, true}) {
			t.Errorf("sequence = %v", got)
		}
	})
}

// Source: SupportBenchmarkTest::testMeasure, SupportBenchmarkTest::testValue
func TestMeasure(t *testing.T) {
	d := Measure(func() { time.Sleep(time.Millisecond) }, 2)
	if d < time.Millisecond {
		t.Errorf("Measure = %v", d)
	}
	if Measure(func() {}, 0) < 0 {
		t.Error("negative duration")
	}
	all := MeasureAll(map[string]func(){"a": func() {}, "b": func() {}}, 1)
	if len(all) != 2 {
		t.Errorf("MeasureAll = %v", all)
	}
	v, took := MeasureValue(func() string { time.Sleep(time.Millisecond); return "x" })
	if v != "x" || took < time.Millisecond {
		t.Errorf("MeasureValue = %q, %v", v, took)
	}
}

func TestWithSleeperScopesSleep(t *testing.T) {
	ctx, f := FakeSleepContext(context.Background())
	if err := Sleep(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	f.AssertSleptTimes(t, 1)
	start := time.Now()
	if err := Sleep(context.Background(), time.Millisecond); err != nil || time.Since(start) < time.Millisecond {
		t.Errorf("a context without a sleeper sleeps for real")
	}
	f.AssertSleptTimes(t, 1)
}
