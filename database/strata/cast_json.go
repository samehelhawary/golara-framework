package strata

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
)

// JSON is the json cast: a column holding JSON text, decoded into V. It
// covers the source framework's json, array, object and collection casts
// and AsArrayObject, AsCollection, AsFluent, AsEnumCollection and
// AsEnumArrayObject:
//
//	Options strata.JSON[map[string]any]                 // array, AsArrayObject
//	Tags    strata.JSON[[]string]                       // json
//	Items   strata.JSON[collection.Collection[Item]]    // AsCollection
//	Extra   strata.JSON[fluent.Fluent]                  // AsFluent
//	Roles   strata.JSON[[]Role]                         // AsEnumCollection
//	Profile strata.JSON[*Profile]                       // object, nullable
//
// NULL: a NULL column scans into the zero V, and a V whose JSON encoding
// is null (a nil map, slice or pointer) is written as NULL. A struct V is
// never NULL; use a pointer for a nullable column.
//
// Strings and bytes assigned through Scan (database values, and values
// given to Fill) are JSON text; any other value is converted to V through
// its JSON encoding. JSON is written without HTML escaping, as the
// source's json:unicode flag keeps characters unescaped.
//
// Dirty tracking compares the decoded JSON with the JSON as it was loaded
// or saved, so changing a map or slice in place is seen as a change, while
// a different key order or spacing is not.
type JSON[T any] struct {
	V T
	// raw is the JSON as last read from or recorded for the database.
	raw []byte
}

// NewJSON returns a JSON cast holding v.
func NewJSON[T any](v T) JSON[T] { return JSON[T]{V: v} }

// Get returns the value.
func (j JSON[T]) Get() T { return j.V }

// Scan decodes a database value, or converts a value assigned by Fill.
func (j *JSON[T]) Scan(src any) error {
	var zero T
	j.V = zero
	j.raw = nil
	switch x := src.(type) {
	case nil:
		return nil
	case []byte:
		return j.decode(bytes.Clone(x))
	case string:
		return j.decode([]byte(x))
	case T:
		j.V = x
		return nil
	case JSON[T]:
		j.V = x.V
		return nil
	}
	b, err := marshalJSON(src)
	if err != nil {
		return fmt.Errorf("strata: json cast: %w", err)
	}
	if err := json.Unmarshal(b, &j.V); err != nil {
		return fmt.Errorf("strata: json cast: cannot convert %T: %w", src, err)
	}
	return nil
}

func (j *JSON[T]) decode(b []byte) error {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, &j.V); err != nil {
		return fmt.Errorf("strata: json cast: %w", err)
	}
	j.raw = b
	return nil
}

// encode returns the JSON of V; nil for JSON null.
func (j *JSON[T]) encode() ([]byte, error) {
	b, err := marshalJSON(&j.V)
	if err != nil {
		return nil, fmt.Errorf("strata: json cast: %w", err)
	}
	if string(b) == "null" {
		return nil, nil
	}
	return b, nil
}

// Value returns the JSON text, or nil for NULL.
func (j JSON[T]) Value() (driver.Value, error) {
	b, err := j.encode()
	if b == nil || err != nil {
		return nil, err
	}
	return string(b), nil
}

// MarshalJSON encodes V.
func (j JSON[T]) MarshalJSON() ([]byte, error) { return marshalJSON(&j.V) }

// jsonPayload returns the value MarshalJSON encodes (serialize.go).
func (j *JSON[T]) jsonPayload() any { return &j.V }

// UnmarshalJSON decodes into V.
func (j *JSON[T]) UnmarshalJSON(b []byte) error {
	j.raw = nil
	return json.Unmarshal(b, &j.V)
}

// StrataEquivalent implements CastComparer.
func (j JSON[T]) StrataEquivalent(original any) bool {
	o, ok := original.(JSON[T])
	if !ok {
		return false
	}
	cur, err := j.encode()
	if err != nil {
		return false
	}
	prev := o.raw
	if prev == nil {
		if prev, err = o.encode(); err != nil {
			return false
		}
	}
	return jsonEquivalent(cur, prev)
}

// StrataSnapshot implements CastSnapshotter: it records the current JSON.
func (j *JSON[T]) StrataSnapshot() {
	j.raw, _ = j.encode()
}
