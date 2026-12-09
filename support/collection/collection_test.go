package collection

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
)

func eq[T comparable](t *testing.T, got Collection[T], want ...T) {
	t.Helper()
	if !slices.Equal(got.items, want) {
		t.Fatalf("got %v, want %v", got.items, want)
	}
}

func chunks[T comparable](t *testing.T, got Collection[Collection[T]], want ...[]T) {
	t.Helper()
	if got.Count() != len(want) {
		t.Fatalf("got %d chunks %v, want %d %v", got.Count(), got.items, len(want), want)
	}
	for i, c := range got.items {
		if !slices.Equal(c.items, want[i]) {
			t.Fatalf("chunk %d = %v, want %v", i, c.items, want[i])
		}
	}
}

func isEven(n int) bool { return n%2 == 0 }

func TestConstructors(t *testing.T) {
	// Source: SupportCollectionTest::testCollectionIsConstructed, testEmptyMethod, testMakeMethod
	eq(t, New(1, 2, 3), 1, 2, 3)
	eq(t, Empty[int]())
	src := []int{1, 2}
	c := From(src)
	src[0] = 9
	eq(t, c, 1, 2)
	eq(t, Wrap([]int{4, 5}), 4, 5)
	eq(t, Collect(slices.Values([]string{"a", "b"})), "a", "b")
	var zero Collection[int]
	if !zero.IsEmpty() || zero.IsNotEmpty() || zero.Count() != 0 {
		t.Fatal("zero value should be empty")
	}
}

func TestTimesAndRange(t *testing.T) {
	// Source: SupportCollectionTest::testTimesMethod
	eq(t, Times(3, func(i int) int { return i * 10 }), 10, 20, 30)
	eq(t, Times(0, func(i int) int { return i }))
	eq(t, Times(-1, func(i int) int { return i }))

	// Source: SupportCollectionTest::testRangeMethod
	tests := []struct {
		from, to int
		want     []int
	}{
		{1, 5, []int{1, 2, 3, 4, 5}},
		{-2, 2, []int{-2, -1, 0, 1, 2}},
		{-4, -2, []int{-4, -3, -2}},
		{5, 1, []int{5, 4, 3, 2, 1}},
		{2, -2, []int{2, 1, 0, -1, -2}},
		{-2, -4, []int{-2, -3, -4}},
	}
	for _, tt := range tests {
		eq(t, Range(tt.from, tt.to), tt.want...)
	}
	eq(t, Range(0, 10, 5), 0, 5, 10)
	eq(t, Range(10, 0, -5), 10, 5, 0)
}

func TestFirstLast(t *testing.T) {
	// Source: SupportCollectionTest::testFirstReturnsFirstItemInCollection, testFirstWithCallback,
	// testFirstWithCallbackAndDefault, testFirstWithDefaultAndWithoutCallback, testLast*
	c := New("foo", "bar", "baz")
	if v, ok := c.First(); !ok || v != "foo" {
		t.Errorf("First = %q", v)
	}
	if v, _ := c.First(func(s string) bool { return s == "bar" }); v != "bar" {
		t.Errorf("First(cb) = %q", v)
	}
	if v := c.FirstOr("default", func(s string) bool { return s == "x" }); v != "default" {
		t.Errorf("FirstOr = %q", v)
	}
	if v := Empty[string]().FirstOr("default"); v != "default" {
		t.Errorf("FirstOr on empty = %q", v)
	}
	if v, _ := c.FirstWhere(func(s string) bool { return strings.HasPrefix(s, "b") }); v != "bar" {
		t.Errorf("FirstWhere = %q", v)
	}
	if v, ok := c.Last(); !ok || v != "baz" {
		t.Errorf("Last = %q", v)
	}
	if v, _ := c.Last(func(s string) bool { return strings.HasPrefix(s, "b") }); v != "baz" {
		t.Errorf("Last(cb) = %q", v)
	}
	if v := c.LastOr("default", func(s string) bool { return s == "x" }); v != "default" {
		t.Errorf("LastOr = %q", v)
	}
	if v := c.LastOr("default"); v != "baz" {
		t.Errorf("LastOr = %q", v)
	}
	if _, ok := Empty[int]().Last(); ok {
		t.Error("Last on empty should be false")
	}
}

func TestSoleAndFirstOrFail(t *testing.T) {
	// Source: SupportCollectionTest::testSoleReturnsFirstItemInCollectionIfOnlyOneExists,
	// testSoleThrowsExceptionIfNoItemsExist, testSoleThrowsExceptionIfMoreThanOneItemExists (+ WithCallback)
	if v, err := New("foo").Sole(); err != nil || v != "foo" {
		t.Errorf("Sole = %q, %v", v, err)
	}
	if _, err := Empty[string]().Sole(); !errors.Is(err, ErrItemNotFound) {
		t.Errorf("Sole on empty err = %v", err)
	}
	_, err := New("a", "b", "c").Sole()
	var multi *MultipleItemsFoundError
	if !errors.As(err, &multi) || multi.Count != 3 || !strings.Contains(err.Error(), "3 items") {
		t.Errorf("Sole multiple err = %v", err)
	}
	c := New("foo", "bar", "bar")
	if v, err := c.Sole(func(s string) bool { return s == "foo" }); err != nil || v != "foo" {
		t.Errorf("Sole(cb) = %q, %v", v, err)
	}
	if _, err := c.Sole(func(s string) bool { return s == "baz" }); !errors.Is(err, ErrItemNotFound) {
		t.Errorf("Sole(cb) none err = %v", err)
	}

	// Source: SupportCollectionTest::testFirstOrFail*
	if v, err := c.FirstOrFail(); err != nil || v != "foo" {
		t.Errorf("FirstOrFail = %q, %v", v, err)
	}
	if v, err := c.FirstOrFail(func(s string) bool { return s == "bar" }); err != nil || v != "bar" {
		t.Errorf("FirstOrFail(cb) = %q, %v", v, err)
	}
	if _, err := Empty[int]().FirstOrFail(); !errors.Is(err, ErrItemNotFound) {
		t.Errorf("FirstOrFail empty err = %v", err)
	}
	// Source: SupportCollectionTest::testFirstOrFailStopsIteratingAtFirstMatch
	calls := 0
	_, _ = New(1, 2, 3).FirstOrFail(func(int) bool { calls++; return true })
	if calls != 1 {
		t.Errorf("FirstOrFail visited %d items, want 1", calls)
	}
}

func TestHasSoleHasMany(t *testing.T) {
	// Source: SupportCollectionTest::testHasSole, testHasMany, testContainsOneItem, testContainsManyItems
	tests := []struct {
		items      []int
		pred       func(int) bool
		sole, many bool
	}{
		{nil, nil, false, false},
		{[]int{1}, nil, true, false},
		{[]int{1, 2}, nil, false, true},
		{[]int{1, 2, 3}, isEven, true, false},
		{[]int{1, 2, 4}, isEven, false, true},
		{[]int{1, 3}, isEven, false, false},
	}
	for _, tt := range tests {
		c := From(tt.items)
		var preds []func(int) bool
		if tt.pred != nil {
			preds = append(preds, tt.pred)
		}
		if got := c.HasSole(preds...); got != tt.sole {
			t.Errorf("%v HasSole = %v", tt.items, got)
		}
		if got := c.ContainsOneItem(preds...); got != tt.sole {
			t.Errorf("%v ContainsOneItem = %v", tt.items, got)
		}
		if got := c.HasMany(preds...); got != tt.many {
			t.Errorf("%v HasMany = %v", tt.items, got)
		}
		if got := c.ContainsManyItems(preds...); got != tt.many {
			t.Errorf("%v ContainsManyItems = %v", tt.items, got)
		}
	}
}

func TestFilterRejectPartition(t *testing.T) {
	// Source: SupportCollectionTest::testFilter, testRejectRemovesElementsPassingTruthTest, testPartition, testWhere
	c := New(1, 2, 3, 4, 5, 6)
	eq(t, c.Filter(isEven), 2, 4, 6)
	eq(t, c.Where(isEven), 2, 4, 6)
	eq(t, c.Reject(isEven), 1, 3, 5)
	eq(t, c.FilterIndexed(func(_ int, i int) bool { return i < 2 }), 1, 2)
	even, odd := c.Partition(isEven)
	eq(t, even, 2, 4, 6)
	eq(t, odd, 1, 3, 5)
	// Source: SupportCollectionTest::testPartitionEmptyCollection
	a, b := Empty[int]().Partition(isEven)
	eq(t, a)
	eq(t, b)
	eq(t, c, 1, 2, 3, 4, 5, 6) // unchanged
}

func TestEachEveryContains(t *testing.T) {
	// Source: SupportCollectionTest::testEach
	var seen []int
	New(1, 2, 3, 4).Each(func(v int) bool { seen = append(seen, v); return v < 2 })
	if !slices.Equal(seen, []int{1, 2}) {
		t.Errorf("Each stop: %v", seen)
	}
	var idx []int
	New("a", "b").EachIndexed(func(_ string, i int) bool { idx = append(idx, i); return true })
	if !slices.Equal(idx, []int{0, 1}) {
		t.Errorf("EachIndexed: %v", idx)
	}
	New("a", "b").EachIndexed(func(_ string, i int) bool { return false })

	// Source: SupportCollectionTest::testEvery
	if !Empty[int]().Every(isEven) {
		t.Error("Every on empty should be true")
	}
	if New(2, 4).Every(isEven) != true || New(2, 3).Every(isEven) != false {
		t.Error("Every")
	}

	// Source: SupportCollectionTest::testContains, testDoesntContain, testSome, testContainsStrict
	c := New(1, 3, 5)
	if !Contains(c, 1) || Contains(c, 2) || !DoesntContain(c, 2) || DoesntContain(c, 1) {
		t.Error("Contains/DoesntContain")
	}
	if !c.ContainsFunc(func(v int) bool { return v > 4 }) || c.Some(isEven) || !c.DoesntContainFunc(isEven) {
		t.Error("ContainsFunc/Some/DoesntContainFunc")
	}
}

func TestSearchBeforeAfter(t *testing.T) {
	// Source: SupportCollectionTest::testSearchReturnsIndexOfFirstFoundItem, testSearchReturnsFalseWhenItemIsNotFound
	c := New(1, 2, 3, 4, 5, 2, 5)
	if i, ok := Search(c, 2); !ok || i != 1 {
		t.Errorf("Search = %d", i)
	}
	if _, ok := Search(c, 6); ok {
		t.Error("Search missing should be false")
	}
	if i, _ := c.SearchFunc(func(v int) bool { return v > 3 }); i != 3 {
		t.Errorf("SearchFunc = %d", i)
	}

	// Source: SupportCollectionTest::testBeforeReturnsItemBeforeTheGivenItem, testBeforeReturnsNullWhenItemIsNotFound,
	// testBeforeReturnsNullWhenItemOnTheFirstitem, testAfter* equivalents
	if v, ok := Before(c, 3); !ok || v != 2 {
		t.Errorf("Before = %d", v)
	}
	if _, ok := Before(c, 1); ok {
		t.Error("Before first should be false")
	}
	if _, ok := Before(c, 9); ok {
		t.Error("Before missing should be false")
	}
	if v, ok := After(c, 3); !ok || v != 4 {
		t.Errorf("After = %d", v)
	}
	if v, _ := After(c, 2); v != 3 {
		t.Errorf("After first occurrence = %d", v)
	}
	if _, ok := After(New(1, 2), 2); ok {
		t.Error("After last should be false")
	}
	if _, ok := After(c, 9); ok {
		t.Error("After missing should be false")
	}
	if v, _ := c.AfterFunc(func(v int) bool { return v > 2 }); v != 4 {
		t.Errorf("AfterFunc = %d", v)
	}
	if v, _ := c.BeforeFunc(func(v int) bool { return v > 2 }); v != 2 {
		t.Errorf("BeforeFunc = %d", v)
	}
}

func TestSlice(t *testing.T) {
	// Source: SupportCollectionTest::testSliceOffset, testSliceNegativeOffset, testSliceOffsetAndLength,
	// testSliceOffsetAndNegativeLength, testSliceNegativeOffsetAndLength, testSliceNegativeOffsetAndNegativeLength
	c := New(1, 2, 3, 4, 5, 6, 7, 8)
	eq(t, c.Slice(3), 4, 5, 6, 7, 8)
	eq(t, c.Slice(-3), 6, 7, 8)
	eq(t, c.Slice(3, 3), 4, 5, 6)
	eq(t, c.Slice(3, -1), 4, 5, 6, 7)
	eq(t, c.Slice(-5, 3), 4, 5, 6)
	eq(t, c.Slice(-6, -2), 3, 4, 5, 6)
	eq(t, c.Slice(20))
	eq(t, c.Slice(-20, 2), 1, 2)
	eq(t, c.Slice(5, -5))
}

func TestTakeSkip(t *testing.T) {
	// Source: SupportCollectionTest::testTake, testTakeLast, testTakeLastWithLimitGreaterThanCollectionSize
	c := New("taylor", "dayle", "shawn")
	eq(t, c.Take(2), "taylor", "dayle")
	eq(t, c.Take(-2), "dayle", "shawn")
	eq(t, c.Take(-10), "taylor", "dayle", "shawn")

	// Source: SupportCollectionTest::testTakeUntilUsingCallback, testTakeUntilReturnsAllItemsForUnmetValue,
	// testTakeWhileUsingCallback, testTakeWhileReturnsNoItemsForUnmetValue
	n := New(1, 2, 3, 4)
	eq(t, n.TakeUntil(func(v int) bool { return v >= 3 }), 1, 2)
	eq(t, n.TakeUntil(func(v int) bool { return v > 9 }), 1, 2, 3, 4)
	eq(t, n.TakeWhile(func(v int) bool { return v < 3 }), 1, 2)
	eq(t, n.TakeWhile(func(v int) bool { return v > 9 }))
	eq(t, n.TakeWhile(func(v int) bool { return v < 9 }), 1, 2, 3, 4)

	// Source: SupportCollectionTest::testSkipMethod, testSkipUntil, testSkipWhile
	s := New(1, 2, 3, 4, 5, 6)
	eq(t, s.Skip(4), 5, 6)
	eq(t, s.Skip(-1), 1, 2, 3, 4, 5, 6)
	eq(t, s.Skip(10))
	eq(t, New(1, 1, 2, 2, 3, 3).SkipUntil(func(v int) bool { return v >= 3 }), 3, 3)
	eq(t, s.SkipUntil(func(v int) bool { return v > 9 }))
	eq(t, New(1, 1, 2, 2, 3, 3, 4, 4).SkipWhile(func(v int) bool { return v <= 3 }), 4, 4)
	eq(t, s.SkipWhile(func(v int) bool { return v < 9 }))

	// Source: SupportCollectionTest::testPaginate
	p := New("one", "two", "three", "four")
	eq(t, p.ForPage(0, 2), "one", "two")
	eq(t, p.ForPage(1, 2), "one", "two")
	eq(t, p.ForPage(2, 2), "three", "four")
	eq(t, p.ForPage(3, 2))
}

func TestNth(t *testing.T) {
	// Source: SupportCollectionTest::testNth
	data := New("a", "b", "c", "d", "e", "f")
	tests := []struct {
		step, offset int
		want         []string
	}{
		{4, 0, []string{"a", "e"}},
		{4, 1, []string{"b", "f"}},
		{4, 2, []string{"c"}},
		{4, 3, []string{"d"}},
		{2, 2, []string{"c", "e"}},
		{1, 2, []string{"c", "d", "e", "f"}},
		{1, -2, []string{"e", "f"}},
		{2, -4, []string{"c", "e"}},
		{4, -2, []string{"e"}},
		{2, -2, []string{"e"}},
	}
	for _, tt := range tests {
		eq(t, data.Nth(tt.step, tt.offset), tt.want...)
	}
	eq(t, data.Nth(4), "a", "e")
	// Source: SupportCollectionTest::testNthThrowsExceptionForInvalidStep, testNthThrowsExceptionForNegativeStep
	mustPanic(t, func() { data.Nth(0) })
	mustPanic(t, func() { data.Nth(-1) })
}

func mustPanic(t *testing.T, fn func()) {
	t.Helper()
	defer func() {
		if recover() == nil {
			t.Fatal("expected a panic")
		}
	}()
	fn()
}

func TestReversePadMultiplyConcat(t *testing.T) {
	// Source: SupportCollectionTest::testReverse
	eq(t, New("zaeed", "alan").Reverse(), "alan", "zaeed")
	// Source: SupportCollectionTest::testPadPadsArrayWithValue
	eq(t, New(1, 2, 3).Pad(4, 0), 1, 2, 3, 0)
	eq(t, New(1, 2, 3, 4, 5).Pad(4, 0), 1, 2, 3, 4, 5)
	eq(t, New(1, 2, 3).Pad(-4, 0), 0, 1, 2, 3)
	eq(t, New(1, 2, 3, 4, 5).Pad(-4, 0), 1, 2, 3, 4, 5)
	// Source: SupportCollectionTest::testMultiplyCollection
	eq(t, New("A", "B").Multiply(3), "A", "B", "A", "B", "A", "B")
	eq(t, New("A").Multiply(0))
	eq(t, New("A").Multiply(-1))
	// Source: SupportCollectionTest::testConcatWithArray, testMergeArray
	eq(t, New(4, 5).Concat([]int{6}, []int{7, 8}), 4, 5, 6, 7, 8)
	eq(t, New("a").Merge([]string{"b"}), "a", "b")
	// Source: SupportCollectionTest::testUnionArray (list semantics: PHP + on lists)
	eq(t, New(1, 2).Union([]int{8, 9, 10}), 1, 2, 10)
	eq(t, New(1, 2).Union([]int{8}), 1, 2)
	// Source: SupportCollectionTest::testReplaceArray
	eq(t, New("a", "b", "c").Replace(map[int]string{1: "d", 5: "f", 3: "e", -1: "x"}), "a", "d", "c", "e", "f")
}

func TestOnlyExceptKeysValues(t *testing.T) {
	// Source: SupportCollectionTest::testOnly, testExcept (by index on a list)
	c := New("a", "b", "c", "d")
	eq(t, c.Only(0, 2), "a", "c")
	eq(t, c.Except(0, 2), "b", "d")
	// Source: SupportCollectionTest::testKeys, testValues
	eq(t, c.Keys(), 0, 1, 2, 3)
	eq(t, c.Values(), "a", "b", "c", "d")
	// Source: SupportCollectionTest::testHas, testHasAny
	if !c.Has(0, 3) || c.Has(0, 4) || c.Has() || !c.HasAny(9, 1) || c.HasAny(9, -1) {
		t.Error("Has/HasAny")
	}
	// Source: SupportCollectionTest::testGetWithDefaultValue
	if c.GetOr(9, "z") != "z" || c.GetOr(-1, "z") != "d" {
		t.Error("GetOr")
	}
	if _, ok := c.Get(-9); ok {
		t.Error("Get out of range")
	}
}

func TestMutations(t *testing.T) {
	// Source: SupportCollectionTest::testPushWithOneItem, testPushWithMultipleItems, testPrepend,
	// testUnshiftWithOneItem, testUnshiftWithMultipleItems, testAdd
	c := New(1)
	c.Push(2, 3).Add(4)
	c.Prepend(0).Unshift(-2, -1)
	eq(t, c, -2, -1, 0, 1, 2, 3, 4)

	// Source: SupportCollectionTest::testPopReturnsAndRemovesLastItemInCollection, testPopReturnsAndRemovesLastXItemsInCollection
	if v, ok := c.Pop(); !ok || v != 4 {
		t.Errorf("Pop = %d", v)
	}
	eq(t, c.PopN(2), 3, 2)
	eq(t, c, -2, -1, 0, 1)

	// Source: SupportCollectionTest::testShiftReturnsAndRemovesFirstItemInCollection, testShiftReturnsAndRemovesFirstXItemsInCollection
	if v, _ := c.Shift(); v != -2 {
		t.Errorf("Shift = %d", v)
	}
	eq(t, c.ShiftN(2), -1, 0)
	eq(t, c, 1)
	// Source: SupportCollectionTest::testShiftReturnsNullOnEmptyCollection, testShiftManyReturnsEmptyCollectionOnEmptyCollection
	var e Collection[int]
	if _, ok := e.Shift(); ok {
		t.Error("Shift on empty")
	}
	if _, ok := e.Pop(); ok {
		t.Error("Pop on empty")
	}
	eq(t, e.ShiftN(3))
	eq(t, e.PopN(3))

	// Source: SupportCollectionTest::testPut, testPutWithNoKey
	p := New("a", "b")
	p.Put(1, "B").Put(5, "c")
	eq(t, p, "a", "B", "c")

	// Source: SupportCollectionTest::testForgetSingleKey, testForgetArrayOfKeys
	p.Forget(0, 2)
	eq(t, p, "B")

	// Source: SupportCollectionTest::testPullRetrievesItemFromCollection, testPullRemovesItemFromCollection, testPullReturnsDefault
	q := New("foo", "bar", "baz")
	if v, ok := q.Pull(-1); !ok || v != "baz" {
		t.Errorf("Pull(-1) = %q", v)
	}
	if v, _ := q.Pull(0); v != "foo" {
		t.Errorf("Pull(0) = %q", v)
	}
	if _, ok := q.Pull(5); ok {
		t.Error("Pull missing should be false")
	}
	eq(t, q, "bar")

	// Source: SupportCollectionTest::testTransform
	tr := New("taylor", "colin")
	tr.Transform(strings.ToUpper)
	eq(t, tr, "TAYLOR", "COLIN")
}

func TestSplice(t *testing.T) {
	// Source: SupportCollectionTest::testSplice
	d := New("foo", "baz")
	d.Splice(1, d.Count())
	eq(t, d, "foo")

	d = New("foo", "baz")
	d.Splice(1, 0, "bar")
	eq(t, d, "foo", "bar", "baz")

	d = New("foo", "baz")
	d.Splice(1, 1)
	eq(t, d, "foo")

	d = New("foo", "baz")
	cut := d.Splice(1, 1, "bar")
	eq(t, d, "foo", "bar")
	eq(t, cut, "baz")

	d = New("a", "b", "c", "d")
	eq(t, d.Splice(-3, -1), "b", "c")
	eq(t, d, "a", "d")
}

func TestSortAndShuffle(t *testing.T) {
	// Source: SupportCollectionTest::testSort, testSortDesc, testSortWithCallback
	eq(t, Sort(New(5, 3, 1, 2, 4)), 1, 2, 3, 4, 5)
	eq(t, SortDesc(New(5, 3, 1, 2, 4)), 5, 4, 3, 2, 1)
	eq(t, Sort(New("foo", "bar-10", "bar-1")), "bar-1", "bar-10", "foo")
	cmpInt := func(a, b int) int { return a - b }
	eq(t, New(5, 3, 1, 2, 4).SortFunc(cmpInt), 1, 2, 3, 4, 5)
	eq(t, New(5, 3, 1, 2, 4).SortDescFunc(cmpInt), 5, 4, 3, 2, 1)

	// Source: SupportCollectionTest::testSortBy, testSortByString
	type person struct {
		Name string
		Age  int
	}
	people := New(person{"taylor", 30}, person{"dayle", 20}, person{"abigail", 30})
	byName := SortBy(people, func(p person) string { return p.Name })
	if got := Map(byName, func(p person) string { return p.Name }); !slices.Equal(got.items, []string{"abigail", "dayle", "taylor"}) {
		t.Errorf("SortBy name = %v", got.items)
	}
	// stable: equal ages keep input order
	byAgeDesc := SortByDesc(people, func(p person) int { return p.Age })
	if got := Map(byAgeDesc, func(p person) string { return p.Name }); !slices.Equal(got.items, []string{"taylor", "abigail", "dayle"}) {
		t.Errorf("SortByDesc age = %v", got.items)
	}

	// Seeded shuffle is reproducible and keeps every item.
	c := Range(1, 20)
	a := c.Shuffle(rand.New(rand.NewPCG(1, 2)))
	b := c.Shuffle(rand.New(rand.NewPCG(1, 2)))
	if !slices.Equal(a.items, b.items) {
		t.Error("seeded shuffle not reproducible")
	}
	eq(t, Sort(c.Shuffle()), c.items...)
}

func TestRandom(t *testing.T) {
	// Source: SupportCollectionTest::testRandom, testRandomOnEmptyCollection,
	// testRandomThrowsAnExceptionUsingAmountBiggerThanCollectionSize
	c := Range(1, 6)
	r := rand.New(rand.NewPCG(3, 4))
	if v, ok := c.Random(r); !ok || v < 1 || v > 6 {
		t.Errorf("Random = %d", v)
	}
	if v, ok := c.Random(); !ok || v < 1 || v > 6 {
		t.Errorf("Random = %d", v)
	}
	if _, ok := Empty[int]().Random(); ok {
		t.Error("Random on empty should be false")
	}
	three, err := c.RandomN(3, r)
	if err != nil || three.Count() != 3 || !slices.IsSorted(three.items) || Unique(three).Count() != 3 {
		t.Errorf("RandomN(3) = %v, %v", three.items, err)
	}
	all, _ := c.RandomN(6)
	eq(t, all, 1, 2, 3, 4, 5, 6)
	none, _ := c.RandomN(0)
	eq(t, none)
	if _, err := c.RandomN(7); err == nil || !strings.Contains(err.Error(), "only 6 items") {
		t.Errorf("RandomN(7) err = %v", err)
	}
}

func TestImplodeJoin(t *testing.T) {
	// Source: SupportCollectionTest::testImplode
	if got := Implode(New("taylor", "dayle"), ""); got != "taylordayle" {
		t.Errorf("Implode = %q", got)
	}
	if got := New(1, 2).ImplodeFunc(",", func(v int) string { return itoa(v) }); got != "1,2" {
		t.Errorf("ImplodeFunc = %q", got)
	}
	// Source: SupportCollectionTest::testJoin
	tests := []struct {
		items []string
		want  string
	}{
		{[]string{"a", "b", "c"}, "a, b and c"},
		{[]string{"a", "b"}, "a and b"},
		{[]string{"a"}, "a"},
		{nil, ""},
	}
	for _, tt := range tests {
		if got := Join(From(tt.items), ", ", " and "); got != tt.want {
			t.Errorf("Join(%v) = %q, want %q", tt.items, got, tt.want)
		}
	}
	if got := Join(New("a", "b", "c"), ", "); got != "a, b, c" {
		t.Errorf("Join = %q", got)
	}
}

func TestPercentage(t *testing.T) {
	// Source: SupportCollectionTest::testPercentageWithFlatCollection, testPercentageReturnsNullForEmptyCollections
	c := New(1, 1, 2, 2, 2, 3)
	tests := []struct {
		v         int
		precision []int
		want      float64
	}{
		{1, nil, 33.33},
		{2, nil, 50.00},
		{3, nil, 16.67},
		{5, nil, 0},
		{3, []int{3}, 16.667},
	}
	for _, tt := range tests {
		got, ok := c.Percentage(func(x int) bool { return x == tt.v }, tt.precision...)
		if !ok || got != tt.want {
			t.Errorf("Percentage(%d) = %v, want %v", tt.v, got, tt.want)
		}
	}
	if _, ok := Empty[int]().Percentage(isEven); ok {
		t.Error("Percentage on empty should be false")
	}
}

func TestConditionalsAndPipes(t *testing.T) {
	add := func(v int) func(Collection[int]) Collection[int] {
		return func(c Collection[int]) Collection[int] { c.Push(v); return c }
	}
	// Source: SupportCollectionTest::testWhen, testWhenDefault, testUnless, testUnlessDefault
	eq(t, New(1).When(true, add(2)), 1, 2)
	eq(t, New(1).When(false, add(2)), 1)
	eq(t, New(1).When(false, add(2), add(3)), 1, 3)
	eq(t, New(1).Unless(false, add(2)), 1, 2)
	eq(t, New(1).Unless(true, add(2), add(3)), 1, 3)
	// Source: SupportCollectionTest::testWhenEmpty, testWhenNotEmpty, testUnlessEmpty, testUnlessNotEmpty (+ Default)
	eq(t, Empty[int]().WhenEmpty(add(1)), 1)
	eq(t, New(9).WhenEmpty(add(1), add(2)), 9, 2)
	eq(t, New(9).WhenNotEmpty(add(1)), 9, 1)
	eq(t, Empty[int]().WhenNotEmpty(add(1)))
	eq(t, New(9).UnlessEmpty(add(1)), 9, 1)
	eq(t, Empty[int]().UnlessNotEmpty(add(1)), 1)

	// Source: SupportCollectionTest::testTap
	var tapped int
	eq(t, New(1, 2).Tap(func(c Collection[int]) { tapped = c.Count() }), 1, 2)
	if tapped != 2 {
		t.Error("Tap")
	}
	// Source: SupportCollectionTest::testPipe, testPipeThrough
	if got := Pipe(New(1, 2, 3), func(c Collection[int]) int { return Sum(c) }); got != 6 {
		t.Errorf("Pipe = %d", got)
	}
	eq(t, New(1).Pipe(add(5)), 1, 5)
	eq(t, New(1, 2, 3).PipeThrough(add(4), add(5)), 1, 2, 3, 4, 5)
}

func TestJSON(t *testing.T) {
	// Source: SupportCollectionTest::testJsonSerialize, testToJsonEncodesTheJsonSerializeResult,
	// testToPrettyJsonEncodesTheJsonSerializeResult, testFromJson
	b, err := json.Marshal(New("foo", "bar"))
	if err != nil || string(b) != `["foo","bar"]` {
		t.Errorf("Marshal = %s, %v", b, err)
	}
	if s, _ := Empty[int]().ToJSON(); s != "[]" {
		t.Errorf("empty ToJSON = %s", s)
	}
	if s, _ := New(1).ToPrettyJSON(); s != "[\n    1\n]" {
		t.Errorf("ToPrettyJSON = %q", s)
	}
	if s, _ := Empty[int]().ToPrettyJSON(); s != "[]" {
		t.Errorf("empty ToPrettyJSON = %q", s)
	}
	c, err := FromJSON[int]([]byte(`[1,2,3]`))
	if err != nil {
		t.Fatal(err)
	}
	eq(t, c, 1, 2, 3)
	if _, err := FromJSON[int]([]byte(`{"a":1}`)); err == nil {
		t.Error("FromJSON object should fail")
	}
	var wrapped struct{ Items Collection[string] }
	if err := json.Unmarshal([]byte(`{"Items":["x"]}`), &wrapped); err != nil {
		t.Fatal(err)
	}
	eq(t, wrapped.Items, "x")
}

func TestIterationAndCopies(t *testing.T) {
	// Source: SupportCollectionTest::testIterable
	c := New(1, 2, 3)
	if got := slices.Collect(c.All()); !slices.Equal(got, []int{1, 2, 3}) {
		t.Errorf("All = %v", got)
	}
	n := 0
	for i, v := range c.Indexed() {
		n += i * v
	}
	if n != 8 {
		t.Errorf("Indexed sum = %d", n)
	}
	s := c.ToSlice()
	s[0] = 99
	if c.Unwrap()[0] != 1 {
		t.Error("ToSlice must copy")
	}
	// A derived collection must not share the parent's backing array.
	parent := New(1, 2, 3, 4)
	child := parent.Take(2)
	child.Push(42)
	eq(t, parent, 1, 2, 3, 4)
	cl := parent.Clone()
	cl.Put(0, 9)
	eq(t, parent, 1, 2, 3, 4)
}
