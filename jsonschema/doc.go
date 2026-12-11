// Package jsonschema is a fluent JSON Schema builder: the source
// framework's JsonSchema component (Illuminate\JsonSchema).
//
//	user := jsonschema.Object(
//		jsonschema.P("name", jsonschema.String().Min(1).Max(50).Required()),
//		jsonschema.P("age", jsonschema.Integer().Min(0)),
//		jsonschema.P("tags", jsonschema.Array().Items(jsonschema.String()).Unique()),
//	).Title("User").WithoutAdditionalProperties()
//
//	user.String()       // pretty JSON, byte for byte the source's toString
//	user.ToSchema()     // the ordered toArray form (*Schema)
//	json.Marshal(user)  // compact JSON
//
// The types are String, Integer, Number, Boolean, Array, Object, Union
// (a multi-type "type": [...]) and AnyOf. Each shares Required, Nullable,
// Title, Description, Enum and a typed Default. Serialization follows the
// source's Serializer exactly: the same keys in the same order, nullable
// types as [type, "null"] (anyOf gains a {"type": "null"} branch), and
// required properties listed on their parent object. The output is checked
// against JSON written by the source framework (testdata/golden.json).
//
// FromJSON, FromSchema and FromMap read a JSON Schema back into types: the
// source's Deserializer, with local $ref resolution, nullable unions
// (type arrays, anyOf/oneOf with a null branch), type inference and its
// limits (MaxNodes fragments, 64 nested refs). FromJSON keeps property
// order; FromMap, over unordered Go maps, sorts it.
//
// Rules converts an object schema to validation rules, the source's
// JsonSchema::rules: a validation.RuleList keyed by dotted attributes
// ("address.city", "tags.*") with presence, type, bound, format, enum,
// uniqueness and anyOf rules, failing with the source's messages
// (validation.any_of, validation.in, …).
//
// FromStruct[T]() returns the schema of a struct marked //golara:schema,
// written at build time by golara gen schemas (see package gen); the core
// uses no reflection.
//
// Types are mutable builders, as in the source: build a schema once and
// share it read-only.
package jsonschema
