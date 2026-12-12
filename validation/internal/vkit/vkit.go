// Package vkit gives the rule packages of the module (validation/dbrule,
// validation/rule) the helpers of package validation that applications do
// not need. Package validation installs its Kit when it is initialised; a
// rule package loads it once, with validation's types:
//
//	var kit = vkit.Load[*validation.Value, validation.PresenceQuery]()
package vkit

import (
	"fmt"
	"time"
)

// Kit holds the helpers, for a value type V and a presence query type Q.
type Kit[V, Q any] struct {
	// CountExisting runs an exists check: whether every value (each
	// distinct element of an array value) is present.
	CountExisting func(v V, q Q) bool
	// CountUnique runs a unique check: whether no other record has the
	// value.
	CountUnique func(v V, q Q) bool
	// QueryColumn returns the column a presence rule compares.
	QueryColumn func(column string, v V) string
	// UniqueID resolves the ignored id of a unique rule.
	UniqueID func(v V, id string) any
	// ParseTable splits a table argument into connection and table.
	ParseTable func(table string) (connection, name string)
	// FormatDate formats t with a PHP date format.
	FormatDate func(t time.Time, format string) string
}

var installed any

// Install records package validation's Kit. Only package validation calls
// it.
func Install[V, Q any](k Kit[V, Q]) { installed = k }

// Load returns the installed Kit. It panics when the type arguments do not
// match package validation's types, which is a programming error.
func Load[V, Q any]() Kit[V, Q] {
	k, ok := installed.(Kit[V, Q])
	if !ok {
		panic(fmt.Sprintf("vkit: Load[%T]: package validation installed %T", Kit[V, Q]{}, installed))
	}
	return k
}
