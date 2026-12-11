package jsonschema

import (
	"fmt"
	"slices"
)

// Type is a JSON Schema node built with the fluent constructors (String,
// Integer, Object…) or read back with FromJSON and FromMap. The concrete
// types are *StringType, *IntegerType, *NumberType, *BooleanType,
// *ArrayType, *ObjectType, *UnionType and *AnyOfType.
//
// Types are mutable builders, as in the source framework: build a schema
// once (at package level or in a constructor) and share it read-only
// afterwards.
type Type interface {
	// ToSchema returns the schema in the source framework's toArray shape,
	// with its keys in the source's order.
	ToSchema() *Schema
	// String returns the schema as pretty-printed JSON, the source
	// framework's toString.
	String() string
	// MarshalJSON encodes the schema as compact JSON.
	MarshalJSON() ([]byte, error)

	common() *base
}

// base holds the keywords every type shares: the source framework's Type.
type base struct {
	required    bool
	nullable    bool
	title       *string
	description *string
	def         any
	hasDefault  bool
	enum        []any
	hasEnum     bool
}

func (b *base) common() *base { return b }

// fluent gives each concrete type the shared keyword setters with its own
// pointer as the result, so chains keep their type.
type fluent[T any] struct {
	base
	self *T
}

// Required marks the property as required in its parent object (false
// unsets it).
func (f *fluent[T]) Required(required ...bool) *T {
	f.required = len(required) == 0 || required[0]
	return f.self
}

// Nullable allows null as well as the type (false unsets it): the type
// becomes [type, "null"].
func (f *fluent[T]) Nullable(nullable ...bool) *T {
	f.nullable = len(nullable) == 0 || nullable[0]
	return f.self
}

// Title sets the title annotation.
func (f *fluent[T]) Title(value string) *T {
	f.title = &value
	return f.self
}

// Description sets the description annotation.
func (f *fluent[T]) Description(value string) *T {
	f.description = &value
	return f.self
}

// Enum restricts the value to values, kept in order; values may be
// scalars, slices or maps. Go has no backed enums: pass the cases (for
// example the constants of a named type) as values.
func (f *fluent[T]) Enum(values ...any) *T {
	f.enum = slices.Clone(values)
	if f.enum == nil {
		f.enum = []any{}
	}
	f.hasEnum = true
	return f.self
}

func (f *fluent[T]) setDefault(v any) *T {
	f.def, f.hasDefault = v, true
	return f.self
}

// StringType is a "string" schema.
type StringType struct {
	fluent[StringType]
	minLength, maxLength *int
	pattern, format      *string
}

// String returns a "string" schema.
func String() *StringType { t := &StringType{}; t.self = t; return t }

// Min sets minLength.
func (t *StringType) Min(n int) *StringType { t.minLength = &n; return t }

// Max sets maxLength.
func (t *StringType) Max(n int) *StringType { t.maxLength = &n; return t }

// Pattern sets the pattern (an ECMA-262 regular expression).
func (t *StringType) Pattern(p string) *StringType { t.pattern = &p; return t }

// Format sets the format ("email", "uri", "date-time"…).
func (t *StringType) Format(f string) *StringType { t.format = &f; return t }

// Default sets the default value.
func (t *StringType) Default(v string) *StringType { return t.setDefault(v) }

// IntegerType is an "integer" schema.
type IntegerType struct {
	fluent[IntegerType]
	minimum, maximum, multipleOf *int64
}

// Integer returns an "integer" schema.
func Integer() *IntegerType { t := &IntegerType{}; t.self = t; return t }

// Min sets minimum.
func (t *IntegerType) Min(n int64) *IntegerType { t.minimum = &n; return t }

// Max sets maximum.
func (t *IntegerType) Max(n int64) *IntegerType { t.maximum = &n; return t }

// MultipleOf sets multipleOf.
func (t *IntegerType) MultipleOf(n int64) *IntegerType { t.multipleOf = &n; return t }

// Default sets the default value.
func (t *IntegerType) Default(v int64) *IntegerType { return t.setDefault(v) }

// NumberType is a "number" schema. Its bounds are float64; whole values
// are written without a fraction (5, not 5.0).
type NumberType struct {
	fluent[NumberType]
	minimum, maximum, multipleOf *float64
}

// Number returns a "number" schema.
func Number() *NumberType { t := &NumberType{}; t.self = t; return t }

// Min sets minimum.
func (t *NumberType) Min(n float64) *NumberType { t.minimum = &n; return t }

// Max sets maximum.
func (t *NumberType) Max(n float64) *NumberType { t.maximum = &n; return t }

// MultipleOf sets multipleOf.
func (t *NumberType) MultipleOf(n float64) *NumberType { t.multipleOf = &n; return t }

// Default sets the default value.
func (t *NumberType) Default(v float64) *NumberType { return t.setDefault(v) }

// BooleanType is a "boolean" schema.
type BooleanType struct {
	fluent[BooleanType]
}

// Boolean returns a "boolean" schema.
func Boolean() *BooleanType { t := &BooleanType{}; t.self = t; return t }

// Default sets the default value.
func (t *BooleanType) Default(v bool) *BooleanType { return t.setDefault(v) }

// ArrayType is an "array" schema.
type ArrayType struct {
	fluent[ArrayType]
	minItems, maxItems *int
	items              Type
	uniqueItems        bool
}

// Array returns an "array" schema.
func Array() *ArrayType { t := &ArrayType{}; t.self = t; return t }

// Min sets minItems.
func (t *ArrayType) Min(n int) *ArrayType { t.minItems = &n; return t }

// Max sets maxItems.
func (t *ArrayType) Max(n int) *ArrayType { t.maxItems = &n; return t }

// Items sets the schema of every item.
func (t *ArrayType) Items(item Type) *ArrayType { t.items = item; return t }

// Unique sets uniqueItems (false unsets it).
func (t *ArrayType) Unique(unique ...bool) *ArrayType {
	t.uniqueItems = len(unique) == 0 || unique[0]
	return t
}

// Default sets the default value.
func (t *ArrayType) Default(v []any) *ArrayType { return t.setDefault(v) }

// Property is one named property of an object schema.
type Property struct {
	Name string
	Type Type
}

// P builds a Property, for Object.
func P(name string, t Type) Property { return Property{name, t} }

// ObjectType is an "object" schema. Its properties keep their order.
type ObjectType struct {
	fluent[ObjectType]
	noAdditional bool
	properties   []Property
}

// Object returns an "object" schema with properties, in order.
func Object(properties ...Property) *ObjectType {
	t := &ObjectType{properties: slices.Clone(properties)}
	t.self = t
	return t
}

// Property adds (or replaces) a property.
func (t *ObjectType) Property(name string, p Type) *ObjectType {
	for i := range t.properties {
		if t.properties[i].Name == name {
			t.properties[i].Type = p
			return t
		}
	}
	t.properties = append(t.properties, Property{name, p})
	return t
}

// Properties returns the properties in order.
func (t *ObjectType) Properties() []Property { return slices.Clone(t.properties) }

// WithoutAdditionalProperties sets additionalProperties to false.
func (t *ObjectType) WithoutAdditionalProperties() *ObjectType { t.noAdditional = true; return t }

// Default sets the default value (a map, or a *Schema to keep key order).
func (t *ObjectType) Default(v any) *ObjectType { return t.setDefault(v) }

// supportedUnion lists the type names a UnionType accepts.
var supportedUnion = []string{"string", "integer", "number", "boolean", "object", "array"}

// UnionType is a multi-type schema ("type": ["string", "integer"]).
type UnionType struct {
	fluent[UnionType]
	types []string
}

// Union returns a multi-type schema. A "null" member makes it nullable;
// duplicates are dropped and the order kept. An unsupported name is an
// error, the source framework's InvalidArgumentException.
func Union(types ...string) (*UnionType, error) {
	t := &UnionType{}
	t.self = t
	for _, name := range types {
		if name == "null" {
			t.nullable = true
			continue
		}
		if !slices.Contains(supportedUnion, name) {
			return nil, fmt.Errorf("%w: unsupported JSON Schema type [%s] in a multi-type union", ErrInvalid, name)
		}
		if !slices.Contains(t.types, name) {
			t.types = append(t.types, name)
		}
	}
	return t, nil
}

// MustUnion is Union that panics on an unsupported type name.
func MustUnion(types ...string) *UnionType {
	t, err := Union(types...)
	if err != nil {
		panic(err)
	}
	return t
}

// Types returns the member type names, without "null".
func (t *UnionType) Types() []string { return slices.Clone(t.types) }

// AnyOfType is an anyOf composition of schemas.
type AnyOfType struct {
	fluent[AnyOfType]
	schemas []Type
}

// AnyOf returns an anyOf composition of schemas.
func AnyOf(schemas ...Type) *AnyOfType {
	t := &AnyOfType{schemas: slices.Clone(schemas)}
	t.self = t
	return t
}

// Schemas returns the branches.
func (t *AnyOfType) Schemas() []Type { return slices.Clone(t.schemas) }
