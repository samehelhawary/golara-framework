package strata

import (
	"database/sql/driver"
	"unsafe"
)

// callValuer calls v.Value; a nil pointer is NULL, as database/sql binds
// a nil pointer whose Value method has a value receiver (which cannot be
// called on it). A pointer-receiver Value that would turn nil into
// something else is not called either: Strata treats every nil pointer
// as NULL, as valuerValue does.
func callValuer(v driver.Valuer) (driver.Value, error) {
	if nilData(v) {
		return nil, nil
	}
	return v.Value()
}

// nilPointer reports whether the non-nil interface v holds a nil pointer
// (or another nil pointer-shaped value), from its data word.
func nilPointer(v any) bool {
	return v != nil && (*[2]unsafe.Pointer)(unsafe.Pointer(&v))[1] == nil
}
