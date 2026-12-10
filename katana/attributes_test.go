package katana

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// Not applicable from ViewComponentAttributeBagTest (the source's
// InteractsWithData helpers that return PHP-specific types or take
// callbacks; Go code converts values itself):
//   - testWhenEnum, testEnum, testEnums — PHP backed enums
//   - testStr — returns a Stringable; use String
//   - testClamp — use min/max on Integer
//   - testDate, testInterval — Carbon values; parse with time
//   - testUuid, testUlid — use the support/str UUID helpers
//   - testArray, testCollect — Arrayable/Collection; use Get with a type assertion
//   - testWhenFilled, testWhenHas, testWhenMissing — callback forms of Filled/Has/Missing
//
// The strict variants of String, Boolean, Integer and Float (a third
// $strict argument returning null) are not ported: Go code wanting a
// strict conversion uses As.

func bagHTML(a Attributes) string { return string(a.ToHTML()) }

func eq[T comparable](t *testing.T, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestAttributeRetrieval(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testAttributeRetrieval
	bag := AttributesOf("class", "font-bold", "name", "test")
	eq(t, bagHTML(bag.WhereStartsWith("class")), `class="font-bold"`)
	eq(t, bag.WhereStartsWith("class").First(), any("font-bold"))
	eq(t, bagHTML(bag.WhereDoesntStartWith("class")), `name="test"`)
	eq(t, bag.WhereDoesntStartWith("class").First(), any("test"))
	eq(t, bagHTML(bag.ThatStartWith("na")), `name="test"`)
	eq(t, bagHTML(bag.Merge("class", "mt-4")), `class="mt-4 font-bold" name="test"`)
	eq(t, bagHTML(bag.Merge("class", "mt-4", "name", "foo")), `class="mt-4 font-bold" name="test"`)
	eq(t, bagHTML(bag.Merge("class", "mt-4", "id", "bar")), `class="mt-4 font-bold" id="bar" name="test"`)
	eq(t, bagHTML(bag.Only("class").Merge("class", "mt-4")), `class="mt-4 font-bold"`)
	eq(t, bagHTML(bag.Merge("name", "default")), `name="test" class="font-bold"`)
	eq(t, bagHTML(bag.Merge()), `class="font-bold" name="test"`)
	eq(t, bagHTML(bag.Merge("class", "mt-4").Only("class")), `class="mt-4 font-bold"`)
	eq(t, bag.Get("class"), any("font-bold"))
	eq(t, bag.Get("foo", "bar"), any("bar"))
	eq(t, bag.Get("foo"), nil)
	eq(t, bagHTML(bag.Class("mt-4")), `class="mt-4 font-bold" name="test"`)
	eq(t, bagHTML(bag.Class("mt-4", When(true, "ml-2"), When(false, "mr-2"))), `class="mt-4 ml-2 font-bold" name="test"`)

	bag = AttributesOf("class", "font-bold", "name", "test", "style", "margin-top: 10px")
	eq(t, bagHTML(bag.Class("mt-4", When(true, "ml-2"), When(false, "mr-2"))), `class="mt-4 ml-2 font-bold" style="margin-top: 10px;" name="test"`)
	eq(t, bagHTML(bag.Style("margin-top: 4px", "margin-left: 10px;")), `style="margin-top: 4px; margin-left: 10px; margin-top: 10px;" class="font-bold" name="test"`)

	bag = AttributesOf("class", "font-bold", "name", "test", "style", "margin-top: 10px; font-weight: bold")
	eq(t, bagHTML(bag.Class("mt-4", When(true, "ml-2"), When(false, "mr-2"))), `class="mt-4 ml-2 font-bold" style="margin-top: 10px; font-weight: bold;" name="test"`)
	eq(t, bagHTML(bag.Style("margin-top: 4px", "margin-left: 10px;")), `style="margin-top: 4px; margin-left: 10px; margin-top: 10px; font-weight: bold;" class="font-bold" name="test"`)

	eq(t, bagHTML(Attributes{}.Merge("class", "mt-4")), `class="mt-4"`)

	bag = AttributesOf("test-string", "ok", "test-null", nil, "test-false", false, "test-true", true,
		"test-0", 0, "test-0-string", "0", "test-empty-string", "")
	want := `test-string="ok" test-true="test-true" test-0="0" test-0-string="0" test-empty-string=""`
	eq(t, bagHTML(bag), want)
	eq(t, bagHTML(bag.Merge()), want)
	eq(t, bagHTML(Attributes{}.Merge("test-string", "ok", "test-null", nil, "test-false", false, "test-true", true,
		"test-0", 0, "test-0-string", "0", "test-empty-string", "")), want)

	eq(t, bagHTML(Attributes{}.Merge("test-escaped", `<tag attr="attr">`)), `test-escaped="&lt;tag attr=&quot;attr&quot;&gt;"`)

	bag = Attributes{}.Merge("test-extract-1", "extracted-1", "test-extract-2", "extracted-2", "test-discard-1", "discarded-1", "test-discard-2", "discarded-2")
	eq(t, bagHTML(bag.ExceptProps("test-discard-1", "test-discard-2")), `test-extract-1="extracted-1" test-extract-2="extracted-2"`)
	eq(t, bagHTML(bag.OnlyProps("test-extract-1", "test-extract-2")), `test-extract-1="extracted-1" test-extract-2="extracted-2"`)
	// Prop names are matched in kebab-case too.
	camelBag := AttributesOf("user-id", 1, "title", "x")
	eq(t, bagHTML(camelBag.OnlyProps("userId")), `user-id="1"`)
	eq(t, bagHTML(camelBag.ExceptProps("userId")), `title="x"`)
}

func TestAttributesOnly(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testOnly
	bag := AttributesOf("class", "font-bold", "name", "test", "id", "my-id")
	eq(t, bagHTML(bag.Only("class")), `class="font-bold"`)
	eq(t, bagHTML(bag.Only("class", "name")), `class="font-bold" name="test"`)
	eq(t, bagHTML(bag.Only("missing")), ``)
	eq(t, bagHTML(bag.Only("name", "missing")), `name="test"`)
	eq(t, fmt.Sprint(bag.Only("class").Map()), `map[class:font-bold]`)
}

func TestAttributesExcept(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testExcept
	bag := AttributesOf("class", "font-bold", "name", "test", "id", "my-id")
	eq(t, bagHTML(bag.Except("class")), `name="test" id="my-id"`)
	eq(t, bagHTML(bag.Except("class", "name")), `id="my-id"`)
	eq(t, bagHTML(bag.Except("missing")), `class="font-bold" name="test" id="my-id"`)
	eq(t, bagHTML(bag.Except("name", "missing")), `class="font-bold" id="my-id"`)
	eq(t, bagHTML(bag.Without("name")), `class="font-bold" id="my-id"`)
}

func TestAttributesHas(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testHas
	d := AttributesOf("name", "Taylor", "age", "", "city", "   ")
	eq(t, d.Has("name"), true)
	eq(t, d.Has("age"), true)
	eq(t, d.Has("city"), true)
	eq(t, d.Has("foo"), false)
	eq(t, d.Has("name", "email"), false)
	d = AttributesOf("name", "Taylor", "email", "foo")
	eq(t, d.Has("name", "email"), true)
	d = AttributesOf("foo", []any{"bar", "bar"})
	eq(t, d.Has("foo"), true)
}

func TestAttributesHasAny(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testHasAny
	d := AttributesOf("name", "Taylor", "age", "", "city", "   ")
	eq(t, d.HasAny("name"), true)
	eq(t, d.HasAny("age"), true)
	eq(t, d.HasAny("city"), true)
	eq(t, d.HasAny("foo"), false)
	eq(t, d.HasAny("name", "email"), true)
	eq(t, d.HasAny("surname", "password"), false)
}

func TestAttributesMissing(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testMissing
	d := AttributesOf("name", "Taylor", "age", "", "city", "   ")
	eq(t, d.Missing("name"), false)
	eq(t, d.Missing("age"), false)
	eq(t, d.Missing("city"), false)
	eq(t, d.Missing("foo"), true)
	// The source's missing is !hasAny… of every key: missing('name',
	// 'email') is true because has('name', 'email') is false.
	eq(t, !d.Has("name", "email"), true)
	d = AttributesOf("name", "Taylor", "email", "foo")
	eq(t, d.Missing("name", "email"), false)
}

func TestAttributesExists(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testExists
	d := AttributesOf("name", "Taylor", "surname", "Otwell", "age", "")
	eq(t, d.Exists("name"), true)
	eq(t, d.Exists("age"), true)
	eq(t, d.Exists("name", "surname"), true)
	eq(t, d.Exists("votes"), false)
	eq(t, d.Exists("name", "votes"), false)
}

func TestAttributesFilled(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testFilled
	d := AttributesOf("name", "Taylor", "age", "", "city", "   ")
	eq(t, d.Filled("name"), true)
	eq(t, d.Filled("age"), false)
	eq(t, d.Filled("city"), false)
	eq(t, d.Filled("foo"), false)
	eq(t, d.Filled("name", "email"), false)
	d = AttributesOf("name", "Taylor", "email", "foo")
	eq(t, d.Filled("name", "email"), true)
	d = AttributesOf("zero", "0", "false", false, "whitespace", "   ")
	eq(t, d.Filled("zero"), true)
	eq(t, d.Filled("false"), true)
	eq(t, d.Filled("whitespace"), false)
	d = AttributesOf("foo", []any{"bar", "baz"}, "e1", []any{}, "e2", []string{}, "e3", map[string]any{},
		"h", HTML(" "), "s", Slot{}, "l", lener(0), "n", 0)
	eq(t, d.Filled("foo"), true)
	eq(t, d.Filled("n"), true)
	eq(t, d.AnyFilled("e1", "e2", "e3", "h", "s", "l"), false)
}

func TestAttributesIsNotFilled(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testIsNotFilled
	d := AttributesOf("name", "Taylor", "age", "", "city", "0", "whitespace", "   ")
	eq(t, d.IsNotFilled("name"), false)
	eq(t, d.IsNotFilled("age"), true)
	eq(t, d.IsNotFilled("city"), false)
	eq(t, d.IsNotFilled("whitespace"), true)
	eq(t, d.IsNotFilled("foo"), true)
	eq(t, d.IsNotFilled("name", "email"), false)
	eq(t, d.IsNotFilled("foo", "age"), true)
	eq(t, d.IsNotFilled("age", "whitespace"), true)
	eq(t, d.IsNotFilled("age", "city"), false)
}

func TestAttributesAnyFilled(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testAnyFilled
	d := AttributesOf("name", "Taylor", "age", "", "city", "   ")
	eq(t, d.AnyFilled("name"), true)
	eq(t, d.AnyFilled("age"), false)
	eq(t, d.AnyFilled("foo"), false)
	eq(t, d.AnyFilled("age", "name"), true)
	eq(t, d.AnyFilled("foo", "name"), true)
	eq(t, d.AnyFilled("age", "city"), false)
	eq(t, d.AnyFilled("foo", "bar"), false)
}

func TestAttributesString(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testString
	d := AttributesOf("int", 123, "int_str", "456", "float", 123.456, "float_str", "123.456",
		"float_str_zero", "0.000", "str", "abc", "empty_str", "", "html", HTML("<b>"))
	eq(t, d.String("int"), "123")
	eq(t, d.String("int_str"), "456")
	eq(t, d.String("float"), "123.456")
	eq(t, d.String("float_str"), "123.456")
	eq(t, d.String("float_str_zero"), "0.000")
	eq(t, d.String("str"), "abc")
	eq(t, d.String("empty_str"), "")
	eq(t, d.String("unknown_key"), "")
	eq(t, d.String("unknown_key", "default"), "default")
	eq(t, d.String("html"), "<b>")
}

func TestAttributesBoolean(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testBoolean
	d := AttributesOf("with_trashed", "false", "download", true, "checked", 1, "unchecked", "0",
		"with_on", "on", "with_off", "off", "with_yes", "YES", "with_no", "no", "with_true", "true", "html", HTML("1"))
	eq(t, d.Boolean("checked"), true)
	eq(t, d.Boolean("download"), true)
	eq(t, d.Boolean("unchecked"), false)
	eq(t, d.Boolean("with_trashed"), false)
	eq(t, d.Boolean("with_on"), true)
	eq(t, d.Boolean("with_off"), false)
	eq(t, d.Boolean("with_yes"), true)
	eq(t, d.Boolean("with_no"), false)
	eq(t, d.Boolean("with_true"), true)
	eq(t, d.Boolean("html"), true)
	eq(t, d.Boolean("some_undefined_key"), false)
	eq(t, d.Boolean("some_undefined_key", true), true)
}

func TestAttributesInteger(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testInteger
	d := AttributesOf("int", "123", "raw_int", 456, "float", "123.45", "zero_padded", "078",
		"space_padded", " 901", "nan", "nan", "mixed", "1ab", "underscore_notation", "2_000",
		"raw_float", 7.9, "neg", "-12x", "t", true, "f", false)
	eq(t, d.Integer("int"), 123)
	eq(t, d.Integer("raw_int"), 456)
	eq(t, d.Integer("float"), 123)
	eq(t, d.Integer("zero_padded"), 78)
	eq(t, d.Integer("space_padded"), 901)
	eq(t, d.Integer("nan"), 0)
	eq(t, d.Integer("mixed"), 1)
	eq(t, d.Integer("underscore_notation"), 2)
	eq(t, d.Integer("raw_float"), 7)
	eq(t, d.Integer("neg"), -12)
	eq(t, d.Integer("t"), 1)
	eq(t, d.Integer("f"), 0)
	eq(t, d.Integer("unknown_key"), 0)
	eq(t, d.Integer("unknown_key", 123456), 123456)
}

func TestAttributesFloat(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testFloat
	d := AttributesOf("float", "1.23", "raw_float", 45.6, "int", "123", "decimal_only", ".6",
		"zero_padded", "0.78", "space_padded", " 90.1", "nan", "nan", "mixed", "1.ab",
		"scientific_notation", "1e3", "bad_exp", "2e", "dot", ".", "t", true, "f", false)
	eq(t, d.Float("float"), 1.23)
	eq(t, d.Float("raw_float"), 45.6)
	eq(t, d.Float("int"), 123.0)
	eq(t, d.Float("decimal_only"), .6)
	eq(t, d.Float("zero_padded"), 0.78)
	eq(t, d.Float("space_padded"), 90.1)
	eq(t, d.Float("nan"), 0.0)
	eq(t, d.Float("mixed"), 1.0)
	eq(t, d.Float("scientific_notation"), 1e3)
	eq(t, d.Float("bad_exp"), 2.0)
	eq(t, d.Float("dot"), 0.0)
	eq(t, d.Float("t"), 1.0)
	eq(t, d.Float("f"), 0.0)
	eq(t, d.Float("unknown_key"), 0.0)
	eq(t, d.Float("unknown_key", 123.456), 123.456)
}

func TestAttributesNullValues(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testNullValues
	d := AttributesOf("name", "Taylor", "city", nil)
	eq(t, d.Exists("city"), true)
	eq(t, d.Has("city"), true)
	eq(t, d.Has("name", "city"), true)
	eq(t, d.HasAny("city"), true)
	eq(t, d.Missing("city"), false)
	eq(t, d.Filled("city"), false)
	eq(t, d.IsNotFilled("city"), true)
	eq(t, d.AnyFilled("city"), false)
	eq(t, d.AnyFilled("city", "name"), true)
	eq(t, d.String("city"), "")
	eq(t, d.Boolean("city"), false)
	eq(t, d.Integer("city"), 0)
	eq(t, d.Float("city"), 0.0)

	d = AttributesOf("city", nil)
	eq(t, d.String("city", "default"), "default")
	eq(t, d.Boolean("city", true), true)
	eq(t, d.Integer("city", 42), 42)
	eq(t, d.Float("city", 4.2), 4.2)
}

func TestMergeTerminatesDefaultStyleWithSemicolon(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testMergeTerminatesDefaultStyleWithSemicolon
	bag := AttributesOf("style", "color: blue")
	eq(t, bagHTML(bag.Merge("style", "font-weight: bold")), `style="font-weight: bold; color: blue;"`)
	eq(t, bagHTML(bag.Merge("style", "font-weight: bold;")), `style="font-weight: bold; color: blue;"`)
	eq(t, bagHTML(bag.Merge()), `style="color: blue;"`)
}

func TestAttributeRetrievalUsingDotNotation(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testAttributeRetrievalUsingDotNotation
	bag := AttributesOf("data.config", "value1", "x-on:click.prevent", "handler", "wire:model.lazy", "username",
		"@submit.prevent", "submitForm", "wire:model.debounce.500ms", "search")
	eq(t, bag.Has("data"), false)
	eq(t, bag.Has("wire:model.debounce"), false)
	for _, k := range []string{"data.config", "x-on:click.prevent", "wire:model.lazy", "@submit.prevent", "wire:model.debounce.500ms"} {
		eq(t, bag.Has(k), true)
	}
	eq(t, bag.Get("data.config"), any("value1"))
	eq(t, bag.Get("@submit.prevent"), any("submitForm"))
	eq(t, bag.Get("wire:model.debounce.500ms"), any("search"))
}

func TestItMakesAnExceptionForAlpineXdata(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testItMakesAnExceptionForAlpineXdata
	eq(t, bagHTML(AttributesOf("required", true, "x-data", true)), `required="required" x-data=""`)
}

func TestItMakesAnExceptionForLivewireWireAttributes(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testItMakesAnExceptionForLivewireWireAttributes
	eq(t, bagHTML(AttributesOf("wire:loading", true, "wire:loading.remove", true, "wire:poll", true)),
		`wire:loading="" wire:loading.remove="" wire:poll=""`)
}

func TestAttributeIsEmpty(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testAttributeIsEmpty
	eq(t, Attributes{}.IsEmpty(), true)
	eq(t, AttributesOf("hidden", false).IsEmpty(), true)
}

func TestAttributeIsNotEmpty(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testAttributeIsNotEmpty
	eq(t, AttributesOf("name", "test").IsNotEmpty(), true)
	eq(t, Attributes{}.IsNotEmpty(), false)
}

func TestAttributeIsArray(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testAttributeIsArray
	bag := AttributesOf("name", "test", "class", "font-bold")
	m := bag.Map()
	eq(t, len(m), 2)
	eq(t, m["name"], any("test"))
	eq(t, m["class"], any("font-bold"))
	eq(t, strings.Join(bag.Keys(), ","), "name,class")
	eq(t, bag.Len(), 2)
	eq(t, len(bag.All()), 2)
}

type strValue string

func (s strValue) String() string { return string(s) }

func TestStringableAttributesAreEscaped(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testStringableAttributesAreEscaped
	const xss = `x" onmouseover=alert(1) data-x="`
	eq(t, bagHTML(Attributes{}.Merge("title", xss)), `title="x&quot; onmouseover=alert(1) data-x=&quot;"`)
	eq(t, bagHTML(Attributes{}.Merge("title", strValue(xss))), `title="x&quot; onmouseover=alert(1) data-x=&quot;"`)
}

func TestHtmlableAttributesAreNotEscaped(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testHtmlableAttributesAreNotEscaped
	eq(t, bagHTML(Attributes{}.Merge("title", HTML("<em>safe</em>"))), `title="<em>safe</em>"`)
	// Deviation: a " in trusted HTML is written as &quot; (the source
	// wrote \", which closes the attribute).
	eq(t, bagHTML(AttributesOf("title", HTML(` say "hi" `))), `title="say &quot;hi&quot;"`)
}

func TestMergePreservesClosureDefaults(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testMergePreservesClosureDefaults
	called := false
	fn := func() { called = true }
	bag := Attributes{}.Merge("callback", fn)
	got, ok := bag.Get("callback").(func())
	if !ok {
		t.Fatal("callback lost")
	}
	got()
	eq(t, called, true)
}

func TestStringableAttributesInPrependsAreEscaped(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testStringableAttributesInPrependsAreEscaped
	const xss = `x" onmouseover=alert(1) data-x="`
	bag := AttributesOf("class", "bar")
	out := bagHTML(bag.Merge("class", bag.Prepends(strValue(xss))))
	if !strings.Contains(out, `x&quot; onmouseover=alert(1) data-x=&quot;`) {
		t.Errorf("not escaped: %s", out)
	}
}

func TestPrependsAreEscapedWhenAttributeIsNotPresent(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testPrependsAreEscapedWhenAttributeIsNotPresent
	const xss = `x" onmouseover=alert(1) data-x="`
	bag := Attributes{}
	eq(t, bagHTML(bag.Merge("class", bag.Prepends(xss))), `class="x&quot; onmouseover=alert(1) data-x=&quot;"`)
	eq(t, bagHTML(bag.Merge("data-foo", bag.Prepends(xss))), `data-foo="x&quot; onmouseover=alert(1) data-x=&quot;"`)
	eq(t, bagHTML(bag.Merge("data-foo", bag.Prepends(strValue(xss)))), `data-foo="x&quot; onmouseover=alert(1) data-x=&quot;"`)
	eq(t, bagHTML(bag.Merge("data-foo", bag.Prepends(HTML("<em>safe</em>")))), `data-foo="<em>safe</em>"`)
}

func TestHtmlableAttributesInPrependsAreNotEscaped(t *testing.T) {
	// Source: ViewComponentAttributeBagTest::testHtmlableAttributesInPrependsAreNotEscaped
	bag := AttributesOf("class", "bar")
	eq(t, bagHTML(bag.Merge("class", bag.Prepends(HTML("<em>safe</em>")))), `class="<em>safe</em> bar"`)
	// Appendable defaults join with the bag's value for any key.
	bag = AttributesOf("data-action", "click")
	eq(t, bagHTML(bag.Merge("data-action", Prepends("toggle"))), `data-action="toggle click"`)
	eq(t, bagHTML(bag.Merge("data-action", Prepends("click"))), `data-action="click"`)
	eq(t, bagHTML(AttributesOf("class", "").Merge("class", "a")), `class="a"`)
	eq(t, bagHTML(AttributesOf("class", false).Merge("class", "a")), `class="a"`)
}

func TestNewAttributesAndAttributesOf(t *testing.T) {
	bag := NewAttributes(Attr{Key: "a", Value: 1}, Attr{Key: "b", Value: 2}, Attr{Key: "a", Value: 3})
	eq(t, bagHTML(bag), `a="3" b="2"`)
	bag = AttributesOf(Attr{Key: "x", Value: "1"}, AttributesOf("y", "2", "z", "3"), 7, "seven", "lonely")
	eq(t, strings.Join(bag.Keys(), ","), "x,y,z,7,lonely")
	eq(t, bag.Get("lonely"), nil)
	eq(t, bag.Get("7"), any("seven"))
	eq(t, bag.First(), any("1"))
	eq(t, Attributes{}.First("d"), any("d"))
	eq(t, Attributes{}.First(), nil)
	v, ok := bag.Lookup("z")
	eq(t, ok, true)
	eq(t, v, any("3"))
}

func TestAttributesWith(t *testing.T) {
	bag := AttributesOf("a", "1", "b", "2")
	eq(t, bagHTML(bag.With("a", "x")), `a="x" b="2"`)
	eq(t, bagHTML(bag.With("c", "3")), `a="1" b="2" c="3"`)
	eq(t, bagHTML(bag), `a="1" b="2"`) // unchanged
	eq(t, bagHTML(bag.Filter(func(k string, v any) bool { return v == "2" })), `b="2"`)
}

type rendValue struct{ err error }

func (r rendValue) RenderKatana(w *Writer) error {
	w.Raw(` <i>"r"</i> `)
	return r.err
}

type htmlValue struct{}

func (htmlValue) ToHTML() HTML { return "<u>h</u>" }

func TestAttributesRendering(t *testing.T) {
	bag := AttributesOf("s", "  padded  ", "n", 3.5, "h", htmlValue{}, "r", rendValue{}, "slot", NewSlot(" <b>s</b> ", Attributes{}),
		"err", errors.New("<e>"), "nested", AttributesOf("x", "1"))
	eq(t, bagHTML(bag), `s="padded" n="3.5" h="<u>h</u>" r="<i>&quot;r&quot;</i>" slot="<b>s</b>" err="&lt;e&gt;" nested="x=&quot;1&quot;"`)
	eq(t, string(bag.Only("s").AppendTo([]byte("x "))), `x s="padded"`)
}

func TestAttributesMarshalJSON(t *testing.T) {
	bag := AttributesOf("z", 1, "a", "two", "h", HTML("<b>"))
	b, err := json.Marshal(bag)
	if err != nil {
		t.Fatal(err)
	}
	eq(t, string(b), `{"z":1,"a":"two","h":"`+"\\u003cb\\u003e"+`"}`)
	b, err = json.Marshal(Attributes{})
	eq(t, err, nil)
	eq(t, string(b), `{}`)
	_, err = json.Marshal(AttributesOf("bad", func() {}))
	if err == nil {
		t.Error("want an error for a func value")
	}
}

func TestClassesAndStyles(t *testing.T) {
	eq(t, Classes("p-4", When(true, "font-bold"), When(false, "hidden"), "", HTML("x"), 3, "  "), "p-4 font-bold x 3")
	eq(t, Styles("color: red", When(true, "margin: 0;"), When(false, "top: 0")), "color: red; margin: 0;")
	eq(t, Classes(), "")
}

func TestAttributesNumbers(t *testing.T) {
	d := AttributesOf("i", int(1), "i8", int8(2), "i16", int16(3), "i32", int32(4), "i64", int64(5),
		"u", uint(6), "u8", uint8(7), "u16", uint16(8), "u32", uint32(9), "u64", uint64(10), "f32", float32(1.5),
		"exp", "1e+3x", "plus", "+5", "minus", "-.5")
	sum := 0.0
	for _, k := range []string{"i", "i8", "i16", "i32", "i64", "u", "u8", "u16", "u32", "u64", "f32"} {
		sum += d.Float(k)
	}
	eq(t, sum, 56.5)
	eq(t, d.Float("exp"), 1000.0)
	eq(t, d.Integer("plus"), 5)
	eq(t, d.Float("minus"), -0.5)
}

func TestMergeJoinsValues(t *testing.T) {
	// Joined values take trusted markup as it is and escape the rest.
	bag := AttributesOf("class", NewSlot("<s>", Attributes{}))
	eq(t, bagHTML(bag.Merge("class", htmlValue{})), `class="<u>h</u> <s>"`)
	eq(t, bagHTML(AttributesOf("class", nil).Merge("class", false)), `class=""`)
	eq(t, bagHTML(AttributesOf("class", true).Merge("class", 2)), `class="2 true"`)
}

func TestCase(t *testing.T) {
	eq(t, kebab("userId"), "user-id")
	eq(t, kebab("UserID"), "user-i-d")
	eq(t, kebab("user-id"), "user-id")
	eq(t, camel("user-id"), "userId")
	eq(t, camel("user_name here"), "userNameHere")
	eq(t, camel("Title"), "title")
	eq(t, camel("title"), "title")
	eq(t, camel("test-extract-1"), "testExtract1")
}

func BenchmarkAttributesMerge(b *testing.B) {
	bag := AttributesOf("class", HTML("font-bold"), "id", "x", "disabled", true)
	b.ReportAllocs()
	for b.Loop() {
		_ = bag.Merge("class", "btn btn-primary", "type", "button")
	}
}

func BenchmarkEscapeAttributes(b *testing.B) {
	bag := AttributesOf("class", HTML("btn font-bold"), "id", "submit", "type", "button")
	w := NewWriter(context.Background())
	b.ReportAllocs()
	for b.Loop() {
		w.Reset(context.Background())
		Escape(w, bag)
	}
}
