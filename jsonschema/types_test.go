package jsonschema

import (
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
)

// equalJSON is assertEquals over arrays: key order is ignored.
func equalJSON(t *testing.T, got Type, want map[string]any) {
	t.Helper()
	g, err := json.Marshal(got.ToSchema().ToMap())
	if err != nil {
		t.Fatal(err)
	}
	w, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if string(g) != string(w) {
		t.Errorf("schema\n got %s\nwant %s", g, w)
	}
}

type m = map[string]any

func TestObjectType(t *testing.T) {
	// Source: ObjectTypeTest
	equalJSON(t, Object().Title("Payload"), m{"type": "object", "title": "Payload"})

	equalJSON(t, Object(
		P("age-a", Integer().Min(0).Required()),
		P("age-b", Integer().Default(30).Max(45)),
	).Description("Root object"), m{
		"type": "object", "description": "Root object",
		"properties": m{
			"age-a": m{"type": "integer", "minimum": 0},
			"age-b": m{"type": "integer", "default": 30, "maximum": 45},
		},
		"required": []any{"age-a"},
	})

	numeric := Object(P("1", String().Required()), P("4", String().Required())).ToSchema()
	if req, _ := numeric.Get("required"); jsonString(req) != `["1","4"]` {
		t.Errorf("numeric required = %s", jsonString(req))
	}

	equalJSON(t, Object().Default(m{"age": 1}).WithoutAdditionalProperties(),
		m{"type": "object", "default": m{"age": 1}, "additionalProperties": false})

	equalJSON(t, Object().Enum(m{"a": 1}, m{"a": 2}),
		m{"type": "object", "enum": []any{m{"a": 1}, m{"a": 2}}})

	o := Object().Property("a", String()).Property("b", Integer()).Property("a", Boolean())
	if ps := o.Properties(); len(ps) != 2 || ps[0].Name != "a" {
		t.Fatalf("properties = %v", ps)
	}
	if _, ok := o.Properties()[0].Type.(*BooleanType); !ok {
		t.Error("Property should replace an existing property in place")
	}
}

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestStringType(t *testing.T) {
	// Source: StringTypeTest
	equalJSON(t, String().Min(5).Description("User name"), m{"type": "string", "description": "User name", "minLength": 5})
	equalJSON(t, String().Max(10).Description("User name"), m{"type": "string", "description": "User name", "maxLength": 10})
	equalJSON(t, String().Pattern("^[a-z]+$"), m{"type": "string", "pattern": "^[a-z]+$"})
	equalJSON(t, String().Format("email"), m{"type": "string", "format": "email"})
	equalJSON(t, String().Enum("draft", "published"), m{"type": "string", "enum": []any{"draft", "published"}})
}

func TestIntegerType(t *testing.T) {
	// Source: IntegerTypeTest
	equalJSON(t, Integer().Min(5).Title("Age"), m{"type": "integer", "title": "Age", "minimum": 5})
	equalJSON(t, Integer().Max(10), m{"type": "integer", "maximum": 10})
	equalJSON(t, Integer().Default(18), m{"type": "integer", "default": 18})
	equalJSON(t, Integer().MultipleOf(5), m{"type": "integer", "multipleOf": 5})
	equalJSON(t, Integer().Min(0).Max(100).MultipleOf(10), m{"type": "integer", "minimum": 0, "maximum": 100, "multipleOf": 10})
	equalJSON(t, Integer().Enum(1, 2, 3), m{"type": "integer", "enum": []any{1, 2, 3}})
}

func TestNumberType(t *testing.T) {
	// Source: NumberTypeTest
	equalJSON(t, Number().Min(5.5), m{"type": "number", "minimum": 5.5})
	equalJSON(t, Number().Min(5), m{"type": "number", "minimum": 5})
	equalJSON(t, Number().Max(10.75), m{"type": "number", "maximum": 10.75})
	equalJSON(t, Number().Max(10), m{"type": "number", "maximum": 10})
	equalJSON(t, Number().Default(9.99), m{"type": "number", "default": 9.99})
	equalJSON(t, Number().MultipleOf(0.5), m{"type": "number", "multipleOf": 0.5})
	equalJSON(t, Number().MultipleOf(5), m{"type": "number", "multipleOf": 5})
	equalJSON(t, Number().Min(0).Max(10).MultipleOf(2.5), m{"type": "number", "minimum": 0, "maximum": 10, "multipleOf": 2.5})
	equalJSON(t, Number().Enum(1.5, 2.5), m{"type": "number", "enum": []any{1.5, 2.5}})
	if got := Number().Min(5).String(); !strings.Contains(got, `"minimum": 5,`) {
		t.Errorf("a whole bound should print without a fraction: %s", got)
	}
}

func TestBooleanType(t *testing.T) {
	// Source: BooleanTypeTest
	equalJSON(t, Boolean().Title("Active").Description("Is active"), m{"type": "boolean", "title": "Active", "description": "Is active"})
	equalJSON(t, Boolean().Default(true), m{"type": "boolean", "default": true})
	equalJSON(t, Boolean().Default(false), m{"type": "boolean", "default": false})
	equalJSON(t, Boolean().Enum(true, false), m{"type": "boolean", "enum": []any{true, false}})
}

func TestArrayType(t *testing.T) {
	// Source: ArrayTypeTest
	equalJSON(t, Array().Min(1), m{"type": "array", "minItems": 1})
	equalJSON(t, Array().Max(10), m{"type": "array", "maxItems": 10})
	equalJSON(t, Array().Items(String().Max(20)), m{"type": "array", "items": m{"type": "string", "maxLength": 20}})
	equalJSON(t, Array().Default([]any{"a", "b"}), m{"type": "array", "default": []any{"a", "b"}})
	equalJSON(t, Array().Unique(), m{"type": "array", "uniqueItems": true})
	equalJSON(t, Array().Unique().Unique(false), m{"type": "array"})
	equalJSON(t, Array().Min(1).Max(5).Unique(), m{"type": "array", "minItems": 1, "maxItems": 5, "uniqueItems": true})
	equalJSON(t, Array().Enum([]any{1, 2}, []any{3}), m{"type": "array", "enum": []any{[]any{1, 2}, []any{3}}})
}

func TestUnionType(t *testing.T) {
	// Source: UnionTypeTest
	equalJSON(t, MustUnion("string", "integer"), m{"type": []any{"string", "integer"}})
	equalJSON(t, MustUnion("string", "integer").Title("Id").Description("The id."), m{"type": []any{"string", "integer"}, "title": "Id", "description": "The id."})
	equalJSON(t, MustUnion("string", "integer", "string"), m{"type": []any{"string", "integer"}})
	equalJSON(t, MustUnion("string", "integer").Nullable(), m{"type": []any{"string", "integer", "null"}})
	u := MustUnion("string", "null", "integer")
	equalJSON(t, u, m{"type": []any{"string", "integer", "null"}})
	equalJSON(t, u.Nullable(), m{"type": []any{"string", "integer", "null"}})
	if got := u.Types(); len(got) != 2 {
		t.Errorf("Types = %v", got)
	}
	_, err := Union("string", "wat")
	if !errors.Is(err, ErrInvalid) || !strings.Contains(err.Error(), "unsupported JSON Schema type [wat] in a multi-type union") {
		t.Errorf("err = %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustUnion should panic")
		}
	}()
	MustUnion("123")
}

func TestAnyOfType(t *testing.T) {
	// Source: AnyOfTypeTest
	equalJSON(t, AnyOf(String(), Integer()).Description("Either"), m{"description": "Either", "anyOf": []any{m{"type": "string"}, m{"type": "integer"}}})
	equalJSON(t, AnyOf(String()).Nullable(), m{"anyOf": []any{m{"type": "string"}, m{"type": "null"}}})
	equalJSON(t, AnyOf(
		Object(P("type", String().Enum("card").Required())),
		Object(P("type", String().Enum("bank").Required())),
	), m{"anyOf": []any{
		m{"type": "object", "properties": m{"type": m{"type": "string", "enum": []any{"card"}}}, "required": []any{"type"}},
		m{"type": "object", "properties": m{"type": m{"type": "string", "enum": []any{"bank"}}}, "required": []any{"type"}},
	}})
	if len(AnyOf(String(), Integer()).Schemas()) != 2 {
		t.Error("Schemas")
	}
}

func TestTypeCommon(t *testing.T) {
	// Source: TypeTest::test_as_a_array_representation, test_required_may_be_unset, test_nullable_may_be_unset
	equalJSON(t, Object(P("age", Integer().Min(0).Required())).Title("User").Description("User payload").Default(m{"age": 20}), m{
		"type": "object", "title": "User", "description": "User payload", "default": m{"age": 20},
		"properties": m{"age": m{"type": "integer", "minimum": 0}}, "required": []any{"age"},
	})
	equalJSON(t, Object(P("name", String().Required().Required(false))), m{"type": "object", "properties": m{"name": m{"type": "string"}}})
	equalJSON(t, String().Nullable().Nullable(false), m{"type": "string"})
	equalJSON(t, String().Enum(), m{"type": "string", "enum": []any{}})
}

func TestToString(t *testing.T) {
	// Source: TypeTest::test_does_have_a_string_representation, test_does_have_a_stringable_representation
	got := Object(P("age", Integer().Min(0).Required())).Title("User").String()
	want := `{
    "title": "User",
    "properties": {
        "age": {
            "minimum": 0,
            "type": "integer"
        }
    },
    "type": "object",
    "required": [
        "age"
    ]
}`
	if got != want {
		t.Errorf("String() =\n%s", got)
	}
	b, err := json.Marshal(Object(P("age", Integer().Min(0).Required())).Description("Payload"))
	if err != nil || string(b) != `{"description":"Payload","properties":{"age":{"minimum":0,"type":"integer"}},"type":"object","required":["age"]}` {
		t.Errorf("MarshalJSON = %s, %v", b, err)
	}
}

// goldenCases mirror testdata/gen_golden.php.
func goldenCases() map[string]Type {
	return map[string]Type{
		"string":          String().Title("Name").Description("The name.").Min(1).Max(50).Pattern("^[a-z]+/$").Format("email").Default("x").Enum("a", "b"),
		"string_nullable": String().Nullable(),
		"integer":         Integer().Min(0).Max(120).MultipleOf(5).Default(18).Enum(0, 5),
		"number":          Number().Min(0.5).Max(9.9).MultipleOf(0.1).Default(1.5),
		"number_whole":    Number().Min(0).Max(100),
		"boolean":         Boolean().Default(true).Title("Flag"),
		"array":           Array().Title("Tags").Min(1).Max(5).Items(String().Max(20)).Unique().Default([]any{"a"}),
		"object": Object(
			P("name", String().Required()),
			P("age", Integer().Min(0)),
			P("meta", Object(P("created", String().Format("date-time").Required())).WithoutAdditionalProperties()),
		).Title("User").Description("A user payload").Default(NewSchema().Set("name", "Taylor").Set("age", 20)).WithoutAdditionalProperties(),
		"object_empty": Object().Title("Payload"),
		"union":        MustUnion("string", "integer", "null").Title("Id").Enum("a", 1),
		"any_of":       AnyOf(String(), Integer().Min(1)).Description("Either").Nullable(),
		"unicode":      String().Description("Café \U0001F600 \"quoted\" a/b\\c\n"),
		"nested": Object(
			P("tags", Array().Items(Object(P("id", Integer().Required()))).Required()),
			P("status", String().Enum("draft", "published").Nullable()),
		),
	}
}

func TestGolden(t *testing.T) {
	// The output of the source framework's toString for the same schemas,
	// byte for byte (key order, escaping, number format).
	raw, err := os.ReadFile("testdata/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var golden map[string]string
	if err := json.Unmarshal(raw, &golden); err != nil {
		t.Fatal(err)
	}
	cases := goldenCases()
	if len(cases) != len(golden) {
		t.Fatalf("%d cases, %d golden", len(cases), len(golden))
	}
	for name, typ := range cases {
		if got := typ.String(); got != golden[name] {
			t.Errorf("%s:\n got %s\nwant %s", name, got, golden[name])
		}
		// Round trip through the deserializer gives the same output.
		back, err := FromJSON([]byte(golden[name]))
		if err != nil {
			t.Errorf("%s: FromJSON: %v", name, err)
			continue
		}
		if got := back.String(); got != golden[name] {
			t.Errorf("%s round trip:\n got %s\nwant %s", name, got, golden[name])
		}
	}
}

func TestSchemaValue(t *testing.T) {
	s := NewSchema().Set("a", 1).Set("b", []any{"x", 2.5, nil, true}).Set("c", m{"z": 1, "y": int32(2)})
	s.Set("a", 3)
	if got := strings.Join(s.Keys(), ","); got != "a,b,c" {
		t.Errorf("keys = %s", got)
	}
	b, err := s.MarshalJSON()
	if err != nil || string(b) != `{"a":3,"b":["x",2.5,null,true],"c":{"y":2,"z":1}}` {
		t.Errorf("json = %s %v", b, err)
	}
	s.Delete("b")
	s.Delete("missing")
	if s.Len() != 2 || s.Has("b") {
		t.Error("Delete")
	}
	var nilSchema *Schema
	if nilSchema.Len() != 0 || nilSchema.Keys() != nil || nilSchema.Has("x") {
		t.Error("nil schema")
	}
	if _, err := NewSchema().Set("x", struct{ A int }{1}).MarshalJSON(); err != nil {
		t.Error(err)
	}
	if _, err := NewSchema().Set("x", func() {}).MarshalJSON(); err == nil {
		t.Error("a func should not encode")
	}
	for _, c := range []struct {
		f    float64
		want string
	}{{1, "1.0"}, {0.1, "0.1"}, {1e25, "1.0e+25"}, {1.5e-7, "1.5e-7"}, {-2, "-2.0"}} {
		if got := string(must(NewSchema().Set("v", c.f).MarshalJSON())); got != `{"v":`+c.want+`}` {
			t.Errorf("%v = %s", c.f, got)
		}
	}
	if s := (&Schema{}).Set("k", []string{"a"}).Set("e", []any{}).Set("o", NewSchema()); s.String() != "{\n    \"k\": [\n        \"a\"\n    ],\n    \"e\": [],\n    \"o\": {}\n}" {
		t.Errorf("pretty = %s", s.String())
	}
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}
