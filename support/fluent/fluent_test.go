package fluent_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/oklog/ulid/v2"

	"github.com/samehelhawary/golara-framework/support/fluent"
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

func truthy(t *testing.T, name string, got bool) {
	t.Helper()
	if !got {
		t.Errorf("%s: want true", name)
	}
}

func falsy(t *testing.T, name string, got bool) {
	t.Helper()
	if got {
		t.Errorf("%s: want false", name)
	}
}

// Source: SupportFluentTest::testAttributesAreSetByConstructor
func TestAttributesAreSetByConstructor(t *testing.T) {
	src := M{"name": "Taylor", "age": 25}
	f := fluent.New(src)
	eq(t, f.Attributes(), src)
	f.Set("name", "Dayle")
	eq(t, src["name"], "Taylor") // constructor copies
	var zero fluent.Fluent
	eq(t, zero.Attributes(), M{})
	eq(t, zero.Get("x"), nil)
}

// Source: SupportFluentTest::testGetMethodReturnsAttribute
func TestGetMethodReturnsAttribute(t *testing.T) {
	f := fluent.New(M{"name": "Taylor"})
	eq(t, f.Get("name"), "Taylor")
	eq(t, f.GetOr("foo", "Default"), "Default")
	eq(t, f.Get("foo"), nil)
}

// Source: SupportFluentTest::testSetMethodSetsAttribute
func TestSetMethodSetsAttribute(t *testing.T) {
	f := &fluent.Fluent{}
	f.Set("name", "Taylor").Set("developer", true).Set("posts", 25).Set("computer.color", "silver")
	eq(t, f.Get("name"), "Taylor")
	eq(t, f.Get("developer"), true)
	eq(t, f.Get("posts"), 25)
	eq(t, f.Get("computer"), M{"color": "silver"})
	eq(t, f.Get("computer.color"), "silver")
}

// Source: SupportFluentTest::testToArrayReturnsAttribute
func TestToArrayReturnsAttribute(t *testing.T) {
	src := M{"name": "Taylor", "age": 25}
	eq(t, fluent.New(src).ToArray(), src)
}

// Source: SupportFluentTest::testToJsonEncodesTheToArrayResult
func TestToJSON(t *testing.T) {
	f := fluent.New(M{"foo": "bar"})
	s, err := f.ToJSON()
	eq(t, err, nil)
	eq(t, s, `{"foo":"bar"}`)
	b, _ := json.Marshal(f)
	eq(t, string(b), `{"foo":"bar"}`)

	var back fluent.Fluent
	if err := json.Unmarshal([]byte(`{"a":{"b":1}}`), &back); err != nil {
		t.Fatal(err)
	}
	eq(t, back.Get("a.b"), float64(1))
	if err := json.Unmarshal([]byte(`[1]`), &back); err == nil {
		t.Fatal("array accepted")
	}
}

// Source: SupportFluentTest::testToPrettyJson
func TestToPrettyJSON(t *testing.T) {
	s, err := fluent.New(M{"foo": "bar", "bar": "foo"}).ToPrettyJSON()
	eq(t, err, nil)
	eq(t, s, "{\n    \"bar\": \"foo\",\n    \"foo\": \"bar\"\n}")
}

// Source: SupportFluentTest::testScope
func TestScope(t *testing.T) {
	f := fluent.New(M{"user": M{"name": "taylor"}})
	eq(t, f.Scope("user.name", nil).ToArray(), M{"0": "taylor"})
	eq(t, f.Scope("user.age", "dayle").ToArray(), M{"0": "dayle"})
	eq(t, f.Scope("user", nil).Get("name"), "taylor")
	eq(t, f.Scope("missing", nil).IsEmpty(), true)

	f = fluent.New(M{"products": L{"forge", "vapour", "spark"}})
	eq(t, f.Scope("products", nil).ToArray(), M{"0": "forge", "1": "vapour", "2": "spark"})
	eq(t, f.Scope("missing", L{"foo", "bar"}).ToArray(), M{"0": "foo", "1": "bar"})

	f = fluent.New(M{"o": omap.Of(omap.P[string, any]("k", 1))})
	eq(t, f.Scope("o", nil).ToArray(), M{"k": 1})
}

// Source: SupportFluentTest::testFill
func TestFill(t *testing.T) {
	f := fluent.New(M{"name": "John Doe"})
	f.Fill(M{"email": "john.doe@example.com", "age": 30, "a.b": 1})
	eq(t, f.Attributes(), M{"name": "John Doe", "email": "john.doe@example.com", "age": 30, "a.b": 1})
}

// Source: SupportFluentTest::testFluentIsIterable
func TestEach(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "role": "admin"})
	var keys []string
	for k := range f.Each() {
		keys = append(keys, k)
	}
	eq(t, keys, []string{"name", "role"})
	for range f.Each() {
		break
	}
}

// Source: SupportFluentTest::testFluentIsEmpty, SupportFluentTest::testFluentIsNotEmpty
func TestIsEmpty(t *testing.T) {
	f := &fluent.Fluent{}
	truthy(t, "IsEmpty", f.IsEmpty())
	falsy(t, "IsNotEmpty", f.IsNotEmpty())
	f = fluent.New(M{"name": "Taylor", "role": "admin"})
	truthy(t, "IsNotEmpty", f.IsNotEmpty())
	falsy(t, "IsEmpty", f.IsEmpty())
	eq(t, f.Len(), 2)
}

func TestValueAndUnset(t *testing.T) {
	f := fluent.New(M{"a.b": 1, "a": M{"b": 2}})
	eq(t, f.Value("a.b", nil), 1)
	eq(t, f.Value("missing", "d"), "d")
	f.Unset("a.b")
	eq(t, f.Get("a.b"), 2)
}

// Source: SupportFluentTest::testExistsMethod
func TestExists(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "surname": "Otwell", "age": ""})
	truthy(t, "name", f.Exists("name"))
	truthy(t, "age", f.Exists("age"))
	truthy(t, "name,surname", f.Exists("name", "surname"))
	falsy(t, "votes", f.Exists("votes"))
	falsy(t, "name,votes", f.Exists("name", "votes"))
	falsy(t, "no keys", f.Exists())

	f = fluent.New(M{"name": "Taylor", "foo": M{"bar": "bar", "baz": ""}})
	truthy(t, "foo", f.Exists("foo"))
	truthy(t, "foo.bar", f.Exists("foo.bar"))
	truthy(t, "name,foo.baz", f.Exists("name", "foo.baz"))
	falsy(t, "name,foo.bax", f.Exists("name", "foo.bax"))
}

// Source: SupportFluentTest::testHasMethod
func TestHas(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	truthy(t, "name", f.Has("name"))
	truthy(t, "age", f.Has("age"))
	truthy(t, "city", f.Has("city"))
	falsy(t, "foo", f.Has("foo"))
	falsy(t, "name,email", f.Has("name", "email"))
	truthy(t, "list", fluent.New(M{"foo": L{"bar", "bar"}}).Has("foo"))

	f = fluent.New(M{"foo": M{"bar": "bar", "baz": ""}})
	truthy(t, "foo.bar", f.Has("foo.bar"))
	truthy(t, "foo.baz", f.Has("foo.baz"))
	falsy(t, "foo.bax", f.Has("foo.bax"))
	falsy(t, "foo.bar,foo.bax", f.Has("foo.bar", "foo.bax"))
}

// Source: SupportFluentTest::testHasAnyMethod
func TestHasAny(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	truthy(t, "name", f.HasAny("name"))
	truthy(t, "age", f.HasAny("age"))
	falsy(t, "foo", f.HasAny("foo"))
	truthy(t, "name,email", f.HasAny("name", "email"))
	falsy(t, "surname,password", f.HasAny("surname", "password"))

	f = fluent.New(M{"foo": M{"bar": "bar", "baz": ""}})
	truthy(t, "foo.bar", f.HasAny("foo.bar"))
	falsy(t, "foo.bax", f.HasAny("foo.bax"))
	truthy(t, "foo.bax,foo.baz", f.HasAny("foo.bax", "foo.baz"))
	truthy(t, "votes,foo", f.HasAny("votes", "foo"))
}

// Source: SupportFluentTest::testWhenHasMethod
func TestWhenHas(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	var name, age, city any
	foo, bar := false, false
	f.WhenHas("name", func(v any) { name = v }, nil)
	f.WhenHas("age", func(v any) { age = v }, nil)
	f.WhenHas("city", func(v any) { city = v }, nil)
	f.WhenHas("foo", func(any) { foo = true }, nil)
	ret := f.WhenHas("bar", func(any) { bar = false }, func() { bar = true })
	eq(t, name, "Taylor")
	eq(t, age, "")
	eq(t, city, "   ")
	eq(t, foo, false)
	eq(t, bar, true)
	eq(t, ret, f)

	f = fluent.New(M{"foo": M{"bar": ""}})
	var fooV, barV any
	baz := false
	f.WhenHas("foo", func(v any) { fooV = v }, nil)
	f.WhenHas("foo.bar", func(v any) { barV = v }, nil)
	f.WhenHas("foo.baz", func(any) { baz = true }, nil)
	eq(t, fooV, M{"bar": ""})
	eq(t, barV, "")
	eq(t, baz, false)
}

// Source: SupportFluentTest::testFilledMethod
func TestFilled(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	truthy(t, "name", f.Filled("name"))
	falsy(t, "age", f.Filled("age"))
	falsy(t, "city", f.Filled("city"))
	falsy(t, "foo", f.Filled("foo"))
	falsy(t, "name,email", f.Filled("name", "email"))
	truthy(t, "name,email", fluent.New(M{"name": "Taylor", "email": "foo"}).Filled("name", "email"))

	f = fluent.New(M{"zero": "0", "false": false, "whitespace": "   ", "num": 0, "list": L{"a"}})
	truthy(t, "zero", f.Filled("zero"))
	truthy(t, "false", f.Filled("false"))
	truthy(t, "num", f.Filled("num"))
	truthy(t, "list", f.Filled("list"))
	falsy(t, "whitespace", f.Filled("whitespace"))

	f = fluent.New(M{"name": "Taylor", "foo": M{"bar": "   ", "baz": "", "bax": "bax"}})
	truthy(t, "name,foo", f.Filled("name", "foo"))
	truthy(t, "foo.bax", f.Filled("foo.bax"))
	falsy(t, "foo.bar", f.Filled("foo.bar"))
	falsy(t, "name,foo.baz", f.Filled("name", "foo.baz"))
}

// Source: SupportFluentTest::testIsNotFilledMethod
func TestIsNotFilled(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "0", "whitespace": "   "})
	falsy(t, "name", f.IsNotFilled("name"))
	truthy(t, "age", f.IsNotFilled("age"))
	falsy(t, "city", f.IsNotFilled("city"))
	truthy(t, "whitespace", f.IsNotFilled("whitespace"))
	truthy(t, "foo", f.IsNotFilled("foo"))
	falsy(t, "name,email", f.IsNotFilled("name", "email"))
	truthy(t, "foo,age", f.IsNotFilled("foo", "age"))
	truthy(t, "age,whitespace", f.IsNotFilled("age", "whitespace"))
	falsy(t, "age,city", f.IsNotFilled("age", "city"))

	f = fluent.New(M{"foo": M{"0": "bar", "baz": "0", "bax": ""}})
	falsy(t, "foo", f.IsNotFilled("foo"))
	falsy(t, "foo.baz", f.IsNotFilled("foo.baz"))
	truthy(t, "foo.bar", f.IsNotFilled("foo.bar"))
	truthy(t, "foo.bax", f.IsNotFilled("foo.bax"))
}

// Source: SupportFluentTest::testAnyFilledMethod
func TestAnyFilled(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	truthy(t, "name", f.AnyFilled("name"))
	falsy(t, "age", f.AnyFilled("age"))
	falsy(t, "foo", f.AnyFilled("foo"))
	truthy(t, "age,name", f.AnyFilled("age", "name"))
	truthy(t, "foo,name", f.AnyFilled("foo", "name"))
	falsy(t, "age,city", f.AnyFilled("age", "city"))
	falsy(t, "foo,bar", f.AnyFilled("foo", "bar"))

	f = fluent.New(M{"foo": M{"bar": "", "baz": "baz"}})
	truthy(t, "foo", f.AnyFilled("foo"))
	truthy(t, "foo.bar,foo.baz", f.AnyFilled("foo.bar", "foo.baz"))
	falsy(t, "foo.bar", f.AnyFilled("foo.bar"))
}

// Source: SupportFluentTest::testWhenFilledMethod
func TestWhenFilled(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	var name any
	age, city, foo, bar := false, false, false, false
	f.WhenFilled("name", func(v any) { name = v }, nil)
	f.WhenFilled("age", func(any) { age = true }, nil)
	f.WhenFilled("city", func(any) { city = true }, nil)
	f.WhenFilled("foo", func(any) { foo = true }, nil)
	f.WhenFilled("bar", func(any) {}, func() { bar = true })
	eq(t, name, "Taylor")
	eq(t, []bool{age, city, foo, bar}, []bool{false, false, false, true})

	f = fluent.New(M{"foo": M{"bar": "", "baz": "baz"}})
	var fooV, bazV any
	barCalled := false
	f.WhenFilled("foo", func(v any) { fooV = v }, nil)
	f.WhenFilled("foo.bar", func(any) { barCalled = true }, nil)
	f.WhenFilled("foo.baz", func(v any) { bazV = v }, nil)
	eq(t, fooV, M{"bar": "", "baz": "baz"})
	eq(t, barCalled, false)
	eq(t, bazV, "baz")
}

// Source: SupportFluentTest::testMissingMethod
func TestMissing(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "city": "   "})
	falsy(t, "name", f.Missing("name"))
	falsy(t, "age", f.Missing("age"))
	truthy(t, "foo", f.Missing("foo"))
	truthy(t, "name,email", f.Missing("name", "email"))
	falsy(t, "name,email", fluent.New(M{"name": "Taylor", "email": "foo"}).Missing("name", "email"))

	f = fluent.New(M{"foo": M{"bar": "bar", "baz": ""}})
	falsy(t, "foo.baz", f.Missing("foo.baz"))
	truthy(t, "foo.bax", f.Missing("foo.bax"))
	truthy(t, "foo.bar,foo.bax", f.Missing("foo.bar", "foo.bax"))
}

// Source: SupportFluentTest::testWhenMissingMethod
func TestWhenMissing(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "bar": ""})
	age, name, bar := false, false, false
	f.WhenMissing("age", func() { age = true }, nil)
	f.WhenMissing("name", func() { name = true }, nil)
	f.WhenMissing("bar", func() {}, func() { bar = true })
	eq(t, []bool{age, name, bar}, []bool{true, false, true})

	f = fluent.New(M{"foo": M{"bar": ""}})
	foo, fooBar, baz := false, false, false
	f.WhenMissing("foo", func() { foo = true }, nil)
	f.WhenMissing("foo.bar", func() { fooBar = true }, nil)
	f.WhenMissing("foo.baz", func() { baz = true }, nil)
	eq(t, []bool{foo, fooBar, baz}, []bool{false, false, true})
}

// Source: SupportFluentTest::testStringMethod
func TestString(t *testing.T) {
	f := fluent.New(M{
		"int": 123, "int_str": "456", "float": 123.456, "float_str": "123.456",
		"float_str_zero": "0.000", "str": "abc", "empty_str": "", "true": true, "false": false,
		"num": json.Number("7"), "f32": float32(1.5), "array": L{"a"},
	})
	cases := map[string]string{
		"int": "123", "int_str": "456", "float": "123.456", "float_str": "123.456",
		"float_str_zero": "0.000", "str": "abc", "empty_str": "", "unknown_key": "",
		"true": "1", "false": "", "num": "7", "f32": "1.5", "array": "",
	}
	for key, want := range cases {
		if got := f.String(key, ""); got != want {
			t.Errorf("String(%s) = %q, want %q", key, got, want)
		}
	}
	eq(t, f.String("unknown_key", "default"), "default")

	strict := map[string]any{"int": "123", "float": "123.456", "str": "abc", "empty_str": ""}
	for key, want := range strict {
		got, ok := f.StringStrict(key)
		if !ok || got != want {
			t.Errorf("StringStrict(%s) = %q %v", key, got, ok)
		}
	}
	for _, key := range []string{"array", "unknown_key", "true", "false"} {
		if _, ok := f.StringStrict(key); ok {
			t.Errorf("StringStrict(%s) accepted", key)
		}
	}
}

// Source: SupportFluentTest::testBooleanMethod
func TestBoolean(t *testing.T) {
	f := fluent.New(M{
		"with_trashed": "false", "download": true, "checked": 1, "unchecked": "0",
		"with_on": "on", "with_off": "off", "with_yes": "yes", "with_no": "no", "with_true": "TRUE",
	})
	for key, want := range map[string]bool{
		"checked": true, "download": true, "unchecked": false, "with_trashed": false, "with_on": true,
		"with_off": false, "with_yes": true, "with_no": false, "with_true": true, "some_undefined_key": false,
	} {
		if got := f.Boolean(key, false); got != want {
			t.Errorf("Boolean(%s) = %v", key, got)
		}
	}
	truthy(t, "default", f.Boolean("some_undefined_key", true))

	s := fluent.New(M{
		"one": "1", "true": "true", "on": "on", "yes": "yes", "raw_one": 1, "native_true": true,
		"zero": "0", "false": "false", "off": "off", "no": "no", "raw_zero": 0, "native_false": false,
		"two": "2", "maybe": "maybe", "empty_str": "", "whitespace": "   ", "array": L{"1"},
	})
	for key, want := range map[string]bool{
		"one": true, "true": true, "on": true, "yes": true, "raw_one": true, "native_true": true,
		"zero": false, "false": false, "off": false, "no": false, "raw_zero": false, "native_false": false,
	} {
		got, ok := s.BooleanStrict(key)
		if !ok || got != want {
			t.Errorf("BooleanStrict(%s) = %v %v", key, got, ok)
		}
	}
	for _, key := range []string{"two", "maybe", "empty_str", "whitespace", "array", "unknown_key"} {
		if _, ok := s.BooleanStrict(key); ok {
			t.Errorf("BooleanStrict(%s) accepted", key)
		}
	}
	falsy(t, "maybe lenient", s.Boolean("maybe", true))
}

// Source: SupportFluentTest::testIntegerMethod
func TestInteger(t *testing.T) {
	f := fluent.New(M{
		"int": "123", "raw_int": 456, "float": "123.45", "zero_padded": "078", "space_padded": " 901",
		"nan": "nan", "mixed": "1ab", "underscore_notation": "2_000", "sci": "1e3", "raw_float": 9.9,
		"true": true, "big": "99999999999999999999", "array": L{1}, "i64": int64(5),
	})
	for key, want := range map[string]int{
		"int": 123, "raw_int": 456, "float": 123, "zero_padded": 78, "space_padded": 901, "nan": 0,
		"mixed": 1, "underscore_notation": 2, "unknown_key": 0, "sci": 1000, "raw_float": 9, "true": 1,
		"array": 0, "i64": 5,
	} {
		if got := f.Integer(key, 0); got != want {
			t.Errorf("Integer(%s) = %d, want %d", key, got, want)
		}
	}
	eq(t, f.Integer("unknown_key", 123456), 123456)
	if f.Integer("big", 0) <= 0 {
		t.Error("big integer string")
	}

	s := fluent.New(M{
		"int": "123", "raw_int": 456, "zero": "0", "negative": "-5", "signed": "+5", "space_padded": " 901 ",
		"float": "123.45", "whole_float": "1.0", "zero_padded": "078", "mixed": "1ab",
		"underscore_notation": "2_000", "scientific_notation": "1e3", "nan": "nan", "empty_str": "",
		"array": L{"1"}, "true": true, "false": false, "raw_whole": 3.0, "raw_frac": 3.5, "double_sign": "+-1",
		"nil": nil,
	})
	for key, want := range map[string]int{
		"int": 123, "raw_int": 456, "zero": 0, "negative": -5, "signed": 5, "space_padded": 901, "raw_whole": 3,
	} {
		got, ok := s.IntegerStrict(key)
		if !ok || got != want {
			t.Errorf("IntegerStrict(%s) = %d %v", key, got, ok)
		}
	}
	for _, key := range []string{
		"float", "whole_float", "zero_padded", "mixed", "underscore_notation", "scientific_notation",
		"nan", "empty_str", "array", "unknown_key", "true", "false", "raw_frac", "double_sign", "nil",
	} {
		if _, ok := s.IntegerStrict(key); ok {
			t.Errorf("IntegerStrict(%s) accepted", key)
		}
	}
}

// Source: SupportFluentTest::testFloatMethod
func TestFloat(t *testing.T) {
	f := fluent.New(M{
		"float": "1.23", "raw_float": 45.6, "int": "123", "decimal_only": ".6", "zero_padded": "0.78",
		"space_padded": " 90.1", "nan": "nan", "mixed": "1.ab", "scientific_notation": "1e3",
		"exp_no_digits": "2e", "array": L{1}, "dot": ".",
	})
	for key, want := range map[string]float64{
		"float": 1.23, "raw_float": 45.6, "int": 123, "decimal_only": .6, "zero_padded": 0.78,
		"space_padded": 90.1, "nan": 0, "mixed": 1, "scientific_notation": 1e3, "unknown_key": 0,
		"exp_no_digits": 2, "array": 0, "dot": 0,
	} {
		if got := f.Float(key, 0); got != want {
			t.Errorf("Float(%s) = %v, want %v", key, got, want)
		}
	}
	eq(t, f.Float("unknown_key", 123.456), 123.456)

	s := fluent.New(M{
		"float": "1.23", "raw_float": 45.6, "int": "123", "raw_int": 5, "zero": "0", "negative": "-1.5",
		"decimal_only": ".6", "space_padded": " 90.1 ", "scientific_notation": "1e3", "nan": "nan",
		"infinity": "INF", "mixed": "1.ab", "thousands": "1,000", "empty_str": "", "array": L{"1.5"},
		"true": true, "huge": "1e999",
	})
	for key, want := range map[string]float64{
		"float": 1.23, "raw_float": 45.6, "int": 123, "raw_int": 5, "zero": 0, "negative": -1.5,
		"decimal_only": .6, "space_padded": 90.1, "scientific_notation": 1e3,
	} {
		got, ok := s.FloatStrict(key)
		if !ok || got != want {
			t.Errorf("FloatStrict(%s) = %v %v", key, got, ok)
		}
	}
	for _, key := range []string{"nan", "infinity", "mixed", "thousands", "empty_str", "array", "unknown_key", "true", "huge"} {
		if _, ok := s.FloatStrict(key); ok {
			t.Errorf("FloatStrict(%s) accepted", key)
		}
	}
}

// Source: SupportFluentTest::testClampMethod
func TestClamp(t *testing.T) {
	f := fluent.New(M{"per_page": 100, "float": 9.24, "numeric_string": "50", "empty": "", "string": "string"})
	eq(t, f.Clamp("per_page", 100, 101, 0), 100.0)
	eq(t, f.Clamp("per_page", -10, 10, 0), 10.0)
	eq(t, f.Clamp("per_page_2", 25, 100, 1), 25.0)
	eq(t, f.Clamp("per_page", 1, 250, 99), 100.0)
	eq(t, f.Clamp("per_page", 1.11, 22.4, 2), 22.4)
	eq(t, f.Clamp("float", 1, 10, 0), 9.24)
	eq(t, f.Clamp("numeric_string", 1, 100, 0), 50.0)
	eq(t, f.Clamp("empty", 10, 100, 15), 15.0)
	eq(t, f.Clamp("string", 10, 100, 15), 15.0)
}

// Source: SupportFluentTest::testUuidMethod
func TestUUID(t *testing.T) {
	f := fluent.New(M{
		"as_empty": "", "as_uuid": "a0a2a2d2-0b87-4a18-83f2-2529882be2de",
		"as_uppercase": "A0A2A2D2-0B87-4A18-83F2-2529882BE2DE", "invalid": "invalid",
	})
	for _, key := range []string{"as_empty", "doesnt_exist"} {
		u, err := f.UUID(key)
		if err != nil || u != uuid.Nil {
			t.Errorf("UUID(%s) = %v %v", key, u, err)
		}
	}
	u, err := f.UUID("as_uuid")
	eq(t, err, nil)
	eq(t, u.String(), "a0a2a2d2-0b87-4a18-83f2-2529882be2de")
	up, _ := f.UUID("as_uppercase")
	eq(t, up, u)
	if _, err := f.UUID("invalid"); err == nil {
		t.Error("invalid UUID accepted")
	}
}

// Source: SupportFluentTest::testUlidMethod
func TestULID(t *testing.T) {
	f := fluent.New(M{
		"as_empty": "", "as_ulid": "01ARZ3NDEKTSV4RRFFQ69G5FAV", "as_lowercase": "01arz3ndektsv4rrffq69g5fav",
		"as_uuid": "a0a2a2d2-0b87-4a18-83f2-2529882be2de", "invalid": "invalid",
	})
	for _, key := range []string{"as_empty", "doesnt_exist"} {
		u, err := f.ULID(key)
		if err != nil || u != (ulid.ULID{}) {
			t.Errorf("ULID(%s) = %v %v", key, u, err)
		}
	}
	u, err := f.ULID("as_ulid")
	eq(t, err, nil)
	eq(t, u.String(), "01ARZ3NDEKTSV4RRFFQ69G5FAV")
	low, _ := f.ULID("as_lowercase")
	eq(t, low, u)
	for _, key := range []string{"invalid", "as_uuid"} {
		if _, err := f.ULID(key); err == nil {
			t.Errorf("ULID(%s) accepted", key)
		}
	}
}

// Source: SupportFluentTest::testArrayMethod
func TestArray(t *testing.T) {
	f := fluent.New(M{"users": L{"1", "2", "3"}, "roles": L{"4", "5", "6"}, "email": "test@example.com"})
	eq(t, f.Array("users"), L{"1", "2", "3"})
	eq(t, f.Array("email"), L{"test@example.com"})
	eq(t, f.Array("missing"), L{})
	eq(t, f.Array("users", "email"), M{"users": L{"1", "2", "3"}, "email": "test@example.com"})
	eq(t, f.Array(), M{"users": L{"1", "2", "3"}, "roles": L{"4", "5", "6"}, "email": "test@example.com"})
	eq(t, (&fluent.Fluent{}).Array(), M{})
}

// Source: SupportFluentTest::testOnlyMethod
func TestOnly(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "", "email": "taylor@example.com"})
	eq(t, f.Only("name"), M{"name": "Taylor"})
	eq(t, f.Only("name", "age", "missing"), M{"name": "Taylor", "age": ""})
	eq(t, f.Only("missing"), M{})

	f = fluent.New(M{"name": "Taylor", "developer": M{"name": "Taylor", "age": ""}})
	eq(t, f.Only("developer.name", "developer.skills"), M{"developer": M{"name": "Taylor"}})
	eq(t, f.Only("developer.age"), M{"developer": M{"age": ""}})
	eq(t, f.Only("name", "developer"), M{"name": "Taylor", "developer": M{"name": "Taylor", "age": ""}})
	eq(t, f.Only("developer.skills"), M{})
}

// Source: SupportFluentTest::testExceptMethod
func TestExcept(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "age": "25"})
	eq(t, f.Except("age"), M{"name": "Taylor"})
	eq(t, f.Except("missing"), M{"name": "Taylor", "age": "25"})
	eq(t, f.Except("age", "name"), M{})

	f = fluent.New(M{"name": "Taylor", "developer": M{"name": "Taylor", "age": ""}})
	eq(t, f.Except("developer.age"), M{"name": "Taylor", "developer": M{"name": "Taylor"}})
	eq(t, f.Except("name", "developer.name"), M{"developer": M{"age": ""}})
	eq(t, f.Get("developer.age"), "") // original untouched
}

func TestAll(t *testing.T) {
	f := fluent.New(M{"a": M{"b": 1}, "c": 2})
	eq(t, f.All(), M{"a": M{"b": 1}, "c": 2})
	eq(t, f.All("a.b", "missing"), M{"a": M{"b": 1}, "missing": nil})
}

// Source: SupportFluentTest::testNullValues
func TestNullValues(t *testing.T) {
	f := fluent.New(M{"name": "Taylor", "city": nil})
	truthy(t, "exists", f.Exists("city"))
	truthy(t, "has", f.Has("name", "city"))
	truthy(t, "hasAny", f.HasAny("city"))
	falsy(t, "missing", f.Missing("city"))
	falsy(t, "filled", f.Filled("city"))
	truthy(t, "isNotFilled", f.IsNotFilled("city"))
	falsy(t, "anyFilled", f.AnyFilled("city"))
	truthy(t, "anyFilled2", f.AnyFilled("city", "name"))

	var city any = "unset"
	missing, filled := false, false
	f.WhenHas("city", func(v any) { city = v }, nil)
	f.WhenMissing("city", func() { missing = true }, nil)
	f.WhenFilled("city", func(any) { filled = true }, nil)
	eq(t, city, nil)
	falsy(t, "whenMissing", missing)
	falsy(t, "whenFilled", filled)

	// Present nil values ignore defaults.
	eq(t, f.String("city", "default"), "")
	falsy(t, "boolean", f.Boolean("city", true))
	eq(t, f.Integer("city", 123456), 0)
	eq(t, f.Float("city", 123.456), 0.0)
	eq(t, f.Clamp("city", 10, 100, 15), 15.0)
	if _, ok := f.StringStrict("city"); ok {
		t.Error("StringStrict(nil)")
	}
	if _, ok := f.FloatStrict("city"); ok {
		t.Error("FloatStrict(nil)")
	}

	n := fluent.New(M{"name": "Taylor", "foo": M{"bar": nil}})
	truthy(t, "nested exists", n.Exists("foo.bar"))
	falsy(t, "nested missing", n.Missing("foo.bar"))
	truthy(t, "foo filled", n.Filled("foo"))
	falsy(t, "foo.bar filled", n.Filled("foo.bar"))
	eq(t, n.Only("foo.bar"), M{"foo": M{"bar": nil}})
	eq(t, n.Only("name", "foo.bar", "foo.baz"), M{"name": "Taylor", "foo": M{"bar": nil}})
	eq(t, n.Except("name"), M{"foo": M{"bar": nil}})
}

func TestZeroValueFillAndStrings(t *testing.T) {
	var f fluent.Fluent
	f.Fill(M{"a": 1})
	eq(t, f.Get("a"), 1)
	s, err := f.ToPrettyJSON()
	if err != nil || !strings.Contains(s, "    \"a\": 1") {
		t.Fatalf("ToPrettyJSON = %q %v", s, err)
	}
}
