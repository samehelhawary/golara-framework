package validation

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Test-only rules, prefixed so they never collide with the built-ins.
func init() {
	registerRule(ruleDef{Name: "t_string", Fn: func(v *Value, _ *Params) bool { _, ok := v.Value.(string); return ok }})
	registerRule(ruleDef{Name: "t_array", Fn: func(v *Value, _ *Params) bool {
		switch v.Value.(type) {
		case []any, map[string]any:
			return true
		}
		return false
	}, MaxArgs: -1})
	registerRule(ruleDef{Name: "t_min", Size: true, MinArgs: 1, MaxArgs: 1, Fn: func(v *Value, p *Params) bool {
		s, _ := v.Value.(string)
		return len(s) >= p.State.(int)
	}, Prepare: func(args []string) (any, error) {
		var n int
		if _, err := fmt.Sscan(args[0], &n); err != nil {
			return nil, err
		}
		return n, nil
	}})
	registerRule(ruleDef{Name: "t_same", Dependent: true, MinArgs: 1, MaxArgs: 1, Fn: func(v *Value, p *Params) bool {
		o, _ := v.Lookup(p.Args[0])
		return o == v.Value
	}})
	registerRule(ruleDef{Name: "t_args", MaxArgs: -1, Fn: func(v *Value, p *Params) bool {
		return strings.Join(p.Args, "|") == v.Value
	}})
}

func validate(t *testing.T, rules any, data map[string]any, opts ...Option) *Result {
	t.Helper()
	var set *Set
	var err error
	switch r := rules.(type) {
	case Rules:
		set, err = r.Compile()
	case RuleList:
		set, err = r.Compile()
	}
	if err != nil {
		t.Fatalf("compile: %v", err)
	}
	return set.Validate(context.Background(), data, opts...)
}

func failedNames(r *Result, attr string) []string {
	var out []string
	for _, f := range r.FailuresFor(attr) {
		out = append(out, f.Rule)
	}
	return out
}

func TestParseRule(t *testing.T) {
	// Source: ValidationRuleParserTest
	for in, want := range map[string]ruleSpec{
		"required":              {name: "required"},
		"Required":              {name: "required"},
		"max:255":               {name: "max", args: []string{"255"}},
		"in:a,b,c":              {name: "in", args: []string{"a", "b", "c"}},
		`in:"a,b",c`:            {name: "in", args: []string{"a,b", "c"}},
		"regex:/^(a,b)$/":       {name: "regex", args: []string{"/^(a,b)$/"}},
		"not_regex:/x,y/":       {name: "not_regex", args: []string{"/x,y/"}},
		"int":                   {name: "integer"},
		"bool":                  {name: "boolean"},
		"RequiredIf:type,admin": {name: "required_if", args: []string{"type", "admin"}},
		"date_format:Y-m-d H:i": {name: "date_format", args: []string{"Y-m-d H:i"}},
		"in:":                   {name: "in", args: []string{""}},
	} {
		got := parseRule(in)
		if got.name != want.name || !reflect.DeepEqual(got.args, want.args) {
			t.Errorf("%q = %+v, want %+v", in, got, want)
		}
	}
	if got := parseArrayRule([]string{"In", "a|b", "c"}); got.name != "in" || len(got.args) != 2 {
		t.Errorf("array rule = %+v", got)
	}
	if parseArrayRule(nil).name != "" || splitRuleString("") != nil {
		t.Error("empty rules")
	}
}

func TestCompileErrors(t *testing.T) {
	for name, rules := range map[string]Rules{
		"unknown":       {"a": "required|nope"},
		"too few args":  {"a": "required_if:x"},
		"too many args": {"a": "t_min:1,2"},
		"prepare":       {"a": "t_min:abc"},
		"bad value":     {"a": 42},
		"bad nested":    {"a": []any{When(true, "nope")}},
		"bad otherwise": {"a": []any{When(true, "required", "nope")}},
		"bad list":      {"a": []string{"nope"}},
		"bad element":   {"a": []any{"nope"}},
		"bad array":     {"a": []any{[]string{"nope"}}},
		"bad any array": {"a": []any{[]any{"nope", 1}}},
		"bad strings":   {"a": []any{ruleStrings{"nope"}}},
		"pipe in regex": {"a": "required|regex:/a|b/"},
	} {
		if _, err := rules.Compile(); err == nil {
			t.Errorf("%s: expected a compile error", name)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("MustCompile should panic")
		}
	}()
	Rules{"a": "nope"}.MustCompile()
}

type ruleStrings []string

func (r ruleStrings) RuleStrings() []string { return r }

func TestRuleValueForms(t *testing.T) {
	set := RuleList{
		{"a", "required|t_string"},
		{"b", []string{"required", "t_string"}},
		{"c", []any{"required", []string{"t_args", "x", "y"}, []any{"t_args", "x", "y"}, ruleStrings{"t_string"}, nil}},
		{"d", nil},
	}.MustCompile()
	r := set.Validate(context.Background(), map[string]any{"a": 1, "b": "ok", "c": "x|y"})
	if got := failedNames(r, "a"); !reflect.DeepEqual(got, []string{"t_string"}) {
		t.Errorf("a = %v", got)
	}
	if r.FailuresFor("b") != nil || r.FailuresFor("c") != nil {
		t.Errorf("unexpected failures %v", r.Failures())
	}
	// Source: testValidateUsingRegexRuleWithPipe: the list form keeps the pipe.
	registerForTest(t, ruleDef{Name: "t_regex_echo", MaxArgs: -1, Fn: func(v *Value, p *Params) bool { return p.Args[0] == "/a|b/" }})
	if r := validate(t, Rules{"x": []any{"t_regex_echo:/a|b/"}}, map[string]any{"x": "v"}); r.Fails() {
		t.Error("list-form rule should keep the pipe")
	}
}

func TestExpandWildcards(t *testing.T) {
	data := map[string]any{
		"items": []any{
			map[string]any{"name": "a", "tags": []any{"x", "y"}},
			map[string]any{"tags": []any{}},
			"scalar",
			[]any{},
		},
		"meta":  map[string]any{"b": 1, "a": 2},
		"empty": []any{},
		"str":   "abc",
	}
	keys := func(p string) []string {
		var out []string
		for _, e := range expand(p, data) {
			out = append(out, e.key+"="+strings.Join(e.indices, ","))
		}
		return out
	}
	for pattern, want := range map[string][]string{
		"items.*":              {"items.0=0", "items.1=1", "items.2=2", "items.3=3"},
		"items.*.name":         {"items.0.name=0", "items.1.name=1", "items.2.name=2", "items.3.name=3"},
		"items.*.tags.*":       {"items.0.tags.0=0,0", "items.0.tags.1=0,1"},
		"items.*.tags.*.label": {"items.0.tags.0.label=0,0", "items.0.tags.1.label=0,1"},
		"meta.*":               {"meta.a=a", "meta.b=b"},
		"missing.*":            nil,
		"missing.*.name":       nil,
		"empty.*":              nil,
		"empty.*.name":         nil,
		"str.*":                nil,
		"*":                    {"empty=empty", "items=items", "meta=meta", "str=str"},
	} {
		if got := keys(pattern); !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %v, want %v", pattern, got, want)
		}
	}
	if replaceAsterisks("a.*.b.*", []string{"1"}) != "a.1.b.*" || replaceAsterisks("a", []string{"1"}) != "a" {
		t.Error("replaceAsterisks")
	}
}

func TestWildcardValidation(t *testing.T) {
	// Source: ValidationValidatorTest::testValidateImplicitEachWithAsterisks
	data := map[string]any{"items": []any{
		map[string]any{"name": "a", "confirm": "a"},
		map[string]any{"confirm": "x"},
		map[string]any{"name": "c", "confirm": "z"},
	}}
	r := validate(t, RuleList{
		{"title", "t_string"},
		{"items.*.name", "required|t_same:items.*.confirm"},
	}, data)
	got := []string{}
	for _, af := range r.Failures() {
		got = append(got, af.Attribute+":"+strings.Join(failedNamesOf(af.Failures), ","))
	}
	want := []string{"items.1.name:required", "items.2.name:t_same"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("failures = %v, want %v", got, want)
	}
	if args := r.FailuresFor("items.2.name")[0].Args; args[0] != "items.2.confirm" {
		t.Errorf("dependent args = %v (asterisks should be replaced)", args)
	}
	if fr := r.FailedRules(); fr["items.1.name"]["required"] == nil {
		t.Errorf("FailedRules = %v", fr)
	}
}

func failedNamesOf(fs []Failure) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Rule)
	}
	return out
}

func TestExplicitAndWildcardOrder(t *testing.T) {
	// Explicit attributes keep their position; expansions are appended.
	r := validate(t, RuleList{
		{"items.*", "required"},
		{"first", "required"},
		{"items.0", "t_string"},
	}, map[string]any{"items": []any{nil, 2}})
	var order []string
	for _, af := range r.Failures() {
		order = append(order, af.Attribute)
	}
	// Source order: the explicit attributes keep their position (items.0 was
	// a key of the rules array), expansions are appended (items.1).
	if !reflect.DeepEqual(order, []string{"first", "items.0"}) {
		t.Errorf("order = %v", order)
	}
	// items.0 was explicit and listed after the wildcard: its own rules
	// replace the merged ones, as in the source framework, so only t_string
	// runs (and fails on null).
	if got := failedNames(r, "items.0"); !reflect.DeepEqual(got, []string{"t_string"}) {
		t.Errorf("items.0 = %v", got)
	}
	r = validate(t, RuleList{{"items.0", "t_string"}, {"items.*", "required"}}, map[string]any{"items": []any{nil}})
	if got := failedNames(r, "items.0"); !reflect.DeepEqual(got, []string{"t_string", "required"}) {
		t.Errorf("merged = %v", got)
	}
}

func TestPresenceRules(t *testing.T) {
	type tc struct {
		rule string
		data map[string]any
		pass bool
	}
	file := map[string]any{"x": "1"}
	for _, c := range []tc{
		// required — Source: testValidateRequired
		{"required", map[string]any{}, false},
		{"required", map[string]any{"name": ""}, false},
		{"required", map[string]any{"name": "  "}, false},
		{"required", map[string]any{"name": nil}, false},
		{"required", map[string]any{"name": []any{}}, false},
		{"required", map[string]any{"name": map[string]any{}}, false},
		{"required", map[string]any{"name": "foo"}, true},
		{"required", map[string]any{"name": 0.0}, true},
		{"required", map[string]any{"name": false}, true},
		{"required", map[string]any{"name": []string{}}, false},
		{"required", map[string]any{"name": map[string]string{"a": "b"}}, true},
		// required_if — Source: testRequiredIf
		{"required_if:first,taylor", map[string]any{"first": "taylor"}, false},
		{"required_if:first,taylor", map[string]any{"first": "taylor", "name": "x"}, true},
		{"required_if:first,taylor,dayle", map[string]any{"first": "dayle"}, false},
		{"required_if:first,taylor", map[string]any{"first": "other"}, true},
		{"required_if:first,taylor", map[string]any{}, true},
		{"required_if:first,true", map[string]any{"first": true}, false},
		{"required_if:first,false", map[string]any{"first": false}, false},
		{"required_if:first,true", map[string]any{"first": false}, true},
		{"required_if:first,null", map[string]any{"first": nil}, false},
		{"required_if:first,1", map[string]any{"first": 1.0}, false},
		{"required_if:first,1", map[string]any{"first": "1"}, false},
		{"required_if:first,1.0", map[string]any{"first": 1}, false},
		{"required_if:first,abc", map[string]any{"first": 0}, true},
		{"required_if:first,abc", map[string]any{"first": []any{}}, true},
		{"required_if_accepted:terms", map[string]any{"terms": "yes"}, false},
		{"required_if_accepted:terms", map[string]any{"terms": "no"}, true},
		{"required_if_declined:terms", map[string]any{"terms": false}, false},
		{"required_if_declined:terms", map[string]any{"terms": true}, true},
		{"required_unless:first,taylor", map[string]any{"first": "sven"}, false},
		{"required_unless:first,taylor", map[string]any{"first": "taylor"}, true},
		{"required_unless:first,null", map[string]any{"first": nil}, true},
		{"required_unless:first,null", map[string]any{}, true},
		// required_with* — Source: testValidateRequiredWith...
		{"required_with:first", map[string]any{"first": "x"}, false},
		{"required_with:first", map[string]any{"first": ""}, true},
		{"required_with:first,last", map[string]any{"last": "x"}, false},
		{"required_with_all:first,last", map[string]any{"first": "x"}, true},
		{"required_with_all:first,last", map[string]any{"first": "x", "last": "y"}, false},
		{"required_without:first", map[string]any{}, false},
		{"required_without:first", map[string]any{"first": "x"}, true},
		{"required_without:first,last", map[string]any{"first": "x"}, false},
		{"required_without_all:first,last", map[string]any{"first": "x"}, true},
		{"required_without_all:first,last", map[string]any{}, false},
		{"required_array_keys:a,b", map[string]any{"name": map[string]any{"a": 1, "b": 2}}, true},
		{"required_array_keys:a,b", map[string]any{"name": map[string]any{"a": 1}}, false},
		{"required_array_keys:0", map[string]any{"name": []any{"x"}}, true},
		{"required_array_keys:1", map[string]any{"name": []any{"x"}}, false},
		{"required_array_keys:a", map[string]any{"name": "x"}, false},
		// present / missing
		{"present", map[string]any{}, false},
		{"present", map[string]any{"name": nil}, true},
		{"present", map[string]any{"name": ""}, true},
		{"present_if:type,a", map[string]any{"type": "a"}, false},
		{"present_if:type,a", map[string]any{"type": "b"}, true},
		{"present_unless:type,a", map[string]any{"type": "b"}, false},
		{"present_with:other", map[string]any{"other": 1}, false},
		{"present_with:other", map[string]any{}, true},
		{"present_with_all:a,b", map[string]any{"a": 1, "b": 1}, false},
		{"present_with_all:a,b", map[string]any{"a": 1}, true},
		{"missing", map[string]any{"name": nil}, false},
		{"missing", map[string]any{}, true},
		{"missing_if:type,a", map[string]any{"type": "a", "name": 1}, false},
		{"missing_unless:type,a", map[string]any{"type": "b", "name": 1}, false},
		{"missing_unless:type,a", map[string]any{"type": "a", "name": 1}, true},
		{"missing_with:other", map[string]any{"other": 1, "name": 1}, false},
		{"missing_with:other", map[string]any{"name": 1}, true},
		{"missing_with_all:a,b", map[string]any{"a": 1, "b": 1, "name": 1}, false},
		{"missing_with_all:a,b", map[string]any{"a": 1, "name": 1}, true},
		// filled
		{"filled", map[string]any{}, true},
		{"filled", map[string]any{"name": ""}, false},
		{"filled", map[string]any{"name": "x"}, true},
		// prohibited
		{"prohibited", map[string]any{}, true},
		{"prohibited", map[string]any{"name": ""}, true},
		{"prohibited", map[string]any{"name": "x"}, false},
		{"prohibited", map[string]any{"name": file}, false},
		{"prohibited_if:type,a", map[string]any{"type": "a", "name": "x"}, false},
		{"prohibited_if:type,a", map[string]any{"type": "b", "name": "x"}, true},
		{"prohibited_if_accepted:t", map[string]any{"t": "on", "name": "x"}, false},
		{"prohibited_if_declined:t", map[string]any{"t": "off", "name": "x"}, false},
		{"prohibited_if_declined:t", map[string]any{"t": "on", "name": "x"}, true},
		{"prohibited_unless:type,a", map[string]any{"type": "b", "name": "x"}, false},
		{"prohibited_unless:type,a", map[string]any{"type": "a", "name": "x"}, true},
		{"prohibits:other", map[string]any{"name": "x", "other": "y"}, false},
		{"prohibits:other", map[string]any{"name": "x"}, true},
		{"prohibits:other", map[string]any{"name": "", "other": "y"}, true},
		// accepted / declined — Source: testValidateAccepted / testValidateDeclined
		{"accepted", map[string]any{}, false},
		{"accepted", map[string]any{"name": "no"}, false},
		{"accepted", map[string]any{"name": "yes"}, true},
		{"accepted", map[string]any{"name": "on"}, true},
		{"accepted", map[string]any{"name": "1"}, true},
		{"accepted", map[string]any{"name": 1.0}, true},
		{"accepted", map[string]any{"name": 1}, true},
		{"accepted", map[string]any{"name": true}, true},
		{"accepted", map[string]any{"name": "true"}, true},
		{"accepted", map[string]any{"name": 2}, false},
		{"accepted_if:foo,bar", map[string]any{"foo": "bar", "name": "no"}, false},
		{"accepted_if:foo,bar", map[string]any{"foo": "baz", "name": "no"}, true},
		{"declined", map[string]any{"name": "yes"}, false},
		{"declined", map[string]any{"name": "no"}, true},
		{"declined", map[string]any{"name": "off"}, true},
		{"declined", map[string]any{"name": 0.0}, true},
		{"declined", map[string]any{"name": false}, true},
		{"declined", map[string]any{"name": "false"}, true},
		{"declined", map[string]any{"name": 1.5}, false},
		{"declined_if:foo,bar", map[string]any{"foo": "bar", "name": "yes"}, false},
	} {
		r := validate(t, Rules{"name": c.rule}, c.data)
		if r.Passes() != c.pass {
			t.Errorf("%s on %v: passes = %v, want %v", c.rule, c.data, r.Passes(), c.pass)
		}
	}
}

func TestRequiredIfBooleanRule(t *testing.T) {
	// Source: testRequiredIf with a boolean other attribute.
	r := validate(t, RuleList{{"flag", "boolean"}, {"name", "required_if:flag,true"}}, map[string]any{"flag": "1"})
	if r.Passes() {
		t.Error(`"1" equals true when the other attribute has the boolean rule`)
	}
}

func init() {
	// The boolean rule belongs to the type rules; register a stand-in only
	// when the built-ins do not provide it.
	if _, ok := lookupRule("boolean"); !ok {
		registerRule(ruleDef{Name: "boolean", Fn: func(*Value, *Params) bool { return true }})
	}
}

func TestExclude(t *testing.T) {
	// Source: ValidationValidatorTest::testExcludeIf / testExclude...
	data := map[string]any{
		"has_appointment": false,
		"appointment":     map[string]any{"date": "x", "name": "y"},
		"other":           "kept",
	}
	r := validate(t, RuleList{
		{"has_appointment", "required"},
		{"appointment", "exclude_if:has_appointment,false|required|t_array"},
		{"appointment.date", "required"},
		{"appointment.name", "required"},
		{"other", "required"},
	}, data)
	if r.Fails() {
		t.Fatalf("failures = %v", r.Failures())
	}
	got := r.Validated()
	if !reflect.DeepEqual(got, map[string]any{"has_appointment": false, "other": "kept"}) {
		t.Errorf("validated = %v", got)
	}
	if _, ok := data["appointment"]; !ok {
		t.Error("the input data must not be modified")
	}

	for _, c := range []struct {
		rules string
		data  map[string]any
		kept  bool
	}{
		{"exclude", map[string]any{"x": 1}, false},
		{"exclude_unless:type,a", map[string]any{"type": "b", "x": 1}, false},
		{"exclude_unless:type,a", map[string]any{"type": "a", "x": 1}, true},
		{"exclude_with:type", map[string]any{"type": "b", "x": 1}, false},
		{"exclude_with:type", map[string]any{"x": 1}, true},
		{"exclude_without:type", map[string]any{"x": 1}, false},
		{"exclude_without:type", map[string]any{"type": "t", "x": 1}, true},
		{"exclude_if:type,a", map[string]any{"x": 1}, true},
	} {
		r := validate(t, Rules{"x": c.rules + "|required", "type": "t_string"}, c.data)
		if _, ok := r.Validated()["x"]; ok != c.kept {
			t.Errorf("%s: kept = %v", c.rules, ok)
		}
	}

	// Excluded list element and AddFailure with an exclude rule.
	r = validate(t, Rules{"items.*": "exclude_if:items.*,b", "keep": "required"},
		map[string]any{"items": []any{"a", "b", "c"}, "keep": 1},
		After(func(r *Result) { r.AddFailure("keep", "exclude") }))
	v := r.Validated()
	if items, _ := v["items"].(map[string]any); len(items) != 2 || items["2"] != "c" {
		t.Errorf("validated items = %#v", v["items"])
	}
	if _, ok := v["keep"]; !ok {
		t.Error("an exclusion from After does not remove validated keys already gathered")
	}
}

func TestBailAndImplicitStop(t *testing.T) {
	// Source: testBail / testImplicitRuleStopsFurtherRules
	registerForTest(t, ruleDef{Name: "t_fail", Fn: func(*Value, *Params) bool { return false }})
	r := validate(t, Rules{"a": "bail|t_string|t_fail", "b": "t_string|t_fail", "c": "required|t_fail", "d": "required_with:x|t_fail"},
		map[string]any{"a": 1, "b": 1, "c": "", "d": 1})
	if got := failedNames(r, "a"); !reflect.DeepEqual(got, []string{"t_string"}) {
		t.Errorf("bail = %v", got)
	}
	if got := failedNames(r, "b"); !reflect.DeepEqual(got, []string{"t_string", "t_fail"}) {
		t.Errorf("no bail = %v", got)
	}
	if got := failedNames(r, "c"); !reflect.DeepEqual(got, []string{"required"}) {
		t.Errorf("implicit stop = %v", got)
	}
	if got := failedNames(r, "d"); !reflect.DeepEqual(got, []string{"t_fail"}) {
		t.Errorf("passing implicit rule = %v", got)
	}
	// unique/exists are skipped once the attribute failed.
	r = validate(t, Rules{"e": "t_string|unique:users"}, map[string]any{"e": 1})
	if got := failedNames(r, "e"); !reflect.DeepEqual(got, []string{"t_string"}) {
		t.Errorf("presence rule after failure = %v", got)
	}
}

func TestOptionalAndNullable(t *testing.T) {
	// Source: testSometimes / testNullable
	for _, c := range []struct {
		rules string
		data  map[string]any
		pass  bool
	}{
		{"t_string", map[string]any{}, true},
		{"t_string", map[string]any{"a": ""}, true},
		{"t_string", map[string]any{"a": "   "}, true},
		{"t_string", map[string]any{"a": nil}, false},
		{"nullable|t_string", map[string]any{"a": nil}, true},
		{"nullable|required", map[string]any{"a": nil}, false},
		{"sometimes|required", map[string]any{}, true},
		{"sometimes|required", map[string]any{"a": ""}, false},
	} {
		if r := validate(t, Rules{"a": c.rules}, c.data); r.Passes() != c.pass {
			t.Errorf("%s on %v = %v", c.rules, c.data, r.Passes())
		}
	}
	// A nested attribute holding a non-empty array is skipped by sometimes,
	// as in the source framework's passesOptionalCheck.
	if r := validate(t, Rules{"a.b": "sometimes|t_string"}, map[string]any{"a": map[string]any{"b": []any{1}}}); r.Fails() {
		t.Error("sometimes should skip a nested non-empty array")
	}
	if r := validate(t, Rules{"a.b": "sometimes|t_string"}, map[string]any{"a": map[string]any{"b": 1}}); r.Passes() {
		t.Error("sometimes should validate a present nested scalar")
	}
	if r := validate(t, Rules{"a.b": "sometimes|t_string"}, map[string]any{"a": map[string]any{"b": []any{}}}); r.Passes() {
		t.Error("sometimes should validate a present nested empty array")
	}
}

func TestStopOnFirstFailureAndAfter(t *testing.T) {
	r := validate(t, RuleList{{"a", "required"}, {"b", "required"}}, map[string]any{}, StopOnFirstFailure())
	if len(r.Failures()) != 1 {
		t.Errorf("failures = %v", r.Failures())
	}
	r = validate(t, Rules{"a": "required"}, map[string]any{"a": 1}, After(func(r *Result) {
		r.AddFailure("a", "Custom", "x")
		r.AddError("b", "Something is wrong.")
	}))
	if r.Passes() || r.FailuresFor("a")[0].Rule != "custom" || r.FailuresFor("b")[0].Message != "Something is wrong." {
		t.Errorf("after = %v", r.Failures())
	}
}

type upper struct{}

func (upper) Validate(v *Value) error {
	if s, _ := v.Value.(string); s != strings.ToUpper(s) {
		return errors.New("The :attribute must be uppercase.") //nolint:revive // a validation message
	}
	return nil
}

type alwaysImplicit struct{}

func (alwaysImplicit) Validate(v *Value) error { return errors.New("implicit ran") }
func (alwaysImplicit) Implicit() bool          { return true }

func TestCustomRules(t *testing.T) {
	// Source: testCustomValidationObject / testImplicitCustomValidationObjects
	r := validate(t, Rules{
		"a": []any{upper{}},
		"b": []any{"required", func(v *Value) error { return errors.New("closure failed") }},
		"c": []any{RuleFn(func(v *Value) error { return nil })},
		"d": []any{alwaysImplicit{}},
		"e": []any{upper{}},
		"f": upper{},
	}, map[string]any{"a": "abc", "b": "x", "c": "y", "f": "lower"})
	if fs := r.FailuresFor("a"); len(fs) != 1 || fs[0].Rule != "validation.upper" || fs[0].Message != "The :attribute must be uppercase." {
		t.Errorf("a = %+v", fs)
	}
	if fs := r.FailuresFor("b"); len(fs) != 1 || fs[0].Rule != "closure" {
		t.Errorf("b = %+v", fs)
	}
	if r.FailuresFor("c") != nil || r.FailuresFor("e") != nil {
		t.Error("passing / skipped custom rules")
	}
	if fs := r.FailuresFor("d"); len(fs) != 1 || fs[0].Message != "implicit ran" {
		t.Errorf("implicit custom = %+v", fs)
	}
	if r.FailuresFor("f") == nil {
		t.Error("a bare Rule value")
	}
	forgetRulesAfter(t, "t_custom_ext", "t_custom_impl")
	Extend("t_custom_ext", func(v *Value, p *Params) bool { return v.Value == "ok" })
	ExtendImplicit("t_custom_impl", func(v *Value, p *Params) bool { return v.Present })
	r = validate(t, Rules{"a": "t_custom_ext", "b": "t_custom_impl|t_fail_never"}, map[string]any{"a": "no"})
	if failedNames(r, "a")[0] != "t_custom_ext" || failedNames(r, "b")[0] != "t_custom_impl" {
		t.Errorf("extend = %v", r.Failures())
	}
}

func init() {
	registerRule(ruleDef{Name: "t_fail_never", Fn: func(*Value, *Params) bool { return false }})
}

func TestConditionalRules(t *testing.T) {
	// Source: ValidationRuleWhenTest / ConditionalRulesTest
	isAdmin := func(d map[string]any) bool { return d["role"] == "admin" }
	set := Rules{
		"a": When(isAdmin, "required", "t_string"),
		"b": []any{"t_string", When(true, []any{"required"})},
		"c": When(false, "required"),
	}.MustCompile()
	r := set.Validate(context.Background(), map[string]any{"role": "admin", "a": nil})
	if failedNames(r, "a")[0] != "required" || failedNames(r, "b")[0] != "required" || r.FailuresFor("c") != nil {
		t.Errorf("admin = %v", r.Failures())
	}
	r = set.Validate(context.Background(), map[string]any{"role": "user", "a": 3, "b": "x"})
	if failedNames(r, "a")[0] != "t_string" || r.FailuresFor("b") != nil {
		t.Errorf("user = %v", r.Failures())
	}
	defer func() {
		if recover() == nil {
			t.Error("When with a bad condition should panic")
		}
	}()
	When("x", "required")
}

func TestForEach(t *testing.T) {
	// Source: ValidationForEachTest
	data := map[string]any{"items": []any{
		map[string]any{"discounts": []any{map[string]any{"id": 1}, map[string]any{"id": nil}}},
		map[string]any{"discounts": []any{}},
	}, "single": "x"}
	r := validate(t, RuleList{
		{"items.*", ForEach(func(value any, attribute string, data map[string]any) any {
			return Rules{"discounts.*.id": "required", "discounts": "t_array"}
		})},
		{"single", ForEach(func(value any, attribute string, _ map[string]any) any {
			if attribute != "single" || value != "x" {
				t.Errorf("ForEach got %v %q", value, attribute)
			}
			return "t_args:y"
		})},
		{"items.*.discounts.*.id", []any{ForEach(func(value any, _ string, _ map[string]any) any {
			return []any{"t_string", When(value == nil, "required")}
		})}},
		{"ignored", []any{ForEach(func(any, string, map[string]any) any { return Rules{"x": "required"} })}},
	}, data)
	if got := failedNames(r, "items.0.discounts.1.id"); !reflect.DeepEqual(got, []string{"required"}) {
		t.Errorf("nested = %v (all %v)", got, r.Failures())
	}
	if got := failedNames(r, "items.0.discounts.0.id"); !reflect.DeepEqual(got, []string{"t_string"}) {
		t.Errorf("list ForEach = %v", got)
	}
	if got := failedNames(r, "single"); !reflect.DeepEqual(got, []string{"t_args"}) {
		t.Errorf("explicit ForEach = %v", got)
	}
	r = validate(t, Rules{"items.*": ForEach(func(any, string, map[string]any) any { return "required" })},
		map[string]any{"items": []any{"", "x"}})
	if failedNames(r, "items.0")[0] != "required" || r.FailuresFor("items.1") != nil {
		t.Errorf("whole ForEach list = %v", r.Failures())
	}
	defer func() {
		if recover() == nil {
			t.Error("a bad ForEach rule should panic")
		}
	}()
	validate(t, Rules{"a": ForEach(func(any, string, map[string]any) any { return "nope" })}, map[string]any{})
}

func TestValidatedData(t *testing.T) {
	// Source: testValidated / testValidatedExcludesUnvalidatedArrayKeys
	data := map[string]any{
		"name":  "Taylor",
		"extra": "dropped",
		"users": []any{map[string]any{"name": "a", "secret": 1}, map[string]any{"name": "b", "secret": 2}},
		"tags":  []any{"x", "y"},
		"meta":  map[string]any{"a": 1, "b": 2},
	}
	r := validate(t, Rules{
		"name":         "required",
		"missing":      "t_string",
		"users":        "t_array",
		"users.*.name": "required",
		"tags":         "t_array",
		"meta":         "t_array",
	}, data)
	want := map[string]any{
		"name":  "Taylor",
		"users": []any{map[string]any{"name": "a"}, map[string]any{"name": "b"}},
		"tags":  []any{"x", "y"},
		"meta":  map[string]any{"a": 1, "b": 2},
	}
	if r.Validated()["users"] == nil {
		t.Fatalf("validated = %v", r.Validated())
	}
	// "users" has the t_array rule but the built-in "array" rule decides the
	// exclusion; t_array is a stand-in, so users is kept whole here.
	if _, ok := r.Validated()["extra"]; ok {
		t.Error("unvalidated keys are dropped")
	}
	if !reflect.DeepEqual(r.Validated()["tags"], want["tags"]) || !reflect.DeepEqual(r.Validated()["meta"], want["meta"]) {
		t.Errorf("validated = %v", r.Validated())
	}

	registerForTest(t, ruleDef{Name: "t_noop_array", Fn: func(*Value, *Params) bool { return true }})
	if _, ok := lookupRule("array"); !ok {
		registerRule(ruleDef{Name: "array", Fn: func(*Value, *Params) bool { return true }, MaxArgs: -1})
	}
	r = validate(t, Rules{"users": "array", "users.*.name": "required"}, data)
	if got := r.Validated()["users"]; !reflect.DeepEqual(got, want["users"]) {
		t.Errorf("array with child rules = %#v", got)
	}
	r = validate(t, Rules{"users": "array", "users.*.name": "required"}, data, ExcludeUnvalidatedArrayKeys(false))
	if got := r.Validated()["users"]; !reflect.DeepEqual(got, data["users"]) {
		t.Errorf("keep unvalidated = %#v", got)
	}
	if u := data["users"].([]any)[0].(map[string]any); u["secret"] != 1 || len(u) != 2 {
		t.Errorf("input data was modified: %v", u)
	}

	safe := r.Safe()
	if !safe.Has("users.0.name") || safe.Has("nope") {
		t.Error("Safe.Has")
	}
	if v, _ := safe.Get("users.1.name"); v != "b" {
		t.Error("Safe.Get")
	}
	if only := safe.Only("users.0.name"); !reflect.DeepEqual(only, map[string]any{"users": []any{map[string]any{"name": "a"}}}) {
		t.Errorf("Only = %#v", only)
	}
	if ex := safe.Except("users"); len(ex) != 0 {
		t.Errorf("Except = %v", ex)
	}
	if m := safe.Merge(map[string]any{"x": 1}).All(); m["x"] != 1 || m["users"] == nil {
		t.Errorf("Merge = %v", m)
	}
}

func TestValidAndInvalid(t *testing.T) {
	// Source: testValid / testInvalid
	data := map[string]any{"name": "", "age": 3, "items": []any{map[string]any{"x": ""}, map[string]any{"x": "ok"}}}
	r := validate(t, Rules{"name": "required", "age": "required", "items.*.x": "required"}, data)
	if !reflect.DeepEqual(r.Valid(), map[string]any{"age": 3}) {
		t.Errorf("Valid = %v", r.Valid())
	}
	if got := r.Invalid(); !reflect.DeepEqual(got, map[string]any{"name": "", "items": []any{map[string]any{"x": ""}}}) {
		t.Errorf("Invalid = %#v", got)
	}
	if r.Data()["age"] != 3 {
		t.Error("Data")
	}
}

func TestValueScope(t *testing.T) {
	data := map[string]any{"a": []any{map[string]any{"b": 1, "c": 2}}}
	var seen *Value
	registerForTest(t, ruleDef{Name: "t_scope", Fn: func(v *Value, _ *Params) bool { seen = v; return true }})
	validate(t, Rules{"a.*.b": "t_scope|t_string|nullable"}, data)
	if seen == nil || seen.Attribute != "a.0.b" || seen.Value != 1 || !seen.Present {
		t.Fatalf("value = %+v", seen)
	}
	if c, ok := seen.Lookup("a.*.c"); !ok || c != 2 {
		t.Errorf("Lookup = %v %v", c, ok)
	}
	if !seen.HasRule("nullable", "x") || seen.HasRule("required") || seen.OtherHasRule("nope", "x") {
		t.Error("HasRule")
	}
	if seen.Data()["a"] == nil || seen.Context() == nil || seen.resolveKey("a.*.c") != "a.0.c" {
		t.Error("Data/Context/resolveKey")
	}
	nv := NewValue(nil, "x", 1, true, map[string]any{"y": 2}) //nolint:staticcheck // nil ctx falls back to Background
	if y, _ := nv.Lookup("y"); y != 2 || nv.HasRule("x") || nv.OtherHasRule("y", "x") || nv.Context() == nil || nv.resolveKey("a.*") != "a.*" {
		t.Error("NewValue scope")
	}
	empty := &Value{}
	if empty.Data() != nil || empty.HasRule("x") || empty.OtherHasRule("a", "x") {
		t.Error("zero Value")
	}
	if _, ok := empty.Lookup("x"); ok {
		t.Error("zero Value lookup")
	}
}

func TestGetAndForget(t *testing.T) {
	data := map[string]any{"a": []any{"x", map[string]any{"b": 1}, "z"}, "s": "str"}
	for key, want := range map[string]any{"a.1.b": 1, "a.0": "x", "s": "str"} {
		if v, ok := Get(data, key); !ok || v != want {
			t.Errorf("Get %s = %v", key, v)
		}
	}
	for _, key := range []string{"a.9", "a.x", "s.x", "missing.x", "a.1.c"} {
		if _, ok := Get(data, key); ok {
			t.Errorf("Get %s should miss", key)
		}
	}
	m := deepCopyMap(data)
	forget(m, "a.2")
	if l, _ := m["a"].([]any); len(l) != 2 {
		t.Errorf("forget last = %v", m["a"])
	}
	forget(m, "a.0")
	if am, _ := m["a"].(map[string]any); len(am) != 1 || am["1"] == nil {
		t.Errorf("forget first = %#v", m["a"])
	}
	forget(m, "s.x")
	forget(m, "missing.x")
	forget(m, "a.9")
	m2 := deepCopyMap(data)
	forget(m2, "a.1.b")
	if inner := m2["a"].([]any)[1].(map[string]any); len(inner) != 0 {
		t.Error("nested forget")
	}
	if data["a"].([]any)[1].(map[string]any)["b"] != 1 {
		t.Error("deep copy shares data")
	}
}

func TestLooseComparison(t *testing.T) {
	for _, c := range []struct {
		a, b any
		eq   bool
	}{
		{"1", "1.0", true}, {"abc", "abc", true}, {"abc", "ABC", false},
		{1.5, "1.5", true}, {2.0, "2", true}, {3.0, "abc", false}, {int64(7), "7", true},
		{true, "1", true}, {false, "", true}, {nil, nil, true}, {"", nil, true}, {"x", nil, false},
		{[]any{}, "a", false}, {map[string]any{}, "a", false}, {1.0, true, true}, {struct{}{}, "x", false},
	} {
		if got := presLooseEqual(c.a, c.b); got != c.eq {
			t.Errorf("%#v == %#v: %v", c.a, c.b, got)
		}
	}
	if !presTruthy(struct{}{}) || presTruthy([]any{}) || !presTruthy(map[string]any{"a": 1}) || presTruthy(0.0) {
		t.Error("truthy")
	}
	for _, s := range []string{"0x1A", "inf", "1_000", "", "nan"} {
		if _, ok := presNumeric(s); ok {
			t.Errorf("%q should not be numeric", s)
		}
	}
	if presFormatNumber(2.5) != "2.5" || presFormatNumber(3) != "3" {
		t.Error("format")
	}
	for _, v := range []any{int8(1), int16(1), int32(1), uint(1), uint8(1), uint16(1), uint32(1), uint64(1), float32(1)} {
		if n, ok := presInt(v); !ok || n != 1 {
			t.Errorf("presInt(%T)", v)
		}
	}
	if _, ok := presInt(float32(1.5)); ok {
		t.Error("float32 fraction")
	}
	if f, ok := presFloat(float32(2)); !ok || f != 2 {
		t.Error("presFloat float32")
	}
}

func TestNormalize(t *testing.T) {
	in := map[string]any{
		"s":  []string{"a"},
		"i":  []int{1},
		"i6": []int64{2},
		"f":  []float64{1.5},
		"b":  []bool{true},
		"m":  map[string]string{"k": "v"},
		"mi": map[int]any{0: []string{"x"}},
		"lm": []map[string]any{{"a": []string{"b"}}},
		"l":  []any{[]string{"c"}},
		"n":  map[string]any{"x": []int{3}},
	}
	out := FromMap(in)
	want := map[string]any{
		"s": []any{"a"}, "i": []any{1}, "i6": []any{int64(2)}, "f": []any{1.5}, "b": []any{true},
		"m": map[string]any{"k": "v"}, "mi": map[string]any{"0": []any{"x"}},
		"lm": []any{map[string]any{"a": []any{"b"}}}, "l": []any{[]any{"c"}},
		"n": map[string]any{"x": []any{3}},
	}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("FromMap = %#v", out)
	}
	plain := map[string]any{"a": "b", "c": []any{1}}
	if got := FromMap(plain); reflect.ValueOf(got).Pointer() != reflect.ValueOf(plain).Pointer() {
		t.Error("already-normalized data should be returned as is")
	}
	if FromMap(nil) == nil {
		t.Error("nil map")
	}
}

func TestValuePatternIsTheRuleKey(t *testing.T) {
	// distinct compares siblings under the rule's pattern; for the key
	// "foo.0.0" under "foo.0.*" the pattern must not be guessed.
	data := map[string]any{"foo": []any{[]any{"a", "a"}}}
	var seen []string
	set := Rules{"foo.0.*": []any{RuleFn(func(v *Value) error {
		seen = append(seen, v.Pattern)
		return nil
	}), "distinct"}}.MustCompile()
	res := set.Validate(t.Context(), data)
	if len(seen) != 2 || seen[0] != "foo.0.*" {
		t.Errorf("patterns = %v", seen)
	}
	if !res.Fails() {
		t.Error("duplicate values under foo.0.* should fail distinct")
	}
}

type namedRule struct{}

func (namedRule) Validate(*Value) error { return errors.New("nope") }
func (namedRule) RuleName() string      { return "any_of" }

func TestRuleNamer(t *testing.T) {
	res := Rules{"x": []any{namedRule{}}}.MustCompile().Validate(t.Context(), map[string]any{"x": "1"})
	if f := res.FailuresFor("x"); len(f) != 1 || f[0].Rule != "any_of" {
		t.Errorf("failures = %v", f)
	}
}

// registerForTest registers a rule for one test and removes it when the
// test ends, so the test can run again (-count) or with other values.
func registerForTest(t *testing.T, def ruleDef) {
	t.Helper()
	registerRule(def)
	forgetRulesAfter(t, def.Name)
}

// forgetRulesAfter removes the named rules when the test ends.
func forgetRulesAfter(t *testing.T, names ...string) {
	t.Cleanup(func() {
		registryMu.Lock()
		defer registryMu.Unlock()
		for _, n := range names {
			delete(registry, normalizeRuleName(n))
		}
	})
}
