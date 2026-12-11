package jsonschema

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func fromJSON(t *testing.T, src string) Type {
	t.Helper()
	typ, err := FromJSON([]byte(src))
	if err != nil {
		t.Fatalf("FromJSON(%s): %v", src, err)
	}
	return typ
}

func wantErr(t *testing.T, src, msg string) {
	t.Helper()
	_, err := FromJSON([]byte(src))
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), msg) {
		t.Errorf("FromJSON(%s) error = %v, want %q", src, err, msg)
	}
}

func TestDeserializeRoundTrip(t *testing.T) {
	// Source: DeserializerTest::test_it_round_trips_a_type_built_with_the_factory
	typ := Object(
		P("name", String().Min(1).Max(50).Pattern("^[a-z]+$").Required()),
		P("age", Integer().Min(0).Max(120).Default(18)),
		P("score", Number().Min(0).Max(100).MultipleOf(0.5)),
		P("active", Boolean().Default(true)),
		P("tags", Array().Items(String().Max(20)).Min(1).Max(5).Unique()),
		P("meta", Object(P("created", String().Format("date-time").Required())).WithoutAdditionalProperties()),
		P("status", String().Enum("draft", "published").Nullable()),
	).Title("User").Description("A user payload")
	want := typ.String()
	back, err := FromSchema(typ.ToSchema())
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := back.(*ObjectType); !ok {
		t.Fatalf("type = %T", back)
	}
	if got := back.String(); got != want {
		t.Errorf("round trip\n got %s\nwant %s", got, want)
	}
}

func TestDeserializeTypes(t *testing.T) {
	// Source: DeserializerTest::test_it_maps_every_supported_type
	for name, want := range map[string]string{
		"object": "*jsonschema.ObjectType", "array": "*jsonschema.ArrayType", "string": "*jsonschema.StringType",
		"integer": "*jsonschema.IntegerType", "number": "*jsonschema.NumberType", "boolean": "*jsonschema.BooleanType",
	} {
		if got := fmt.Sprintf("%T", fromJSON(t, `{"type":"`+name+`"}`)); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
	wantErr(t, `{"type":"date"}`, "unsupported JSON Schema type [date]")
}

func TestDeserializeConstraints(t *testing.T) {
	// Source: DeserializerTest::test_it_applies_string_constraints, integer, number, array
	equalJSON(t, fromJSON(t, `{"type":"string","minLength":2,"maxLength":8,"pattern":"^foo.*$","format":"email"}`),
		m{"type": "string", "minLength": 2, "maxLength": 8, "pattern": "^foo.*$", "format": "email"})
	equalJSON(t, fromJSON(t, `{"type":"integer","minimum":0,"maximum":100,"multipleOf":5}`),
		m{"type": "integer", "minimum": 0, "maximum": 100, "multipleOf": 5})
	num := fromJSON(t, `{"type":"number","minimum":0.5,"maximum":9.9,"multipleOf":0.1}`)
	if got := jsonString(num.ToSchema().ToMap()); got != `{"maximum":9.9,"minimum":0.5,"multipleOf":0.1,"type":"number"}` {
		t.Errorf("number = %s", got)
	}
	equalJSON(t, fromJSON(t, `{"type":"array","items":{"type":"string","maxLength":3},"minItems":1,"maxItems":4,"uniqueItems":true}`),
		m{"type": "array", "minItems": 1, "maxItems": 4, "items": m{"type": "string", "maxLength": 3}, "uniqueItems": true})
	// Numeric strings are numbers, as is_numeric accepts them.
	equalJSON(t, fromJSON(t, `{"type":"integer","minimum":"3"}`), m{"type": "integer", "minimum": 3})
}

func TestDeserializeObjects(t *testing.T) {
	// Source: DeserializerTest::test_it_builds_nested_objects_and_marks_required_children,
	// test_it_preserves_numeric_string_property_names_when_marking_required,
	// test_it_disallows_additional_properties_when_false
	equalJSON(t, fromJSON(t, `{"type":"object","properties":{"name":{"type":"string","minLength":1},"age":{"type":"integer","minimum":0},
		"address":{"type":"object","properties":{"city":{"type":"string"}},"required":["city"]}},"required":["name"]}`), m{
		"type": "object",
		"properties": m{
			"name": m{"type": "string", "minLength": 1}, "age": m{"type": "integer", "minimum": 0},
			"address": m{"type": "object", "properties": m{"city": m{"type": "string"}}, "required": []any{"city"}},
		},
		"required": []any{"name"},
	})
	numeric := fromJSON(t, `{"type":"object","properties":{"1":{"type":"string"},"4":{"type":"string"}},"required":["1","4"]}`)
	if req, _ := numeric.ToSchema().Get("required"); jsonString(req) != `["1","4"]` {
		t.Errorf("required = %s", jsonString(req))
	}
	equalJSON(t, fromJSON(t, `{"type":"object","additionalProperties":false}`), m{"type": "object", "additionalProperties": false})
	wantErr(t, `{"type":"object","properties":{"meta":true}}`, "unable to represent the schema for property [meta]; boolean schemas are not supported")
}

func TestDeserializeNullable(t *testing.T) {
	// Source: DeserializerTest::test_it_normalizes_nullable_from_a_type_array, ..._any_of_null_branch, ..._one_of_null_branch
	s := fromJSON(t, `{"type":["string","null"],"minLength":1}`)
	if _, ok := s.(*StringType); !ok {
		t.Fatalf("type = %T", s)
	}
	equalJSON(t, s, m{"type": []any{"string", "null"}, "minLength": 1})
	equalJSON(t, fromJSON(t, `{"title":"Nickname","anyOf":[{"type":"string","minLength":1},{"type":"null"}]}`),
		m{"title": "Nickname", "minLength": 1, "type": []any{"string", "null"}})
	i := fromJSON(t, `{"oneOf":[{"type":"null"},{"type":"integer","minimum":0}]}`)
	if _, ok := i.(*IntegerType); !ok {
		t.Fatalf("type = %T", i)
	}
	equalJSON(t, i, m{"minimum": 0, "type": []any{"integer", "null"}})
	wantErr(t, `{"type":"integer","anyOf":[{"type":"string","minLength":3},{"type":"null"}]}`, `conflicting [type] between a "anyOf" branch and its sibling keys`)
	wantErr(t, `{"oneOf":[{"type":"string"},{"type":"integer"}]}`, `only a nullable "oneOf" (a single schema plus a "null" branch) is supported`)
	// A sibling equal to the branch's value is no conflict.
	equalJSON(t, fromJSON(t, `{"type":"string","oneOf":[{"type":"string"},{"type":["null"]}]}`), m{"type": []any{"string", "null"}})
}

func TestDeserializeRefs(t *testing.T) {
	// Source: DeserializerTest ref cases
	equalJSON(t, fromJSON(t, `{"type":"object","properties":{"author":{"$ref":"#/$defs/User"}},"required":["author"],
		"$defs":{"User":{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}}}`), m{
		"type":       "object",
		"properties": m{"author": m{"type": "object", "properties": m{"name": m{"type": "string"}}, "required": []any{"name"}}},
		"required":   []any{"author"},
	})
	tag := fromJSON(t, `{"$ref":"#/definitions/Tag","definitions":{"Tag":{"type":"string","minLength":1}}}`)
	if _, ok := tag.(*StringType); !ok {
		t.Fatalf("type = %T", tag)
	}
	equalJSON(t, tag, m{"type": "string", "minLength": 1})
	equalJSON(t, fromJSON(t, `{"type":"object","properties":{"handle":{"$ref":"#/$defs/Name","description":"Overridden description"}},
		"$defs":{"Name":{"type":"string","description":"Original description","minLength":1}}}`), m{
		"type": "object", "properties": m{"handle": m{"description": "Overridden description", "minLength": 1, "type": "string"}},
	})
	equalJSON(t, fromJSON(t, `{"type":"object","properties":{"home":{"$ref":"#/$defs/address"},"work":{"$ref":"#/$defs/address"}},
		"$defs":{"address":{"type":"object","properties":{"city":{"type":"string"}}}}}`), m{
		"type": "object", "properties": m{
			"home": m{"type": "object", "properties": m{"city": m{"type": "string"}}},
			"work": m{"type": "object", "properties": m{"city": m{"type": "string"}}},
		},
	})
	// JSON Pointer escapes: ~1 is "/", ~0 is "~", and percent-encoding.
	equalJSON(t, fromJSON(t, `{"$ref":"#/$defs/a~1b~0c%20d","$defs":{"a/b~c d":{"type":"boolean"}}}`), m{"type": "boolean"})

	wantErr(t, `{"$ref":"#/$defs/Missing","$defs":{}}`, "unable to resolve JSON Schema $ref [#/$defs/Missing]")
	wantErr(t, `{"$ref":"https://example.com/user.json"}`, "unable to resolve non-local JSON Schema $ref [https://example.com/user.json]")
	wantErr(t, `{"$ref":"#/$defs/x","$defs":{"x":3}}`, "the JSON Schema $ref [#/$defs/x] does not point to a schema")
	wantErr(t, `{"type":"object","properties":{"children":{"type":"array","items":{"$ref":"#/$defs/node"}}},
		"$defs":{"node":{"type":"object","properties":{"children":{"type":"array","items":{"$ref":"#/$defs/node"}}}}}}`,
		"circular JSON Schema $ref [#/$defs/node] detected")
	wantErr(t, `{"$ref":"#"}`, "circular JSON Schema $ref [#] detected")
}

func refChain(n int) string {
	defs := NewSchema()
	for i := range n {
		defs.Set(fmt.Sprintf("d%d", i), NewSchema().Set("$ref", fmt.Sprintf("#/$defs/d%d", i+1)))
	}
	defs.Set(fmt.Sprintf("d%d", n), NewSchema().Set("type", "object"))
	return string(must(NewSchema().Set("$defs", defs).Set("$ref", "#/$defs/d0").MarshalJSON()))
}

func TestDeserializeRefDepth(t *testing.T) {
	// Source: DeserializerTest::test_it_throws_for_unbounded_ref_chain, test_it_allows_deep_but_bounded_ref_chains
	wantErr(t, refChain(100), `the JSON Schema nests "$ref" beyond [64] levels`)
	if _, ok := fromJSON(t, refChain(60)).(*ObjectType); !ok {
		t.Error("a 60-ref chain should resolve to the object")
	}
}

func TestDeserializeInference(t *testing.T) {
	// Source: DeserializerTest::test_it_infers_object_type_from_properties, ..._array_type_from_items,
	// ..._scalar_type_from_a_homogeneous_enum, test_it_throws_when_the_type_cannot_be_determined
	for src, want := range map[string]string{
		`{"properties":{"name":{"type":"string"}}}`: "*jsonschema.ObjectType",
		`{"required":["a"]}`:                        "*jsonschema.ObjectType",
		`{"items":{"type":"integer"}}`:              "*jsonschema.ArrayType",
		`{"uniqueItems":true}`:                      "*jsonschema.ArrayType",
		`{"enum":["draft","published"]}`:            "*jsonschema.StringType",
		`{"enum":[1,2,3]}`:                          "*jsonschema.IntegerType",
		`{"enum":[1,2.5,3]}`:                        "*jsonschema.NumberType",
		`{"enum":[true,false]}`:                     "*jsonschema.BooleanType",
		`{"pattern":"x"}`:                           "*jsonschema.StringType",
		`{"maximum":3}`:                             "*jsonschema.NumberType",
	} {
		if got := fmt.Sprintf("%T", fromJSON(t, src)); got != want {
			t.Errorf("%s: %s, want %s", src, got, want)
		}
	}
	equalJSON(t, fromJSON(t, `{"items":{"type":"integer"}}`), m{"type": "array", "items": m{"type": "integer"}})
	wantErr(t, `{"title":"Mystery"}`, "unable to determine the JSON Schema type for the given schema")
	wantErr(t, `{"enum":["a",1]}`, "unable to determine the JSON Schema type")
	wantErr(t, `{"enum":[["a"]]}`, "unable to determine the JSON Schema type")
}

func TestDeserializeEnumDefaultAndUnknownKeywords(t *testing.T) {
	// Source: DeserializerTest::test_it_applies_enum_and_default, test_it_ignores_unknown_keywords, test_it_throws_for_a_null_default
	equalJSON(t, fromJSON(t, `{"type":"string","enum":["draft","published"],"default":"draft"}`),
		m{"type": "string", "default": "draft", "enum": []any{"draft", "published"}})
	equalJSON(t, fromJSON(t, `{"type":"string","minLength":1,"$schema":"https://json-schema.org/draft/2020-12/schema","$comment":"ignore me","readOnly":true,"contentEncoding":"base64"}`),
		m{"type": "string", "minLength": 1})
	wantErr(t, `{"type":"string","default":null}`, "a null JSON Schema [default] is not supported")
}

func TestDeserializeUnions(t *testing.T) {
	// Source: DeserializerTest union and anyOf cases
	u, ok := fromJSON(t, `{"type":["string","number","boolean"]}`).(*UnionType)
	if !ok || strings.Join(u.Types(), ",") != "string,number,boolean" {
		t.Fatalf("union = %v", u)
	}
	equalJSON(t, u, m{"type": []any{"string", "number", "boolean"}})
	nu := fromJSON(t, `{"type":["string","number","null"]}`).(*UnionType)
	if strings.Join(nu.Types(), ",") != "string,number" {
		t.Errorf("types = %v", nu.Types())
	}
	equalJSON(t, nu, m{"type": []any{"string", "number", "null"}})
	equalJSON(t, fromJSON(t, `{"type":["string","null"]}`), m{"type": []any{"string", "null"}})
	if got := fromJSON(t, `{"type":["number","string","number","boolean","string"]}`).(*UnionType).Types(); strings.Join(got, ",") != "number,string,boolean" {
		t.Errorf("dedupe = %v", got)
	}
	equalJSON(t, fromJSON(t, `{"type":"object","properties":{"value":{"type":["string","number"]}}}`),
		m{"type": "object", "properties": m{"value": m{"type": []any{"string", "number"}}}})
	equalJSON(t, fromJSON(t, `{"type":"array","items":{"type":["string","integer","null"]}}`),
		m{"type": "array", "items": m{"type": []any{"string", "integer", "null"}}})
	equalJSON(t, fromJSON(t, `{"title":"Identifier","anyOf":[{"type":"string"},{"type":"integer"}]}`),
		m{"title": "Identifier", "anyOf": []any{m{"type": "string"}, m{"type": "integer"}}})
	equalJSON(t, fromJSON(t, `{"anyOf":[{"type":"string"},{"type":"integer"},{"type":"null"}]}`),
		m{"anyOf": []any{m{"type": "string"}, m{"type": "integer"}, m{"type": "null"}}})
	equalJSON(t, fromJSON(t, `{"type":"object","properties":{"value":{"anyOf":[{"type":"string"},{"type":"integer"}]}},"required":["value"]}`),
		m{"type": "object", "properties": m{"value": m{"anyOf": []any{m{"type": "string"}, m{"type": "integer"}}}}, "required": []any{"value"}})
	wantErr(t, `{"type":["string","wat"]}`, "unsupported JSON Schema type [wat] in a multi-type union")
	wantErr(t, `{"type":["string",123]}`, "unsupported JSON Schema type [123] in a multi-type union")
	wantErr(t, `{"type":["array","string"],"items":{"type":"integer"}}`, "type-specific keywords [items] are not supported on a multi-type JSON Schema union")
	wantErr(t, `{"anyOf":[true,{"type":"string"}]}`, "boolean schemas are not supported")
}

func TestDeserializeErrors(t *testing.T) {
	// Source: DeserializerTest::test_it_throws_for_a_non_numeric_numeric_constraint,
	// test_it_throws_for_a_non_integer_integer_constraint, test_it_throws_for_tuple_items
	wantErr(t, `{"type":"number","minimum":"oops"}`, "the JSON Schema [minimum] constraint must be a number")
	wantErr(t, `{"type":"integer","minimum":"oops"}`, "the JSON Schema [minimum] constraint must be a number")
	wantErr(t, `{"type":"integer","minimum":1.9}`, "the JSON Schema integer constraint [1.9] must be an integer")
	wantErr(t, `{"type":"array","items":[{"type":"string"},{"type":"integer"}]}`, `tuple and boolean JSON Schema "items" are not supported`)
	equalJSON(t, fromJSON(t, `{"type":"array","items":[]}`), m{"type": "array"})
	wantErr(t, `[1]`, "the schema must be a JSON object")
	wantErr(t, `{"type":"string"} {}`, "trailing data")
	wantErr(t, `{"type":`, "invalid schema")
}

func TestDeserializeNodeLimit(t *testing.T) {
	// Source: JsonSchema::MAX_NODES in the Deserializer
	props := NewSchema()
	for i := range MaxNodes {
		props.Set(fmt.Sprintf("p%d", i), NewSchema().Set("type", "string"))
	}
	if _, err := FromSchema(NewSchema().Set("type", "object").Set("properties", props)); !errors.Is(err, ErrInvalid) ||
		!strings.Contains(err.Error(), "it expands beyond [20000] fragments") {
		t.Errorf("err = %v", err)
	}
}

func TestFromMap(t *testing.T) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(`{"type":"object","properties":{"b":{"type":"integer","minimum":1},"a":{"type":"number","minimum":0.5}},"required":["b"]}`), &raw); err != nil {
		t.Fatal(err)
	}
	typ, err := FromMap(raw)
	if err != nil {
		t.Fatal(err)
	}
	// Properties are sorted; whole numbers come back as integers.
	if got := string(must(typ.MarshalJSON())); got != `{"properties":{"a":{"minimum":0.5,"type":"number"},"b":{"minimum":1,"type":"integer"}},"type":"object","required":["b"]}` {
		t.Errorf("FromMap = %s", got)
	}
}

func TestCoercions(t *testing.T) {
	// PHP's casts of keyword values in the Deserializer.
	equalJSON(t, fromJSON(t, `{"type":"array","minItems":"2","maxItems":true,"uniqueItems":"0"}`), m{"type": "array", "minItems": 2, "maxItems": 1})
	equalJSON(t, fromJSON(t, `{"type":"array","uniqueItems":1}`), m{"type": "array", "uniqueItems": true})
	equalJSON(t, fromJSON(t, `{"type":"string","title":5,"description":true,"pattern":1.5}`), m{"type": "string", "title": "5", "description": "1", "pattern": "1.5"})
	for _, c := range []struct {
		v    any
		want bool
	}{{nil, false}, {"", false}, {"0", false}, {"x", true}, {[]any{}, false}, {[]any{1}, true}, {NewSchema(), false}, {int64(0), false}, {2.5, true}} {
		if got := truthy(c.v); got != c.want {
			t.Errorf("truthy(%v) = %v", c.v, got)
		}
	}
	if stringValue(false) != "" || stringValue(int64(4)) != "4" || stringValue(2.5) != "2.5" || stringValue([]int{1}) != "[1]" {
		t.Error("stringValue")
	}
	if intValue("x") != 0 || intValue(false) != 0 {
		t.Error("intValue")
	}
}
