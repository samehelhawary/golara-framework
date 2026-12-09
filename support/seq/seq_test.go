package seq

import (
	"context"
	"errors"
	"io"
	"iter"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support"
	"github.com/samehelhawary/golara-framework/support/chrono"
)

func eq[T comparable](t *testing.T, name string, got, want []T) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Errorf("%s = %v, want %v", name, got, want)
	}
}

// Source: SupportLazyCollectionTest::testCanCreateEmptyCollection,
// testCanCreateCollectionFromArray, testCanCreateCollectionFromGeneratorFunction
func TestConstructors(t *testing.T) {
	eq(t, "Empty", Collect(Empty[int]()), nil)
	eq(t, "Of", Collect(Of(1, 2, 3)), []int{1, 2, 3})
	eq(t, "FromSlice", Collect(FromSlice([]string{"a", "b"})), []string{"a", "b"})
	eq(t, "Range up", Collect(Range(1, 4)), []int{1, 2, 3, 4})
	eq(t, "Range down", Collect(Range(3, 1)), []int{3, 2, 1})
	eq(t, "Range one", Collect(Range(uint8(255), 255)), []uint8{255})
	eq(t, "Range to max", Collect(Range(int8(125), 127)), []int8{125, 126, 127})
	eq(t, "Times", Collect(Times(3, func(i int) int { return i * 10 })), []int{10, 20, 30})
	eq(t, "TimesInt 0", Collect(TimesInt(0)), nil)
	eq(t, "Repeat", Collect(Repeat("x", 3)), []string{"x", "x", "x"})
	eq(t, "Eager", Collect(Eager(Of(1, 2))), []int{1, 2})
	for range Range(1, 5) {
		break // stopping early must be safe
	}
	for range Range(5, 1) {
		break
	}
}

func TestLines(t *testing.T) {
	var got []string
	for line, err := range Lines(strings.NewReader("a\r\nb\n\nc")) {
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, line)
	}
	eq(t, "Lines", got, []string{"a", "b", "", "c"})

	for line, err := range Lines(strings.NewReader("first\nsecond")) {
		if line != "first" || err != nil {
			t.Errorf("first line = %q", line)
		}
		break
	}

	boom := errors.New("boom")
	var lastErr error
	for _, err := range Lines(io.MultiReader(strings.NewReader("ok\n"), errReader{boom})) {
		lastErr = err
	}
	if !errors.Is(lastErr, boom) {
		t.Errorf("read error = %v, want boom", lastErr)
	}
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }

func TestTransforms(t *testing.T) {
	isOdd := func(v int) bool { return v%2 == 1 }
	eq(t, "Map", Collect(Map(Of(1, 2), func(v int) string { return strings.Repeat("a", v) })), []string{"a", "aa"})
	eq(t, "Filter", Collect(Filter(Of(1, 2, 3, 4), isOdd)), []int{1, 3})
	eq(t, "Reject", Collect(Reject(Of(1, 2, 3, 4), isOdd)), []int{2, 4})
	eq(t, "FlatMap", Collect(FlatMap(Of(1, 2), func(v int) []int { return []int{v, v * 10} })), []int{1, 10, 2, 20})
	eq(t, "Collapse", Collect(Collapse(Of([]int{1}, nil, []int{2, 3}))), []int{1, 2, 3})
	eq(t, "Concat", Collect(Concat(Of(1), Empty[int](), Of(2, 3))), []int{1, 2, 3})
	eq(t, "Multiply", Collect(Multiply(Of(1, 2), 2)), []int{1, 2, 1, 2})
	eq(t, "Multiply 0", Collect(Multiply(Of(1, 2), 0)), nil)
	eq(t, "Take", Collect(Take(Of(1, 2, 3), 2)), []int{1, 2})
	eq(t, "Take 0", Collect(Take(Of(1, 2, 3), 0)), nil)
	eq(t, "Take more", Collect(Take(Of(1, 2), 5)), []int{1, 2})
	eq(t, "TakeWhile", Collect(TakeWhile(Of(1, 2, 3, 1), func(v int) bool { return v < 3 })), []int{1, 2})
	eq(t, "TakeUntil", Collect(TakeUntil(Of(1, 2, 3, 1), func(v int) bool { return v == 3 })), []int{1, 2})
	eq(t, "Skip", Collect(Skip(Of(1, 2, 3), 2)), []int{3})
	eq(t, "SkipWhile", Collect(SkipWhile(Of(1, 2, 3, 1), func(v int) bool { return v < 3 })), []int{3, 1})
	eq(t, "SkipUntil", Collect(SkipUntil(Of(1, 2, 3, 1), func(v int) bool { return v == 2 })), []int{2, 3, 1})
	eq(t, "Slice", Collect(Slice(Of(1, 2, 3, 4, 5), 1, 2)), []int{2, 3})
	eq(t, "Slice open", Collect(Slice(Of(1, 2, 3), 1, -1)), []int{2, 3})
	eq(t, "Slice negative", Collect(Slice(Of(1, 2, 3, 4, 5), -2, -1)), []int{4, 5})
	eq(t, "Slice negative length", Collect(Slice(Of(1, 2, 3, 4, 5), -3, 1)), []int{3})
	eq(t, "Slice past start", Collect(Slice(Of(1, 2), -5, 1)), []int{1})
	eq(t, "ForPage", Collect(ForPage(Range(1, 9), 2, 3)), []int{4, 5, 6})
	eq(t, "ForPage 0", Collect(ForPage(Range(1, 9), 0, 3)), []int{1, 2, 3})
	// Source: SupportCollectionTest::testNth (shared with the lazy collection)
	eq(t, "Nth", Collect(Nth(Of("a", "b", "c", "d", "e", "f"), 4, 0)), []string{"a", "e"})
	eq(t, "Nth offset", Collect(Nth(Of("a", "b", "c", "d", "e", "f"), 4, 1)), []string{"b", "f"})
	eq(t, "Nth step 1 offset 3", Collect(Nth(Of("a", "b", "c", "d", "e", "f"), 1, 3)), []string{"d", "e", "f"})
	eq(t, "Pad", Collect(Pad(Of(1, 2), 4, 0)), []int{1, 2, 0, 0})
	eq(t, "Pad short", Collect(Pad(Of(1, 2, 3), 2, 0)), []int{1, 2, 3})
	eq(t, "Pad negative", Collect(Pad(Of(1, 2), -4, 0)), []int{0, 0, 1, 2})
	eq(t, "Unique", Collect(Unique(Of(1, 2, 1, 3, 2))), []int{1, 2, 3})
	eq(t, "UniqueBy", Collect(UniqueBy(Of("apple", "avocado", "banana"), func(s string) byte { return s[0] })), []string{"apple", "banana"})
}

// Source: SupportLazyCollectionTest::testUniqueDoubleEnumeration
func TestUniqueDoubleEnumeration(t *testing.T) {
	s := Unique(TimesInt(2))
	Collect(s)
	eq(t, "second run", Collect(s), []int{1, 2})
}

func TestPanicsOnBadArguments(t *testing.T) {
	for name, fn := range map[string]func(){
		"Nth step":     func() { Nth(Of(1), 0, 0) },
		"Sliding size": func() { Sliding(Of(1), 0, 1) },
		"Sliding step": func() { Sliding(Of(1), 1, 0) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Error("did not panic")
				}
			}()
			fn()
		})
	}
}

func TestMapErr(t *testing.T) {
	bad := errors.New("bad")
	var got []int
	var gotErr error
	for v, err := range MapErr(Of(1, 2, 3, 4), func(v int) (int, error) {
		if v == 3 {
			return 0, bad
		}
		return v * 2, nil
	}) {
		if err != nil {
			gotErr = err
			continue
		}
		got = append(got, v)
	}
	eq(t, "MapErr", got, []int{2, 4})
	if !errors.Is(gotErr, bad) {
		t.Errorf("err = %v", gotErr)
	}
	for _, err := range MapErr(Of(1, 2), func(v int) (int, error) { return v, nil }) {
		if err != nil {
			t.Fatal(err)
		}
		break
	}
}

func TestWindows(t *testing.T) {
	// Source: SupportCollectionTest::testChunk (shared behaviour)
	if got := Collect(Chunk(Range(1, 10), 3)); len(got) != 4 || !slices.Equal(got[3], []int{10}) {
		t.Errorf("Chunk = %v", got)
	}
	if got := Collect(Chunk(Of(1, 2), 0)); got != nil {
		t.Errorf("Chunk(0) = %v", got)
	}
	chunks := Collect(Chunk(Range(1, 4), 2))
	chunks[0][0] = 99 // each chunk is its own slice
	if chunks[1][0] != 3 {
		t.Error("chunks share memory")
	}

	// Source: SupportCollectionTest::testChunkWhileOnEqualElements
	same := func(v string, chunk []string) bool { return v == chunk[len(chunk)-1] }
	got := Collect(ChunkWhile(Of("A", "A", "B", "B", "C", "C", "C"), same))
	if len(got) != 3 || !slices.Equal(got[2], []string{"C", "C", "C"}) {
		t.Errorf("ChunkWhile = %v", got)
	}
	// Source: SupportCollectionTest::testChunkWhileOnContiguouslyIncreasingIntegers
	inc := func(v int, chunk []int) bool { return v == chunk[len(chunk)-1]+1 }
	got2 := Collect(ChunkWhile(Of(1, 4, 9, 10, 11, 12, 15, 16, 19, 20, 21), inc))
	if len(got2) != 5 || !slices.Equal(got2[2], []int{9, 10, 11, 12}) {
		t.Errorf("ChunkWhile increasing = %v", got2)
	}
	if Collect(ChunkWhile(Empty[int](), inc)) != nil {
		t.Error("ChunkWhile of empty yielded")
	}

	// Source: SupportCollectionTest::testSliding (shared behaviour)
	tests := []struct {
		size, step int
		want       [][]int
	}{
		{2, 1, [][]int{{1, 2}, {2, 3}, {3, 4}, {4, 5}}},
		{3, 1, [][]int{{1, 2, 3}, {2, 3, 4}, {3, 4, 5}}},
		{2, 2, [][]int{{1, 2}, {3, 4}}},
		{3, 2, [][]int{{1, 2, 3}, {3, 4, 5}}},
		{2, 3, [][]int{{1, 2}, {4, 5}}},
		{6, 1, nil},
	}
	for _, tt := range tests {
		got := Collect(Sliding(Range(1, 5), tt.size, tt.step))
		if !slices.EqualFunc(got, tt.want, slices.Equal[[]int]) {
			t.Errorf("Sliding(%d, %d) = %v, want %v", tt.size, tt.step, got, tt.want)
		}
	}
}

// Source: SupportLazyCollectionTest::testRemember
func TestRemember(t *testing.T) {
	source := []int{1, 2, 3, 4}
	r := Remember(Seq(func(yield func(int) bool) {
		for _, v := range source {
			if !yield(v) {
				return
			}
		}
	}))
	eq(t, "first run", Collect(r.All()), []int{1, 2, 3, 4})
	source = nil
	eq(t, "second run", Collect(r.All()), []int{1, 2, 3, 4})
	r.Stop() // safe after the source is exhausted
}

// Seq converts a function literal to an iter.Seq, for readability in tests.
func Seq[T any](fn func(yield func(T) bool)) iter.Seq[T] { return fn }

// Source: SupportLazyCollectionTest::testRememberWithTwoRunners
func TestRememberWithTwoRunners(t *testing.T) {
	r := Remember(Of(1, 2, 3, 4))
	defer r.Stop()
	nextA, stopA := iter.Pull(r.All())
	defer stopA()
	nextB, stopB := iter.Pull(r.All())
	defer stopB()

	steps := []struct {
		advance string
		wantA   int
		wantB   int
	}{
		{"", 1, 1}, {"b", 1, 2}, {"b", 1, 3}, {"a", 2, 3}, {"a", 3, 3}, {"a", 4, 3}, {"b", 4, 4},
	}
	a, _ := nextA()
	b, _ := nextB()
	for i, s := range steps {
		switch s.advance {
		case "a":
			a, _ = nextA()
		case "b":
			b, _ = nextB()
		}
		if a != s.wantA || b != s.wantB {
			t.Fatalf("step %d: a=%d b=%d, want %d %d", i, a, b, s.wantA, s.wantB)
		}
	}
}

func TestRememberStopAndCleanup(t *testing.T) {
	pulled := 0
	r := Remember(counted(TimesInt(-1), &pulled))
	eq(t, "take", Collect(Take(r.All(), 3)), []int{1, 2, 3})
	r.Stop()
	eq(t, "after stop", Collect(r.All()), []int{1, 2, 3})
	if pulled != 3 {
		t.Errorf("pulled %d, want 3", pulled)
	}

	// An abandoned Remembered releases its paused source when collected.
	func() {
		r := Remember(TimesInt(-1))
		Collect(Take(r.All(), 2))
	}()
	runtime.GC()
}

func TestZip(t *testing.T) {
	var keys []int
	var vals []string
	for k, v := range Zip(Of(1, 2, 3), Of("a", "b")) {
		keys = append(keys, k)
		vals = append(vals, v)
	}
	eq(t, "Zip keys", keys, []int{1, 2})
	eq(t, "Zip values", vals, []string{"a", "b"})
}

func TestTerminals(t *testing.T) {
	if Count(Of(1, 2, 3)) != 3 {
		t.Error("Count")
	}
	if v, ok := First(Empty[int]()); ok || v != 0 {
		t.Error("First of empty")
	}
	if v, ok := Last(Of(1, 2, 3)); !ok || v != 3 {
		t.Error("Last")
	}
	if v, ok := LastFunc(Of(1, 2, 3, 4), func(v int) bool { return v < 3 }); !ok || v != 2 {
		t.Error("LastFunc")
	}
	if v, err := FirstOrFail(Of(1, 2), func(v int) bool { return v > 1 }); err != nil || v != 2 {
		t.Error("FirstOrFail")
	}
	if _, err := FirstOrFail(Empty[int](), nil); !errors.Is(err, ErrItemNotFound) {
		t.Errorf("FirstOrFail empty err = %v", err)
	}

	// Source: SupportCollectionTest::testSoleReturnsFirstItemInCollectionIfOnlyOneExists and friends
	if v, err := Sole(Of("foo"), nil); err != nil || v != "foo" {
		t.Error("Sole one")
	}
	if _, err := Sole(Empty[int](), nil); !errors.Is(err, ErrItemNotFound) {
		t.Error("Sole empty")
	}
	_, err := Sole(Of(1, 2, 3), nil)
	var multi *MultipleItemsFoundError
	if !errors.As(err, &multi) || multi.Count != 2 || err.Error() != "2 items were found" {
		t.Errorf("Sole many err = %v", err)
	}
	if !HasSole(Of(1, 2), func(v int) bool { return v == 2 }) || HasSole(Of(1, 2), nil) {
		t.Error("HasSole")
	}

	// Source: SupportLazyCollectionTest::testContainsOneItem, testContainsManyItems
	if !ContainsOneItem(Of(5)) || ContainsOneItem(Empty[int]()) || ContainsOneItem(Of(1, 2, 3)) {
		t.Error("ContainsOneItem")
	}
	if ContainsManyItems(Empty[int]()) || ContainsManyItems(Of(1)) || !ContainsManyItems(Of(1, 2)) {
		t.Error("ContainsManyItems")
	}
	// Source: SupportLazyCollectionTest::testDoesntContain
	if !DoesntContain(Of(1, 2, 3, 4, 5), 10) || DoesntContain(Of(1, 2, 3, 4, 5), 3) {
		t.Error("DoesntContain")
	}
	if Some(Of(1, 2, 3, 4, 5), func(v int) bool { return v > 10 }) {
		t.Error("Some")
	}
	if !Every(Empty[int](), func(int) bool { return false }) || Every(Of(1, 2), func(v int) bool { return v == 1 }) {
		t.Error("Every")
	}
	if !IsEmpty(Empty[int]()) || IsNotEmpty(Empty[int]()) {
		t.Error("IsEmpty")
	}

	if i, ok := Index(Of("a", "b"), "b"); !ok || i != 1 {
		t.Error("Index")
	}
	if i, ok := Search(Of(1), func(int) bool { return false }); ok || i != -1 {
		t.Error("Search missing")
	}

	if Sum(Of(1.5, 2.5)) != 4 {
		t.Error("Sum")
	}
	if avg, ok := Avg(Of(1, 2, 3, 4)); !ok || avg != 2.5 {
		t.Error("Avg")
	}
	if _, ok := Avg(Empty[int]()); ok {
		t.Error("Avg empty")
	}
	if v, ok := Min(Of(3, 1, 2)); !ok || v != 1 {
		t.Error("Min")
	}
	if v, ok := Max(Of("b", "c", "a")); !ok || v != "c" {
		t.Error("Max")
	}
	if _, ok := Max(Empty[int]()); ok {
		t.Error("Max empty")
	}

	sum := 0
	Each(Of(1, 2, 3, 4), func(v int) bool { sum += v; return v < 2 })
	if sum != 3 {
		t.Errorf("Each sum = %d", sum)
	}
	if Reduce(Of("a", "b"), "", func(acc, v string) string { return acc + v }) != "ab" {
		t.Error("Reduce")
	}

	if Implode(Of("a", "b", "c"), ", ") != "a, b, c" || Implode(Empty[string](), ",") != "" {
		t.Error("Implode")
	}
	// Source: SupportCollectionTest::testJoin (shared behaviour)
	for _, tt := range []struct {
		in   []string
		want string
	}{
		{[]string{"a", "b", "c"}, "a, b and c"},
		{[]string{"a", "b"}, "a and b"},
		{[]string{"a"}, "a"},
		{nil, ""},
	} {
		if got := Join(FromSlice(tt.in), ", ", " and "); got != tt.want {
			t.Errorf("Join(%v) = %q, want %q", tt.in, got, tt.want)
		}
	}

	counts := CountBy(Of("a", "b", "a", "c", "a"), func(s string) string { return s })
	if eq(t, "CountBy keys", counts.Keys(), []string{"a", "b", "c"}); counts.GetOr("a", 0) != 3 {
		t.Error("CountBy a")
	}
}

// Source: SupportLazyCollectionTest::testBefore, testAfter
func TestBeforeAfter(t *testing.T) {
	if v, ok := Before(Of(1, 2, 3, 4), 2); !ok || v != 1 {
		t.Error("Before")
	}
	if _, ok := Before(Of(1, 2), 1); ok {
		t.Error("Before first item")
	}
	if _, ok := Before(Of(1, 2), 9); ok {
		t.Error("Before missing")
	}
	if v, ok := After(Of(1, 2, 3, 4), 2); !ok || v != 3 {
		t.Error("After")
	}
	if _, ok := After(Of(1, 2), 2); ok {
		t.Error("After last item")
	}
	type user struct {
		name string
		age  int
	}
	users := Of(user{"Taylor", 35}, user{"Jeffrey", 45}, user{"Mohamed", 35})
	isJeffrey := func(u user) bool { return u.name == "Jeffrey" }
	if u, ok := BeforeFunc(users, isJeffrey); !ok || u.name != "Taylor" {
		t.Error("BeforeFunc")
	}
	if u, ok := AfterFunc(users, isJeffrey); !ok || u.name != "Mohamed" {
		t.Error("AfterFunc")
	}
}

func TestSeq2Helpers(t *testing.T) {
	m := CollectMap(MapWithKeys(Of("a", "bb", "a"), func(s string) (string, int) { return s, len(s) }))
	eq(t, "CollectMap keys", m.Keys(), []string{"a", "bb"})
	byLen := CollectMap(KeyBy(Of("x", "yy"), func(s string) int { return len(s) }))
	if v, _ := byLen.Get(2); v != "yy" {
		t.Error("KeyBy")
	}
	flipped := CollectMap(Flip(Enumerate(Of("a", "b"))))
	if v, _ := flipped.Get("b"); v != 1 {
		t.Error("Flip")
	}
	// Source: SupportLazyCollectionTest::testHasDoesNotCountDuplicateKeys (key lookups)
	pairs := Enumerate(Of("a", "b", "c"))
	if !HasKey(pairs, 2) || HasKey(pairs, 3) || !HasAnyKey(pairs, 9, 1) || HasAnyKey(pairs, 9) {
		t.Error("HasKey/HasAnyKey")
	}
	if v, ok := Get(pairs, 1); !ok || v != "b" {
		t.Error("Get")
	}
	if _, ok := Get(pairs, 7); ok {
		t.Error("Get missing")
	}
	for range Flip(pairs) {
		break
	}
	for range MapWithKeys(Of(1, 2), func(v int) (int, int) { return v, v }) {
		break
	}
	for range KeyBy(Of(1, 2), func(v int) int { return v }) {
		break
	}
	for range Enumerate(Of(1, 2)) {
		break
	}
}

// Source: SupportLazyCollectionTest::testTapEach
func TestTapEach(t *testing.T) {
	var tapped []int
	s := TapEach(TimesInt(10), func(v int) { tapped = append(tapped, v) })
	if tapped != nil {
		t.Fatal("tapped before iteration")
	}
	eq(t, "data", Collect(Take(s, 5)), []int{1, 2, 3, 4, 5})
	eq(t, "tapped", tapped, []int{1, 2, 3, 4, 5})
}

// Source: SupportLazyCollectionTest::testTakeUntilTimeout
func TestTakeUntilTimeout(t *testing.T) {
	timeout := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	clock := chrono.NewFake(timeout.Add(-2 * time.Minute))
	ctx := chrono.WithClock(context.Background(), clock)

	var lastVal, lastIdx int
	src := TapEach(TimesInt(10), func(n int) { clock.Set(timeout.Add(-time.Duration(2-n) * time.Minute)) })
	got := Collect(TakeUntilTimeout(ctx, src, timeout, func(v, i int) { lastVal, lastIdx = v, i }))
	eq(t, "results", got, []int{1, 2})
	if lastVal != 2 || lastIdx != 1 {
		t.Errorf("timed out with (%d, %d), want (2, 1)", lastVal, lastIdx)
	}

	clock.Set(timeout)
	called := false
	Collect(TakeUntilTimeout(ctx, TimesInt(3), timeout, func(v, i int) { called = v == 0 && i == -1 }))
	if !called {
		t.Error("callback not called for an already expired deadline")
	}

	cctx, cancel := context.WithCancel(chrono.WithClock(context.Background(), chrono.NewFake(timeout.Add(-time.Hour))))
	got = Collect(TakeUntilTimeout(cctx, TapEach(TimesInt(10), func(v int) {
		if v == 3 {
			cancel()
		}
	}), timeout, nil))
	eq(t, "cancelled", got, []int{1, 2, 3})
}

// Source: SupportLazyCollectionTest::testThrottle
func TestThrottle(t *testing.T) {
	sleep := support.FakeSleep(t)
	ctx := chrono.WithClock(context.Background(), chrono.NewFake(time.Now()))
	eq(t, "data", Collect(Throttle(ctx, TimesInt(3), 2*time.Second)), []int{1, 2, 3})
	sleep.AssertSlept(t, 2*time.Second, 3)
}

// Source: SupportLazyCollectionTest::testThrottleAccountsForTimePassed
func TestThrottleAccountsForTimePassed(t *testing.T) {
	sleep := support.FakeSleep(t)
	clock := chrono.NewFake(time.Now())
	ctx := chrono.WithClock(context.Background(), clock)
	src := Enumerate(Throttle(ctx, TimesInt(3), 3*time.Second))
	var got []int
	for i, v := range src {
		if i == 1 {
			clock.Travel(time.Second)
		}
		got = append(got, v)
	}
	eq(t, "data", got, []int{1, 2, 3})
	eq(t, "sleeps", sleep.Slept(), []time.Duration{3 * time.Second, 2 * time.Second, 3 * time.Second})

	cctx, cancel := context.WithCancel(ctx)
	cancel()
	eq(t, "cancelled", Collect(Throttle(cctx, TimesInt(3), time.Second)), []int{1})
}

// Source: SupportLazyCollectionTest::testWithHeartbeat
func TestWithHeartbeat(t *testing.T) {
	start := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := chrono.NewFake(start)
	ctx := chrono.WithClock(context.Background(), clock)
	marks := map[int]time.Duration{3: 2 * time.Minute, 4: 5 * time.Minute, 6: 7 * time.Minute, 9: 11 * time.Minute}

	var output []string
	src := TapEach(Range(1, 10), func(n int) {
		if d, ok := marks[n]; ok {
			clock.Set(start.Add(d))
		}
	})
	beats := WithHeartbeat(ctx, src, 5*time.Minute, func() {
		output = append(output, clock.Now().Sub(start).String())
	})
	numbers := Collect(TapEach(beats, func(n int) { output = append(output, string(rune('0'+n%10))) }))

	eq(t, "numbers", numbers, Collect(Range(1, 10)))
	eq(t, "output", output, []string{"1", "2", "3", "5m0s", "4", "5", "6", "7", "8", "11m0s", "9", "0"})

	for range WithHeartbeat(ctx, TimesInt(5), time.Hour, func() {}) {
		break
	}
}
