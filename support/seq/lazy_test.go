package seq

import (
	"context"
	"iter"
	"slices"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

// counted wraps s and counts the items pulled from it, the equivalent of the
// source's CountsEnumerations trait.
func counted[T any](s iter.Seq[T], n *int) iter.Seq[T] {
	return func(yield func(T) bool) {
		for v := range s {
			*n++
			if !yield(v) {
				return
			}
		}
	}
}

// Source: SupportLazyCollectionIsLazyTest (the assertEnumerates cases).
// Every case runs over TimesInt(100), like assertEnumerates; "once" cases
// over TimesInt(10) expect exactly 10 pulls.
func TestIsLazy(t *testing.T) {
	isEven := func(v int) bool { return v%2 == 0 }
	tests := []struct {
		name string
		src  int // size of the counted source: 100 or 10
		run  func(s iter.Seq[int])
		want int
	}{
		// Source: testMakeWithLazyCollectionIsLazy, and the "does not enumerate"
		// half of every *IsLazy test: building a chain pulls nothing.
		{"building a chain", 100, func(s iter.Seq[int]) {
			_ = Map(Filter(Skip(Take(s, 10), 2), isEven), func(v int) int { return v })
		}, 0},
		// Source: testEagerEnumeratesOnce
		{"Eager", 10, func(s iter.Seq[int]) { e := Eager(s); Count(e); Collect(e) }, 10},
		// Source: testChunkIsLazy
		{"Chunk", 100, func(s iter.Seq[int]) { Collect(Take(Chunk(s, 5), 3)) }, 15},
		// Source: testConcatIsLazy is TestConcatIsLazy below.
		// Source: testContainsIsLazy
		{"Contains", 100, func(s iter.Seq[int]) { Contains(s, 5) }, 5},
		// Source: testCountEnumeratesOnce
		{"Count", 10, func(s iter.Seq[int]) { Count(s) }, 10},
		// Source: testEachIsLazy
		{"Each", 100, func(s iter.Seq[int]) { Each(s, func(v int) bool { return v < 5 }) }, 5},
		// Source: testEveryIsLazy
		{"Every", 100, func(s iter.Seq[int]) { Every(s, func(v int) bool { return v == 1 }) }, 2},
		// Source: testFilterIsLazy
		{"Filter", 10, func(s iter.Seq[int]) { Collect(Filter(s, func(v int) bool { return v > 5 })) }, 10},
		// Source: testFirstIsLazy
		{"First", 100, func(s iter.Seq[int]) { First(s) }, 1},
		{"FirstFunc", 100, func(s iter.Seq[int]) { FirstFunc(s, func(v int) bool { return v == 2 }) }, 2},
		// Source: testFindFirstOrFailIsLazy
		{"FirstOrFail", 100, func(s iter.Seq[int]) { _, _ = FirstOrFail(s, nil) }, 1},
		{"FirstOrFail missing", 100, func(s iter.Seq[int]) { _, _ = FirstOrFail(s, func(v int) bool { return v == 101 }) }, 100},
		{"FirstOrFail even", 100, func(s iter.Seq[int]) { _, _ = FirstOrFail(s, isEven) }, 2},
		// Source: testImplodeEnumeratesOnce
		{"Implode", 10, func(s iter.Seq[int]) { Implode(Map(s, func(int) string { return "x" }), ",") }, 10},
		// Source: testIsEmptyIsLazy / testIsNotEmptyIsLazy
		{"IsEmpty", 100, func(s iter.Seq[int]) { IsEmpty(s) }, 1},
		{"IsNotEmpty", 100, func(s iter.Seq[int]) { IsNotEmpty(s) }, 1},
		// Source: testContainsOneItemIsLazy / testHasManyIsLazy
		{"ContainsOneItem", 100, func(s iter.Seq[int]) { ContainsOneItem(s) }, 2},
		{"ContainsManyItems", 100, func(s iter.Seq[int]) { ContainsManyItems(s) }, 2},
		// Source: testHasSoleIsLazy
		{"HasSole", 100, func(s iter.Seq[int]) { HasSole(s, nil) }, 2},
		// Source: testLastEnumeratesOnce
		{"Last", 10, func(s iter.Seq[int]) { Last(s) }, 10},
		// Source: testMapIsLazy
		{"Map", 100, func(s iter.Seq[int]) { Collect(Take(Map(s, func(v int) int { return v + 1 }), 2)) }, 2},
		// Source: testMaxEnumeratesOnce / testMinEnumeratesOnce / testSumEnumeratesOnce / testAvgEnumeratesOnce
		{"Max", 10, func(s iter.Seq[int]) { Max(s) }, 10},
		{"Min", 10, func(s iter.Seq[int]) { Min(s) }, 10},
		{"Sum", 10, func(s iter.Seq[int]) { Sum(s) }, 10},
		{"Avg", 10, func(s iter.Seq[int]) { Avg(s) }, 10},
		// Source: testNthIsLazy
		{"Nth", 100, func(s iter.Seq[int]) { Collect(Take(Nth(s, 5, 0), 3)) }, 11},
		// Source: testPadIsLazy
		{"Pad", 10, func(s iter.Seq[int]) { Collect(Pad(s, 20, 0)) }, 10},
		{"Pad negative", 10, func(s iter.Seq[int]) { Collect(Pad(s, -20, 0)) }, 10},
		// Source: testReduceIsLazy
		{"Reduce", 10, func(s iter.Seq[int]) { Reduce(s, 0, func(a, v int) int { return a + v }) }, 10},
		// Source: testRejectIsLazy
		{"Reject", 10, func(s iter.Seq[int]) { Collect(Reject(s, isEven)) }, 10},
		// Source: testSearchIsLazy
		{"Search", 100, func(s iter.Seq[int]) { Index(s, 5) }, 5},
		{"Search missing", 10, func(s iter.Seq[int]) { Index(s, -1) }, 10},
		// Source: testSkipIsLazy
		{"Skip", 100, func(s iter.Seq[int]) { Collect(Take(Skip(s, 10), 2)) }, 12},
		// Source: testSkipUntilIsLazy
		{"SkipUntil", 100, func(s iter.Seq[int]) { First(SkipUntil(s, func(v int) bool { return v == 10 })) }, 10},
		// Source: testSkipWhileIsLazy
		{"SkipWhile one", 100, func(s iter.Seq[int]) { First(SkipWhile(s, func(v int) bool { return v == 1 })) }, 2},
		{"SkipWhile", 100, func(s iter.Seq[int]) { First(SkipWhile(s, func(v int) bool { return v < 10 })) }, 10},
		// Source: testSliceIsLazy
		{"Slice offset", 100, func(s iter.Seq[int]) { Collect(Take(Slice(s, 2, -1), 2)) }, 4},
		{"Slice offset length", 100, func(s iter.Seq[int]) { Collect(Slice(s, 2, 2)) }, 4},
		{"Slice negative", 10, func(s iter.Seq[int]) { Collect(Slice(s, -2, 2)) }, 10},
		// Source: testSlidingIsLazy
		{"Sliding take 1", 100, func(s iter.Seq[int]) { Collect(Take(Sliding(s, 2, 1), 1)) }, 2},
		{"Sliding take 2", 100, func(s iter.Seq[int]) { Collect(Take(Sliding(s, 2, 1), 2)) }, 3},
		{"Sliding 3,5", 100, func(s iter.Seq[int]) { Collect(Take(Sliding(s, 3, 5), 3)) }, 13},
		{"Sliding all", 10, func(s iter.Seq[int]) { Collect(Sliding(s, 2, 1)) }, 10},
		// Source: testSoleIsLazy
		{"Sole many", 100, func(s iter.Seq[int]) { _, _ = Sole(s, nil) }, 2},
		{"Sole one", 10, func(s iter.Seq[int]) { _, _ = Sole(s, func(v int) bool { return v == 1 }) }, 10},
		{"Sole even", 100, func(s iter.Seq[int]) { _, _ = Sole(s, isEven) }, 4},
		// Source: testSomeIsLazy
		{"Some", 100, func(s iter.Seq[int]) { Some(s, func(v int) bool { return v == 5 }) }, 5},
		{"Some none", 10, func(s iter.Seq[int]) { Some(s, func(int) bool { return false }) }, 10},
		// Source: testTakeIsLazy
		{"Take", 100, func(s iter.Seq[int]) { Collect(Take(s, 10)) }, 10},
		// Source: testTakeUntilIsLazy
		{"TakeUntil", 100, func(s iter.Seq[int]) { Collect(TakeUntil(s, func(v int) bool { return v == 10 })) }, 10},
		// Source: testTakeWhileIsLazy
		{"TakeWhile zero", 100, func(s iter.Seq[int]) { Collect(TakeWhile(s, func(v int) bool { return v == 0 })) }, 1},
		{"TakeWhile", 100, func(s iter.Seq[int]) { Collect(TakeWhile(s, func(v int) bool { return v < 10 })) }, 10},
		// Source: testTapEachIsLazy
		{"TapEach", 10, func(s iter.Seq[int]) { Collect(TapEach(s, func(int) {})) }, 10},
		// Source: testUniqueIsLazy
		{"Unique", 10, func(s iter.Seq[int]) { Collect(Unique(s)) }, 10},
		// Source: testValuesIsLazy / testKeysIsLazy
		{"Enumerate+Values", 100, func(s iter.Seq[int]) { Collect(Take(Values(Enumerate(s)), 3)) }, 3},
		{"Keys", 100, func(s iter.Seq[int]) { Collect(Take(Keys(Enumerate(s)), 3)) }, 3},
		// Source: testKeyByIsLazy
		{"KeyBy", 100, func(s iter.Seq[int]) { Collect(Take(Values(KeyBy(s, func(v int) int { return v })), 3)) }, 3},
		// Source: testMapWithKeysIsLazy
		{"MapWithKeys", 100, func(s iter.Seq[int]) {
			Collect(Take(Keys(MapWithKeys(s, func(v int) (int, int) { return v, v })), 3))
		}, 3},
		// Source: testFlipIsLazy
		{"Flip", 100, func(s iter.Seq[int]) { Collect(Take(Keys(Flip(Enumerate(s))), 2)) }, 2},
		// Source: testHasIsLazy / testHasAnyIsLazy / testGetIsLazy
		{"HasKey", 100, func(s iter.Seq[int]) { HasKey(Enumerate(s), 4) }, 5},
		{"HasAnyKey", 100, func(s iter.Seq[int]) { HasAnyKey(Enumerate(s), 4, 50) }, 5},
		{"Get", 100, func(s iter.Seq[int]) { Get(Enumerate(s), 4) }, 5},
		// Source: testForPageIsLazy
		{"ForPage", 100, func(s iter.Seq[int]) { Collect(ForPage(s, 2, 10)) }, 20},
		// Source: testRememberIsLazy
		{"Remember all twice", 10, func(s iter.Seq[int]) { r := Remember(s); Collect(r.All()); Collect(r.All()) }, 10},
		{"Remember take twice", 100, func(s iter.Seq[int]) {
			r := Remember(s)
			defer r.Stop()
			Collect(Take(r.All(), 5))
			Collect(Take(r.All(), 5))
		}, 5},
		// Source: testCountByIsLazy
		{"CountBy", 10, func(s iter.Seq[int]) { CountBy(s, isEven) }, 10},
		// Source: testJoinIsLazy
		{"Join", 10, func(s iter.Seq[int]) { Join(Map(s, func(int) string { return "x" }), ",", " and ") }, 10},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			n := 0
			tt.run(counted(TimesInt(tt.src), &n))
			if n != tt.want {
				t.Errorf("pulled %d items, want %d", n, tt.want)
			}
		})
	}
}

// Source: SupportLazyCollectionIsLazyTest::testChunkWhileIsLazy
func TestChunkWhileIsLazy(t *testing.T) {
	same := func(v string, chunk []string) bool { return v == chunk[len(chunk)-1] }
	n := 0
	src := counted(Of("A", "A", "B", "B", "C", "C", "C"), &n)
	_ = ChunkWhile(src, same)
	if n != 0 {
		t.Fatalf("building pulled %d", n)
	}
	First(ChunkWhile(src, same))
	if n != 3 {
		t.Errorf("First pulled %d, want 3", n)
	}
	n = 0
	Collect(ChunkWhile(src, same))
	if n != 7 {
		t.Errorf("Collect pulled %d, want 7", n)
	}
}

// Source: SupportLazyCollectionIsLazyTest::testCollapseIsLazy, testFlatMapIsLazy
func TestFlatMapIsLazy(t *testing.T) {
	n := 0
	src := counted(Of(1, 2, 3, 4, 5), &n)
	Collect(Take(FlatMap(src, func(v int) []int { return Collect(Range(1, v)) }), 5))
	if n != 3 {
		t.Errorf("pulled %d, want 3", n)
	}
	n = 0
	Collect(Take(Collapse(Map(src, func(v int) []int { return []int{v, v} })), 3))
	if n != 2 {
		t.Errorf("Collapse pulled %d, want 2", n)
	}
}

// Source: SupportLazyCollectionIsLazyTest::testConcatIsLazy
func TestConcatIsLazy(t *testing.T) {
	var a, b int
	first := counted(Of(1, 2), &a)
	second := counted(Of(1, 2), &b)
	Collect(Take(Concat(first, second), 2))
	if a != 2 || b != 0 {
		t.Errorf("take 2: pulled %d and %d, want 2 and 0", a, b)
	}
	a, b = 0, 0
	Collect(Take(Concat(first, second), 3))
	if a != 2 || b != 1 {
		t.Errorf("take 3: pulled %d and %d, want 2 and 1", a, b)
	}
}

// Source: SupportLazyCollectionIsLazyTest::testZipIsLazy
func TestZipIsLazy(t *testing.T) {
	var a, b int
	first := counted(Of(1, 2), &a)
	second := counted(Of(1, 2), &b)
	_ = Zip(first, second)
	if a != 0 || b != 0 {
		t.Fatal("building Zip pulled items")
	}
	for range Zip(first, second) {
		break
	}
	if a != 1 || b != 1 {
		t.Errorf("pulled %d and %d, want 1 and 1", a, b)
	}
}

// Source: SupportLazyCollectionIsLazyTest::testMultiplyIsLazy
func TestMultiplyIsLazy(t *testing.T) {
	n := 0
	Collect(Take(Multiply(counted(TimesInt(10), &n), 3), 15))
	if n != 15 {
		t.Errorf("pulled %d, want 15", n)
	}
}

// Source: SupportLazyCollectionIsLazyTest::testTimesIsLazy, testRangeIsLazy
func TestInfiniteSourcesStopEarly(t *testing.T) {
	n := 0
	if got := Collect(Take(counted(TimesInt(-1), &n), 2)); !slices.Equal(got, []int{1, 2}) || n != 2 {
		t.Errorf("Times(INF): got %v after %d pulls", got, n)
	}
	n = 0
	if got := Collect(Take(counted(Range(10, 1000), &n), 5)); !slices.Equal(got, []int{10, 11, 12, 13, 14}) || n != 5 {
		t.Errorf("Range: got %v after %d pulls", got, n)
	}

	calls := 0
	gen := Generate(func() int { calls++; return calls })
	chain := Take(Filter(Map(gen, func(v int) int { return v * 3 }), func(v int) bool { return v%2 == 0 }), 4)
	if got := Collect(chain); !slices.Equal(got, []int{6, 12, 18, 24}) || calls != 8 {
		t.Errorf("Generate chain: got %v after %d calls", got, calls)
	}
	calls = 0
	for v := range Repeat(1, -1) {
		calls += v
		if calls == 3 {
			break
		}
	}
	if calls != 3 {
		t.Error("Repeat(-1) did not stop on break")
	}
}

// Source: SupportLazyCollectionIsLazyTest::testThrottleIsLazy, testWithHeartbeatIsLazy,
// testTakeUntilTimeoutIsLazy
func TestTimingAdaptersAreLazy(t *testing.T) {
	support.FakeSleep(t)
	ctx := context.Background()

	n := 0
	Collect(Take(Throttle(ctx, counted(TimesInt(100), &n), time.Second), 5))
	if n != 5 {
		t.Errorf("Throttle pulled %d, want 5", n)
	}

	n = 0
	Collect(WithHeartbeat(ctx, counted(TimesInt(10), &n), time.Second, func() {}))
	if n != 10 {
		t.Errorf("WithHeartbeat pulled %d, want 10", n)
	}

	deadline := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := chrono.NewFake(deadline)
	tctx := chrono.WithClock(ctx, clock)
	n = 0
	Collect(TakeUntilTimeout(tctx, counted(TimesInt(100), &n), deadline, nil))
	if n != 0 {
		t.Errorf("expired deadline pulled %d, want 0", n)
	}

	clock.Set(deadline.Add(-time.Minute))
	n = 0
	src := TapEach(counted(TimesInt(100), &n), func(int) { clock.Set(deadline) })
	Collect(TakeUntilTimeout(tctx, src, deadline, nil))
	if n != 1 {
		t.Errorf("deadline reached on first item: pulled %d, want 1", n)
	}

	clock.Set(deadline.Add(-time.Minute))
	n = 0
	Collect(TakeUntilTimeout(tctx, counted(TimesInt(100), &n), deadline, nil))
	if n != 100 {
		t.Errorf("deadline not reached: pulled %d, want 100", n)
	}
}
