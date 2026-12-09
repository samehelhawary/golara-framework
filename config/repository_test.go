package config

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// fixture mirrors RepositoryTest::setUp in the source framework.
func fixture() map[string]any {
	return map[string]any{
		"foo":     "bar",
		"bar":     "baz",
		"baz":     "bat",
		"null":    nil,
		"boolean": true,
		"integer": 1,
		"float":   1.1,
		"associate": map[string]any{
			"x": "xxx",
			"y": "yyy",
		},
		"array": []any{"aaa", "zzz"},
		"x":     map[string]any{"z": "zoo"},
		"a.b":   "c",
		"a":     map[string]any{"b.c": "d"},
	}
}

func repo() *Repository { return New(fixture()) }

func TestGet(t *testing.T) {
	r := repo()
	tests := []struct {
		name string
		key  string
		want any
	}{
		// Source: RepositoryTest::testGet
		{"top level", "foo", "bar"},
		// Source: RepositoryTest::testGetBooleanValue
		{"boolean", "boolean", true},
		// Source: RepositoryTest::testGetNullValue
		{"null", "null", nil},
		// Source: RepositoryTest::testGetValueWhenKeyContainDot
		{"literal dotted key", "a.b", "c"},
		{"no fallback into dotted child", "a.b.c", nil},
		{"missing nested", "x.y.z", nil},
		{"single dot", ".", nil},
		{"nested", "x.z", "zoo"},
		{"list index", "array.1", "zzz"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := r.Get(tt.key); got != tt.want {
				t.Errorf("Get(%q) = %v, want %v", tt.key, got, tt.want)
			}
		})
	}
}

func TestGetWithDefault(t *testing.T) {
	// Source: RepositoryTest::testGetWithDefault
	r := repo()
	if got := r.Get("not-exist", "default"); got != "default" {
		t.Errorf("got %v", got)
	}
	if got := r.Get("null", "default"); got != nil {
		t.Errorf("a present nil must not use the default, got %v", got)
	}
}

func TestHas(t *testing.T) {
	// Source: RepositoryTest::testHasIsTrue, testHasIsFalse, testOffsetExists
	r := repo()
	if !r.Has("foo") || !r.Has("null") || !r.Has("x.z") {
		t.Error("Has should be true")
	}
	if r.Has("not-exist") || r.Has("x.y") {
		t.Error("Has should be false")
	}
}

func TestGetMany(t *testing.T) {
	// Source: RepositoryTest::testGetMany, testGetWithArrayOfKeys
	r := repo()
	got := r.GetMany("foo", "bar", "none")
	want := map[string]any{"foo": "bar", "bar": "baz", "none": nil}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetMany = %v", got)
	}
	got = r.GetManyOr(map[string]any{"x.y": "default", "x.z": "default", "bar": "default", "baz": nil})
	want = map[string]any{"x.y": "default", "x.z": "zoo", "bar": "baz", "baz": "bat"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("GetManyOr = %v", got)
	}
}

func TestSet(t *testing.T) {
	// Source: RepositoryTest::testSet, testSetArray, testOffsetSet
	r := repo()
	if err := r.Set("key", "value"); err != nil {
		t.Fatal(err)
	}
	if r.Get("key") != "value" {
		t.Error("Set")
	}
	err := r.SetMany(map[string]any{
		"key1":          "value1",
		"key2":          "value2",
		"key4":          map[string]any{"foo": "bar", "bar": map[string]any{"foo": "bar"}},
		"deep.new.path": 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{
		"key1": "value1", "key2": "value2", "key4.foo": "bar", "key4.bar.foo": "bar", "key5": nil, "deep.new.path": 1,
	} {
		if got := r.Get(key); got != want {
			t.Errorf("Get(%q) = %v, want %v", key, got, want)
		}
	}
	_ = r.Set("", "empty key")
	if r.Get("") != "empty key" {
		t.Error("empty key")
	}
}

func TestUnset(t *testing.T) {
	// Source: RepositoryTest::testOffsetUnset
	r := repo()
	if err := r.Unset("associate"); err != nil {
		t.Fatal(err)
	}
	if _, ok := r.All()["associate"]; !ok {
		t.Error("the key must stay present")
	}
	if r.Get("associate") != nil {
		t.Error("the value must be nil")
	}
}

func TestPrependPush(t *testing.T) {
	tests := []struct {
		name string
		op   func(r *Repository) error
		key  string
		want []any
	}{
		// Source: RepositoryTest::testPrepend
		{"prepend", func(r *Repository) error { return r.Prepend("array", "xxx") }, "array", []any{"xxx", "aaa", "zzz"}},
		// Source: RepositoryTest::testPush
		{"push", func(r *Repository) error { return r.Push("array", "xxx") }, "array", []any{"aaa", "zzz", "xxx"}},
		{"push many", func(r *Repository) error { return r.Push("array", "1", "2") }, "array", []any{"aaa", "zzz", "1", "2"}},
		// Source: RepositoryTest::testPrependWithNewKey
		{"prepend new key", func(r *Repository) error { return r.Prepend("new_key", "xxx") }, "new_key", []any{"xxx"}},
		// Source: RepositoryTest::testPushWithNewKey
		{"push new key", func(r *Repository) error { return r.Push("new_key", "xxx") }, "new_key", []any{"xxx"}},
		{"push onto nil", func(r *Repository) error { return r.Push("null", "xxx") }, "null", []any{"xxx"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := repo()
			if err := tt.op(r); err != nil {
				t.Fatal(err)
			}
			if got := r.Get(tt.key); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
	r := repo()
	if err := r.Push("foo", "x"); !errors.Is(err, ErrType) {
		t.Errorf("Push onto a string: err = %v", err)
	}
	if err := r.Prepend("foo", "x"); !errors.Is(err, ErrType) {
		t.Errorf("Prepend onto a string: err = %v", err)
	}
}

func TestPushDoesNotAliasCallerSlices(t *testing.T) {
	list := make([]any, 1, 4)
	list[0] = "a"
	r := New(nil)
	_ = r.Set("list", list)
	before := r.Get("list").([]any)
	_ = r.Push("list", "b")
	if len(before) != 1 || before[:2][1] != nil {
		t.Error("Push must not write into the spare capacity of a slice handed out earlier")
	}
}

func TestAllIsACopy(t *testing.T) {
	// Source: RepositoryTest::testAll
	r := repo()
	all := r.All()
	if !reflect.DeepEqual(all, fixture()) {
		t.Errorf("All = %v", all)
	}
	all["x"].(map[string]any)["z"] = "changed"
	if r.Get("x.z") != "zoo" {
		t.Error("All must return a deep copy")
	}
	in := fixture()
	r2 := New(in)
	in["x"].(map[string]any)["z"] = "changed"
	if r2.Get("x.z") != "zoo" {
		t.Error("New must copy its input")
	}
	if len(New(nil).All()) != 0 {
		t.Error("New(nil)")
	}
}

var typeErrPattern = regexp.MustCompile(`configuration value for key \[(.*)\] must be (an? \w+), (\w+) given`)

func TestTypedGetters(t *testing.T) {
	r := repo()
	// Source: RepositoryTest::testItGetsAsString
	if s, err := r.String("a.b"); err != nil || s != "c" {
		t.Errorf("String = %q, %v", s, err)
	}
	// Source: RepositoryTest::testItGetsAsArray
	if v, err := r.Array("array"); err != nil || !reflect.DeepEqual(v, []any{"aaa", "zzz"}) {
		t.Errorf("Array = %v, %v", v, err)
	}
	if v, err := r.Slice("array"); err != nil || len(v) != 2 {
		t.Errorf("Slice = %v, %v", v, err)
	}
	if v, err := r.Map("associate"); err != nil || v["x"] != "xxx" {
		t.Errorf("Map = %v, %v", v, err)
	}
	// Source: RepositoryTest::testItGetsAsBoolean
	if b, err := r.Boolean("boolean"); err != nil || !b {
		t.Errorf("Boolean = %v, %v", b, err)
	}
	// Source: RepositoryTest::testItGetsAsInteger
	if n, err := r.Integer("integer"); err != nil || n != 1 {
		t.Errorf("Integer = %v, %v", n, err)
	}
	// Source: RepositoryTest::testItGetsAsFloat
	if f, err := r.Float("float"); err != nil || f != 1.1 {
		t.Errorf("Float = %v, %v", f, err)
	}
	_ = r.Set("f32", float32(0.5))
	if f, err := r.Float("f32"); err != nil || f != 0.5 {
		t.Errorf("Float(float32) = %v, %v", f, err)
	}

	// Defaults apply to missing keys only.
	if s, _ := r.String("missing", "def"); s != "def" {
		t.Error("String default")
	}
	if n, _ := r.Integer("missing", 7); n != 7 {
		t.Error("Integer default")
	}
	if f, _ := r.Float("missing", 2.5); f != 2.5 {
		t.Error("Float default")
	}
	if b, _ := r.Boolean("missing", true); !b {
		t.Error("Boolean default")
	}
	if v, _ := r.Array("missing", []any{1}); len(v.([]any)) != 1 {
		t.Error("Array default")
	}
	if v, _ := r.Map("missing", map[string]any{"k": 1}); v["k"] != 1 {
		t.Error("Map default")
	}
	if v, _ := r.Slice("missing", []any{1}); len(v) != 1 {
		t.Error("Slice default")
	}
}

func TestTypedGetterErrors(t *testing.T) {
	r := repo()
	tests := []struct {
		name  string
		call  func() error
		key   string
		want  string
		given string
	}{
		// Source: RepositoryTest::testItThrowsAnExceptionWhenTryingToGetNonStringValueAsString
		{"string", func() error { _, err := r.String("a"); return err }, "a", "a string", "array"},
		// Source: RepositoryTest::testItThrowsAnExceptionWhenTryingToGetNonArrayValueAsArray
		{"array", func() error { _, err := r.Array("a.b"); return err }, "a.b", "an array", "string"},
		// Source: RepositoryTest::testItThrowsAnExceptionWhenTryingToGetNonBooleanValueAsBoolean
		{"boolean", func() error { _, err := r.Boolean("a.b"); return err }, "a.b", "a boolean", "string"},
		// Source: RepositoryTest::testItThrowsAnExceptionWhenTryingToGetNonIntegerValueAsInteger
		{"integer", func() error { _, err := r.Integer("a.b"); return err }, "a.b", "an integer", "string"},
		// Source: RepositoryTest::testItThrowsAnExceptionWhenTryingToGetNonFloatValueAsFloat
		{"float", func() error { _, err := r.Float("a.b"); return err }, "a.b", "a float", "string"},
		{"map", func() error { _, err := r.Map("array"); return err }, "array", "a map", "array"},
		{"slice", func() error { _, err := r.Slice("missing"); return err }, "missing", "a list", "null"},
		{"integer from float", func() error { _, err := r.Integer("float"); return err }, "float", "an integer", "float"},
		{"string from bool", func() error { _, err := r.String("boolean"); return err }, "boolean", "a string", "bool"},
		{"string from int", func() error { _, err := r.String("integer"); return err }, "integer", "a string", "int"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.call()
			if !errors.Is(err, ErrType) {
				t.Fatalf("err = %v, want ErrType", err)
			}
			m := typeErrPattern.FindStringSubmatch(err.Error())
			if m == nil || m[1] != tt.key || m[2] != tt.want || m[3] != tt.given {
				t.Errorf("err = %q", err)
			}
		})
	}
	_ = r.Set("custom", struct{}{})
	if _, err := r.String("custom"); err == nil || !regexp.MustCompile(`struct \{\} given`).MatchString(err.Error()) {
		t.Errorf("err = %v", err)
	}
}

func TestIntegerAcceptsAllIntTypes(t *testing.T) {
	for _, v := range []any{int8(3), int16(3), int32(3), int64(3), uint(3), uint8(3), uint16(3), uint32(3), uint64(3)} {
		r := New(map[string]any{"n": v})
		if n, err := r.Integer("n"); err != nil || n != 3 {
			t.Errorf("Integer(%T) = %v, %v", v, n, err)
		}
	}
}

func TestGenericGet(t *testing.T) {
	r := New(map[string]any{
		"str": "hello", "int": 8080, "i64": int64(9), "f": 2.0, "half": 2.5, "numstr": "42", "fstr": "1.5",
		"bool": true, "boolstr": "true", "one": 1, "secs": 30, "dur": "1m", "dursecs": "5",
		"list": []any{"a", "b"}, "mixed": []any{"a", 1}, "num": json.Number("12"), "f32": float32(1.5),
		"big": uint64(1 << 63), "nil": nil,
	})
	check := func(name string, got, want any) {
		t.Helper()
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %#v, want %#v", name, got, want)
		}
	}
	check("string", Get[string](r, "str"), "hello")
	check("string from int", Get[string](r, "int"), "8080")
	check("string from float", Get[string](r, "half"), "2.5")
	check("string from float32", Get[string](r, "f32"), "1.5")
	check("string from bool", Get[string](r, "bool"), "true")
	check("string from json.Number", Get[string](r, "num"), "12")
	check("string from list", Get(r, "list", "def"), "def")
	check("int", Get[int](r, "int"), 8080)
	check("int from int64", Get[int](r, "i64"), 9)
	check("int from integral float", Get[int](r, "f"), 2)
	check("int from fractional float", Get(r, "half", -1), -1)
	check("int from float32", Get(r, "f32", -1), -1)
	check("int from numeric string", Get[int](r, "numstr"), 42)
	check("int from json.Number", Get[int](r, "num"), 12)
	check("int from huge uint64", Get(r, "big", -1), -1)
	check("int64", Get[int64](r, "int"), int64(8080))
	check("float64", Get[float64](r, "half"), 2.5)
	check("float64 from int", Get[float64](r, "int"), 8080.0)
	check("float64 from string", Get[float64](r, "fstr"), 1.5)
	check("float64 from float32", Get[float64](r, "f32"), 1.5)
	check("float64 from json.Number", Get[float64](r, "num"), 12.0)
	check("float64 from bool", Get(r, "bool", -1.0), -1.0)
	check("bool", Get[bool](r, "bool"), true)
	check("bool from string", Get[bool](r, "boolstr"), true)
	check("bool from int", Get[bool](r, "one"), true)
	check("bool from list", Get(r, "list", true), true)
	check("duration from int", Get[time.Duration](r, "secs"), 30*time.Second)
	check("duration from string", Get[time.Duration](r, "dur"), time.Minute)
	check("duration from numeric string", Get[time.Duration](r, "dursecs"), 5*time.Second)
	check("duration from bool", Get(r, "bool", time.Hour), time.Hour)
	check("strings", Get[[]string](r, "list"), []string{"a", "b"})
	check("strings from mixed", Get(r, "mixed", []string{"d"}), []string{"d"})
	check("strings from string", Get(r, "str", []string{"d"}), []string{"d"})
	check("any", Get[any](r, "int"), any(8080))
	check("missing with default", Get(r, "nope", "d"), "d")
	check("missing zero", Get[int](r, "nope"), 0)
	check("nil uses default", Get(r, "nil", "d"), "d")
	type custom struct{ A int }
	check("unsupported type", Get(r, "str", custom{1}), custom{1})
}

type cacheConfig struct {
	Default string
	TTL     time.Duration
}

func TestSections(t *testing.T) {
	r := New(map[string]any{"plain": map[string]any{"k": "v"}, "scalar": 1})
	if err := Register(r, "cache", cacheConfig{Default: "file", TTL: time.Minute}); err != nil {
		t.Fatal(err)
	}
	if err := Register(r, "auth", &struct{ Guard string }{"web"}); err != nil {
		t.Fatal(err)
	}

	cc, err := Load[cacheConfig](r, "cache")
	if err != nil || cc.Default != "file" || cc.TTL != time.Minute {
		t.Errorf("Load = %+v, %v", cc, err)
	}
	if got := MustLoad[cacheConfig](r, "cache"); got != cc {
		t.Error("MustLoad")
	}
	if _, err := Load[string](r, "cache"); !errors.Is(err, ErrType) {
		t.Errorf("wrong type: err = %v", err)
	}
	if _, err := Load[cacheConfig](r, "missing"); !errors.Is(err, ErrNoSection) {
		t.Errorf("missing: err = %v", err)
	}
	if m, err := Load[map[string]any](r, "plain"); err != nil || m["k"] != "v" {
		t.Errorf("Load from dot data = %v, %v", m, err)
	}
	if v, ok := r.Section("cache"); !ok || v.(cacheConfig).Default != "file" {
		t.Error("Section")
	}
	if _, ok := r.Section("plain"); ok {
		t.Error("dot data is not a typed section")
	}
	if got := r.Sections(); !slices.Equal(got, []string{"auth", "cache"}) {
		t.Errorf("Sections = %v", got)
	}
	if _, ok := r.All()["cache"]; ok {
		t.Error("typed sections must not appear in All")
	}

	defer func() {
		if recover() == nil {
			t.Error("MustLoad should panic for a missing section")
		}
	}()
	MustLoad[cacheConfig](r, "missing")
}

func TestFreeze(t *testing.T) {
	r := repo()
	if r.Frozen() {
		t.Fatal("new repository is frozen")
	}
	_ = Register(r, "cache", cacheConfig{Default: "file"})
	r.Freeze()
	if !r.Frozen() {
		t.Fatal("Freeze had no effect")
	}
	writes := map[string]func() error{
		"Set":      func() error { return r.Set("foo", "x") },
		"SetMany":  func() error { return r.SetMany(map[string]any{"foo": "x"}) },
		"Unset":    func() error { return r.Unset("foo") },
		"Prepend":  func() error { return r.Prepend("array", "x") },
		"Push":     func() error { return r.Push("array", "x") },
		"Register": func() error { return Register(r, "cache", cacheConfig{}) },
	}
	for name, write := range writes {
		if err := write(); !errors.Is(err, ErrFrozen) {
			t.Errorf("%s after Freeze: err = %v", name, err)
		}
	}
	if r.Get("foo") != "bar" || MustLoad[cacheConfig](r, "cache").Default != "file" || len(r.Sections()) != 1 {
		t.Error("reads after Freeze")
	}
	if len(r.All()) == 0 || !r.Has("x.z") {
		t.Error("All/Has after Freeze")
	}
}

func TestConcurrentAccess(t *testing.T) {
	r := New(nil)
	var wg sync.WaitGroup
	for i := range 4 {
		wg.Go(func() {
			for j := range 200 {
				_ = r.Set("k", i*j)
				_ = r.Push("list", j)
				_ = Register(r, "s", j)
			}
		})
		wg.Go(func() {
			for range 200 {
				_ = r.Get("k")
				_ = Get[int](r, "k")
				_, _ = Load[int](r, "s")
				_ = r.All()
			}
		})
	}
	wg.Wait()
	r.Freeze()
	for range 4 {
		wg.Go(func() {
			for range 200 {
				_ = Get[int](r, "k")
			}
		})
	}
	wg.Wait()
	if n, _ := r.Slice("list"); len(n) != 800 {
		t.Errorf("list has %d items, want 800", len(n))
	}
}

func TestOrderedMapIsAnArray(t *testing.T) {
	r := New(map[string]any{"o": omap.Of(omap.P[string, any]("k", "v"))})
	if _, err := r.Array("o"); err != nil {
		t.Error(err)
	}
	if _, err := r.String("o"); err == nil || !regexp.MustCompile(`array given`).MatchString(err.Error()) {
		t.Errorf("err = %v", err)
	}
}

func BenchmarkConfigGet(b *testing.B) {
	r := New(map[string]any{
		"database": map[string]any{
			"connections": map[string]any{"pgsql": map[string]any{"host": "127.0.0.1"}},
		},
	})
	r.Freeze()
	b.ReportAllocs()
	for b.Loop() {
		if r.Get("database.connections.pgsql") == nil {
			b.Fatal("missing")
		}
	}
}

func BenchmarkConfigGetTyped(b *testing.B) {
	r := New(map[string]any{"app": map[string]any{"server": map[string]any{"port": 8080}}})
	r.Freeze()
	b.ReportAllocs()
	for b.Loop() {
		if Get[int](r, "app.server.port") != 8080 {
			b.Fatal("wrong")
		}
	}
}
