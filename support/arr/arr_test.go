package arr_test

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/omap"
)

type (
	M = map[string]any
	L = []any
)

func eq(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("\n got: %#v\nwant: %#v", got, want)
	}
}

func get(t *testing.T, data any, key string) any {
	t.Helper()
	v, ok := arr.Get(data, key)
	if !ok {
		t.Fatalf("Get(%q) not found", key)
	}
	return v
}

func op(pairs ...omap.Pair[string, any]) *omap.Map[string, any] { return omap.Of(pairs...) }

func p(k string, v any) omap.Pair[string, any] { return omap.P(k, v) }

// Source: SupportArrTest::testAccessible
func TestAccessible(t *testing.T) {
	for _, v := range []any{M{}, L{}, M{"a": 1}, L{1}, omap.New[string, any](0)} {
		if !arr.Accessible(v) {
			t.Errorf("Accessible(%#v) = false", v)
		}
	}
	for _, v := range []any{nil, "abc", 1, 1.5, true, map[string]int{}} {
		if arr.Accessible(v) {
			t.Errorf("Accessible(%#v) = true", v)
		}
	}
}

// Source: SupportArrTest::testAdd
func TestAdd(t *testing.T) {
	eq(t, arr.Add(M{"name": "Desk"}, "price", 100), M{"name": "Desk", "price": 100})
	eq(t, arr.Add(M{}, "surname", "Mövsümov"), M{"surname": "Mövsümov"})
	eq(t, arr.Add(M{}, "developer.name", "Ferid"), M{"developer": M{"name": "Ferid"}})
	eq(t, arr.Add(M{"name": nil}, "name", "x"), M{"name": "x"})
	eq(t, arr.Add(M{"name": "a"}, "name", "x"), M{"name": "a"})
}

// Source: SupportArrTest::testPush
func TestPush(t *testing.T) {
	m := M{}
	if err := arr.Push(m, "office.furniture", "Desk"); err != nil {
		t.Fatal(err)
	}
	eq(t, m, M{"office": M{"furniture": L{"Desk"}}})
	_ = arr.Push(m, "office.furniture", "Chair", "Lamp")
	eq(t, m, M{"office": M{"furniture": L{"Desk", "Chair", "Lamp"}}})

	m = M{"foo": "bar"}
	if err := arr.Push(m, "foo", "x"); !errors.Is(err, arr.ErrType) {
		t.Fatalf("err = %v", err)
	}
}

// Source: SupportArrTest::testCollapse
func TestCollapse(t *testing.T) {
	eq(t, arr.Collapse([][]any{{"foo", "bar"}, {"baz"}}), L{"foo", "bar", "baz"})
	eq(t, arr.Collapse([][]int{{1}, {2}, {3}, {4, 5}, {6}}), []int{1, 2, 3, 4, 5, 6})
	eq(t, len(arr.Collapse([][]int{})), 0)
}

// Source: SupportArrTest::testCrossJoin
func TestCrossJoin(t *testing.T) {
	eq(t, arr.CrossJoin([]int{1}, []int{2}), [][]int{{1, 2}})
	eq(t, arr.CrossJoin([]any{1, 2}, []any{"a", "b"}), [][]any{{1, "a"}, {1, "b"}, {2, "a"}, {2, "b"}})
	eq(t, arr.CrossJoin([]int{1, 2}, []int{}), [][]int{})
	eq(t, arr.CrossJoin[int](), [][]int{{}})
}

// Source: SupportArrTest::testDot
func TestDot(t *testing.T) {
	eq(t, arr.Dot(M{"foo": M{"bar": "baz"}}), M{"foo.bar": "baz"})
	eq(t, arr.Dot(M{"10": 100}), M{"10": 100})
	eq(t, arr.Dot(M{"foo": M{"10": 100}}), M{"foo.10": 100})
	eq(t, arr.Dot(M{}), M{})
	eq(t, arr.Dot(M{"foo": M{}}), M{"foo": M{}})
	eq(t, arr.Dot(M{"foo": M{"bar": L{}}}), M{"foo.bar": L{}})
	eq(t, arr.Dot(M{"user": M{"name": "Taylor", "age": 25, "languages": L{"PHP", "C#"}}}), M{
		"user.name": "Taylor", "user.age": 25, "user.languages.0": "PHP", "user.languages.1": "C#",
	})
	eq(t, arr.Dot(L{"foo", M{"a": "b"}}), M{"0": "foo", "1.a": "b"})
	eq(t, arr.Dot(op(p("x", M{"y": 1}))), M{"x.y": 1})
}

// Source: SupportArrTest::testDotWithDepth
func TestDotWithDepth(t *testing.T) {
	user := M{"user": M{"name": "Taylor", "address": M{"city": "Dallas"}}}
	eq(t, arr.DotDepth(user, "", 1), M{"user.name": "Taylor", "user.address": M{"city": "Dallas"}})
	deep := M{"user": M{"address": M{"city": M{"name": "Dallas"}}}}
	eq(t, arr.DotDepth(deep, "", 2), M{"user.address.city": M{"name": "Dallas"}})
	eq(t, arr.DotDepth(deep, "", -1), M{"user.address.city.name": "Dallas"})
	eq(t, arr.DotDepth(M{"foo": M{"bar": M{}}}, "", 1), M{"foo.bar": M{}})
	eq(t, arr.DotDepth(user, "", 0), user)
	eq(t, arr.DotDepth(M{"user": M{"name": "Taylor"}}, "prefix.", 1), M{"prefix.user.name": "Taylor"})
}

// Source: SupportArrTest::testUndot
func TestUndot(t *testing.T) {
	eq(t, arr.Undot(M{
		"user.name": "Taylor", "user.age": 25, "user.languages.0": "PHP", "user.languages.1": "C#",
	}), M{"user": M{"name": "Taylor", "age": 25, "languages": L{"PHP", "C#"}}})
	eq(t, arr.Undot(M{"pagination.previous": "<<", "pagination.next": ">>"}),
		M{"pagination": M{"previous": "<<", "next": ">>"}})
	eq(t, arr.Undot(M{"0": "foo", "foo.bar": "baz", "foo.baz": M{"a": "b"}}),
		M{"0": "foo", "foo": M{"bar": "baz", "baz": M{"a": "b"}}})
	eq(t, arr.Undot(M{"a.1": "x"}), M{"a": M{"1": "x"}})
}

// Source: SupportArrTest::testExcept
func TestExcept(t *testing.T) {
	m := M{"name": "taylor", "age": 26}
	eq(t, arr.Except(m, "name"), M{"age": 26})
	eq(t, arr.Except(m, "name", "age"), M{})
	nested := M{"name": "taylor", "framework": M{"language": "PHP", "name": "Laravel"}}
	eq(t, arr.Except(nested, "name"), M{"framework": M{"language": "PHP", "name": "Laravel"}})
	eq(t, arr.Except(nested, "framework.language"), M{"name": "taylor", "framework": M{"name": "Laravel"}})
	eq(t, nested["framework"], M{"language": "PHP", "name": "Laravel"}) // input untouched
}

// Source: SupportArrTest::testExceptValues
func TestExceptValues(t *testing.T) {
	eq(t, arr.ExceptValues([]string{"foo", "bar", "baz", "qux"}, "baz"), []string{"foo", "bar", "qux"})
	eq(t, arr.ExceptValues([]int{1, 2, 3, 4}, 2, 4), []int{1, 3})
}

// Source: SupportArrTest::testExists
func TestExists(t *testing.T) {
	if !arr.Exists(L{1}, "0") || !arr.Exists(L{nil}, "0") || !arr.Exists(M{"a": 1}, "a") || !arr.Exists(M{"a": nil}, "a") {
		t.Fatal("Exists false negative")
	}
	if arr.Exists(L{1}, "1") || arr.Exists(L{nil}, "1") || arr.Exists(M{"a": 1}, "b") || arr.Exists(M{"a": M{"b": 1}}, "a.b") {
		t.Fatal("Exists false positive")
	}
	if arr.Exists(L{1}, "-1") || arr.Exists(L{1}, "00") || arr.Exists("x", "0") {
		t.Fatal("Exists bad index")
	}
}

// Source: SupportArrTest::testWhereNotNull
func TestWhereNotNull(t *testing.T) {
	eq(t, arr.WhereNotNull(L{nil, 0, false, "", nil, L{}}), L{0, false, "", L{}})
	eq(t, arr.WhereNotNull(L{1, 2}), L{1, 2})
	eq(t, arr.WhereNotNull(L{nil, nil}), L{})
}

// Source: SupportArrTest::testFirst
func TestFirst(t *testing.T) {
	s := []int{100, 200, 300}
	v, ok := arr.First(s, func(v, _ int) bool { return v >= 150 })
	eq(t, v, 200)
	eq(t, ok, true)
	v, _ = arr.First(s, nil)
	eq(t, v, 100)
	_, ok = arr.First(s, func(v, _ int) bool { return v > 500 })
	eq(t, ok, false)
	_, ok = arr.First([]int{}, nil)
	eq(t, ok, false)
}

// Source: SupportArrTest::testLast
func TestLast(t *testing.T) {
	s := []int{100, 200, 300}
	v, _ := arr.Last(s, func(v, _ int) bool { return v < 250 })
	eq(t, v, 200)
	v, _ = arr.Last(s, func(_, i int) bool { return i < 2 })
	eq(t, v, 200)
	v, _ = arr.Last(s, nil)
	eq(t, v, 300)
	_, ok := arr.Last([]int{}, nil)
	eq(t, ok, false)
}

// Source: SupportArrTest::testJoin
func TestJoin(t *testing.T) {
	eq(t, arr.Join([]string{"a", "b", "c"}, ", ", ""), "a, b, c")
	eq(t, arr.Join([]string{"a", "b", "c"}, ", ", " and "), "a, b and c")
	eq(t, arr.Join([]string{"a", "b"}, ", ", " and "), "a and b")
	eq(t, arr.Join([]string{"a"}, ", ", " and "), "a")
	eq(t, arr.Join([]string{}, ", ", " and "), "")
}

// Source: SupportArrTest::testFlatten
func TestFlatten(t *testing.T) {
	eq(t, arr.Flatten(L{"#foo", "#bar", "#baz"}, -1), L{"#foo", "#bar", "#baz"})
	eq(t, arr.Flatten(L{L{"#foo", "#bar"}, "#baz"}, -1), L{"#foo", "#bar", "#baz"})
	eq(t, arr.Flatten(L{L{"#foo", nil}, "#baz", nil}, -1), L{"#foo", nil, "#baz", nil})
	eq(t, arr.Flatten(L{L{"#foo", L{"#bar"}}, L{"#baz"}}, -1), L{"#foo", "#bar", "#baz"})
	eq(t, arr.Flatten(L{M{"#foo": L{"#bar", "#zap"}}, "#baz"}, -1), L{"#bar", "#zap", "#baz"})
}

// Source: SupportArrTest::testFlattenWithDepth
func TestFlattenWithDepth(t *testing.T) {
	s := L{L{"#foo", L{"#bar", L{"#baz"}}}, "#zap"}
	eq(t, arr.Flatten(s, 1), L{"#foo", L{"#bar", L{"#baz"}}, "#zap"})
	eq(t, arr.Flatten(s, 2), L{"#foo", "#bar", L{"#baz"}, "#zap"})
}

// Source: SupportArrTest::testGet
func TestGet(t *testing.T) {
	eq(t, get(t, M{"products.desk": M{"price": 100}}, "products.desk"), M{"price": 100})
	eq(t, get(t, M{"products": M{"desk": M{"price": 100}}}, "products.desk"), M{"price": 100})

	nulls := M{"foo": nil, "bar": M{"baz": nil}}
	eq(t, arr.GetOr(nulls, "foo", "default"), nil)
	eq(t, arr.GetOr(nulls, "bar.baz", "default"), nil)

	o := op(p("child", op(p("products", M{"desk": M{"price": 100}}))))
	eq(t, get(t, M{"parent": o}, "parent.child.products.desk"), M{"price": 100})
	eq(t, arr.GetOr(M{"parent": o}, "parent.child.desk", nil), nil)
	eq(t, arr.GetOr(M{"parent": M{"products": M{"desk": nil}}}, "parent.products.desk.price", nil), nil)

	eq(t, arr.GetOr(nil, "foo", "default"), "default")
	eq(t, arr.GetOr(false, "foo", "default"), "default")

	list := M{"products": L{M{"name": "desk"}, M{"name": "chair"}}}
	eq(t, get(t, list, "products.0.name"), "desk")
	eq(t, get(t, list, "products.1.name"), "chair")
	eq(t, arr.GetOr(list, "products.2.name", "none"), "none")

	names := M{"names": M{"developer": "taylor"}}
	eq(t, arr.GetOr(names, "names.otherDeveloper", "dayle"), "dayle")
	eq(t, arr.GetOrElse(names, "names.otherDeveloper", func() any { return "dayle" }), "dayle")
	eq(t, arr.GetOrElse(names, "names.developer", func() any { return "dayle" }), "taylor")

	eq(t, get(t, M{"": "bar"}, ""), "bar")
	eq(t, get(t, M{"": M{"": "bar"}}, "."), "bar")
	eq(t, arr.GetOr(M{"a": 1}, "b", 2), 2)
}

// Source: SupportArrTest::testItGetsAString
func TestItGetsAString(t *testing.T) {
	m := M{"name": "Taylor", "age": 25, "nested": M{"k": "v"}}
	s, err := arr.String(m, "name")
	eq(t, s, "Taylor")
	eq(t, err, nil)
	s, _ = arr.String(m, "nested.k")
	eq(t, s, "v")
	s, _ = arr.String(m, "missing", "default")
	eq(t, s, "default")
	_, err = arr.String(m, "age")
	if !errors.Is(err, arr.ErrType) || err.Error() != "arr: value has the wrong type: Array value for key [age] must be a string, integer found" {
		t.Fatalf("err = %v", err)
	}
}

// Source: SupportArrTest::testItGetsAnInteger
func TestItGetsAnInteger(t *testing.T) {
	m := M{"i": 25, "i64": int64(7), "u8": uint8(3), "num": json.Number("12"), "f": 1.5, "s": "1", "big": uint64(1 << 63)}
	for key, want := range map[string]int{"i": 25, "i64": 7, "u8": 3, "num": 12} {
		n, err := arr.Integer(m, key)
		if err != nil || n != want {
			t.Errorf("Integer(%s) = %d, %v", key, n, err)
		}
	}
	n, _ := arr.Integer(m, "missing", 9)
	eq(t, n, 9)
	for _, key := range []string{"f", "s", "big", "missing"} {
		if _, err := arr.Integer(m, key); !errors.Is(err, arr.ErrType) {
			t.Errorf("Integer(%s) err = %v", key, err)
		}
	}
	for _, v := range []any{int8(1), int16(1), int32(1), uint(1), uint16(1), uint32(1), uint64(1)} {
		if n, err := arr.Integer(M{"v": v}, "v"); err != nil || n != 1 {
			t.Errorf("Integer(%T) = %d %v", v, n, err)
		}
	}
}

// Source: SupportArrTest::testItGetsAFloat
func TestItGetsAFloat(t *testing.T) {
	m := M{"f": 1.5, "f32": float32(2.5), "num": json.Number("3.5"), "i": 1, "bad": json.Number("x")}
	for key, want := range map[string]float64{"f": 1.5, "f32": 2.5, "num": 3.5} {
		f, err := arr.Float(m, key)
		if err != nil || f != want {
			t.Errorf("Float(%s) = %v, %v", key, f, err)
		}
	}
	f, _ := arr.Float(m, "missing", 4.5)
	eq(t, f, 4.5)
	for _, key := range []string{"i", "bad"} {
		if _, err := arr.Float(m, key); !errors.Is(err, arr.ErrType) {
			t.Errorf("Float(%s) err = %v", key, err)
		}
	}
}

// Source: SupportArrTest::testItGetsABoolean
func TestItGetsABoolean(t *testing.T) {
	m := M{"t": true, "s": "true"}
	b, err := arr.Boolean(m, "t")
	eq(t, b, true)
	eq(t, err, nil)
	b, _ = arr.Boolean(m, "missing", true)
	eq(t, b, true)
	if _, err := arr.Boolean(m, "s"); !errors.Is(err, arr.ErrType) {
		t.Fatalf("err = %v", err)
	}
}

// Source: SupportArrTest::testItGetsAnArray
func TestItGetsAnArray(t *testing.T) {
	m := M{"list": L{1}, "map": M{"a": 1}, "s": "x", "b": false, "n": nil, "fl": 1.0}
	v, err := arr.Array(m, "list")
	eq(t, v, L{1})
	eq(t, err, nil)
	v, _ = arr.Array(m, "missing", L{})
	eq(t, v, L{})
	want := map[string]string{"s": "string", "b": "boolean", "n": "NULL", "fl": "double"}
	for key, typ := range want {
		_, err := arr.Array(m, key)
		if err == nil || !errors.Is(err, arr.ErrType) || !strings.Contains(err.Error(), typ+" found") {
			t.Errorf("Array(%s) err = %v", key, err)
		}
	}
	_, err = arr.String(m, "map")
	if err == nil || !strings.Contains(err.Error(), "array found") {
		t.Errorf("err = %v", err)
	}
	_, err = arr.String(M{"x": struct{}{}}, "x")
	if err == nil || !strings.Contains(err.Error(), "struct {} found") {
		t.Errorf("err = %v", err)
	}
}

// Source: SupportArrTest::testHas
func TestHas(t *testing.T) {
	if !arr.Has(M{"products.desk": M{"price": 100}}, "products.desk") {
		t.Fatal("verbatim dotted key")
	}
	products := M{"products": M{"desk": M{"price": 100}}}
	checks := []struct {
		keys []string
		want bool
	}{
		{[]string{"products.desk"}, true},
		{[]string{"products.desk.price"}, true},
		{[]string{"products.foo"}, false},
		{[]string{"products.desk.foo"}, false},
		{[]string{"products.desk", "products.desk.price"}, true},
		{[]string{"products", "products"}, true},
		{[]string{"foo"}, false},
		{[]string{}, false},
		{[]string{"products.desk", "products.price"}, false},
	}
	for _, c := range checks {
		if got := arr.Has(products, c.keys...); got != c.want {
			t.Errorf("Has(%v) = %v", c.keys, got)
		}
	}
	nulls := M{"foo": nil, "bar": M{"baz": nil}}
	if !arr.Has(nulls, "foo") || !arr.Has(nulls, "bar.baz") {
		t.Fatal("nil values")
	}
	list := M{"products": L{M{"name": "desk"}}}
	if !arr.Has(list, "products.0.name") || arr.Has(list, "products.0.price") {
		t.Fatal("list index")
	}
	if arr.Has(nil, "foo") || arr.Has(false, "foo") || arr.Has(M{}, "") {
		t.Fatal("non-containers")
	}
	if !arr.Has(M{"": "some"}, "") || arr.Has(L{""}, "") {
		t.Fatal("empty key")
	}
	if arr.Has(omap.New[string, any](0), "a") {
		t.Fatal("empty omap")
	}
}

// Source: SupportArrTest::testHasAllMethod
func TestHasAll(t *testing.T) {
	m := M{"name": "Taylor", "age": "", "city": nil}
	if !arr.HasAll(m, "name") || !arr.HasAll(m, "city") || !arr.HasAll(m, "name", "age", "city") {
		t.Fatal("HasAll false negative")
	}
	if arr.HasAll(m, "age", "car") || arr.HasAll(m, "name", "age", "city", "country") || arr.HasAll(m, "foo") {
		t.Fatal("HasAll false positive")
	}
	if !arr.HasAll(M{"user": M{"name": "Taylor"}}, "user.name") || arr.HasAll(M{"user": M{"name": "Taylor"}}, "user.age") {
		t.Fatal("HasAll nested")
	}
}

// Source: SupportArrTest::testHasAnyMethod
func TestHasAny(t *testing.T) {
	m := M{"name": "Taylor", "age": "", "city": nil}
	if !arr.HasAny(m, "name") || !arr.HasAny(m, "city") || !arr.HasAny(m, "name", "email") || arr.HasAny(m, "foo") {
		t.Fatal("HasAny flat")
	}
	if arr.HasAny(M{"name": "a"}, "surname", "password") || arr.HasAny(M{"a": 1}) || arr.HasAny(M{}, "a") {
		t.Fatal("HasAny false positive")
	}
	n := M{"foo": M{"bar": nil, "baz": ""}}
	if !arr.HasAny(n, "foo.bar") || !arr.HasAny(n, "foo.baz") || arr.HasAny(n, "foo.bax") || !arr.HasAny(n, "foo.bax", "foo.baz") {
		t.Fatal("HasAny nested")
	}
}

// Source: SupportArrTest::testEvery
func TestEvery(t *testing.T) {
	eq(t, arr.Every([]int{1, 2}, func(v, _ int) bool { return v > 0 }), true)
	eq(t, arr.Every([]int{1, 2}, func(v, _ int) bool { return v > 1 }), false)
	eq(t, arr.Every([]int{}, func(int, int) bool { return false }), true)
}

// Source: SupportArrTest::testSome
func TestSome(t *testing.T) {
	eq(t, arr.Some([]int{1, 2}, func(v, _ int) bool { return v == 2 }), true)
	eq(t, arr.Some([]int{1, 2}, func(v, _ int) bool { return v == 3 }), false)
}

// Source: SupportArrTest::testIsAssoc
func TestIsAssoc(t *testing.T) {
	eq(t, arr.IsAssoc(M{"a": "a", "0": "b"}), true)
	eq(t, arr.IsAssoc(omap.New[string, any](0)), true)
	eq(t, arr.IsAssoc(L{"a", "b"}), false)
	eq(t, arr.IsAssoc("x"), false)
}

// Source: SupportArrTest::testIsList
func TestIsList(t *testing.T) {
	eq(t, arr.IsList(L{}), true)
	eq(t, arr.IsList(L{1, 2}), true)
	eq(t, arr.IsList(M{"0": "a"}), false)
}

// Source: SupportArrTest::testOnly
func TestOnly(t *testing.T) {
	m := M{"name": "Desk", "price": 100, "orders": 10}
	eq(t, arr.Only(m, "name", "price"), M{"name": "Desk", "price": 100})
	eq(t, arr.Only(m, "nonExistingKey"), M{})
	eq(t, arr.Only(m), M{})
}

// Source: SupportArrTest::testOnlyValues
func TestOnlyValues(t *testing.T) {
	eq(t, arr.OnlyValues([]string{"foo", "bar", "baz"}, "foo", "baz"), []string{"foo", "baz"})
	eq(t, arr.OnlyValues([]int{1, 2, 3}, 4), []int{})
}

// Source: SupportArrTest::testPluck
func TestPluck(t *testing.T) {
	items := L{
		M{"developer": M{"name": "Taylor"}},
		M{"developer": M{"name": "Abigail"}},
	}
	eq(t, arr.Pluck(items, "developer.name"), L{"Taylor", "Abigail"})
	eq(t, arr.Pluck(items, "developer.missing"), L{nil, nil})
}

// Source: SupportArrTest::testPluckWithKeys
func TestPluckWithKeys(t *testing.T) {
	items := L{
		M{"name": "Taylor", "role": "developer"},
		M{"name": "Abigail", "role": "developer"},
		M{"name": "Ok", "id": 7},
	}
	eq(t, arr.PluckKeyed(items[:2], "role", "name"), M{"Taylor": "developer", "Abigail": "developer"})
	eq(t, arr.PluckKeyed(items[:2], "name", "role"), M{"developer": "Abigail"})
	eq(t, arr.PluckKeyed(items[2:], "name", "id"), M{"7": "Ok"})
}

// Source: SupportArrTest::testArrayPluckWithNestedKeys
func TestPluckNestedKeys(t *testing.T) {
	items := L{M{"user": L{"taylor", "otwell"}}, M{"user": L{"dayle", "rees"}}}
	eq(t, arr.Pluck(items, "user.0"), L{"taylor", "dayle"})
	eq(t, arr.PluckKeyed(items, "user.1", "user.0"), M{"taylor": "otwell", "dayle": "rees"})
}

// Source: SupportArrTest::testMap
func TestMap(t *testing.T) {
	eq(t, arr.Map([]string{"a", "b"}, func(v string, i int) string { return v + string(rune('0'+i)) }), []string{"a0", "b1"})
	eq(t, arr.Map([]int{}, func(v, _ int) int { return v }), []int{})
}

// Source: SupportArrTest::testMapWithKeys
func TestMapWithKeys(t *testing.T) {
	data := []M{{"name": "Blastoise", "type": "Water"}, {"name": "Charmander", "type": "Fire"}}
	got := arr.MapWithKeys(data, func(m M, _ int) (string, any) { return m["name"].(string), m["type"] })
	eq(t, got, map[string]any{"Blastoise": "Water", "Charmander": "Fire"})
}

// Source: SupportArrTest::testPrepend
func TestPrepend(t *testing.T) {
	eq(t, arr.Prepend([]string{"one", "two"}, "zero"), []string{"zero", "one", "two"})
	eq(t, arr.Prepend([]string{}, "zero"), []string{"zero"})
}

// Source: SupportArrTest::testPull
func TestPull(t *testing.T) {
	m := M{"name": "Desk", "price": 100}
	v, ok := arr.Pull(m, "name")
	eq(t, v, "Desk")
	eq(t, ok, true)
	eq(t, m, M{"price": 100})

	m = M{"joe@example.com": "Joe", "jane@localhost": "Jane"}
	v, _ = arr.Pull(m, "joe@example.com")
	eq(t, v, "Joe")
	eq(t, m, M{"jane@localhost": "Jane"})

	m = M{"emails": M{"joe@example.com": "Joe", "jane@localhost": "Jane"}}
	v, ok = arr.Pull(m, "emails.joe@example.com")
	eq(t, v, nil)
	eq(t, ok, false)
	eq(t, m, M{"emails": M{"joe@example.com": "Joe", "jane@localhost": "Jane"}})

	m = M{"a": M{"b": 1}}
	v, _ = arr.Pull(m, "a.b")
	eq(t, v, 1)
	eq(t, m, M{"a": M{}})
}

// Source: SupportArrTest::testQuery
func TestQuery(t *testing.T) {
	eq(t, arr.Query(M{}), "")
	eq(t, arr.Query(M{"foo": "bar"}), "foo=bar")
	eq(t, arr.Query(op(p("foo", "bar"), p("bar", "baz"))), "foo=bar&bar=baz")
	eq(t, arr.Query(op(p("foo", "bar"), p("bar", true))), "foo=bar&bar=1")
	eq(t, arr.Query(op(p("foo", "bar"), p("bar", nil))), "foo=bar")
	eq(t, arr.Query(op(p("foo", "bar"), p("bar", ""))), "foo=bar&bar=")
	eq(t, arr.Query(M{"b": false, "a": 1.5}), "a=1.5&b=0")
	eq(t, arr.Query(M{"a b": "c d~+"}), "a%20b=c%20d~%2B")
	eq(t, arr.Query(M{"user": M{"name": "x", "tags": L{"a", "b"}}}),
		"user%5Bname%5D=x&user%5Btags%5D%5B0%5D=a&user%5Btags%5D%5B1%5D=b")
}

// Source: SupportArrTest::testRandom
func TestRandom(t *testing.T) {
	s := []string{"foo", "bar", "baz"}
	one, err := arr.RandomOne(s)
	if err != nil || !slices.Contains(s, one) {
		t.Fatalf("RandomOne = %v %v", one, err)
	}
	two, _ := arr.Random(s, 2)
	if len(two) != 2 || two[0] == two[1] {
		t.Fatalf("Random(2) = %v", two)
	}
	all, _ := arr.Random(s, 3)
	eq(t, all, s)
	none, _ := arr.Random(s, 0)
	eq(t, none, []string{})
}

// Source: SupportArrTest::testRandomOnEmptyArray
func TestRandomOnEmptyArray(t *testing.T) {
	got, err := arr.Random([]int{}, 0)
	eq(t, got, []int{})
	eq(t, err, nil)
	if _, err := arr.RandomOne([]int{}); !errors.Is(err, arr.ErrNotEnoughItems) {
		t.Fatalf("err = %v", err)
	}
}

// Source: SupportArrTest::testRandomThrowsAnErrorWhenRequestingMoreItemsThanAreAvailable
func TestRandomTooMany(t *testing.T) {
	_, err := arr.Random([]string{"foo", "bar"}, 3)
	if !errors.Is(err, arr.ErrNotEnoughItems) ||
		!strings.Contains(err.Error(), "You requested 3 items, but there are only 2 items available") {
		t.Fatalf("err = %v", err)
	}
}

// Source: SupportArrTest::testSet
func TestSet(t *testing.T) {
	m := M{"products": M{"desk": M{"price": 100}}}
	eq(t, arr.Set(m, "products.desk.price", 200), M{"products": M{"desk": M{"price": 200}}})
	eq(t, arr.Set(M{"products": "desk"}, "products.desk.price", 200), M{"products": M{"desk": M{"price": 200}}})
	eq(t, arr.Set(M{"0": "products"}, "products.desk.price", 200), M{"0": "products", "products": M{"desk": M{"price": 200}}})
	eq(t, arr.Set(M{"products": M{}}, "table", 500), M{"products": M{}, "table": 500})
	eq(t, arr.Set(M{}, "table.price", 350), M{"table": M{"price": 350}})
	eq(t, arr.Set(M{"1": "test"}, "1", "hAz"), M{"1": "hAz"})
	eq(t, arr.Set(M{"l": L{"a", M{}}}, "l.1.x", 1), M{"l": L{"a", M{"x": 1}}})
	eq(t, arr.Set(M{"l": L{"a"}}, "l.1", "b"), M{"l": L{"a", "b"}})
	eq(t, arr.Set(M{"l": L{"a"}}, "l.x", "b"), M{"l": M{"x": "b"}})
	o := omap.New[string, any](0)
	arr.Set(M{"o": o}, "o.a.b", 1)
	eq(t, get(t, o, "a.b"), 1)
}

// Source: SupportArrTest::testShuffleKeepsSameValues
func TestShuffle(t *testing.T) {
	s := []int{1, 2, 3, 4, 5}
	got := arr.Shuffle(s)
	eq(t, arr.Sort(got), s)
	eq(t, len(arr.Shuffle([]int{})), 0)
}

// Source: SupportArrTest::testSoleReturnsFirstItemInCollectionIfOnlyOneExists
func TestSole(t *testing.T) {
	v, err := arr.Sole([]string{"foo"}, nil)
	eq(t, v, "foo")
	eq(t, err, nil)
	v, _ = arr.Sole([]string{"foo", "bar"}, func(s string, _ int) bool { return s == "bar" })
	eq(t, v, "bar")
	if _, err := arr.Sole([]string{}, nil); !errors.Is(err, arr.ErrItemNotFound) {
		t.Fatalf("empty: %v", err)
	}
	if _, err := arr.Sole([]string{"a", "a"}, nil); !errors.Is(err, arr.ErrMultipleItemsFound) {
		t.Fatalf("multiple: %v", err)
	}
}

// Source: SupportArrTest::testSort, SupportArrTest::testSortDesc
func TestSort(t *testing.T) {
	eq(t, arr.Sort([]string{"Desk", "Chair", "Table"}), []string{"Chair", "Desk", "Table"})
	eq(t, arr.SortDesc([]string{"Desk", "Chair", "Table"}), []string{"Table", "Desk", "Chair"})
	type item struct{ name string }
	in := []item{{"Desk"}, {"Chair"}}
	eq(t, arr.SortBy(in, func(i item) string { return i.name }), []item{{"Chair"}, {"Desk"}})
	eq(t, arr.SortByDesc(in, func(i item) string { return i.name }), []item{{"Desk"}, {"Chair"}})
}

// Source: SupportArrTest::testToCssClasses
func TestToCSSClasses(t *testing.T) {
	eq(t, arr.ToCSSClasses("font-bold", "mt-4"), "font-bold mt-4")
	cond := omap.Of(omap.P("ml-2", true), omap.P("mr-2", false))
	eq(t, arr.ToCSSClasses("font-bold", "mt-4", cond), "font-bold mt-4 ml-2")
	eq(t, arr.ToCSSClasses(map[string]bool{"b": true, "a": true, "c": false}), "a b")
	eq(t, arr.ToCSSClasses(), "")
}

// Source: SupportArrTest::testToCssStyles
func TestToCSSStyles(t *testing.T) {
	eq(t, arr.ToCSSStyles("font-weight: bold", "margin-top: 4px;"), "font-weight: bold; margin-top: 4px;")
	cond := omap.Of(omap.P("margin-left: 2px;", true), omap.P("margin-right: 2px", false))
	eq(t, arr.ToCSSStyles("font-weight: bold;", "margin-top: 4px", cond),
		"font-weight: bold; margin-top: 4px; margin-left: 2px;")
}

// Source: SupportArrTest::testWhere, SupportArrTest::testWhereKey
func TestWhere(t *testing.T) {
	isString := func(v any, _ int) bool { _, ok := v.(string); return ok }
	eq(t, arr.Where(L{100, "200", 300, "400", 500}, isString), L{"200", "400"})
	eq(t, arr.Where([]int{1, 2, 3}, func(_, i int) bool { return i != 1 }), []int{1, 3})
}

// Source: SupportArrTest::testReject
func TestReject(t *testing.T) {
	eq(t, arr.Reject([]int{1, 2, 3, 4, 5, 6}, func(v, _ int) bool { return v%2 == 0 }), []int{1, 3, 5})
	eq(t, arr.Reject([]int{}, func(int, int) bool { return true }), []int{})
}

// Source: SupportArrTest::testPartition
func TestPartition(t *testing.T) {
	pass, fail := arr.Partition([]string{"John", "Jane", "Greg"}, func(s string, _ int) bool { return s[0] == 'J' })
	eq(t, pass, []string{"John", "Jane"})
	eq(t, fail, []string{"Greg"})
}

// Source: SupportArrTest::testForget
func TestForget(t *testing.T) {
	cases := []struct {
		in   M
		keys []string
		want M
	}{
		{M{"products": M{"desk": M{"price": 100}}}, nil, M{"products": M{"desk": M{"price": 100}}}},
		{M{"products": M{"desk": M{"price": 100}}}, []string{"products.desk"}, M{"products": M{}}},
		{M{"products": M{"desk": M{"price": 100}}}, []string{"products.desk.price"}, M{"products": M{"desk": M{}}}},
		{M{"products": M{"desk": M{"price": 100}}}, []string{"products.final.price"}, M{"products": M{"desk": M{"price": 100}}}},
		{M{"shop": M{"cart": M{"150": 0}}}, []string{"shop.final.cart"}, M{"shop": M{"cart": M{"150": 0}}}},
		{
			M{"products": M{"desk": M{"price": M{"original": 50, "taxes": 60}}}},
			[]string{"products.desk.price.taxes"},
			M{"products": M{"desk": M{"price": M{"original": 50}}}},
		},
		{
			M{"products": M{"desk": M{"price": 50}, "": "something"}},
			[]string{"products.amount.all", "products.desk.price"},
			M{"products": M{"desk": M{}, "": "something"}},
		},
		{M{"joe@example.com": "Joe", "jane@example.com": "Jane"}, []string{"joe@example.com"}, M{"jane@example.com": "Jane"}},
		{
			M{"emails": M{"joe@example.com": M{"name": "Joe"}, "jane@localhost": M{"name": "Jane"}}},
			[]string{"emails.joe@example.com", "emails.jane@localhost"},
			M{"emails": M{"joe@example.com": M{"name": "Joe"}}},
		},
		{M{"name": "hAz", "1": "test", "2": "bAz"}, []string{"1"}, M{"name": "hAz", "2": "bAz"}},
		{M{"2": M{"1": "products", "3": "users"}}, []string{"2.3"}, M{"2": M{"1": "products"}}},
		{M{"users": M{"name": "Joe", "id": 1}, "id": 99}, []string{"users.name", "id"}, M{"users": M{"id": 1}}},
		{
			M{"a": M{"b": M{"c": 1, "e.d": "literal"}}, "e": M{"d": 3}},
			[]string{"a.b.c", "e.d"},
			M{"a": M{"b": M{"e.d": "literal"}}, "e": M{}},
		},
		{M{"l": L{"a", "b", "c"}}, []string{"l.1"}, M{"l": L{"a", "c"}}},
		{M{"l": L{M{"x": 1, "y": 2}}}, []string{"l.0.x"}, M{"l": L{M{"y": 2}}}},
		{M{"l": L{"a"}}, []string{"l.5", "l.0.x", "nope"}, M{"l": L{"a"}}},
	}
	for i, c := range cases {
		arr.Forget(c.in, c.keys...)
		if !reflect.DeepEqual(c.in, c.want) {
			t.Errorf("case %d:\n got: %#v\nwant: %#v", i, c.in, c.want)
		}
	}
	o := op(p("a", 1), p("b", op(p("c", 1))))
	m := M{"o": o}
	arr.Forget(m, "o.a", "o.b.c")
	eq(t, o.Keys(), []string{"b"})
	eq(t, arr.Has(m, "o.b.c"), false)
}

// Source: SupportArrTest::testWrap
func TestWrap(t *testing.T) {
	eq(t, arr.Wrap("a"), L{"a"})
	eq(t, arr.Wrap(L{"a"}), L{"a"})
	eq(t, arr.Wrap(nil), L{})
	eq(t, arr.Wrap(M{"a": 1}), L{M{"a": 1}})
}

// Source: SupportArrTest::testKeyBy
func TestKeyBy(t *testing.T) {
	items := L{M{"id": "123", "data": "abc"}, M{"id": "345", "data": "def"}, M{"id": "498", "data": "hgi"}}
	eq(t, arr.KeyBy(items, "id"), M{"123": items[0], "345": items[1], "498": items[2]})
	eq(t, arr.KeyBy(L{M{"k": true}, M{"k": nil}}, "k"), M{"1": M{"k": true}, "": M{"k": nil}})
	eq(t, arr.KeyBy(L{M{"k": false}}, "k"), M{"": M{"k": false}})
}

// Source: SupportArrTest::testPrependKeysWith
func TestPrependKeysWith(t *testing.T) {
	eq(t, arr.PrependKeysWith(M{"id": "123", "data": "456"}, "test."), M{"test.id": "123", "test.data": "456"})
}

// Source: SupportArrTest::testTake
func TestTake(t *testing.T) {
	s := []int{1, 2, 3, 4, 5, 6}
	eq(t, arr.Take(s, 3), []int{1, 2, 3})
	eq(t, arr.Take(s, -3), []int{4, 5, 6})
	eq(t, arr.Take(s, 0), []int{})
	eq(t, arr.Take(s, 10), s)
	eq(t, arr.Take(s, -10), s)
}

// Source: SupportArrTest::testSelect
func TestSelect(t *testing.T) {
	items := L{
		M{"name": "Taylor", "role": "Developer", "age": 1},
		M{"name": "Abigail", "role": "Infrastructure", "age": 2},
	}
	eq(t, arr.Select(items, "name", "age"), L{M{"name": "Taylor", "age": 1}, M{"name": "Abigail", "age": 2}})
	eq(t, arr.Select(items, "missing"), L{M{}, M{}})
}

func TestDeepClone(t *testing.T) {
	o := op(p("k", L{1}))
	src := M{"a": L{M{"b": 1}}, "o": o}
	c := arr.DeepClone(src).(M)
	c["a"].(L)[0].(M)["b"] = 2
	c["o"].(*omap.Map[string, any]).Set("k", 3)
	eq(t, src["a"], L{M{"b": 1}})
	eq(t, get(t, o, "k"), L{1})
}

// Source: SupportArrTest::testArrayPluckWithNestedArrays
func TestPluckWithNestedArrays(t *testing.T) {
	items := L{
		M{"account": "a", "users": L{M{"first": "taylor", "last": "otwell", "email": "taylorotwell@gmail.com"}}},
		M{"account": "b", "users": L{M{"first": "abigail", "last": "otwell"}, M{"first": "dayle", "last": "rees"}}},
	}
	eq(t, arr.Pluck(items, "users.*.first"), L{L{"taylor"}, L{"abigail", "dayle"}})
	eq(t, arr.PluckKeyed(items, "users.*.first", "account"), M{"a": L{"taylor"}, "b": L{"abigail", "dayle"}})
	eq(t, arr.Pluck(items, "users.*.email"), L{L{"taylorotwell@gmail.com"}, L{nil, nil}})
	eq(t, arr.Pluck(L{M{"users": L{}}, M{"users": "x"}}, "users.*"), L{L{}, nil})
}

// Source: SupportArrTest::testShuffleProducesDifferentShuffles, SupportArrTest::testShuffleActuallyShuffles
func TestShuffleShuffles(t *testing.T) {
	s := make([]int, 100)
	for i := range s {
		s[i] = i
	}
	first := arr.Shuffle(s)
	for range 10 {
		if !slices.Equal(arr.Shuffle(s), first) && !slices.Equal(first, s) {
			return
		}
	}
	t.Fatal("Shuffle produced the same order every time")
}
