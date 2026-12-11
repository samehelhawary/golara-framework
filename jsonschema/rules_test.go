package jsonschema

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/validation"
)

// schemaOf is the source test's schema(): an object of props, serialized.
func schemaOf(props ...Property) *Schema { return Object(props...).ToSchema() }

// strict is the source test's strict(): additionalProperties false on every
// nested object.
func strict(s *Schema) *Schema {
	s = s.Clone()
	isObject := s.vals["type"] == "object"
	if list, ok := s.vals["type"].([]any); ok {
		for _, v := range list {
			isObject = isObject || v == "object"
		}
	}
	if isObject {
		s.Set("additionalProperties", false)
		if props, ok := s.vals["properties"].(*Schema); ok {
			np := NewSchema()
			for _, k := range props.keys {
				np.Set(k, strict(props.vals[k].(*Schema)))
			}
			s.Set("properties", np)
		}
	}
	if items, ok := s.vals["items"].(*Schema); ok {
		s.Set("items", strict(items))
	}
	if list, ok := s.vals["anyOf"].([]any); ok {
		out := make([]any, len(list))
		for i, b := range list {
			out[i] = strict(b.(*Schema))
		}
		s.Set("anyOf", out)
	}
	return s
}

func validate(t *testing.T, s *Schema, data map[string]any) *validation.Result {
	t.Helper()
	rules, err := RulesFromSchema(s)
	if err != nil {
		t.Fatal(err)
	}
	set, err := rules.Compile()
	if err != nil {
		t.Fatalf("compile %v: %v", rules, err)
	}
	return set.Validate(context.Background(), data)
}

func passes(t *testing.T, s *Schema, data map[string]any) bool {
	t.Helper()
	return validate(t, s, data).Passes()
}

func TestRulesSchemaCases(t *testing.T) {
	// Source: ValidationRulesTest::test_a_value_passes_or_fails_the_schema_it_was_declared_with
	city := func() *ObjectType { return Object(P("city", String().Required())) }
	cases := []struct {
		name  string
		props []Property
		data  map[string]any
		pass  bool
	}{
		{"required present", []Property{P("name", String().Required())}, m{"name": "Taylor"}, true},
		{"required missing", []Property{P("name", String().Required())}, m{}, false},
		{"required null", []Property{P("name", String().Required())}, m{"name": nil}, false},
		{"optional missing", []Property{P("name", String())}, m{}, true},
		{"nullable null", []Property{P("name", String().Nullable().Required())}, m{"name": nil}, true},
		{"string given integer", []Property{P("name", String().Required())}, m{"name": 5}, false},
		{"string too long", []Property{P("name", String().Max(3).Required())}, m{"name": "Taylor"}, false},
		{"string off pattern", []Property{P("code", String().Pattern("^[A-Z]{3}$").Required())}, m{"code": "ab/"}, false},
		{"string on pattern", []Property{P("code", String().Pattern("^[A-Z]{3}$").Required())}, m{"code": "LIS"}, true},
		{"string on an escaped slash pattern", []Property{P("path", String().Pattern(`^a\/b$`).Required())}, m{"path": "a/b"}, true},
		{"date-time in RFC 3339", []Property{P("at", String().Format("date-time").Required())}, m{"at": "2026-11-06T10:30:00.250+05:30"}, true},
		{"date-time in UTC", []Property{P("at", String().Format("date-time").Required())}, m{"at": "2026-11-06T10:30:00Z"}, true},
		{"date-time as a relative phrase", []Property{P("at", String().Format("date-time").Required())}, m{"at": "tomorrow"}, false},
		{"date-time on an impossible day", []Property{P("at", String().Format("date-time").Required())}, m{"at": "2026-02-30T10:30:00Z"}, false},
		{"email format", []Property{P("email", String().Format("email").Required())}, m{"email": "not-an-email"}, false},
		{"enum outside", []Property{P("plan", String().Enum("Basic", "Pro").Required())}, m{"plan": "Gold"}, false},
		{"enum inside", []Property{P("plan", String().Enum("Basic", "Pro").Required())}, m{"plan": "Pro"}, true},
		{"integer below minimum", []Property{P("seats", Integer().Min(1).Required())}, m{"seats": 0}, false},
		{"integer given float", []Property{P("seats", Integer().Required())}, m{"seats": 1.5}, false},
		{"integer given numeric string", []Property{P("seats", Integer().Required())}, m{"seats": "5"}, true},
		{"number given numeric string", []Property{P("ratio", Number().Required())}, m{"ratio": "0.5"}, true},
		{"boolean given string", []Property{P("agree", Boolean().Required())}, m{"agree": "1"}, true},
		{"number above maximum", []Property{P("ratio", Number().Max(1).Required())}, m{"ratio": 1.5}, false},
		{"boolean false", []Property{P("agree", Boolean().Required())}, m{"agree": false}, true},
		{"array too many items", []Property{P("tags", Array().Items(String()).Max(1).Required())}, m{"tags": []any{"a", "b"}}, false},
		{"array with a bad item", []Property{P("tags", Array().Items(String().Enum("a", "b")).Required())}, m{"tags": []any{"a", "c"}}, false},
		{"array given an object", []Property{P("tags", Array().Items(String()).Required())}, m{"tags": m{"x": "a"}}, false},
		{"array with duplicates", []Property{P("tags", Array().Items(String()).Unique().Required())}, m{"tags": []any{"a", "a"}}, false},
		{"object missing a nested key", []Property{P("address", city().Required())}, m{"address": m{}}, false},
		{"object with an unknown key", []Property{P("address", city().Required())}, m{"address": m{"city": "Lisbon", "admin": true}}, false},
		{"optional empty string", []Property{P("note", String().Enum("a", "b"))}, m{"note": ""}, false},
		{"empty string item", []Property{P("tags", Array().Items(String()).Required())}, m{"tags": []any{""}}, false},
		{"optional nullable null", []Property{P("note", String().Nullable())}, m{"note": nil}, true},
		{"optional empty array", []Property{P("tags", Array().Items(String()))}, m{"tags": []any{}}, true},
		{"object valid", []Property{P("address", city().Required())}, m{"address": m{"city": "Lisbon"}}, true},
		{"required empty array", []Property{P("tags", Array().Items(String()).Required())}, m{"tags": []any{}}, false},
		{"required empty object", []Property{P("meta", Object().Required())}, m{"meta": m{}}, false},
		{"empty object given a key", []Property{P("meta", Object().Required())}, m{"meta": m{"admin": true}}, false},
		{"optional object missing with a required key", []Property{P("address", city())}, m{}, true},
		{"optional object given with a missing key", []Property{P("address", city())}, m{"address": m{}}, false},
		{"nullable object null with a required key", []Property{P("address", city().Nullable().Required())}, m{"address": nil}, true},
		{"required nested key given null", []Property{P("address", city().Required())}, m{"address": m{"city": nil}}, false},
		{"required nested key given an empty string", []Property{P("address", city().Required())}, m{"address": m{"city": ""}}, false},
		{"required nested key given an empty array", []Property{P("order", Object(P("tags", Array().Items(String()).Required())).Required())}, m{"order": m{"tags": []any{}}}, false},
		{"nullable nested key given null", []Property{P("address", Object(P("city", String().Nullable().Required())).Required())}, m{"address": m{"city": nil}}, true},
		{"nullable nested key missing", []Property{P("address", Object(P("city", String().Nullable().Required())).Required())}, m{"address": m{"zip": "1000"}}, false},
		{"optional array of objects missing a required key", []Property{P("people", Array().Items(Object(P("age", Integer().Required()))))}, m{"people": []any{m{"age": 1}, m{}}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := passes(t, strict(schemaOf(c.props...)), c.data); got != c.pass {
				rules, _ := RulesFromSchema(strict(schemaOf(c.props...)))
				t.Errorf("passes = %v, want %v (rules %v, errors %v)", got, c.pass, rules, validate(t, strict(schemaOf(c.props...)), c.data).Messages())
			}
		})
	}
}

func check(t *testing.T, s *Schema, cases ...any) {
	t.Helper()
	for i := 0; i < len(cases); i += 2 {
		data, want := cases[i].(map[string]any), cases[i+1].(bool)
		if got := passes(t, s, data); got != want {
			t.Errorf("%v: passes = %v, want %v (%v)", data, got, want, validate(t, s, data).Messages())
		}
	}
}

func TestRulesAnyOfAndUnions(t *testing.T) {
	// Source: ValidationRulesTest::test_an_any_of_value_passes_when_any_branch_matches,
	// test_a_multi_type_union_passes_any_of_its_types, test_an_any_of_value_must_also_pass_a_sibling_enum,
	// test_nullable_any_of_accepts_null, test_any_of_branch_checks_nested_objects,
	// test_nullable_union_accepts_null, test_union_applies_type_keywords_to_each_branch
	check(t, schemaOf(P("plan", AnyOf(String().Enum("Basic", "Pro"), Integer()).Required())),
		m{"plan": "Pro"}, true, m{"plan": 3}, true, m{"plan": "Gold"}, false, m{"plan": nil}, false)
	check(t, schemaOf(P("id", MustUnion("string", "integer").Required())),
		m{"id": "abc"}, true, m{"id": 7}, true, m{"id": []any{"a"}}, false)
	check(t, schemaOf(P("v", AnyOf(String(), Integer()).Enum("allowed", 7).Required())),
		m{"v": "allowed"}, true, m{"v": 7}, true, m{"v": "other"}, false)
	check(t, schemaOf(P("plan", AnyOf(String(), Integer()).Nullable().Required())),
		m{"plan": nil}, true, m{"plan": "Pro"}, true, m{"plan": []any{"a"}}, false, m{}, false)
	check(t, schemaOf(P("target", AnyOf(
		Object(P("url", String().Format("url").Required())),
		Object(P("email", String().Format("email").Required())),
	).Required())), m{"target": m{"email": "taylor@laravel.com"}}, true, m{"target": m{"email": "nope"}}, false)
	check(t, schemaOf(P("id", MustUnion("string", "integer", "null").Required())),
		m{"id": nil}, true, m{"id": 7}, true, m{"id": []any{"a"}}, false)
	check(t, schemaOf(P("id", MustUnion("string", "integer").Enum("a", 1).Required())),
		m{"id": "a"}, true, m{"id": 1}, true, m{"id": "b"}, false)
}

func TestRulesAnyOfMessage(t *testing.T) {
	// Source: ValidationRulesTest::test_an_any_of_failure_uses_the_any_of_translation
	r := validate(t, schemaOf(P("v", AnyOf(String(), Integer()).Required())), m{"v": []any{"a"}})
	if got := r.FailuresFor("v"); len(got) != 1 || got[0].Rule != "any_of" {
		t.Errorf("failures = %v", got)
	}
	if got := r.Messages()["v"]; len(got) != 1 || got[0] != "The v field is invalid." {
		t.Errorf("messages = %v", got)
	}
}

func TestRulesKeysAndNames(t *testing.T) {
	// Source: ValidationRulesTest::test_it_keys_nested_rules_in_dot_notation,
	// test_numeric_property_names_keep_their_own_rules, test_it_accepts_a_type
	rules, err := Rules(Object(P("address", Object(P("city", String()))), P("tags", Array().Items(String()))))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, f := range rules {
		keys = append(keys, f.Attribute)
	}
	if strings.Join(keys, ",") != "address,address.city,tags,tags.*" {
		t.Errorf("keys = %v", keys)
	}
	check(t, schemaOf(P("1", String()), P("2", Integer().Required())), m{"2": "x"}, false, m{"2": 7}, true)
	set := MustRules(Object(P("name", String().Required()))).Compile
	s, err := set()
	if err != nil {
		t.Fatal(err)
	}
	if !s.Validate(context.Background(), m{"name": "Taylor"}).Passes() || s.Validate(context.Background(), m{}).Passes() {
		t.Error("rules from a type")
	}
	// A property name with a dot cannot become an attribute (the source
	// escapes it; the engine has no escapes).
	if _, err := Rules(Object(P("v1.0", Integer().Required()))); !errors.Is(err, ErrInvalid) {
		t.Errorf("dotted name err = %v", err)
	}
}

func TestRulesPatterns(t *testing.T) {
	// Source: ValidationRulesTest pattern cases
	check(t, schemaOf(P("path", String().Pattern(`^a\/b$`).Required())), m{"path": "a/b"}, true, m{"path": `a\/b`}, false)
	check(t, schemaOf(P("path", String().Pattern(`^a\\/b$`).Required())), m{"path": `a\/b`}, true, m{"path": "a/b"}, false)
	check(t, schemaOf(P("path", String().Pattern(`^a/b/c$`).Required())), m{"path": "a/b/c"}, true, m{"path": "a-b-c"}, false)
	for in, want := range map[string]string{`a/b`: `a\/b`, `a\/b`: `a\/b`, `a\\/b`: `a\\\/b`, `/`: `\/`} {
		if got := escapeDelimiter(in); got != want {
			t.Errorf("escapeDelimiter(%s) = %s, want %s", in, got, want)
		}
	}
}

func TestRulesBoundsAndFormats(t *testing.T) {
	// Source: ValidationRulesTest bound and format cases
	check(t, schemaOf(P("name", String().Min(3).Required())), m{"name": "abc"}, true, m{"name": "ab"}, false)
	check(t, schemaOf(P("ratio", Number().Min(0.5).Required())), m{"ratio": 0.5}, true, m{"ratio": 0.4}, false)
	check(t, schemaOf(P("seats", Integer().Max(10).Required())), m{"seats": 10}, true, m{"seats": 11}, false)
	check(t, schemaOf(P("seats", Integer().MultipleOf(5).Required())), m{"seats": 15}, true, m{"seats": 12}, false)
	check(t, schemaOf(P("price", Number().MultipleOf(0.25).Required())), m{"price": 1.75}, true, m{"price": 1.8}, false)
	check(t, schemaOf(P("tags", Array().Items(String()).Min(2).Required())), m{"tags": []any{"a", "b"}}, true, m{"tags": []any{"a"}}, false)
	check(t, schemaOf(P("size", Integer().Enum(1, 2, 3).Required())), m{"size": 2}, true, m{"size": 4}, false)
	check(t, schemaOf(P("id", String().Format("uuid").Required())), m{"id": "3c8ff5cb-4bc1-457b-a477-1833c477b254"}, true, m{"id": "not-a-uuid"}, false)
	for _, f := range []string{"uri", "url"} {
		check(t, schemaOf(P("link", String().Format(f).Required())), m{"link": "https://laravel.com"}, true, m{"link": "laravel"}, false)
	}
	check(t, schemaOf(P("email", String().Format("email").Required())), m{"email": "taylor@laravel.com"}, true)
	check(t, schemaOf(P("on", String().Format("date").Required())),
		m{"on": "2026-11-06"}, true, m{"on": "2026-02-30"}, false, m{"on": "06/11/2026"}, false, m{"on": "2026-11-06T10:30:00Z"}, false)
	check(t, schemaOf(P("host", String().Format("hostname").Required())), m{"host": "not a hostname"}, true)

	price := schemaOf(P("price", Number().Required()))
	p := price.vals["properties"].(*Schema).vals["price"].(*Schema)
	p.Set("exclusiveMinimum", int64(0)).Set("exclusiveMaximum", int64(100))
	check(t, price, m{"price": 0.01}, true, m{"price": 99}, true, m{"price": 0}, false, m{"price": 100}, false, m{"price": -5}, false)
}

func TestRulesAnnotationsAndPresence(t *testing.T) {
	// Source: ValidationRulesTest::test_annotations_add_no_rules, test_required_nullable_rejects_missing_and_empty_string,
	// test_optional_nullable_rejects_empty_string, test_optional_value_rejects_null
	s := schemaOf(P("name", String().Title("Name").Description("The name.").Default("Taylor")))
	s.vals["properties"].(*Schema).vals["name"].(*Schema).Set("examples", []any{"Taylor"})
	check(t, s, m{}, true, m{"name": "Abigail"}, true, m{"name": 5}, false)
	check(t, schemaOf(P("note", String().Nullable().Required())), m{}, false, m{"note": ""}, false, m{"note": "text"}, true)
	check(t, schemaOf(P("note", String().Nullable())), m{"note": ""}, false, m{}, true)
	check(t, schemaOf(P("note", String())), m{"note": nil}, false)
}

func TestRulesObjects(t *testing.T) {
	// Source: ValidationRulesTest::test_nested_object_allows_unknown_keys_unless_additional_properties_is_false,
	// test_array_items_are_checked_against_nested_object_schemas
	data := m{"address": m{"city": "Lisbon", "admin": true}}
	check(t, schemaOf(P("address", Object(P("city", String().Required())).Required())), data, true)
	check(t, schemaOf(P("address", Object(P("city", String().Required())).WithoutAdditionalProperties().Required())), data, false)
	check(t, schemaOf(P("people", Array().Items(Object(P("age", Integer().Min(0).Required()))).Required())),
		m{"people": []any{m{"age": 1}, m{"age": 2}}}, true, m{"people": []any{m{"age": 1}, m{"age": -1}}}, false)
}

func TestRulesUniqueAndEnums(t *testing.T) {
	// Source: ValidationRulesTest unique and enum cases
	check(t, schemaOf(P("rows", Array().Items(Object(P("a", Integer()))).Unique().Required())),
		m{"rows": []any{m{"a": 1}, m{"a": 1}}}, false, m{"rows": []any{m{"a": 1}, m{"a": 2}}}, true)
	check(t, schemaOf(P("point", Object().Enum(m{"x": 1, "y": 2}).Required())),
		m{"point": m{"y": 2, "x": 1}}, true, m{"point": m{"x": 1, "y": 3}}, false)
	check(t, schemaOf(P("tags", Array().Items(String()).Unique().Required())), m{"tags": []any{"a", "b"}}, true)
	check(t, schemaOf(P("codes", Array().Items(String()).Unique().Required())),
		m{"codes": []any{"1", "01"}}, true, m{"codes": []any{"1e3", "1000"}}, true, m{"codes": []any{"01", "01"}}, false)

	rows := fromJSONSchema(t, `{"type":"object","properties":{"rows":{"type":"array","items":{"type":"object"},"uniqueItems":true}},"required":["rows"]}`)
	check(t, rows, m{"rows": []any{m{"code": "1"}, m{"code": "01"}}}, true, m{"rows": []any{m{"code": "7"}, m{"code": 7}}}, true,
		m{"rows": []any{m{"a": 1, "b": 2}, m{"b": 2, "a": 1}}}, false)

	size := fromJSONSchema(t, `{"type":"object","properties":{"size":{"enum":[[10,20],{"w":"1","h":"2"}]}},"required":["size"]}`)
	check(t, size, m{"size": []any{10, 20}}, true, m{"size": m{"h": "2", "w": "1"}}, true, m{"size": true}, false, m{"size": m{"w": "01", "h": "2.0"}}, false)

	filter := fromJSONSchema(t, `{"type":"object","properties":{"filter":{"enum":[["all"],true,0,1]}},"required":["filter"]}`)
	check(t, filter, m{"filter": []any{"all"}}, true, m{"filter": true}, true, m{"filter": 0}, true, m{"filter": 1}, true,
		m{"filter": "anything"}, false, m{"filter": "01"}, false, m{"filter": "1"}, false, m{"filter": false}, false)
}

func fromJSONSchema(t *testing.T, src string) *Schema {
	t.Helper()
	s, err := DecodeSchema([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRulesNodeLimit(t *testing.T) {
	// Source: ValidationRulesTest::test_a_schema_within_the_node_limit_builds_rules, test_a_schema_beyond_the_node_limit_is_refused
	props := func(n int) *Schema {
		p := NewSchema()
		for i := range n {
			p.Set(fmt.Sprint(i), NewSchema().Set("type", "string"))
		}
		return NewSchema().Set("type", "object").Set("properties", p)
	}
	rules, err := RulesFromSchema(props(MaxNodes))
	if err != nil || len(rules) != MaxNodes {
		t.Fatalf("len = %d, %v", len(rules), err)
	}
	if _, err := RulesFromSchema(props(MaxNodes + 1)); !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "it expands beyond [20000] fragments") {
		t.Errorf("err = %v", err)
	}
}

func TestRulesFromMap(t *testing.T) {
	rules, err := RulesFromMap(m{"type": "object", "properties": m{"n": m{"type": "integer", "minimum": float64(2)}}, "required": []any{"n"}})
	if err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(rules[0].Rules); got != "[required integer min:2]" {
		t.Errorf("rules = %s", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustRules should panic")
		}
	}()
	MustRules(Object(P("a.b", String())))
}

func TestRulesBadInput(t *testing.T) {
	for _, src := range []string{
		`{"type":"object","properties":{"a":true}}`,
		`{"type":"object","properties":{"a":{"type":"array","items":[{"type":"string"}]}}}`,
		`{"type":"object","properties":{"a":{"anyOf":[true]}}}`,
	} {
		if _, err := RulesFromSchema(fromJSONSchema(t, src)); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: err = %v", src, err)
		}
	}
}
