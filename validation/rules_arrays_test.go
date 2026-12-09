package validation

import (
	"math"
	"slices"
	"testing"
)

// Cases ported from tests/Validation/ValidationValidatorTest.php; each block
// names the source test.

// validateMap runs rules against data and returns the failing attributes.
func validateMap(t *testing.T, rules Rules, data map[string]any) []string {
	t.Helper()
	set, err := rules.Compile()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range set.Validate(testCtx(), data).Failures() {
		out = append(out, f.Attribute)
	}
	slices.Sort(out)
	return out
}

func TestDistinctRule(t *testing.T) {
	foo := func(v any) map[string]any { return map[string]any{"foo": v} }
	cases := []struct {
		rules Rules
		data  map[string]any
		fails []string
	}{
		// testValidateDistinct
		{Rules{"foo.*": "distinct"}, foo([]any{"foo", "foo"}), []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"à", "À"}), []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"f/oo", "F/OO"}), []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"1", "1"}), []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"1", "11"}), nil},
		{Rules{"foo.*": "distinct"}, foo([]any{"foo", "bar"}), nil},
		{Rules{"foo.*.id": "distinct"}, foo(map[string]any{"bar": map[string]any{"id": 1.0}, "baz": map[string]any{"id": 1.0}}), []string{"foo.bar.id", "foo.baz.id"}},
		{Rules{"foo.*.id": "distinct"}, foo(map[string]any{"bar": map[string]any{"id": "qux"}, "baz": map[string]any{"id": "QUX"}}), nil},
		{Rules{"foo.*.id": "distinct:ignore_case"}, foo(map[string]any{"bar": map[string]any{"id": "qux"}, "baz": map[string]any{"id": "QUX"}}), []string{"foo.bar.id", "foo.baz.id"}},
		{Rules{"foo.*.id": "distinct"}, foo(map[string]any{"bar": map[string]any{"id": 1.0}, "baz": map[string]any{"id": 2.0}}), nil},
		{Rules{"foo.*.id": "distinct:ignore_case"}, foo(map[string]any{"bar": map[string]any{"id": 2.0}, "baz": map[string]any{"id": 425.0}}), nil},
		{Rules{"foo.*.id": "distinct"}, foo([]any{map[string]any{"id": 1.0, "nested": map[string]any{"id": 1.0}}}), nil},
		{Rules{"foo.*.id": "distinct"}, foo([]any{map[string]any{"id": 1.0}, map[string]any{"id": 1.0}}), []string{"foo.0.id", "foo.1.id"}},
		{Rules{"foo.*.id": "distinct"}, foo([]any{map[string]any{"id": 1.0}, map[string]any{"id": 2.0}}), nil},
		{Rules{"cat.*.prod.*.id": "distinct"}, map[string]any{"cat": []any{
			map[string]any{"prod": []any{map[string]any{"id": 1.0}}},
			map[string]any{"prod": []any{map[string]any{"id": 1.0}}},
		}}, []string{"cat.0.prod.0.id", "cat.1.prod.0.id"}},
		{Rules{"cat.sub.*.prod.*.id": "distinct"}, map[string]any{"cat": map[string]any{"sub": []any{
			map[string]any{"prod": []any{map[string]any{"id": 1.0}}},
			map[string]any{"prod": []any{map[string]any{"id": 2.0}}},
		}}}, nil},
		{Rules{"foo.*": "distinct", "bar.*": "distinct"}, map[string]any{"foo": []any{"foo", "foo"}, "bar": []any{"bar", "baz"}}, []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct"}, foo([]any{"0100", "100"}), []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct:strict"}, foo([]any{"0100", "100"}), nil},
		{Rules{"foo.*": "distinct"}, foo([]any{"bar", 1.0, "1.0"}), []string{"foo.1", "foo.2"}},
		{Rules{"foo.*": "distinct"}, foo([]any{"bar", "baz", true}), []string{"foo.0", "foo.1", "foo.2"}},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"bar", "K", "k"}), []string{"foo.1", "foo.2"}},
		{Rules{"users.*.name": "distinct:ignore_case"}, map[string]any{"users": []any{
			map[string]any{"name": []any{"John"}}, map[string]any{"name": []any{"john"}},
		}}, nil},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"caf\xE9", "bar"}), nil},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"caf\xE9", "caf\xE9"}), []string{"foo.0", "foo.1"}},
		{Rules{"foo.*": "distinct:ignore_case"}, foo([]any{"\xFF", "bar", "BAR"}), []string{"foo.1", "foo.2"}},
		{Rules{"foo.*.bar.*": "distinct"}, foo(map[string]any{"": map[string]any{"bar": map[string]any{"a": "baz", "b": "baz"}}}), []string{"foo..bar.a", "foo..bar.b"}},
		{Rules{"foo.*": "distinct"}, foo([]any{"99999999999999999999", "099999999999999999999", "1e400", "2e400"}), nil},
		{Rules{"foo.*": "distinct"}, foo([]any{"99999999999999999999", 1e20, "1e400", math.Inf(1)}), []string{"foo.0", "foo.1", "foo.2", "foo.3"}},
		{Rules{"foo": "distinct"}, foo("a"), nil},
	}
	for i, c := range cases {
		if got := validateMap(t, c.rules, c.data); !slices.Equal(got, c.fails) {
			t.Errorf("#%d %v: failures %v, want %v", i, c.rules, got, c.fails)
		}
	}
}

func TestArrayRules(t *testing.T) {
	user := func(m map[string]any) map[string]any { return X(m) }
	runCases(t, []ruleCase{
		// testValidateArray
		{"array", X([]any{"a"}), true},
		{"array", X(map[string]any{"a": 1}), true},
		{"array", X([]string{"a"}), true},
		{"array", X("aslsdlks"), false},
		// testValidateArrayKeys
		{"array:name,username", user(map[string]any{"name": "Duilio", "username": "duilio"}), true},
		{"array:name,username", user(map[string]any{"name": "Duilio"}), true},
		{"array:name,username", user(map[string]any{"name": "Duilio", "username": "duilio", "is_admin": true}), false},
		{"array:0,1", X([]any{"a", "b"}), true},
		{"array:0", X([]any{"a", "b"}), false},
		{"array_keys:name", user(map[string]any{"name": "a"}), true},
		{"array_keys:name", user(map[string]any{"other": "a"}), false},
		// testValidateList
		{"list", X([]any{1.0, 2.0, 3.0}), true},
		{"list", X(map[string]any{"1": 1, "2": 2}), false},
		{"list", X(map[string]any{"bar": "baz"}), false},
		{"list", X(map[string]any{"0": "a", "1": "b"}), true},
		{"list", X([]string{"a"}), true},
		{"list", X("a"), false},
		// testValidateIn
		{"in:bar,baz", X("foo"), false},
		{"in:bar,baz", X(0.0), false},
		{"in:foo,baz", X("foo"), true},
		{"array|in:foo,baz", X([]any{"foo", "bar"}), false},
		{"array|in:foo,baz,qux", X([]any{"foo", "qux"}), true},
		{`array|in:"foo,bar",baz,qux`, X([]any{"foo,bar", "qux"}), true},
		{`in:"f""o""o",baz,qux`, X(`f"o"o`), true},
		{"in:\"a,b\nc,d\"", X("a,b\nc,d"), true},
		{"alpha|in:foo,bar", X([]any{"foo", "bar"}), false},
		{"array|in:foo,bar", X([]any{"foo", []any{}}), false},
		{"in:1,2", X(1.0), true},
		{"in:1,2", X(true), true},
		// testValidateNotIn
		{"not_in:bar,baz", X("foo"), true},
		{"not_in:foo,baz", X("foo"), false},
		{"not_in:1,2", X("1.0"), false},
		{"not_in:1,2", X(1.0), false},
		{"not_in:1,2", X([]any{"3", "4"}), true},
		{"not_in:1,2", X([]any{"3", "1"}), false},
		{"not_in:1,2", X([]any{[]any{"1"}}), true},
		// testValidateContains
		{"contains:bar", X(0.0), false},
		{"contains:baz", X([]any{"foo", "bar"}), false},
		{"contains:baz,buzz", X([]any{"foo", "bar"}), false},
		{"contains:foo,buzz", X([]any{"foo", "bar"}), false},
		{"contains:foo", X([]any{"foo", "bar"}), true},
		{"contains:foo,bar", X([]any{"foo", "bar"}), true},
		{"contains:1", X([]any{1.0}), true},
		// doesnt_contain (source: ValidatesAttributes::validateDoesntContain)
		{"doesnt_contain:baz", X([]any{"foo", "bar"}), true},
		{"doesnt_contain:foo", X([]any{"foo", "bar"}), false},
		{"doesnt_contain:foo", X("foo"), false},
		{"doesnt_contain:foo", X([]any{[]any{"foo"}, struct{}{}}), true},
		// in_array_keys (source: ValidatesAttributes::validateInArrayKeys)
		{"in_array_keys:a,b", X(map[string]any{"a": 1}), true},
		{"in_array_keys:b", X(map[string]any{"a": 1}), false},
		{"in_array_keys:a", X("a"), false},
	})
}

func TestInArrayRule(t *testing.T) {
	// testValidateInArray
	cases := []struct {
		rules Rules
		data  map[string]any
		fails []string
	}{
		{Rules{"foo.*": "in_array:bar.*"}, map[string]any{"foo": []any{1.0, 2.0, 3.0}, "bar": []any{1.0, 2.0}}, []string{"foo.2"}},
		{Rules{"foo.*": "in_array:bar.*"}, map[string]any{"foo": []any{1.0, 2.0}, "bar": []any{1.0, 2.0, 3.0}}, nil},
		{Rules{"foo.*.bar_id": "in_array:bar.*.id"}, map[string]any{
			"foo": []any{map[string]any{"bar_id": 5.0}, map[string]any{"bar_id": 2.0}},
			"bar": []any{map[string]any{"id": 1.0, "0": map[string]any{"id": 2.0}}},
		}, []string{"foo.0.bar_id"}},
		{Rules{"foo.*.bar_id": "in_array:bar.*.id"}, map[string]any{
			"foo": []any{map[string]any{"bar_id": 1.0}, map[string]any{"bar_id": 2.0}},
			"bar": []any{map[string]any{"id": 1.0, "0": map[string]any{"id": 2.0}}},
		}, nil},
		{Rules{"x": "in_array:y"}, map[string]any{"x": "a", "y": "a"}, nil},
		{Rules{"x": "in_array:missing.*"}, map[string]any{"x": "a"}, []string{"x"}},
	}
	for i, c := range cases {
		if got := validateMap(t, c.rules, c.data); !slices.Equal(got, c.fails) {
			t.Errorf("#%d: failures %v, want %v", i, got, c.fails)
		}
	}
}

func TestComparisonRules(t *testing.T) {
	runCases(t, []ruleCase{
		// testValidateConfirmed
		{"confirmed", X("foo"), false},
		{"confirmed", map[string]any{"x": "foo", "x_confirmation": "bar"}, false},
		{"confirmed", map[string]any{"x": "foo", "x_confirmation": "foo"}, true},
		{"confirmed", map[string]any{"x": "1e2", "x_confirmation": "100"}, false},
		{"confirmed:y", map[string]any{"x": "foo", "y": "foo"}, true},
		{"confirmed:y", map[string]any{"x": "foo", "x_confirmation": "foo"}, false},
		// testValidateSame
		{"same:baz", map[string]any{"x": "foo", "baz": "boom"}, false},
		{"same:baz", map[string]any{"x": "foo"}, false},
		{"same:baz", map[string]any{"x": "foo", "baz": "foo"}, true},
		{"same:baz", map[string]any{"x": "1e2", "baz": "100"}, false},
		{"same:baz", map[string]any{"x": nil, "baz": nil}, true},
		// testValidateDifferent
		{"different:baz", map[string]any{"x": "foo", "baz": "boom"}, true},
		{"different:baz", map[string]any{"x": "foo", "baz": nil}, true},
		{"different:baz", map[string]any{"x": "foo"}, true},
		{"different:baz", map[string]any{"x": "foo", "baz": "foo"}, false},
		{"different:baz", map[string]any{"x": "1e2", "baz": "100"}, true},
		{"different:baz,qux", map[string]any{"x": "foo", "baz": "boom", "qux": "foo"}, false},
	})
	// testValidateConfirmed with wildcards: the confirmation is looked up
	// beside each element.
	got := validateMap(t, Rules{"p.*.pw": "confirmed"}, map[string]any{"p": []any{
		map[string]any{"pw": "a"},
	}})
	if len(got) != 1 {
		t.Errorf("wildcard confirmed: %v", got)
	}
}

func TestDistinctIndexAcrossTypes(t *testing.T) {
	for _, tt := range []struct {
		items []any
		rule  string
		fails bool
	}{
		{[]any{"1", 1.0, "x"}, "distinct", true},    // numeric string == float
		{[]any{"1", 1.0}, "distinct:strict", false}, // different types
		{[]any{"1.0", "1"}, "distinct", true},       // numeric strings compare as numbers
		{[]any{true, "x"}, "distinct", true},        // bool is compared with every sibling
		{[]any{nil, ""}, "distinct", true},          // null == ""
		{[]any{"0", ""}, "distinct", false},         // PHP 8: "0" != ""
		{[]any{"Ab", "aB"}, "distinct:ignore_case", true},
		{[]any{"ǅ", "ǆ"}, "distinct:ignore_case", true}, // fold classes
		{[]any{0.0, math.Copysign(0, -1)}, "distinct", true},
		{[]any{"INF", math.Inf(1)}, "distinct", true},
		{[]any{"a", "b", "c"}, "distinct", false},
	} {
		res := Rules{"items.*": tt.rule}.MustCompile().Validate(t.Context(), map[string]any{"items": tt.items})
		if res.Fails() != tt.fails {
			t.Errorf("%v %s: fails = %v, want %v", tt.items, tt.rule, res.Fails(), tt.fails)
		}
	}
}
