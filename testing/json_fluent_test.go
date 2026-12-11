package testing

import (
	stdtesting "testing"
)

type jm = map[string]any

func fluent(r *recTB, data any) *JSON { return NewJSON(r, data) }

// Source: AssertTest::testAssertHas, testAssertHasFailsWhenPropMissing,
// testAssertHasNestedProp, testAssertHasFailsWhenNestedPropMissing
func TestFluentHas(t *stdtesting.T) {
	passes(t, func(r *recTB) { fluent(r, jm{"prop": "value"}).Has("prop") })
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, jm{"bar": "value"}).Has("baz") })
	passes(t, func(r *recTB) { fluent(r, jm{"example": jm{"nested": "nested-value"}}).Has("example.nested") })
	fails(t, "Property [example.another] does not exist.", func(r *recTB) {
		fluent(r, jm{"example": jm{"nested": "nested-value"}}).Has("example.another")
	})
	// A literal key containing a dot.
	passes(t, func(r *recTB) { fluent(r, jm{"a.b": 1}).Has("a.b") })
}

// Source: AssertTest::testAssertHasCountItemsInProp, testAssertHasCountFailsWhenAmountOfItemsDoesNotMatch,
// testAssertHasCountFailsWhenPropMissing, testAssertHasFailsWhenSecondArgumentUnsupportedType
func TestFluentHasCount(t *stdtesting.T) {
	data := jm{"bar": jm{"baz": "example", "prop": "value"}}
	passes(t, func(r *recTB) { fluent(r, data).Has("bar", 2) })
	fails(t, "Property [bar] does not have the expected size.", func(r *recTB) { fluent(r, data).Has("bar", 1) })
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, data).Has("baz", 1) })
	fails(t, "unsupported argument of type string", func(r *recTB) { fluent(r, jm{"bar": "baz"}).Has("bar", "invalid") })
	fails(t, "unsupported argument of type string", func(r *recTB) {
		fluent(r, jm{"bar": "baz"}).Has("bar", "invalid", func(*JSON) {})
	})
	fails(t, "unsupported argument of type string", func(r *recTB) { fluent(r, jm{"bar": "baz"}).Has("bar", 1, "x") })
	fails(t, "too many arguments", func(r *recTB) { fluent(r, jm{"bar": "baz"}).Has("bar", 1, 2, 3) })
	passes(t, func(r *recTB) { fluent(r, jm{"bar": "baz"}).Has("bar", nil) })
}

// Source: AssertTest::testAssertHasOnlyCounts, testAssertHasOnlyCountFails, testAssertHasOnlyCountFailsScoped,
// testAssertCount, testAssertCountFails, testAssertCountFailsScoped
func TestFluentCount(t *stdtesting.T) {
	passes(t, func(r *recTB) { fluent(r, []any{"foo", "bar", "baz"}).Count(3) })
	fails(t, "Root level does not have the expected size.", func(r *recTB) { fluent(r, []any{"foo", "bar", "baz"}).Count(2) })
	data := jm{"bar": jm{"baz": "example", "prop": "value"}}
	fails(t, "Property [bar] does not have the expected size.", func(r *recTB) {
		fluent(r, data).Has("bar", func(b *JSON) { b.Count(3) })
	})
	passes(t, func(r *recTB) { fluent(r, data).CountOf("bar", 2) })
	fails(t, "Property [missing] does not have the expected size.", func(r *recTB) { fluent(r, data).CountOf("missing", 2) })
}

// Source: AssertTest::testAssertBetween, testAssertBetweenFails, testAssertBetweenLowestValueFails, testAssertBetweenFailsScoped
func TestFluentCountBetween(t *stdtesting.T) {
	list := []any{"foo", "bar", "baz"}
	passes(t, func(r *recTB) { fluent(r, list).CountBetween(1, 3) })
	fails(t, "Root level size is not less than or equal to [2].", func(r *recTB) { fluent(r, list).CountBetween(1, 2) })
	fails(t, "Root level size is not greater than or equal to [4].", func(r *recTB) { fluent(r, list).CountBetween(4, 3) })
	data := jm{"bar": jm{"baz": "example", "prop": "value", "foo": "value"}}
	fails(t, "Property [bar] size is not less than or equal to [2].", func(r *recTB) {
		fluent(r, data).Has("bar", func(b *JSON) { b.CountBetween(1, 2) })
	})
	fails(t, "Property [bar] size is not greater than or equal to [4].", func(r *recTB) {
		fluent(r, data).Has("bar", func(b *JSON) { b.CountBetween(4, 5) })
	})
}

// Source: AssertTest::testAssertHasWithWhereNotDoesNotFail, testAssertHasWithWhereNotFails (+Closure variants)
func TestFluentHasEachWhereNot(t *stdtesting.T) {
	data := jm{"data": []any{jm{"id": 1, "name": "Taylor"}, jm{"id": 2, "name": "Mateus"}}}
	passes(t, func(r *recTB) {
		fluent(r, data).Has("data", func(b *JSON) {
			b.Count(2).Each(func(j *JSON) { j.WhereNot("id", 3).Etc() })
		})
	})
	fails(t, "Property [data.1.id] contains a value that should be missing: [id, 2]", func(r *recTB) {
		fluent(r, data).Has("data", func(b *JSON) {
			b.Count(2).Each(func(j *JSON) { j.WhereNot("id", 2).Etc() })
		})
	})
	passes(t, func(r *recTB) {
		fluent(r, data).Has("data", func(b *JSON) {
			b.Each(func(j *JSON) { j.WhereNot("id", func(v any) bool { return v == 3 }).Etc() })
		})
	})
	fails(t, "Property [data.1.id] was marked as invalid using a closure.", func(r *recTB) {
		fluent(r, data).Has("data", func(b *JSON) {
			b.Each(func(j *JSON) { j.WhereNot("id", func(v any) bool { return v == 2 }).Etc() })
		})
	})
}

// Source: AssertTest::testAssertMissing, testAssertMissingFailsWhenPropExists, testAssertMissingAll,
// testAssertMissingAllFailsWhenAtLeastOnePropExists, testAssertMissingAllAcceptsMultipleArgumentsInsteadOfArray
func TestFluentMissing(t *stdtesting.T) {
	passes(t, func(r *recTB) { fluent(r, jm{"foo": jm{"bar": true}}).Missing("foo.baz") })
	fails(t, "Property [foo.bar] was found while it was expected to be missing.", func(r *recTB) {
		fluent(r, jm{"foo": jm{"bar": true}}).Missing("foo.bar")
	})
	passes(t, func(r *recTB) { fluent(r, jm{"baz": "foo"}).MissingAll("foo", "bar") })
	fails(t, "Property [baz] was found while it was expected to be missing.", func(r *recTB) {
		fluent(r, jm{"baz": "foo"}).MissingAll("bar", "baz")
	})
}

// Source: AssertTest::testAssertWhere* (value, missing, loose, closure, arrayable, enum, nested)
func TestFluentWhere(t *stdtesting.T) {
	passes(t, func(r *recTB) { fluent(r, jm{"bar": "value"}).Where("bar", "value") })
	fails(t, "Property [bar] does not match the expected value.", func(r *recTB) { fluent(r, jm{"bar": "value"}).Where("bar", "invalid") })
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, jm{"bar": "value"}).Where("baz", "invalid") })
	fails(t, "Property [bar] does not match the expected value.", func(r *recTB) { fluent(r, jm{"bar": 1}).Where("bar", true) })
	passes(t, func(r *recTB) { fluent(r, jm{"bar": "baz"}).Where("bar", func(v any) bool { return v == "baz" }) })
	fails(t, "Property [bar] was marked as invalid using a closure.", func(r *recTB) {
		fluent(r, jm{"bar": "baz"}).Where("bar", func(v any) bool { return v == "invalid" })
	})
	// Arrays reach the closure as plain maps (the source passes a Collection).
	passes(t, func(r *recTB) {
		fluent(r, jm{"bar": jm{"baz": "foo", "example": "value"}}).Where("bar", func(v any) bool { return len(v.(map[string]any)) == 2 })
	})
	passes(t, func(r *recTB) {
		fluent(r, jm{"bar": jm{"baz": "foo", "example": "value"}}).Where("bar", jm{"example": "value", "baz": "foo"})
	})
	passes(t, func(r *recTB) {
		fluent(r, jm{"data": jm{"status": 200, "user": jm{"id": 1, "name": "Taylor"}}}).
			Where("data", jm{"user": jm{"name": "Taylor", "id": 1}, "status": 200})
	})
	fails(t, "Property [bar] does not match the expected value.", func(r *recTB) {
		fluent(r, jm{"bar": jm{"id": 1, "name": "Example"}}).Where("bar", jm{"id": 1, "name": "Anonymous"})
	})
	passes(t, func(r *recTB) { fluent(r, jm{"bar": "booked"}).Where("bar", status("booked")) })
	fails(t, "Property [bar] does not match the expected value.", func(r *recTB) {
		fluent(r, jm{"bar": "failed"}).Where("bar", status("booked"))
	})
	passes(t, func(r *recTB) {
		fluent(r, jm{"example": jm{"nested": "nested-value"}}).Where("example.nested", "nested-value")
	})
	fails(t, "Property [example.nested] does not match the expected value.", func(r *recTB) {
		fluent(r, jm{"example": jm{"nested": "nested-value"}}).Where("example.nested", "another-value")
	})
	fails(t, "cannot encode", func(r *recTB) { fluent(r, jm{"a": 1}).Where("a", make(chan int)) })
	fails(t, "cannot encode", func(r *recTB) { fluent(r, jm{"a": 1}).WhereNot("a", make(chan int)) })
}

// Source: AssertTest::testAssertWhereDoesNotMatchValue, testAssertWhereNotFailsWhenMatchingValue,
// testAssertWhereNotFailsWhenNotMissing, testAssertWhereNotUsingClosure, testAssertWhereNot*BackedEnum
func TestFluentWhereNot(t *stdtesting.T) {
	passes(t, func(r *recTB) { fluent(r, jm{"bar": "value"}).WhereNot("bar", "invalid") })
	fails(t, "Property [bar] contains a value that should be missing: [bar, value]", func(r *recTB) {
		fluent(r, jm{"bar": "value"}).WhereNot("bar", "value")
	})
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, jm{"bar": "value"}).WhereNot("baz", "value") })
	passes(t, func(r *recTB) {
		fluent(r, jm{"bar": "baz"}).WhereNot("bar", func(v any) bool { return v == "invalid" })
	})
	passes(t, func(r *recTB) { fluent(r, jm{"bar": "failed"}).WhereNot("bar", status("booked")) })
	fails(t, "Property [bar] contains a value that should be missing: [bar, booked]", func(r *recTB) {
		fluent(r, jm{"bar": "booked"}).WhereNot("bar", status("booked"))
	})
}

// Source: AssertTest::testAssertWhereNull*, testAssertWhereNotNull*
func TestFluentWhereNull(t *stdtesting.T) {
	passes(t, func(r *recTB) { fluent(r, jm{"bar": nil}).WhereNull("bar") })
	fails(t, "Property [foo.bar] should be null.", func(r *recTB) { fluent(r, jm{"foo": jm{"bar": "value"}}).WhereNull("foo.bar") })
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, jm{"bar": nil}).WhereNull("baz") })
	passes(t, func(r *recTB) {
		fluent(r, jm{"bar": "value", "a": 1, "b": []any{}, "c": false}).
			WhereNotNull("bar").WhereNotNull("a").WhereNotNull("b").WhereNotNull("c")
	})
	fails(t, "Property [foo.bar] should not be null.", func(r *recTB) { fluent(r, jm{"foo": jm{"bar": nil}}).WhereNotNull("foo.bar") })
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, jm{"bar": "value"}).WhereNotNull("baz") })
}

// Source: AssertTest::testAssertWhereContains* (all variants)
func TestFluentWhereContains(t *stdtesting.T) {
	fails(t, "Property [foo] does not contain [1].", func(r *recTB) { fluent(r, []any{}).WhereContains("foo", []any{"1"}) })
	fails(t, "Property [foo] does not contain [invalid].", func(r *recTB) {
		fluent(r, jm{"foo": []any{"bar", "baz"}}).WhereContains("foo", []any{"bar", "baz", "invalid"})
	})
	ids := []any{jm{"id": 1}, jm{"id": 2}, jm{"id": 3}, jm{"id": 4}}
	fails(t, "Property [id] does not contain [5].", func(r *recTB) { fluent(r, ids).WhereContains("id", []any{1, 2, 3, 4, 5}) })
	fails(t, "Property [foo] does not contain [1].", func(r *recTB) {
		fluent(r, jm{"foo": []any{1, 2, 3, 4}}).WhereContains("foo", []any{"1"})
	})
	closureMsg := "Property [foo] does not contain a value that passes the truth test within the given closure."
	fails(t, closureMsg, func(r *recTB) {
		fluent(r, jm{"foo": []any{1, 2, 3, 4}}).WhereContains("foo", []any{func(v any) bool { return v == 5 }})
	})
	fails(t, closureMsg, func(r *recTB) {
		fluent(r, jm{"foo": []any{1, 2, 3, 4}}).WhereContains("foo", []any{1, func(v any) bool { return v == 5 }})
	})
	fails(t, "Property [foo] does not contain [5].", func(r *recTB) {
		fluent(r, jm{"foo": []any{1, 2, 3, 4}}).WhereContains("foo", []any{5, func(v any) bool { return v == 1 }})
	})
	passes(t, func(r *recTB) {
		j := fluent(r, ids)
		j.WhereContains("id", 1)
		j.WhereContains("id", []any{1, 2, 3, 4})
		j.WhereContains("id", []int{4, 3, 2, 1})
		f := fluent(r, jm{"foo": []any{1, 2, 3, 4}})
		f.WhereContains("foo", 1)
		f.WhereContains("foo", []any{1})
		n := fluent(r, jm{"foo": nil})
		n.WhereContains("foo", nil)
		n.WhereContains("foo", []any{nil})
		fluent(r, jm{"foo": []any{4, 1, 7, 3}}).WhereContains("foo", []any{1, 7, 4, 3})
		fluent(r, []any{jm{"bar": 5}, jm{"baz": 4}, jm{"zal": 8}}).WhereContains("baz", 4)
		f.WhereContains("foo", func(v any) bool { return v.(int)%3 == 0 })
		fluent(r, jm{"foo": 1, "bar": 2, "baz": 3}).WhereContains("baz", func(v any) bool { return v.(int)%3 == 0 })
		f.WhereContains("foo", []any{
			func(v any) bool { return v.(int)%3 == 0 },
			func(v any) bool { return v.(int)%2 == 0 },
		})
		fluent(r, jm{"foo": 1}).WhereContains("foo", nil)
		fluent(r, jm{"bar": []any{"booked"}}).WhereContains("bar", status("booked"))
	})
	fails(t, "Property [bar] does not contain [booked].", func(r *recTB) {
		fluent(r, jm{"bar": []any{""}}).WhereContains("bar", status("booked"))
	})
	fails(t, "cannot encode", func(r *recTB) { fluent(r, jm{"a": 1}).WhereContains("a", make(chan int)) })
	fails(t, "cannot encode", func(r *recTB) { fluent(r, jm{"a": 1}).WhereContains("a", []any{make(chan int)}) })
}

// Source: AssertTest::testScope, testScopeFailsWhenPropMissing, testScopeFailsWhenPropSingleValue
func TestFluentScope(t *stdtesting.T) {
	data := jm{"bar": jm{"baz": "example", "prop": "value"}}
	called := false
	passes(t, func(r *recTB) {
		fluent(r, data).Has("bar", func(b *JSON) {
			b.Where("baz", "example").Where("prop", "value")
			called = true
		})
	})
	if !called {
		t.Fatal("the scoped query was never called")
	}
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, data).Has("baz", func(*JSON) {}) })
	fails(t, "Property [bar] is not scopeable.", func(r *recTB) { fluent(r, jm{"bar": "value"}).Has("bar", func(*JSON) {}) })
}

// Source: AssertTest::testScopeShorthand* (all variants)
func TestFluentScopeShorthand(t *stdtesting.T) {
	data := jm{"bar": []any{jm{"key": "first"}, jm{"key": "second"}}}
	for _, count := range []any{2, nil} {
		called := false
		passes(t, func(r *recTB) {
			fluent(r, data).Has("bar", count, func(item *JSON) {
				item.Where("key", "first")
				called = true
			})
		})
		if !called {
			t.Fatalf("count %v: the scoped query was never called", count)
		}
	}
	for _, n := range []int{0, 1} {
		fails(t, "Property [bar] does not have the expected size.", func(r *recTB) {
			fluent(r, data).Has("bar", n, func(item *JSON) { item.Where("key", "first") })
		})
	}
	empty := "Cannot scope directly onto the first element of property [bar] because it is empty."
	fails(t, empty, func(r *recTB) { fluent(r, jm{"bar": []any{}}).Has("bar", 0, func(*JSON) {}) })
	fails(t, empty, func(r *recTB) { fluent(r, jm{"bar": []any{}}).Has("bar", nil, func(*JSON) {}) })
	fails(t, "Property [missing] does not exist.", func(r *recTB) { fluent(r, data).Has("missing", 1, func(*JSON) {}) })
}

// Source: AssertTest::testFirstScope* and testEachScope* (all variants)
func TestFluentFirstEach(t *stdtesting.T) {
	data := jm{"foo": jm{"key": "first"}, "bar": jm{"key": "second"}}
	// A Go map has no order: it encodes with sorted keys, so "bar" is first.
	passes(t, func(r *recTB) { fluent(r, data).First(func(j *JSON) { j.Where("key", "second") }) })
	// Objects keep their document order.
	passes(t, func(r *recTB) {
		AssertJSONFluent(r, []byte(`{"z":{"key":"first"},"a":{"key":"second"}}`), func(j *JSON) {
			j.First(func(f *JSON) { f.Where("key", "first") }).Etc()
		})
	})
	fails(t, "Cannot scope directly onto the first element of the root level because it is empty.", func(r *recTB) {
		fluent(r, []any{}).First(func(*JSON) {})
	})
	fails(t, "Cannot scope directly onto the first element of property [foo] because it is empty.", func(r *recTB) {
		fluent(r, jm{"foo": []any{}}).Has("foo", func(j *JSON) { j.First(func(*JSON) {}) })
	})
	fails(t, "Property [foo] is not scopeable.", func(r *recTB) { fluent(r, jm{"foo": "bar"}).First(func(*JSON) {}) })

	seen := 0
	passes(t, func(r *recTB) {
		fluent(r, jm{"foo": jm{"key": "first"}, "bar": jm{"key": "second"}}).Each(func(j *JSON) {
			j.WhereType("key", "string")
			seen++
		})
	})
	if seen != 2 {
		t.Fatalf("Each visited %d elements, want 2", seen)
	}
	fails(t, "Cannot scope directly onto each element of the root level because it is empty.", func(r *recTB) {
		fluent(r, []any{}).Each(func(*JSON) {})
	})
	fails(t, "Cannot scope directly onto each element of property [foo] because it is empty.", func(r *recTB) {
		fluent(r, jm{"foo": []any{}}).Has("foo", func(j *JSON) { j.Each(func(*JSON) {}) })
	})
	fails(t, "Property [foo] is not scopeable.", func(r *recTB) { fluent(r, jm{"foo": "bar"}).Each(func(*JSON) {}) })
}

// Source: AssertTest::testFailsWhenNotInteractingWithAllPropsInScope, testDisableInteractionCheckForCurrentScope,
// testCannotDisableInteractionCheckForDifferentScopes, testTopLevelPropInteractionDisabledByDefault,
// testTopLevelInteractionEnabledWhenInteractedFlagSet
func TestFluentInteraction(t *stdtesting.T) {
	data := jm{"bar": jm{"baz": "example", "prop": "value"}}
	fails(t, "Unexpected properties were found in scope [bar].", func(r *recTB) {
		fluent(r, data).Has("bar", func(j *JSON) { j.Where("baz", "example") })
	})
	passes(t, func(r *recTB) { fluent(r, data).Has("bar", func(j *JSON) { j.Etc() }) })
	fails(t, "Unexpected properties were found in scope [bar.baz].", func(r *recTB) {
		fluent(r, jm{"bar": jm{"baz": jm{"foo": "bar", "example": "value"}, "prop": "value"}}).Has("bar", func(j *JSON) {
			j.Etc().Has("baz", func(*JSON) {})
		})
	})
	passes(t, func(r *recTB) { fluent(r, jm{"foo": "bar", "bar": "baz"}).Has("foo") })
	fails(t, "Unexpected properties were found on the root level.", func(r *recTB) {
		fluent(r, jm{"foo": "bar", "bar": "baz"}).Has("foo").Interacted()
	})
}

// Source: AssertTest::testAssertWhereAllMatchesValues, testAssertWhereAllFailsWhenAtLeastOnePropDoesNotMatchValue
func TestFluentWhereAll(t *stdtesting.T) {
	data := jm{"foo": jm{"bar": "value", "example": jm{"hello": "world"}}, "baz": "another"}
	passes(t, func(r *recTB) {
		fluent(r, data).WhereAll(jm{"foo.bar": "value", "foo.example": jm{"hello": "world"}, "baz": "another"})
	})
	fails(t, "Property [baz] does not match the expected value.", func(r *recTB) {
		fluent(r, jm{"foo": "bar", "baz": "example"}).WhereAll(jm{"foo": "bar", "baz": "invalid"})
	})
}

// Source: AssertTest::testAssertWhereType* and testAssertWhereAllType
func TestFluentWhereType(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		fluent(r, jm{"foo": "bar"}).WhereType("foo", "string")
		fluent(r, jm{"foo": 123}).WhereType("foo", "integer")
		fluent(r, jm{"foo": true}).WhereType("foo", "boolean")
		fluent(r, jm{"foo": 12.3}).WhereType("foo", "double")
		fluent(r, jm{"foo": []any{"bar", "baz"}, "bar": jm{"foo": "baz"}}).WhereType("foo", "array").WhereType("bar", "array")
		fluent(r, jm{"foo": nil}).WhereType("foo", "null")
		fluent(r, jm{"one": "foo", "two": 123}).WhereAllType(map[string]string{"one": "string", "two": "integer"})
		fluent(r, jm{"foo": "bar"}).WhereType("foo", "string", "null")
		fluent(r, jm{"foo": 123}).WhereType("foo", "string", "integer")
		fluent(r, jm{"foo": "bar"}).WhereType("foo", "string|null")
	})
	fails(t, "Property [foo] is not of expected type [integer].", func(r *recTB) { fluent(r, jm{"foo": "bar"}).WhereType("foo", "integer") })
	fails(t, "Property [foo] is not of expected type [string|null].", func(r *recTB) {
		fluent(r, jm{"foo": 123}).WhereType("foo", "string", "null")
	})
	fails(t, "Property [foo] is not of expected type [integer|null].", func(r *recTB) {
		fluent(r, jm{"foo": "bar"}).WhereType("foo", "integer|null")
	})
	fails(t, "Property [baz] does not exist.", func(r *recTB) { fluent(r, jm{"foo": "bar"}).WhereType("baz", "string") })
}

// Source: AssertTest::testAssertHasAll, testAssertHasAllFailsWhenAtLeastOnePropMissing,
// testAssertHasAllAcceptsMultipleArgumentsInsteadOfArray, testAssertCountMultipleProps,
// testAssertCountMultiplePropsFailsWhenPropMissing
func TestFluentHasAll(t *stdtesting.T) {
	data := jm{"foo": jm{"bar": "value", "example": jm{"hello": "world"}}, "baz": "another"}
	passes(t, func(r *recTB) { fluent(r, data).HasAll("foo.bar", "foo.example", "baz") })
	fails(t, "Property [foo.baz] does not exist.", func(r *recTB) { fluent(r, data).HasAll("foo.bar", "foo.baz", "baz") })
	counts := jm{"bar": jm{"key": "value", "prop": "example"}, "baz": jm{"another": "value"}}
	passes(t, func(r *recTB) { fluent(r, counts).HasAllCounts(map[string]int{"bar": 2, "baz": 1}) })
	fails(t, "Property [baz] does not exist.", func(r *recTB) {
		fluent(r, jm{"bar": jm{"key": "value", "prop": "example"}}).HasAllCounts(map[string]int{"bar": 2, "baz": 1})
	})
}

// Source: TestResponseTest::testAssertJsonWithFluent, testAssertJsonWithFluentFailsWhenNotInteractingWithAllProps,
// testAssertJsonWithFluentSkipsInteractionWhenTopLevelKeysNonAssociative, testAssertJsonWithFluentHasAnyThrows,
// testAssertJsonWithFluentHasAnyPasses
func TestAssertJSONFluent(t *stdtesting.T) {
	passes(t, func(r *recTB) {
		AssertJSONFluent(r, []byte(singleJSON), func(j *JSON) {
			j.Where("0.foo", "foo 0")
			j.Where("0.meta", []any{})
		})
	})
	fails(t, "Unexpected properties were found on the root level.", func(r *recTB) {
		AssertJSONFluent(r, []byte(mixedJSON), func(j *JSON) { j.Where("foo", "bar") })
	})
	passes(t, func(r *recTB) {
		AssertJSONFluent(r, []byte(`[{"foo":"bar"},{"foo":"baz"}]`), func(*JSON) {})
	})
	fails(t, "None of properties [data, errors, meta] exist.", func(r *recTB) {
		AssertJSONFluent(r, []byte(`[]`), func(j *JSON) { j.HasAny("data", "errors", "meta") })
	})
	passes(t, func(r *recTB) {
		AssertJSONFluent(r, []byte(`{"data":[]}`), func(j *JSON) { j.HasAny("data", "errors", "meta") })
	})
	fails(t, "is not an object or an array", func(r *recTB) { AssertJSONFluent(r, []byte(`"x"`), func(*JSON) {}) })
}

func TestFluentMisc(t *stdtesting.T) {
	r := &recTB{}
	j := NewJSON(r, []any{"a", jm{"b": 1}})
	if v := j.Value().([]any); len(v) != 2 {
		t.Fatalf("Value = %#v", v)
	}
	if mm := j.ToMap(); mm["0"] != "a" || mm["1"].(map[string]any)["b"] != 1 {
		t.Fatalf("ToMap = %#v", mm)
	}
	if j.Dump() != j || j.Dump("1") != j {
		t.Fatal("Dump should return the receiver")
	}
	fails(t, "must be an object or an array", func(r *recTB) { NewJSON(r, "x") })
	fails(t, "cannot encode the JSON data", func(r *recTB) { NewJSON(r, make(chan int)) })
}
