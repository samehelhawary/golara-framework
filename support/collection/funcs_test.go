package collection

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/support/omap"
)

type user struct {
	ID    int
	Name  string
	Email string
	Role  string
	Skill []string
}

var users = New(
	user{ID: 1, Name: "Taylor", Email: "taylor@example.com", Role: "admin", Skill: []string{"php", "go"}},
	user{ID: 2, Name: "Dayle", Email: "dayle@example.com", Role: "user", Skill: []string{"php"}},
	user{ID: 3, Name: "Abigail", Email: "abigail@example.com", Role: "admin", Skill: []string{"go"}},
)

func keysOf[K comparable, V any](m *omap.Map[K, V]) []K { return m.Keys() }

func TestMapFamily(t *testing.T) {
	// Source: SupportCollectionTest::testMap
	eq(t, Map(New(1, 2, 3), func(v int) string { return strconv.Itoa(v * 2) }), "2", "4", "6")
	eq(t, MapIndexed(New("a", "b"), func(v string, i int) string { return v + strconv.Itoa(i) }), "a0", "b1")
	// Source: SupportCollectionTest::testMapInto
	eq(t, MapInto(New(1, 2), func(v int) int { return v * 10 }), 10, 20)
	// Source: SupportCollectionTest::testFlatMap
	eq(t, FlatMap(users, func(u user) []string { return u.Skill }), "php", "go", "php", "go")
	// Source: SupportCollectionTest::testPluckWithClosure
	eq(t, Pluck(users, func(u user) string { return u.Name }), "Taylor", "Dayle", "Abigail")
	// Source: SupportCollectionTest::testPluckDuplicateKeysExist
	byRole := PluckWithKeys(users, func(u user) string { return u.Name }, func(u user) string { return u.Role })
	if v, _ := byRole.Get("admin"); v != "Abigail" || byRole.Len() != 2 {
		t.Errorf("PluckWithKeys = %v", byRole.ToMap())
	}
}

func TestMapWithKeysAndDictionary(t *testing.T) {
	// Source: SupportCollectionTest::testMapWithKeys, testMapWithKeysOverwritingKeys
	m := MapWithKeys(users, func(u user) (string, string) { return u.Email, u.Name })
	if !slices.Equal(keysOf(m), []string{"taylor@example.com", "dayle@example.com", "abigail@example.com"}) {
		t.Errorf("MapWithKeys keys = %v", keysOf(m))
	}
	over := MapWithKeys(New(1, 2, 3), func(v int) (int, int) { return v % 2, v })
	if v, _ := over.Get(1); v != 3 || over.Len() != 2 || keysOf(over)[0] != 1 {
		t.Errorf("overwriting keys = %v", over.ToMap())
	}

	// Source: SupportCollectionTest::testMapToDictionary
	dict := MapToDictionary(users, func(u user) (string, string) { return u.Role, u.Name })
	if admins, _ := dict.Get("admin"); !slices.Equal(admins, []string{"Taylor", "Abigail"}) {
		t.Errorf("MapToDictionary admin = %v", admins)
	}
	// Source: SupportCollectionTest::testMapToGroups
	groups := MapToGroups(users, func(u user) (string, int) { return u.Role, u.ID })
	if g, _ := groups.Get("user"); !slices.Equal(g.items, []int{2}) {
		t.Errorf("MapToGroups user = %v", g.items)
	}
	if !slices.Equal(keysOf(groups), []string{"admin", "user"}) {
		t.Errorf("MapToGroups key order = %v", keysOf(groups))
	}
}

func TestGroupKeyCountBy(t *testing.T) {
	// Source: SupportCollectionTest::testGroupByAttribute, testGroupByCallable
	g := GroupBy(users, func(u user) string { return u.Role })
	if !slices.Equal(keysOf(g), []string{"admin", "user"}) {
		t.Fatalf("GroupBy keys = %v", keysOf(g))
	}
	if admins, _ := g.Get("admin"); admins.Count() != 2 {
		t.Errorf("GroupBy admin count = %d", admins.Count())
	}
	// Source: SupportCollectionTest::testGroupByClosureWhereItemsHaveMultipleGroups
	bySkill := GroupByMany(users, func(u user) []string { return u.Skill })
	if gophers, _ := bySkill.Get("go"); gophers.Count() != 2 {
		t.Errorf("GroupByMany go = %d", gophers.Count())
	}
	if !slices.Equal(keysOf(bySkill), []string{"php", "go"}) {
		t.Errorf("GroupByMany keys = %v", keysOf(bySkill))
	}

	// Source: SupportCollectionTest::testKeyByAttribute, testKeyByClosure
	k := KeyBy(users, func(u user) int { return u.ID })
	if u, _ := k.Get(3); u.Name != "Abigail" {
		t.Errorf("KeyBy = %v", u)
	}
	// Source: SupportCollectionTest::testCountByStandalone, testCountByWithKey, testCountableByWithCallback
	counts := CountBy(New("foo", "foo", "foo", "bar", "bar", "foobar"), func(s string) string { return s })
	if !slices.Equal(counts.Values(), []int{3, 2, 1}) {
		t.Errorf("CountBy = %v", counts.Values())
	}
	byFirst := CountBy(New("alice", "aaron", "bob", "carla"), func(s string) byte { return s[0] })
	if n, _ := byFirst.Get('a'); n != 2 {
		t.Errorf("CountBy callback a = %d", n)
	}
}

func TestReduce(t *testing.T) {
	// Source: SupportCollectionTest::testReduce, testReduceInto
	if got := Reduce(New(1, 2, 3), func(acc, v int) int { return acc + v }, 0); got != 6 {
		t.Errorf("Reduce = %d", got)
	}
	got := ReduceIndexed(New("a", "b"), func(acc string, v string, i int) string { return acc + v + strconv.Itoa(i) }, "")
	if got != "a0b1" {
		t.Errorf("ReduceIndexed = %q", got)
	}
}

func TestZipCrossJoinCombine(t *testing.T) {
	// Source: SupportCollectionTest::testZip
	chunks(t, Zip(New(1, 2, 3), []int{4, 5, 6}), []int{1, 4}, []int{2, 5}, []int{3, 6})
	chunks(t, Zip(New(1, 2, 3), []int{4, 5, 6}, []int{7, 8, 9}), []int{1, 4, 7}, []int{2, 5, 8}, []int{3, 6, 9})
	chunks(t, Zip(New(1, 2, 3), []int{4, 5, 6}, []int{7}), []int{1, 4, 7}, []int{2, 5, 0}, []int{3, 6, 0})
	pairs := ZipPairs(New("a", "b"), []int{1})
	if pairs.items[0] != (Pair[string, int]{"a", 1}) || pairs.items[1] != (Pair[string, int]{"b", 0}) {
		t.Errorf("ZipPairs = %v", pairs.items)
	}

	// Source: SupportCollectionTest::testCrossJoin
	cj := CrossJoin(New("1", "2"), []string{"a", "b"}, []string{"I", "II"})
	want := [][]string{
		{"1", "a", "I"}, {"1", "a", "II"}, {"1", "b", "I"}, {"1", "b", "II"},
		{"2", "a", "I"}, {"2", "a", "II"}, {"2", "b", "I"}, {"2", "b", "II"},
	}
	if cj.Count() != len(want) {
		t.Fatalf("CrossJoin count = %d", cj.Count())
	}
	for i, row := range cj.items {
		if !slices.Equal(row, want[i]) {
			t.Errorf("CrossJoin row %d = %v", i, row)
		}
	}

	// Source: SupportCollectionTest::testCombineWithArray, testCombineWithFewerValuesThanKeysThrows,
	// testCombineWithMoreValuesThanKeysThrows
	m, err := Combine(New(1, 2, 3), []int{4, 5, 6})
	if err != nil || !slices.Equal(m.Values(), []int{4, 5, 6}) {
		t.Errorf("Combine = %v, %v", m, err)
	}
	if _, err := Combine(New("name", "family"), []string{"taylor"}); err == nil {
		t.Error("Combine with fewer values should fail")
	}
	if _, err := Combine(New("name"), []string{"taylor", "otwell"}); err == nil {
		t.Error("Combine with more values should fail")
	}
}

func TestCollapseFlatten(t *testing.T) {
	// Source: SupportCollectionTest::testCollapse, testCollapseWithNestedCollections
	eq(t, CollapseSlices(New([]int{1}, []int{2, 3}, nil)), 1, 2, 3)
	eq(t, Collapse(New(New(1, 2), New(3))), 1, 2, 3)

	// Source: SupportCollectionTest::testFlatten, testFlattenWithDepth
	c := New[any]([]any{"#foo", []any{"#bar", []any{"#baz"}}}, "#zap")
	if got := Flatten(c).items; !slices.Equal(got, []any{"#foo", "#bar", "#baz", "#zap"}) {
		t.Errorf("Flatten = %v", got)
	}
	got := Flatten(c, 1).items
	if len(got) != 3 || got[0] != "#foo" || got[2] != "#zap" {
		t.Errorf("Flatten(1) = %v", got)
	}
	got = Flatten(c, 2).items
	if len(got) != 4 || got[1] != "#bar" || got[3] != "#zap" {
		t.Errorf("Flatten(2) = %v", got)
	}
	// Source: SupportCollectionTest::testFlattenIgnoresKeys, testFlattenWithMixedCollectionTypes
	mixed := New[any](map[string]any{"b": "y", "a": "x"}, New[any]("z"))
	if got := Flatten(mixed).items; !slices.Equal(got, []any{"x", "y", "z"}) {
		t.Errorf("Flatten mixed = %v", got)
	}
}

type shape interface{ Area() int }
type square struct{ side int }
type circle struct{}

func (s square) Area() int { return s.side * s.side }
func (circle) Area() int   { return 3 }

func TestOfTypeEnsure(t *testing.T) {
	// Source: SupportCollectionTest::testWhereInstanceOf
	items := New[shape](square{2}, circle{}, square{3})
	sq := OfType[square](items)
	if sq.Count() != 2 || sq.items[1].side != 3 {
		t.Errorf("OfType = %v", sq.items)
	}
	// Source: SupportCollectionTest::testEnsureForScalar, testEnsureForObjects, testEnsureForInheritance
	if _, err := Ensure[square](items); err == nil {
		t.Error("Ensure should fail on a circle")
	} else {
		var ee *EnsureError
		if !errors.As(err, &ee) || ee.Index != 1 || !strings.Contains(err.Error(), "circle") {
			t.Errorf("Ensure err = %v", err)
		}
	}
	all, err := Ensure[shape](New[any](square{1}, circle{}))
	if err != nil || all.Count() != 2 {
		t.Errorf("Ensure interface = %v, %v", all.items, err)
	}
}

func TestChunking(t *testing.T) {
	// Source: SupportCollectionTest::testChunk, testChunkWhenGivenZeroAsSize, testChunkWhenGivenLessThanZero
	c := Range(1, 10)
	chunks(t, Chunk(c, 3), []int{1, 2, 3}, []int{4, 5, 6}, []int{7, 8, 9}, []int{10})
	chunks(t, Chunk(c, 0))
	chunks(t, Chunk(c, -1))
	chunks(t, Chunk(Empty[int](), 2))

	// Source: SupportCollectionTest::testSplitIn
	chunks(t, SplitIn(c, 3), []int{1, 2, 3, 4}, []int{5, 6, 7, 8}, []int{9, 10})
	// Source: SupportCollectionTest::testSplitInThrowsExceptionForInvalidNumberOfGroups
	mustPanic(t, func() { SplitIn(c, 0) })

	// Source: SupportCollectionTest::testSplitCollectionWithADivisibleCount ... testSplitEmptyCollection
	letters := func(s string) Collection[string] { return From(strings.Split(s, "")) }
	chunks(t, Split(letters("abcd"), 2), []string{"a", "b"}, []string{"c", "d"})
	chunks(t, Split(letters("abcde"), 2), []string{"a", "b", "c"}, []string{"d", "e"})
	chunks(t, Split(letters("abc"), 4), []string{"a"}, []string{"b"}, []string{"c"})
	chunks(t, Split(letters("abcd"), 3), []string{"a", "b"}, []string{"c"}, []string{"d"})
	chunks(t, Split(letters("abcde"), 3), []string{"a", "b"}, []string{"c", "d"}, []string{"e"})
	chunks(t, Split(letters("abcdefghij"), 6), []string{"a", "b"}, []string{"c", "d"}, []string{"e", "f"}, []string{"g", "h"}, []string{"i"}, []string{"j"})
	chunks(t, Split(Empty[string](), 2))
	// Source: SupportCollectionTest::testSplitThrowsExceptionForInvalidNumberOfGroups, ...ForNegativeNumberOfGroups
	mustPanic(t, func() { Split(c, 0) })
	mustPanic(t, func() { Split(c, -1) })

	// Source: SupportCollectionTest::testChunkWhileOnEqualElements
	chunks(t, ChunkWhile(From(strings.Split("AABBCCCD", "")), func(v string, chunk Collection[string]) bool {
		last, _ := chunk.Last()
		return last == v
	}), []string{"A", "A"}, []string{"B", "B"}, []string{"C", "C", "C"}, []string{"D"})
	// Source: SupportCollectionTest::testChunkWhileOnContiguouslyIncreasingIntegers
	chunks(t, ChunkWhile(New(1, 4, 9, 10, 11, 12, 15, 16, 19, 20, 21), func(v int, chunk Collection[int]) bool {
		last, _ := chunk.Last()
		return last+1 == v
	}), []int{1}, []int{4}, []int{9, 10, 11, 12}, []int{15, 16}, []int{19, 20, 21})
	chunks(t, ChunkWhile(Empty[int](), func(int, Collection[int]) bool { return true }))

	// Source: SupportCollectionTest::testChunkByWithCallback, testChunkByWithEmptyCollection, testChunkByWithSingleItem
	chunks(t, ChunkBy(New(1, 1, 2, 2, 3, 3, 3), func(v int) int { return v }), []int{1, 1}, []int{2, 2}, []int{3, 3, 3})
	chunks(t, ChunkBy(Empty[int](), func(v int) int { return v }))
	chunks(t, ChunkBy(New(7), func(v int) int { return v }), []int{7})
}

func TestSliding(t *testing.T) {
	// Source: SupportCollectionTest::testSliding
	times := func(n int) Collection[int] { return Times(n, func(i int) int { return i }) }
	chunks(t, Sliding(times(0), 2))
	chunks(t, Sliding(times(1), 2))
	chunks(t, Sliding(times(2), 2), []int{1, 2})
	chunks(t, Sliding(times(3), 2), []int{1, 2}, []int{2, 3})
	chunks(t, Sliding(times(1), 2, 3))
	chunks(t, Sliding(times(2), 2, 3), []int{1, 2})
	chunks(t, Sliding(times(4), 2, 3), []int{1, 2})
	chunks(t, Sliding(times(5), 2, 3), []int{1, 2}, []int{4, 5})
	chunks(t, Sliding(times(2), 3))
	chunks(t, Sliding(times(4), 3), []int{1, 2, 3}, []int{2, 3, 4})
	chunks(t, Sliding(times(4), 3, 2), []int{1, 2, 3})
	chunks(t, Sliding(times(6), 3, 2), []int{1, 2, 3}, []int{3, 4, 5})
	mustPanic(t, func() { Sliding(times(5), 0, 1) })
	mustPanic(t, func() { Sliding(times(5), -1, 1) })
	mustPanic(t, func() { Sliding(times(5), 2, 0) })
	mustPanic(t, func() { Sliding(times(5), 2, -1) })
}

func TestUniqueDuplicatesDiffIntersect(t *testing.T) {
	// Source: SupportCollectionTest::testUnique, testUniqueWithCallback
	eq(t, Unique(New("Hello", "World", "World")), "Hello", "World")
	eq(t, UniqueBy(users, func(u user) string { return u.Role }).Keys(), 0, 1)
	// Source: SupportCollectionTest::testDuplicates, testDuplicatesWithKey
	eq(t, Duplicates(New("1", "2", "1", "laravel", "", "laravel", "php", "")), "1", "laravel", "")
	eq(t, DuplicatesBy(users, func(u user) string { return u.Role }).Keys(), 0)
	// Source: SupportCollectionTest::testDiffCollection, testDiffNull
	eq(t, Diff(New("id1", "first_word1"), []string{"first_word1", "x"}), "id1")
	eq(t, Diff(New(1, 2, 3, 4), []int{2}, []int{4}), 1, 3)
	eq(t, Diff(New(1, 2)), 1, 2)
	// Source: SupportCollectionTest::testDiffUsingWithCollection
	ci := func(a, b string) bool { return strings.EqualFold(a, b) }
	eq(t, New("en_GB", "fr", "HR").DiffFunc([]string{"en_gb", "hr"}, ci), "fr")
	// Source: SupportCollectionTest::testIntersectCollection, testIntersectUsingCollection
	eq(t, Intersect(New("Taylor", "Otwell"), []string{"Taylor"}), "Taylor")
	eq(t, New("green", "brown", "blue").IntersectFunc([]string{"GREEN", "white"}, ci), "green")
	eq(t, Intersect(New(1), nil))
}

func TestFlipWhere(t *testing.T) {
	// Source: SupportCollectionTest::testFlip
	f := Flip(New("taylor", "laravel"))
	if v, _ := f.Get("laravel"); v != 1 || !slices.Equal(f.Keys(), []string{"taylor", "laravel"}) {
		t.Errorf("Flip = %v", f.ToMap())
	}
	// Source: SupportCollectionTest::testWhereIn, testWhereNotIn
	ids := func(c Collection[user]) []int { return Map(c, func(u user) int { return u.ID }).items }
	id := func(u user) int { return u.ID }
	if got := ids(WhereIn(users, id, 1, 3)); !slices.Equal(got, []int{1, 3}) {
		t.Errorf("WhereIn = %v", got)
	}
	if got := ids(WhereNotIn(users, id, 1, 3)); !slices.Equal(got, []int{2}) {
		t.Errorf("WhereNotIn = %v", got)
	}
	// Source: SupportCollectionTest::testBetween, testWhereNotBetween
	if got := ids(WhereBetween(users, id, 2, 3)); !slices.Equal(got, []int{2, 3}) {
		t.Errorf("WhereBetween = %v", got)
	}
	if got := ids(WhereNotBetween(users, id, 2, 3)); !slices.Equal(got, []int{1}) {
		t.Errorf("WhereNotBetween = %v", got)
	}
}

func TestAggregates(t *testing.T) {
	// Source: SupportCollectionTest::testGettingSumFromCollection, testCanSumValuesWithoutACallback, testGettingSumFromEmptyCollection
	if Sum(New(1, 2, 3, 4, 5)) != 15 || Sum(Empty[int]()) != 0 {
		t.Error("Sum")
	}
	if SumBy(users, func(u user) int { return u.ID }) != 6 {
		t.Error("SumBy")
	}
	// Source: SupportCollectionTest::testGettingMaxItemsFromCollection, testGettingMinItemsFromCollection
	if v, _ := Max(New(1, 5, 3)); v != 5 {
		t.Error("Max")
	}
	if v, _ := Min(New(4, 1, 3)); v != 1 {
		t.Error("Min")
	}
	if _, ok := Max(Empty[int]()); ok {
		t.Error("Max on empty")
	}
	if _, ok := Min(Empty[int]()); ok {
		t.Error("Min on empty")
	}
	if v, _ := MaxBy(users, func(u user) string { return u.Name }); v != "Taylor" {
		t.Error("MaxBy")
	}
	if v, _ := MinBy(users, func(u user) int { return u.ID }); v != 1 {
		t.Error("MinBy")
	}
	// Source: SupportCollectionTest::testGettingAvgItemsFromCollection
	if v, _ := Avg(New(1, 2, 3, 4)); v != 2.5 {
		t.Errorf("Avg = %v", v)
	}
	if v, _ := Average(New(2.0, 4.0)); v != 3 {
		t.Errorf("Average = %v", v)
	}
	if v, _ := AvgBy(users, func(u user) int { return u.ID }); v != 2 {
		t.Errorf("AvgBy = %v", v)
	}
	if _, ok := Avg(Empty[int]()); ok {
		t.Error("Avg on empty")
	}
	// Source: SupportCollectionTest::testMedianValueWithArrayCollection, testEvenMedianCollection,
	// testMedianOutOfOrderCollection, testMedianOnEmptyCollectionReturnsNull
	medians := []struct {
		items []int
		want  float64
	}{
		{[]int{1, 2, 2, 4}, 2},
		{[]int{0, 3}, 1.5},
		{[]int{1, 5, 3, 2, 4}, 3},
		{[]int{10, 1}, 5.5},
	}
	for _, m := range medians {
		if v, ok := Median(From(m.items)); !ok || v != m.want {
			t.Errorf("Median(%v) = %v, want %v", m.items, v, m.want)
		}
	}
	if _, ok := Median(Empty[int]()); ok {
		t.Error("Median on empty")
	}
	// Source: SupportCollectionTest::testMode, testWithMultipleModeValues, testModeOnNullCollection, testModeOnCollectionWithFloats
	if got := Mode(New(1, 2, 3, 4, 4, 5)); !slices.Equal(got, []int{4}) {
		t.Errorf("Mode = %v", got)
	}
	if got := Mode(New(1, 2, 2, 1)); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("Mode multiple = %v", got)
	}
	if got := Mode(Empty[int]()); got != nil {
		t.Errorf("Mode empty = %v", got)
	}
	if got := Mode(New(1.5, 2.5, 1.5)); !slices.Equal(got, []float64{1.5}) {
		t.Errorf("Mode floats = %v", got)
	}
}

func TestKeyedCollection(t *testing.T) {
	// Source: SupportCollectionTest::testOnly, testExcept, testForgetSingleKey, testGetOrPut, testPutAddsItemToCollection
	kc := KeyedOf(omap.P("first", "Taylor"), omap.P("last", "Otwell"), omap.P("email", "taylor@example.com"))
	if got := kc.Only("email", "first").Keys().items; !slices.Equal(got, []string{"first", "email"}) {
		t.Errorf("Only = %v", got)
	}
	if got := kc.Except("last").Keys().items; !slices.Equal(got, []string{"first", "email"}) {
		t.Errorf("Except = %v", got)
	}
	if kc.Count() != 3 || !kc.Has("first", "last") || kc.Has("first", "x") || kc.Has() || !kc.HasAny("x", "email") || kc.HasAny("x") {
		t.Error("Count/Has/HasAny")
	}
	if kc.GetOr("missing", "def") != "def" || kc.GetOr("first", "def") != "Taylor" {
		t.Error("GetOr")
	}
	if got := kc.GetOrPut("name", func() string { return "taylor" }); got != "taylor" {
		t.Errorf("GetOrPut new = %q", got)
	}
	if got := kc.GetOrPut("name", func() string { return "other" }); got != "taylor" {
		t.Errorf("GetOrPut existing = %q", got)
	}
	kc.Put("first", "T").Forget("name")
	if v, _ := kc.Get("first"); v != "T" || kc.Count() != 3 {
		t.Errorf("Put/Forget: %v", kc.ToMap())
	}
	// Source: SupportCollectionTest::testPullRetrievesItemFromCollection (keyed)
	if v, ok := kc.Pull("email"); !ok || v != "taylor@example.com" || kc.Has("email") {
		t.Error("Pull")
	}
	if _, ok := kc.Pull("email"); ok {
		t.Error("Pull missing")
	}
	k, v, ok := kc.First()
	if !ok || k != "first" || v != "T" {
		t.Errorf("First = %q %q", k, v)
	}
	k, _, _ = kc.Last()
	if k != "last" {
		t.Errorf("Last key = %q", k)
	}

	// Source: SupportCollectionTest::testMergeCollection, testUnionCollection
	a := KeyedOf(omap.P("name", "Hello"), omap.P("id", "1"))
	b := KeyedOf(omap.P("id", "2"), omap.P("x", "y"))
	merged := a.Merge(b)
	if got := merged.Values().items; !slices.Equal(got, []string{"Hello", "2", "y"}) {
		t.Errorf("Merge = %v", got)
	}
	union := a.Union(b)
	if got := union.Values().items; !slices.Equal(got, []string{"Hello", "1", "y"}) {
		t.Errorf("Union = %v", got)
	}
	if got, _ := a.Get("id"); got != "1" {
		t.Error("Merge must not change the receiver")
	}

	// Source: SupportCollectionTest::testDiffKeys, testIntersectByKeys, testDiffAssoc, testIntersectAssocCollection
	if got := a.DiffKeys(b).Keys().items; !slices.Equal(got, []string{"name"}) {
		t.Errorf("DiffKeys = %v", got)
	}
	if got := a.IntersectByKeys(b).Keys().items; !slices.Equal(got, []string{"id"}) {
		t.Errorf("IntersectByKeys = %v", got)
	}
	c1 := KeyedOf(omap.P("id", 1), omap.P("first_word", 2), omap.P("second", 3))
	c2 := KeyedOf(omap.P("id", 123), omap.P("first_word", 2))
	if got := DiffAssoc(c1, c2).Keys().items; !slices.Equal(got, []string{"id", "second"}) {
		t.Errorf("DiffAssoc = %v", got)
	}
	if got := IntersectAssoc(c1, c2).Keys().items; !slices.Equal(got, []string{"first_word"}) {
		t.Errorf("IntersectAssoc = %v", got)
	}

	// Source: SupportCollectionTest::testSortKeys, testSortKeysDesc, testSortKeysUsing
	s := KeyedOf(omap.P("b", 2), omap.P("a", 1), omap.P("c", 3))
	if got := SortKeys(s).Keys().items; !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("SortKeys = %v", got)
	}
	if got := SortKeysDesc(s).Keys().items; !slices.Equal(got, []string{"c", "b", "a"}) {
		t.Errorf("SortKeysDesc = %v", got)
	}
	if got := s.SortFunc(func(x, y int) int { return y - x }).Keys().items; !slices.Equal(got, []string{"c", "b", "a"}) {
		t.Errorf("SortFunc = %v", got)
	}

	// Filter, Reject, Transform, MapValues, FlipKeyed, Each
	if got := s.Filter(func(_ string, v int) bool { return v > 1 }).Keys().items; !slices.Equal(got, []string{"b", "c"}) {
		t.Errorf("Filter = %v", got)
	}
	if got := s.Reject(func(_ string, v int) bool { return v > 1 }).Keys().items; !slices.Equal(got, []string{"a"}) {
		t.Errorf("Reject = %v", got)
	}
	if got := s.Transform(func(_ string, v int) int { return v * 10 }).Values().items; !slices.Equal(got, []int{20, 10, 30}) {
		t.Errorf("Transform = %v", got)
	}
	strs := MapValues(s, func(k string, v int) string { return k + strconv.Itoa(v) })
	if got := strs.Values().items; !slices.Equal(got, []string{"b2", "a1", "c3"}) {
		t.Errorf("MapValues = %v", got)
	}
	flipped := FlipKeyed(s)
	if got, _ := flipped.Get(3); got != "c" {
		t.Errorf("FlipKeyed = %v", flipped.ToMap())
	}
	var visited []string
	s.Each(func(k string, _ int) bool { visited = append(visited, k); return k != "a" })
	if !slices.Equal(visited, []string{"b", "a"}) {
		t.Errorf("Each = %v", visited)
	}
}

func TestKeyedConstructorsAndJSON(t *testing.T) {
	m := KeyedFromMap(map[string]int{"b": 2, "a": 1})
	if got := m.Keys().items; !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("KeyedFromMap keys = %v", got)
	}
	b, err := json.Marshal(m)
	if err != nil || string(b) != `{"a":1,"b":2}` {
		t.Errorf("Marshal = %s %v", b, err)
	}
	var back KeyedCollection[string, int]
	if err := json.Unmarshal([]byte(`{"z":1,"y":2}`), &back); err != nil {
		t.Fatal(err)
	}
	if got := back.Keys().items; !slices.Equal(got, []string{"z", "y"}) {
		t.Errorf("Unmarshal order = %v", got)
	}
	if err := json.Unmarshal([]byte(`[1]`), &back); err == nil {
		t.Error("Unmarshal array should fail")
	}
	clone := m.Clone()
	clone.Put("c", 3)
	if m.Count() != 2 || m.ToMap()["a"] != 1 {
		t.Error("Clone must not share storage")
	}

	om := omap.New[string, int](0)
	w := Keyed(om)
	w.Put("x", 1)
	if om.Len() != 1 {
		t.Error("Keyed must wrap without copying")
	}
	empty := NewKeyed[string, int]()
	if !empty.IsEmpty() || empty.IsNotEmpty() {
		t.Error("NewKeyed should be empty")
	}

	// The zero value is safe to read.
	var zero KeyedCollection[string, int]
	if zero.Count() != 0 || zero.Has("a") || zero.HasAny("a") || zero.Keys().Count() != 0 || zero.Values().Count() != 0 {
		t.Error("zero value reads")
	}
	if _, ok := zero.Get("a"); ok {
		t.Error("zero Get")
	}
	if _, _, ok := zero.First(); ok {
		t.Error("zero First")
	}
	if _, _, ok := zero.Last(); ok {
		t.Error("zero Last")
	}
	if len(zero.ToMap()) != 0 || zero.Forget("a").Count() != 0 || zero.Clone().Count() != 0 {
		t.Error("zero ToMap/Forget/Clone")
	}
	if b, _ := zero.MarshalJSON(); string(b) != "{}" {
		t.Errorf("zero MarshalJSON = %s", b)
	}
	if Keyed[string, int](nil).Put("a", 1).Count() != 1 {
		t.Error("Keyed(nil) should be usable")
	}
	if zero.Filter(func(string, int) bool { return true }).Count() != 0 {
		t.Error("zero Filter")
	}
}

func TestGroupsDoNotShareCapacity(t *testing.T) {
	g := GroupBy(New(1, 2, 3, 4), func(v int) bool { return v%2 == 0 })
	odd, _ := g.Get(false)
	odd.Push(99)
	even, _ := g.Get(true)
	eq(t, even, 2, 4)
}
