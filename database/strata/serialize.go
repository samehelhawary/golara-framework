package strata

import (
	"errors"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// This file is the serialization contract (slice 6). The generator emits,
// for every model without the nojson option,
//
//	func (m User) MarshalJSON() ([]byte, error) { return strata.MarshalJSON(&m) }
//
// so json.Marshal of a model, a slice of models or a struct holding them
// produces the source framework's toArray/toJson shape: the columns in
// field order, then appends, aggregates, the pivot and the loaded
// relations, minus hidden keys.

var errSerializeTODO = errors.New("strata: serialization is not implemented yet")

// MarshalJSON encodes m as the source framework's toJson does. Stub.
func MarshalJSON[T any](m *T) ([]byte, error) { return nil, errSerializeTODO }

// ToMap returns m's serialized attributes in output order (the source's
// toArray); relation values are *omap.Map (one) or []*omap.Map (many).
// Stub.
func ToMap[T any](m *T) (*omap.Map[string, any], error) { return nil, errSerializeTODO }
