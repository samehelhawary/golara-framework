package testing

import (
	"fmt"
	"strings"
	stdtesting "testing"
)

// recTB records the failures an assertion reports.
type recTB struct {
	errs    []string
	fatals  []string
	cleanup []func()
}

func (r *recTB) Helper()                        {}
func (r *recTB) Errorf(format string, a ...any) { r.errs = append(r.errs, fmt.Sprintf(format, a...)) }
func (r *recTB) Fatalf(format string, a ...any) {
	r.fatals = append(r.fatals, fmt.Sprintf(format, a...))
}
func (r *recTB) Cleanup(fn func()) { r.cleanup = append(r.cleanup, fn) }
func (r *recTB) Name() string      { return "rec" }

// passes runs fn and fails t when fn reported anything.
func passes(t *stdtesting.T, fn func(r *recTB)) {
	t.Helper()
	r := &recTB{}
	fn(r)
	if len(r.errs) > 0 {
		t.Errorf("unexpected failures:\n%s", strings.Join(r.errs, "\n---\n"))
	}
}

// fails runs fn and fails t unless its first failure contains want.
func fails(t *stdtesting.T, want string, fn func(r *recTB)) {
	t.Helper()
	r := &recTB{}
	fn(r)
	if len(r.errs) == 0 {
		t.Errorf("expected a failure containing %q, got none", want)
		return
	}
	if !strings.Contains(r.errs[0], want) {
		t.Errorf("first failure = %q, want it to contain %q", r.errs[0], want)
	}
}

const mixedJSON = `{
	"foo": "bar",
	"foobar": {"foobar_foo": "foo", "foobar_bar": "bar"},
	"0": ["foo"],
	"bars": [
		{"bar": "foo 0", "foo": "bar 0"},
		{"bar": "foo 1", "foo": "bar 1"},
		{"bar": "foo 2", "foo": "bar 2"}
	],
	"baz": [
		{"foo": "bar 0", "bar": {"foo": "bar 0", "bar": "foo 0"}},
		{"foo": "bar 1", "bar": {"foo": "bar 1", "bar": "foo 1"}}
	],
	"barfoo": [
		{"bar": {"bar": "foo 0"}},
		{"bar": {"bar": "foo 0", "foo": "foo 0"}},
		{"bar": {"foo": "bar 0", "bar": "foo 0", "rab": "rab 0"}}
	],
	"numeric_keys": {
		"2": {"bar": "foo 0", "foo": "bar 0"},
		"3": {"bar": "foo 1", "foo": "bar 1"},
		"4": {"bar": "foo 2", "foo": "bar 2"}
	}
}`

const singleJSON = `[
	{"foo": "foo 0", "bar": "bar 0", "foobar": "foobar 0", "meta": []},
	{"foo": "foo 1", "bar": "bar 1", "foobar": "foobar 1", "meta": null},
	{"foo": "foo 2", "bar": "bar 2", "foobar": "foobar 2", "meta": []},
	{"foo": "foo 3", "bar": "bar 3", "foobar": "foobar 3", "meta": null}
]`

const intsJSON = `[{"id": 10, "foo": "bar"}, {"id": 20, "foo": "bar"}, {"id": 30, "foo": "bar"}]`

func js(s string) *JSONString { return NewJSONString([]byte(s)) }

func singleData() []any {
	return []any{
		map[string]any{"foo": "foo 0", "bar": "bar 0", "foobar": "foobar 0", "meta": []any{}},
		map[string]any{"foo": "foo 1", "bar": "bar 1", "foobar": "foobar 1", "meta": nil},
		map[string]any{"foo": "foo 2", "bar": "bar 2", "foobar": "foobar 2", "meta": []any{}},
		map[string]any{"foo": "foo 3", "bar": "bar 3", "foobar": "foobar 3", "meta": nil},
	}
}

// Source: TestResponseTest::testAssertJsonWithArray
func TestAssertSubsetWithArray(t *stdtesting.T) {
	passes(t, func(r *recTB) { js(singleJSON).AssertSubset(r, singleData(), false) })
	passes(t, func(r *recTB) { js(singleJSON).AssertSubset(r, singleData(), true) })
	passes(t, func(r *recTB) {
		js(mixedJSON).AssertSubset(r, map[string]any{"foobar": map[string]any{"foobar_bar": "bar"}}, true)
	})
	// Lists compare by index, as array_replace_recursive does.
	passes(t, func(r *recTB) { js(`{"a":[1,2,3]}`).AssertSubset(r, map[string]any{"a": []any{1}}, true) })
	fails(t, "Unable to find JSON", func(r *recTB) {
		js(`{"a":[1,2,3]}`).AssertSubset(r, map[string]any{"a": []any{2}}, true)
	})
	fails(t, "Unable to find JSON", func(r *recTB) { js(mixedJSON).AssertSubset(r, map[string]any{"missing": 1}, false) })
}

func TestAssertSubsetLooseAndStrict(t *stdtesting.T) {
	passes(t, func(r *recTB) { js(`{"id":10}`).AssertSubset(r, map[string]any{"id": "10"}, false) })
	fails(t, "Unable to find JSON", func(r *recTB) { js(`{"id":10}`).AssertSubset(r, map[string]any{"id": "10"}, true) })
	passes(t, func(r *recTB) { js(`{"ok":true}`).AssertSubset(r, map[string]any{"ok": 1}, false) })
	passes(t, func(r *recTB) { js(`{"v":null}`).AssertSubset(r, map[string]any{"v": false}, false) })
	passes(t, func(r *recTB) { js(`{"v":"1.0"}`).AssertSubset(r, map[string]any{"v": "1"}, false) })
	passes(t, func(r *recTB) { js(`{"v":1.5}`).AssertSubset(r, map[string]any{"v": "1.5"}, false) })
	fails(t, "Unable to find JSON", func(r *recTB) { js(`{"v":"abc"}`).AssertSubset(r, map[string]any{"v": 0}, false) })
	fails(t, "Unable to find JSON", func(r *recTB) { js(`{"v":[1]}`).AssertSubset(r, map[string]any{"v": "x"}, false) })
	passes(t, func(r *recTB) { js(`{"v":[]}`).AssertSubset(r, map[string]any{"v": nil}, false) })
}

// Source: TestResponseTest::testAssertJsonWithNull, testItHandlesFalseJson
func TestInvalidJSON(t *stdtesting.T) {
	for _, body := range []string{"", "null", "false", "{", `{"a":1} x`} {
		fails(t, "Invalid JSON was returned from the route.", func(r *recTB) {
			js(body).AssertSubset(r, singleData(), false)
		})
	}
	if _, err := js("nope").Decoded(); err == nil {
		t.Fatal("Decoded: want an error for invalid JSON")
	}
	j := js("{")
	for _, fn := range []func(r *recTB){
		func(r *recTB) { j.AssertExact(r, nil) },
		func(r *recTB) { j.AssertSimilar(r, nil) },
		func(r *recTB) { j.AssertFragment(r, nil) },
		func(r *recTB) { j.AssertMissing(r, nil, false) },
		func(r *recTB) { j.AssertMissingPath(r, "a") },
		func(r *recTB) { j.AssertPath(r, "a", 1) },
		func(r *recTB) { j.AssertPathCanonicalizing(r, "a", nil) },
		func(r *recTB) { j.AssertStructure(r, []any{"a"}, false) },
		func(r *recTB) { j.AssertCount(r, 1, "") },
		func(r *recTB) { j.AssertIsArray(r, "") },
		func(r *recTB) { j.AssertIsObject(r, "") },
		func(r *recTB) { AssertJSONFluent(r, []byte("{"), func(*JSON) {}) },
	} {
		fails(t, "Invalid JSON", fn)
	}
}

func TestUnencodableExpected(t *stdtesting.T) {
	ch := make(chan int)
	for _, fn := range []func(r *recTB){
		func(r *recTB) { js(`{}`).AssertSubset(r, ch, false) },
		func(r *recTB) { js(`{}`).AssertExact(r, ch) },
		func(r *recTB) { js(`{}`).AssertSimilar(r, ch) },
		func(r *recTB) { js(`{}`).AssertFragment(r, ch) },
		func(r *recTB) { js(`{}`).AssertMissing(r, ch, false) },
		func(r *recTB) { js(`{}`).AssertPath(r, "a", ch) },
		func(r *recTB) { js(`{}`).AssertPathCanonicalizing(r, "a", []any{ch}) },
	} {
		fails(t, "cannot encode", fn)
	}
}

func TestDecodedAndPath(t *stdtesting.T) {
	j := js(`{"a":{"b":[1,2.5,"x",true,null]},"big":12345678901234567890123}`)
	v, err := j.Decoded()
	if err != nil {
		t.Fatal(err)
	}
	m := v.(map[string]any)
	b := m["a"].(map[string]any)["b"].([]any)
	if b[0] != 1 || b[1] != 2.5 || b[2] != "x" || b[3] != true || b[4] != nil {
		t.Fatalf("Decoded = %#v", b)
	}
	if _, ok := m["big"].(float64); !ok {
		t.Fatalf("big = %#v, want float64", m["big"])
	}
	if got, ok := j.Path("a.b.1"); !ok || got != 2.5 {
		t.Fatalf("Path(a.b.1) = %v, %v", got, ok)
	}
	if _, ok := j.Path("a.c"); ok {
		t.Fatal("Path(a.c) should not exist")
	}
	if _, ok := j.Path("a.b.01"); ok {
		t.Fatal("Path(a.b.01) should not exist")
	}
	got, _ := js(mixedJSON).Path("baz.*.bar.*")
	if l := got.([]any); len(l) != 4 || l[0] != "bar 0" {
		t.Fatalf("Path(baz.*.bar.*) = %#v", got)
	}
	if _, ok := js(`{"a":1}`).Path("a.*"); ok {
		t.Fatal("wildcard on a scalar should not exist")
	}
	got, _ = js(`{"a":[1,2]}`).Path("a.*.*")
	if l := got.([]any); len(l) != 0 {
		t.Fatalf("collapse of scalars = %#v", got)
	}
}

// Source: TestResponseTest::testAssertSimilarJsonWithMixed
func TestAssertSimilar(t *stdtesting.T) {
	expected := map[string]any{"foo": "bar", "bars": []any{
		map[string]any{"bar": "foo 2", "foo": "bar 2"},
		map[string]any{"bar": "foo 1", "foo": "bar 1"},
		map[string]any{"bar": "foo 0", "foo": "bar 0"},
	}}
	passes(t, func(r *recTB) {
		js(`{"bars":[{"foo":"bar 0","bar":"foo 0"},{"bar":"foo 1","foo":"bar 1"},{"bar":"foo 2","foo":"bar 2"}],"foo":"bar"}`).AssertSimilar(r, expected)
	})
	fails(t, "Failed asserting that two strings are equal.", func(r *recTB) {
		js(`{"foo":"baz","bars":[]}`).AssertSimilar(r, expected)
	})
	passes(t, func(r *recTB) { js(`[3,1,2]`).AssertSimilar(r, []any{1, 2, 3}) })
	passes(t, func(r *recTB) { js(`[[2],"b",1,[1]]`).AssertSimilar(r, []any{1, "b", []any{1}, []any{2}}) })
}

// Source: TestResponseTest::testAssertExactJsonWithMixedWhenDataIsExactlySame,
// testAssertExactJsonWithMixedWhenDataIsSimilar
func TestAssertExact(t *stdtesting.T) {
	body := `{"foo":"bar","bars":[{"bar":"foo 0","foo":"bar 0"},{"bar":"foo 1","foo":"bar 1"},{"bar":"foo 2","foo":"bar 2"}]}`
	same := map[string]any{"bars": []any{
		map[string]any{"foo": "bar 0", "bar": "foo 0"},
		map[string]any{"foo": "bar 1", "bar": "foo 1"},
		map[string]any{"foo": "bar 2", "bar": "foo 2"},
	}, "foo": "bar"}
	passes(t, func(r *recTB) { js(body).AssertExact(r, same) })
	swapped := map[string]any{"bars": []any{
		map[string]any{"foo": "bar 2", "bar": "foo 2"},
		map[string]any{"foo": "bar 1", "bar": "foo 1"},
		map[string]any{"foo": "bar 0", "bar": "foo 0"},
	}, "foo": "bar"}
	fails(t, "Failed asserting that two strings are equal.", func(r *recTB) { js(body).AssertExact(r, swapped) })
	fails(t, "Failed asserting that two strings are equal.", func(r *recTB) {
		js(`{"a":1,"b":2}`).AssertExact(r, map[string]any{"a": 1})
	})
	passes(t, func(r *recTB) { js(`{"10":1,"2":2,"x":3}`).AssertExact(r, map[string]any{"x": 3, "2": 2, "10": 1}) })
}

// Source: TestResponseTest::testAssertJsonPath, testAssertJsonPaths
func TestAssertPath(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		s := js(singleJSON)
		s.AssertPath(r, "0.foo", "foo 0")
		s.AssertPath(r, "0.bar", "bar 0")
		s.AssertPath(r, "0.foobar", "foobar 0")
		m := js(mixedJSON)
		m.AssertPath(r, "foo", "bar")
		m.AssertPath(r, "foobar.foobar_foo", "foo")
		m.AssertPath(r, "foobar.foobar_bar", "bar")
		m.AssertPath(r, "bars", []any{
			map[string]any{"bar": "foo 0", "foo": "bar 0"},
			map[string]any{"bar": "foo 1", "foo": "bar 1"},
			map[string]any{"bar": "foo 2", "foo": "bar 2"},
		})
		m.AssertPath(r, "bars.0", map[string]any{"bar": "foo 0", "foo": "bar 0"})
		i := js(intsJSON)
		i.AssertPath(r, "0.id", 10)
		i.AssertPath(r, "1.id", 20)
		i.AssertPath(r, "2.id", 30)
		i.AssertPath(r, "9.id", nil)
	})
}

type status string

// Source: TestResponseTest::testAssertJsonPathCanFail, testAssertJsonPathsCanFail,
// testAssertJsonPathWithEnum, testAssertJsonPathWithEnumCanFail
func TestAssertPathFailures(t *stdtesting.T) {
	fails(t, "Failed asserting that 10 is identical to '10'.", func(r *recTB) { js(intsJSON).AssertPath(r, "0.id", "10") })
	fails(t, "Failed asserting that 10 is identical to 11.", func(r *recTB) { js(intsJSON).AssertPath(r, "0.id", 11) })
	fails(t, "Failed asserting that 10 is identical to 10.5.", func(r *recTB) { js(intsJSON).AssertPath(r, "0.id", 10.5) })
	passes(t, func(r *recTB) { js(`{"data":{"status":"booked"}}`).AssertPath(r, "data.status", status("booked")) })
	fails(t, "Failed asserting that two strings are identical.", func(r *recTB) {
		js(`{"data":{"status":"failed"}}`).AssertPath(r, "data.status", status("booked"))
	})
	fails(t, "is identical to", func(r *recTB) { js(`{"a":true}`).AssertPath(r, "a", 1) })
	fails(t, "is identical to", func(r *recTB) { js(`{"a":[1]}`).AssertPath(r, "a", 1) })
	fails(t, "is identical to", func(r *recTB) { js(`{"a":1}`).AssertPath(r, "a", []any{1}) })
	fails(t, "is identical to", func(r *recTB) { js(`{"a":[1,2]}`).AssertPath(r, "a", []any{1}) })
	fails(t, "is identical to", func(r *recTB) { js(`{"a":{"x":1}}`).AssertPath(r, "a", map[string]any{"y": 1}) })
}

// Source: TestResponseTest::testAssertJsonPathWithClosure, testAssertJsonPathWithClosureCanFail
func TestAssertPathClosure(t *stdtesting.T) {
	body := `{"data":{"foo":"bar"}}`
	passes(t, func(r *recTB) { js(body).AssertPath(r, "data.foo", func(v any) bool { return v == "bar" }) })
	fails(t, "Failed asserting that false is true", func(r *recTB) {
		js(body).AssertPath(r, "data.foo", func(v any) bool { return v == nil })
	})
}

// Source: TestResponseTest::testAssertJsonPathCanonicalizing (+CanFail, Paths variants)
func TestAssertPathCanonicalizing(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		js(singleJSON).AssertPathCanonicalizing(r, "*.foo", []any{"foo 0", "foo 1", "foo 2", "foo 3"})
		js(singleJSON).AssertPathCanonicalizing(r, "*.foo", []any{"foo 1", "foo 0", "foo 3", "foo 2"})
		js(intsJSON).AssertPathCanonicalizing(r, "*.id", []any{10, 20, 30})
		js(intsJSON).AssertPathCanonicalizing(r, "*.id", []any{30, 10, 20})
		d := js(`{"data":[{"id":10,"name":"Taylor"},{"id":20,"name":"Mohamed"},{"id":30,"name":"Nuno"}]}`)
		d.AssertPathCanonicalizing(r, "data.*.id", []any{30, 10, 20})
		d.AssertPathCanonicalizing(r, "data.*.name", []any{"Nuno", "Taylor", "Mohamed"})
		js(`{"a":[]}`).AssertPathCanonicalizing(r, "a", nil)
	})
	fails(t, "Failed asserting that two arrays are equal", func(r *recTB) {
		js(singleJSON).AssertPathCanonicalizing(r, "*.foo", []any{"foo 0", "foo 2", "foo 3"})
	})
}

// Source: TestResponseTest::testAssertJsonFragment, testAssertJsonFragments
func TestAssertFragment(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		s := js(singleJSON)
		s.AssertFragment(r, map[string]any{"foo": "foo 0"})
		s.AssertFragment(r, map[string]any{"foo": "foo 0", "bar": "bar 0", "foobar": "foobar 0"})
		s.AssertFragment(r, map[string]any{"foo": "foo 1"})
		m := js(mixedJSON)
		m.AssertFragment(r, map[string]any{"foo": "bar"})
		m.AssertFragment(r, map[string]any{"foobar_foo": "foo"})
		m.AssertFragment(r, map[string]any{"foobar": map[string]any{"foobar_foo": "foo", "foobar_bar": "bar"}})
		m.AssertFragment(r, map[string]any{"foo": "bar 0", "bar": map[string]any{"foo": "bar 0", "bar": "foo 0"}})
		js(intsJSON).AssertFragment(r, map[string]any{"id": 10})
		js(`["a","b"]`).AssertFragment(r, []any{"b"})
	})
	fails(t, "must be an object or an array", func(r *recTB) { js(`"abc"`).AssertFragment(r, "abc") })
	fails(t, "must be an object or an array", func(r *recTB) { js(`"abc"`).AssertMissing(r, "abc", false) })
	// Source: testAssertJsonFragmentCanFail
	fails(t, "Unable to find JSON fragment", func(r *recTB) { js(intsJSON).AssertFragment(r, map[string]any{"id": 1}) })
	// Source: testAssertJsonFragmentUnicodeCanFail
	fails(t, "Привет", func(r *recTB) {
		js(`[{"id":10,"foo":"Привет"},{"id":20,"foo":"Мир"}]`).AssertFragment(r, map[string]any{"id": 1})
	})
}

// Source: TestResponseTest::testAssertJsonMissing, testAssertJsonMissingExact (+CanFail, CanFail2)
func TestAssertMissing(t *stdtesting.T) {
	fails(t, "Found unexpected JSON fragment", func(r *recTB) { js(intsJSON).AssertMissing(r, map[string]any{"id": 20}, false) })
	passes(t, func(r *recTB) { js(intsJSON).AssertMissing(r, map[string]any{"id": 2}, false) })
	passes(t, func(r *recTB) {
		js(intsJSON).AssertMissing(r, map[string]any{"id": 2}, true)
		js(intsJSON).AssertMissing(r, map[string]any{"id": 20, "foo": "baz"}, true)
	})
	fails(t, "Found unexpected JSON fragment", func(r *recTB) { js(intsJSON).AssertMissing(r, map[string]any{"id": 20}, true) })
	fails(t, "Found unexpected JSON fragment", func(r *recTB) {
		js(intsJSON).AssertMissing(r, map[string]any{"id": 20, "foo": "bar"}, true)
	})
}

// Source: TestResponseTest::testAssertJsonMissingPath* (all variants)
func TestAssertMissingPath(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		m := js(mixedJSON)
		m.AssertMissingPath(r, "missing")
		m.AssertMissingPath(r, "foobar.missing")
		m.AssertMissingPath(r, "numeric_keys.0")
		m.AssertMissingPath(r, "bars.*.missing")
		m.AssertMissingPath(r, "missing.*.bar")
		m.AssertMissingPath(r, "barfoo.*.foo")
		m.AssertMissingPath(r, "")
	})
	for _, p := range []string{"foo", "foobar.foobar_foo", "numeric_keys.3", "bars.*", "bars.*.bar", "barfoo.*.bar.foo"} {
		fails(t, "Found unexpected path ["+p+"]", func(r *recTB) { js(mixedJSON).AssertMissingPath(r, p) })
	}
	// A literal key with a dot counts, as Arr::has looks it up first.
	fails(t, "Found unexpected path", func(r *recTB) { js(`{"a.b":1}`).AssertMissingPath(r, "a.b") })
	// Empty arrays are leaves when flattening.
	fails(t, "Found unexpected path", func(r *recTB) { js(`{"a":[{"b":[]}]}`).AssertMissingPath(r, "a.*.b") })
}

// Source: TestResponseTest::testAssertJsonStructure
func TestAssertStructure(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		m := js(mixedJSON)
		m.AssertStructure(r, nil, false)
		m.AssertStructure(r, []any{"foo"}, false)
		m.AssertStructure(r, []string{"foo", "bars"}, false)
		m.AssertStructure(r, map[string]any{"foobar": []any{"foobar_foo", "foobar_bar"}}, false)
		m.AssertStructure(r, map[string]any{"bars": map[string]any{"*": []any{"bar", "foo"}}}, false)
		m.AssertStructure(r, map[string]any{"numeric_keys": map[string]any{"*": []any{"bar", "foo"}}}, false)
		m.AssertStructure(r, map[string]any{"baz": map[string]any{"*": []any{"foo", map[string]any{"bar": []any{"foo", "bar"}}}}}, false)
		m.AssertStructure(r, []any{0, "foo", map[string]any{"foobar": nil, "x": "bars"}}, false)
		js(singleJSON).AssertStructure(r, map[string]any{"*": []any{"foo", "bar", "foobar"}}, false)
	})
	fails(t, "has the key 'missing'", func(r *recTB) { js(mixedJSON).AssertStructure(r, []any{"missing"}, false) })
	fails(t, "has the key 'nope'", func(r *recTB) {
		js(mixedJSON).AssertStructure(r, map[string]any{"nope": []any{"a"}}, false)
	})
	fails(t, "is of type array", func(r *recTB) {
		js(mixedJSON).AssertStructure(r, map[string]any{"foo": map[string]any{"*": []any{"a"}}}, false)
	})
	fails(t, "has the key 'x'", func(r *recTB) {
		js(mixedJSON).AssertStructure(r, map[string]any{"bars": map[string]any{"*": []any{"x"}}}, false)
	})
	fails(t, "unsupported JSON structure", func(r *recTB) { js(mixedJSON).AssertStructure(r, 3, false) })
	fails(t, "unsupported JSON structure element", func(r *recTB) { js(mixedJSON).AssertStructure(r, []any{1.5}, false) })
}

// Source: TestResponseTest::testAssertExactJsonStructure
func TestAssertExactStructure(t *stdtesting.T) {
	all := func(extra ...any) []any {
		return append(extra, "foo", "foobar", 0, "bars", "baz", "barfoo", "numeric_keys")
	}
	m := js(mixedJSON)
	passes(t, func(r *recTB) { m.AssertStructure(r, nil, true) })
	fails(t, "Failed asserting that two arrays are equal", func(r *recTB) { m.AssertStructure(r, []any{"foo"}, true) })
	passes(t, func(r *recTB) { m.AssertStructure(r, all(), true) })

	without := func(drop string, extra ...any) []any {
		var out []any
		for _, k := range all() {
			if k != drop {
				out = append(out, k)
			}
		}
		return append(extra, out...)
	}
	fails(t, "two arrays are equal", func(r *recTB) {
		m.AssertStructure(r, without("foobar", map[string]any{"foobar": []any{"foobar_foo"}}), true)
	})
	passes(t, func(r *recTB) {
		m.AssertStructure(r, without("foobar", map[string]any{"foobar": []any{"foobar_foo", "foobar_bar"}}), true)
	})
	fails(t, "two arrays are equal", func(r *recTB) {
		m.AssertStructure(r, without("bars", map[string]any{"bars": map[string]any{"*": []any{"bar"}}}), true)
	})
	passes(t, func(r *recTB) {
		m.AssertStructure(r, without("bars", map[string]any{"bars": map[string]any{"*": []any{"bar", "foo"}}}), true)
	})
	fails(t, "two arrays are equal", func(r *recTB) {
		m.AssertStructure(r, without("numeric_keys", map[string]any{"numeric_keys": map[string]any{"*": []any{"bar"}}}), true)
	})
	passes(t, func(r *recTB) {
		m.AssertStructure(r, without("numeric_keys", map[string]any{"numeric_keys": map[string]any{"*": []any{"bar", "foo"}}}), true)
	})
	fails(t, "two arrays are equal", func(r *recTB) {
		m.AssertStructure(r, without("baz", map[string]any{"baz": map[string]any{"*": []any{"foo", map[string]any{"bar": []any{"foo"}}}}}), true)
	})
	passes(t, func(r *recTB) {
		m.AssertStructure(r, without("baz", map[string]any{"baz": map[string]any{"*": []any{"foo", map[string]any{"bar": []any{"foo", "bar"}}}}}), true)
	})
	s := js(singleJSON)
	fails(t, "two arrays are equal", func(r *recTB) {
		s.AssertStructure(r, map[string]any{"*": []any{"foo", "bar"}}, true)
	})
	passes(t, func(r *recTB) { s.AssertStructure(r, map[string]any{"*": []any{"foo", "bar", "foobar", "meta"}}, true) })
	fails(t, "is of type array", func(r *recTB) { js(`"x"`).AssertStructure(r, []any{"a"}, true) })
}

// Source: TestResponseTest::testAssertJsonCount
func TestAssertCount(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		m := js(mixedJSON)
		m.AssertCount(r, 1, "0")
		m.AssertCount(r, 3, "bars")
		m.AssertCount(r, 1, "barfoo.0.bar")
		m.AssertCount(r, 3, "barfoo.2.bar")
		js(singleJSON).AssertCount(r, 4, "")
	})
	fails(t, "matched the expected 2 (actual 3)", func(r *recTB) { js(mixedJSON).AssertCount(r, 2, "bars") })
	fails(t, "is not countable", func(r *recTB) { js(mixedJSON).AssertCount(r, 1, "foo") })
}

// Source: TestResponseTest::testAssertJsonIsArray, testAssertJsonIsNotArray,
// testAssertJsonIsObject, testAssertJsonIsNotObject
func TestAssertIsArrayIsObject(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		js(singleJSON).AssertIsArray(r, "")
		js(`{"foo":"bar"}`).AssertIsObject(r, "")
		js(mixedJSON).AssertIsArray(r, "bars")
		js(mixedJSON).AssertIsObject(r, "foobar")
		js(`{}`).AssertIsObject(r, "")
	})
	fails(t, "the response JSON is a JSON array", func(r *recTB) { js(`{"foo":"bar"}`).AssertIsArray(r, "") })
	fails(t, "the response JSON is a JSON object", func(r *recTB) { js(singleJSON).AssertIsObject(r, "") })
	fails(t, "the JSON at [foo] is a JSON object", func(r *recTB) { js(`{"foo":"bar"}`).AssertIsObject(r, "foo") })
}

func TestEncodeAndHelpers(t *stdtesting.T) {
	v, _ := decodeOrdered([]byte(`{"b":[1,{"x":null}],"a":{},"0":true}`))
	want := "{\n    \"b\": [\n        1,\n        {\n            \"x\": null\n        }\n    ],\n    \"a\": {},\n    \"0\": true\n}"
	if got := encode(v, true, false); got != want {
		t.Fatalf("pretty encode =\n%s\nwant\n%s", got, want)
	}
	l, _ := decodeOrdered([]byte(`{"0":"a","1":"b"}`))
	if got := encode(l, false, true); got != `["a","b"]` {
		t.Fatalf("php encode of a list-like object = %s", got)
	}
	if got := encode(struct{}{}, false, false); got != "{}" {
		t.Fatalf("encode of an unknown value = %s", got)
	}
	for in, want := range map[any]string{nil: "", true: "1", false: "", "s": "s"} {
		if got := phpString(in); got != want {
			t.Errorf("phpString(%v) = %q, want %q", in, got, want)
		}
	}
	if got := phpString([]any{}); got != "[]" {
		t.Errorf("phpString([]) = %q", got)
	}
	for _, c := range []struct {
		a, b string
		want int
	}{{"2", "10", -1}, {"10", "a", -1}, {"a", "10", 1}, {"a", "b", -1}} {
		if got := compareKeys(c.a, c.b); (got < 0) != (c.want < 0) || (got > 0) != (c.want > 0) {
			t.Errorf("compareKeys(%s, %s) = %d", c.a, c.b, got)
		}
	}
	if !truthy(struct{}{}) || truthy(newObject()) || !truthy([]any{1}) {
		t.Error("truthy")
	}
	if looseEqual(newObject(), "x") || looseEqual(struct{}{}, 1) {
		t.Error("looseEqual of unrelated values should be false")
	}
	if !looseEqual("1", parseJSONNumber("1")) {
		t.Error(`looseEqual("1", 1) should be true`)
	}
	if strictEqual("1", parseJSONNumber("1")) || strictEqual(parseJSONNumber("1"), parseJSONNumber("1.0")) {
		t.Error("strictEqual across types should be false")
	}
	if !strictEqual(parseJSONNumber("1.5"), parseJSONNumber("1.50")) {
		t.Error("strictEqual of equal floats should be true")
	}
	if compareValues(parseJSONNumber("2"), parseJSONNumber("1")) != 1 || compareValues(parseJSONNumber("1"), parseJSONNumber("1")) != 0 {
		t.Error("compareValues of numbers")
	}
	if got := gettype(struct{}{}); got != "array" {
		t.Errorf("gettype = %s", got)
	}
	if n, ok := countOf("x"); ok || n != 0 {
		t.Error("countOf scalar")
	}
	if _, ok := arrayGet("x", "a"); ok {
		t.Error("arrayGet on a scalar")
	}
	if keys, _ := entries("x"); keys != nil {
		t.Error("entries of a scalar")
	}
	if got := sortRecursive(l); encode(got, false, false) != `["a","b"]` {
		t.Errorf("sortRecursive of a list-like object = %s", encode(got, false, false))
	}
	if _, err := decodeOrdered([]byte(`{"a":[1,}`)); err == nil {
		t.Error("decodeOrdered should fail on a broken array")
	}
	if _, err := decodeOrdered([]byte(`{"a":{"b":}}`)); err == nil {
		t.Error("decodeOrdered should fail on a broken object")
	}
	if _, err := decodeOrdered([]byte(`{"a" 1}`)); err == nil {
		t.Error("decodeOrdered should fail on a missing colon")
	}
	if n, err := normalize(v); err != nil || n != v {
		t.Error("normalize of an ordered object should return it")
	}
	if numberIsFloat := parseNumber("1e400"); numberIsFloat.isInt {
		t.Error("1e400 is not an integer")
	}
	if f := parseNumber("12345678901234567890").float(); f < 1e19 {
		t.Errorf("big int float = %v", f)
	}
}

func parseJSONNumber(s string) any {
	v, _ := decodeOrdered([]byte(s))
	return v
}
