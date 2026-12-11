package jsonschema

import (
	"fmt"
	"sync"
)

// registry maps a struct type, keyed by any((*T)(nil)), to its generated
// schema builder.
var registry sync.Map

// Register records the schema builder of struct type T. Generated code
// (golara gen schemas) calls it from init; register by hand for types the
// generator cannot read.
func Register[T any](build func() *ObjectType) {
	registry.Store(any((*T)(nil)), build)
}

// FromStruct returns the object schema of struct type T, built by the
// function registered for it (golara gen schemas writes one per type
// marked //golara:schema). Each call returns a fresh schema, so callers
// may change it. An unregistered type is an error wrapping ErrInvalid.
func FromStruct[T any]() (*ObjectType, error) {
	fn, ok := registry.Load(any((*T)(nil)))
	if !ok {
		var zero *T
		return nil, fmt.Errorf("%w: no schema is registered for %T; mark the type //golara:schema and run golara gen schemas", ErrInvalid, zero)
	}
	return fn.(func() *ObjectType)(), nil
}

// MustFromStruct is FromStruct that panics for an unregistered type.
func MustFromStruct[T any]() *ObjectType {
	t, err := FromStruct[T]()
	if err != nil {
		panic(err)
	}
	return t
}
