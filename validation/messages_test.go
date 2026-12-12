package validation

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/translation"
)

func init() {
	registerRule(ruleDef{Name: "t_msg_fail", MaxArgs: -1, Fn: func(*Value, *Params) bool { return false }})
}

func firstMsg(t *testing.T, rules Rules, data map[string]any, attr string, opts ...Option) string {
	t.Helper()
	r := validate(t, rules, data, opts...)
	return r.Errors().First(attr)
}

func wantMsg(t *testing.T, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}

func testTranslator(t *testing.T, lines map[string]string) *translation.Translator {
	t.Helper()
	tr := translation.MustNew(translation.NewFileLoader(translation.DefaultLang), "en")
	if lines != nil {
		// Load the default group first, so the added lines extend it.
		if err := tr.Load("*", "validation", "en"); err != nil {
			t.Fatal(err)
		}
		tr.AddLines(lines, "en")
	}
	return tr
}

func TestDefaultMessages(t *testing.T) {
	// Source: ValidationValidatorTest message tests, against the default lines.
	cases := []struct {
		rules Rules
		data  map[string]any
		attr  string
		want  string
	}{
		{Rules{"name": "required"}, map[string]any{}, "name", "The name field is required."},
		{Rules{"first_name": "required"}, map[string]any{}, "first_name", "The first name field is required."},
		{Rules{"firstName": "required"}, map[string]any{}, "firstName", "The first name field is required."},
		{Rules{"name": "max:3"}, map[string]any{"name": "abcd"}, "name", "The name field must not be greater than 3 characters."},
		{Rules{"age": "numeric|max:3"}, map[string]any{"age": 4}, "age", "The age field must not be greater than 3."},
		{Rules{"tags": "array|max:1"}, map[string]any{"tags": []any{"a", "b"}}, "tags", "The tags field must not have more than 1 items."},
		{Rules{"n": "between:1,2"}, map[string]any{"n": "abc"}, "n", "The n field must be between 1 and 2 characters."},
		{Rules{"type": "in:a,b"}, map[string]any{"type": "c"}, "type", "The selected type is invalid."},
		{Rules{"a": "same:b"}, map[string]any{"a": "x", "b": "y"}, "a", "The a field must match b."},
		{Rules{"x": "required_if:kind,pro"}, map[string]any{"kind": "pro"}, "x", "The x field is required when kind is pro."},
		{Rules{"x": "required_with:foo_bar,baz"}, map[string]any{"foo_bar": "1"}, "x", "The x field is required when foo bar / baz is present."},
		{Rules{"x": "required_unless:kind,a,b"}, map[string]any{"kind": "c"}, "x", "The x field is required unless kind is in a, b."},
		{Rules{"x": "numeric|gt:y"}, map[string]any{"x": 1, "y": 5}, "x", "The x field must be greater than 5."},
		{Rules{"x": "gt:y"}, map[string]any{"x": "a", "y": "abcd"}, "x", "The x field must be greater than 4 characters."},
		{Rules{"x": "numeric|gt:y"}, map[string]any{"x": 1}, "x", "The x field must be greater than y."},
		{Rules{"d": "date|before:2020-01-01"}, map[string]any{"d": "2021-01-01"}, "d", "The d field must be a date before 2020-01-01."},
		{Rules{"d": "date|before:start"}, map[string]any{"d": "2021-01-01", "start": "2020-01-01"}, "d", "The d field must be a date before start."},
		{Rules{"d": "digits_between:1,3"}, map[string]any{"d": "12345"}, "d", "The d field must be between 1 and 3 digits."},
		{Rules{"d": "decimal:1,2"}, map[string]any{"d": "1.234"}, "d", "The d field must have 1-2 decimal places."},
		{Rules{"x": "prohibits:a_b,c"}, map[string]any{"x": "1", "a_b": "1"}, "x", "The x field prohibits a b / c from being present."},
		{Rules{"x": "ends_with:a,b"}, map[string]any{"x": "c"}, "x", "The x field must end with one of the following: a, b."},
		{Rules{"x": "multiple_of:3"}, map[string]any{"x": 4}, "x", "The x field must be a multiple of 3."},
		{Rules{"x": "accepted_if:t,true"}, map[string]any{"t": true}, "x", "The x field must be accepted when t is true."},
		{Rules{"x": "missing_unless:t,a"}, map[string]any{"x": 1, "t": "b"}, "x", "The x field must be missing unless t is a."},
		{Rules{"items.*.name": "required"}, map[string]any{"items": []any{map[string]any{}}}, "items.0.name", "The items.0.name field is required."},
	}
	for _, c := range cases {
		wantMsg(t, firstMsg(t, c.rules, c.data, c.attr), c.want)
	}
}

func TestInlineMessages(t *testing.T) {
	// Source: testInlineValidationMessagesAreRespected,
	// testInlineValidationMessagesAreRespectedWithAsterisks,
	// testInlineValidationMessagesForRuleObjectsAreRespected
	data := map[string]any{"name": ""}
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, data, "name",
		WithMessages(map[string]string{"required": "require it please!"})), "require it please!")
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, data, "name",
		WithMessages(map[string]string{"name.required": "require name!", "required": "x"})), "require name!")
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, data, "name",
		WithMessages(map[string]string{"name": "about name"})), "about name")
	wantMsg(t, firstMsg(t, Rules{"name": "max:1"}, map[string]any{"name": "ab"}, "name",
		WithMessages(map[string]string{"max.string": ":attribute max :max string", "max": "plain"})), "name max 1 string")
	items := map[string]any{"items": []any{map[string]any{"name": ""}, map[string]any{"name": ""}}}
	r := validate(t, Rules{"items.*.name": "required"}, items,
		WithMessages(map[string]string{"items.*.name.required": "Item :position (:index) needs a name"}))
	if got := r.Errors().Get("items.1.name"); !slices.Equal(got, []string{"Item 2 (1) needs a name"}) {
		t.Errorf("wildcard inline = %q", got)
	}
	// A wildcard covers one segment only.
	r = validate(t, Rules{"a.b.c": "required"}, map[string]any{},
		WithMessages(map[string]string{"a.*.required": "nope", "*.b.*.required": "yes"}))
	wantMsg(t, r.Errors().First("a.b.c"), "yes")
	// Custom rule messages may be overridden inline too.
	rr, err := Rules{"x": []any{RuleFn(func(*Value) error { return errors.New("bad :attribute") })}}.Compile()
	if err != nil {
		t.Fatal(err)
	}
	res := rr.Validate(context.Background(), map[string]any{"x": 1})
	wantMsg(t, res.Errors().First("x"), "bad x")
	res = rr.Validate(context.Background(), map[string]any{"x": 1}, WithMessages(map[string]string{"x.closure": "inline :Attribute"}))
	wantMsg(t, res.Errors().First("x"), "inline X")
}

func TestAttributeNames(t *testing.T) {
	// Source: testAttributeNamesAreReplaced, testAttributeNamesAreReplacedInArrays,
	// testDisplayableAttributesAreReplacedInCustomReplacers
	data := map[string]any{}
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, data, "name",
		WithAttributes(map[string]string{"name": "Name"})), "The Name field is required.")
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, data, "name",
		WithMessages(map[string]string{"required": ":ATTRIBUTE / :Attribute"}),
		WithAttributes(map[string]string{"name": "full name"})), "FULL NAME / Full name")
	items := map[string]any{"users": []any{map[string]any{}}}
	wantMsg(t, firstMsg(t, Rules{"users.*.email": "required"}, items, "users.0.email",
		WithAttributes(map[string]string{"users.*.email": "email #:position"})), "The email #1 field is required.")
	wantMsg(t, firstMsg(t, Rules{"x": "required_with:a"}, map[string]any{"a": 1}, "x",
		WithAttributes(map[string]string{"a": "Alpha"})), "The x field is required when Alpha is present.")
	tr := testTranslator(t, map[string]string{
		"validation.attributes.name":       "translated name",
		"validation.attributes.users.*.id": "user id",
	})
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, data, "name", WithTranslator(tr)), "The translated name field is required.")
	wantMsg(t, firstMsg(t, Rules{"users.*.id": "required"}, items, "users.0.id", WithTranslator(tr)), "The user id field is required.")
}

func TestCustomTranslationLines(t *testing.T) {
	// Source: testCustomValidationLinesAreRespected,
	// testCustomValidationLinesAreRespectedWithAsterisks, testSizeCustomMessages
	tr := testTranslator(t, map[string]string{
		"validation.custom.name.required":       "really required!",
		"validation.custom.items.*.qty.integer": "qty must be whole",
		"validation.custom.name.max.string":     "name too long (:max)",
		"validation.required":                   "base required",
		"validation.values.kind.pro":            "Professional",
	})
	wantMsg(t, firstMsg(t, Rules{"name": "required"}, map[string]any{}, "name", WithTranslator(tr)), "really required!")
	wantMsg(t, firstMsg(t, Rules{"other": "required"}, map[string]any{}, "other", WithTranslator(tr)), "base required")
	wantMsg(t, firstMsg(t, Rules{"name": "max:2"}, map[string]any{"name": "abc"}, "name", WithTranslator(tr)), "name too long (2)")
	wantMsg(t, firstMsg(t, Rules{"items.*.qty": "integer"}, map[string]any{"items": []any{map[string]any{"qty": "x"}}}, "items.0.qty", WithTranslator(tr)), "qty must be whole")
	wantMsg(t, firstMsg(t, Rules{"x": "required_if:kind,pro"}, map[string]any{"kind": "pro"}, "x", WithTranslator(tr)), "The x field is required when kind is Professional.")
	wantMsg(t, firstMsg(t, Rules{"x": "required_if:kind,pro"}, map[string]any{"kind": "pro"}, "x",
		WithTranslator(tr), WithMessages(map[string]string{"required_if": ":other is :value"})), "kind is Professional")
	// The message key itself when there is no line.
	wantMsg(t, firstMsg(t, Rules{"x": "t_msg_fail"}, map[string]any{"x": 1}, "x"), "validation.t_msg_fail")
}

func TestDisplayableValues(t *testing.T) {
	// Source: testDisplayableValuesAreReplaced, testInputIsReplaced,
	// testInputIsReplacedByItsDisplayableValue
	vals := WithValues(map[string]map[string]string{"type": {"1": "Admin", "2": "User"}, "t": {"1": "Yes"}})
	msgs := WithMessages(map[string]string{"in": ":attribute must be :values", "required_if": ":other is :value", "max": ":input is long"})
	wantMsg(t, firstMsg(t, Rules{"type": "in:1,2"}, map[string]any{"type": "3"}, "type", vals, msgs), "type must be Admin, User")
	wantMsg(t, firstMsg(t, Rules{"type": "in:1,2"}, map[string]any{"type": "3"}, "type", vals,
		WithMessages(map[string]string{"in": ":Values / :VALUES"})), "Admin, User / ADMIN, USER")
	wantMsg(t, firstMsg(t, Rules{"x": "required_if:t,1"}, map[string]any{"t": "1"}, "x", vals, msgs), "t is Yes")
	wantMsg(t, firstMsg(t, Rules{"x": "max:1"}, map[string]any{"x": "abc"}, "x", msgs), "abc is long")
	wantMsg(t, firstMsg(t, Rules{"x": "max:1"}, map[string]any{"x": []any{1, 2}}, "x", msgs), ":input is long")
	r := validate(t, Rules{"x": "required"}, map[string]any{})
	for _, c := range []struct {
		v    any
		want string
	}{{true, "true"}, {false, "false"}, {nil, "empty"}, {[]any{1}, "array"}, {1.5, "1.5"}, {"s", "s"}} {
		wantMsg(t, r.DisplayableValue("x", c.v), c.want)
	}
	wantMsg(t, firstMsg(t, Rules{"x": "required"}, map[string]any{"x": nil}, "x",
		WithMessages(map[string]string{"required": "got :input"})), "got empty")
}

func TestIndexAndPositionPlaceholders(t *testing.T) {
	// Source: testIndexValuesAreReplaced, testPositionValuesAreReplaced,
	// testOrdinalPositionValuesAreReplaced
	data := map[string]any{"a": []any{map[string]any{"b": []any{nil, map[string]any{}}}, map[string]any{"b": []any{map[string]any{}}}}}
	r := validate(t, Rules{"a.*.b.*.c": "required"}, data, WithMessages(map[string]string{
		"a.*.b.*.c.required": ":index/:Position/:first-index/:second-position/:third-index/:ordinal-position/:second-ordinal-position",
	}))
	wantMsg(t, r.Errors().First("a.0.b.1.c"), "0/1/0/2/:third-index/1st/2nd")
	wantMsg(t, r.Errors().First("a.1.b.0.c"), "1/2/1/1/:third-index/2nd/1st")
	wantMsg(t, indexWord(11), "other")
	if phpInt("1e2") != 100 || phpInt("2.7") != 2 || phpInt("x") != 0 {
		t.Error("phpInt")
	}
	// An attribute name that contains a placeholder is not replaced again.
	wantMsg(t, firstMsg(t, Rules{"x": "required"}, map[string]any{}, "x",
		WithAttributes(map[string]string{"x": ":index field"}), WithMessages(map[string]string{"required": ":attribute"})), ":index field")
}

func TestRuleReplacers(t *testing.T) {
	m := func(msg string) Option { return WithMessages(map[string]string{"x": msg}) }
	cases := []struct {
		rule string
		data map[string]any
		msg  string
		want string
	}{
		{"dimensions:min_width=10,max_height=20", map[string]any{"x": "s"}, ":min_width-:max_height", "10-20"},
		{"array_keys:a,b", map[string]any{"x": map[string]any{"a": 1, "c": 2, "d": 3}}, ":values | :Unexpected", "a, b | C, d"},
		{"mimes:jpg,png", map[string]any{"x": "s"}, ":values", "jpg, png"},
		{"digits:3", map[string]any{"x": "1"}, ":digits", "3"},
		{"size:3", map[string]any{"x": "1"}, ":size", "3"},
		{"date_format:Y-m-d", map[string]any{"x": "s"}, ":format", "Y-m-d"},
		{"decimal:2", map[string]any{"x": "1.234"}, ":decimal", "2"},
		{"different:y", map[string]any{"x": "1", "y": "1"}, ":OTHER", "Y"},
		{"required_unless:kind,a", map[string]any{"kind": "b"}, ":Other in :Values", "Kind in A"},
		{"gt:y", map[string]any{"x": []any{1}, "y": []any{1, 2}}, ":value", "2"},
		{"lte:y", map[string]any{"x": 2.5, "y": 1.25}, ":value", "1.25"},
	}
	for _, c := range cases {
		r := validate(t, Rules{"x": c.rule}, c.data, m(c.msg))
		if r.Passes() {
			t.Errorf("%s passed", c.rule)
			continue
		}
		wantMsg(t, r.Errors().First("x"), c.want)
	}
}

func TestRegisterReplacer(t *testing.T) {
	// Source: testCustomReplacersAreCalled
	RegisterReplacer("t_msg_fail", func(msg, attr, rule string, args []string, r *Result) string {
		return strings.ReplaceAll(msg, ":foo", attr+"/"+rule+"/"+strings.Join(args, ","))
	})
	defer RegisterReplacer("t_msg_fail", nil)
	r := validate(t, Rules{"name": "t_msg_fail"}, map[string]any{"name": 1}, WithMessages(map[string]string{"t_msg_fail": ":attribute :foo"}))
	wantMsg(t, r.Errors().First("name"), "name name/t_msg_fail/")
	if _, ok := replacerFor("t_msg_fail"); !ok {
		t.Error("replacerFor")
	}
}

func TestErrorsCacheAndLaterFailures(t *testing.T) {
	// Source: testAfterCallbacksAreCalled... errors()->add after validation.
	r := validate(t, Rules{"a": "required", "b": "required"}, map[string]any{})
	bag := r.Errors()
	if bag != r.Errors() || bag.Count() != 2 || !slices.Equal(bag.Keys(), []string{"a", "b"}) {
		t.Fatalf("bag = %v", bag)
	}
	r.AddFailure("c", "required")
	r.AddError("d", "custom d")
	wantMsg(t, r.Errors().First("c"), "The c field is required.")
	wantMsg(t, r.Errors().First("d"), "custom d")
	if got := r.Messages(); len(got) != 4 {
		t.Errorf("Messages = %v", got)
	}
}

func TestStrtrAndHelpers(t *testing.T) {
	wantMsg(t, strtr(":ab :a", ":a", "1", ":ab", "2"), "2 1")
	wantMsg(t, strtr("x", ":a", "1"), "x")
	wantMsg(t, strtr("abcdefghij-", "a", "1", "b", "2", "c", "3", "d", "4", "e", "5", "f", "6", "g", "7", "h", "8", "i", "9", "j", "0", "", "z"), "1234567890-")
	wantMsg(t, replaceFold("A :Index :INDEX", ":index", "3"), "A 3 3")
	wantMsg(t, replaceFold("a", "", "3"), "a")
	if arg(nil, 0) != "" || phpString(nil) != "" {
		t.Error("arg")
	}
	wantMsg(t, firstMsg(t, Rules{"tags": "list|max:1"}, map[string]any{"tags": []any{1, 2}}, "tags"), "The tags field must not have more than 1 items.")
	if !matchSegments("a.*", "a.") || matchSegments("a.*", "a.b.c") || matchSegments("a.*.c", "b.x.c") {
		t.Error("matchSegments")
	}
}

func BenchmarkErrorsFormat(b *testing.B) {
	set := Rules{
		"name":         "required|max:3",
		"email":        "required",
		"age":          "numeric|between:18,99",
		"items.*.name": "required",
		"kind":         "in:a,b",
	}.MustCompile()
	data := map[string]any{"name": "abcdef", "age": 5, "kind": "c", "items": []any{map[string]any{}, map[string]any{}}}
	ctx := context.Background()
	b.ReportAllocs()
	for b.Loop() {
		r := set.Validate(ctx, data)
		if r.Errors().Count() != 6 {
			b.Fatal(r.Messages())
		}
	}
}
