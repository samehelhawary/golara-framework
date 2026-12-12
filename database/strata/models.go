package strata

import (
	"unsafe"

	"github.com/samehelhawary/golara-framework/internal/reflectx"
)

// Model type arguments are pointer types: Query[*Post], Relation[*User,
// *Post]. Go compiles one copy of a generic function for all pointer type
// arguments, while every struct type argument gets its own copy, so
// pointer type arguments keep build time and memory from growing with the
// number of models. Register checks the type arguments.

// isNil reports whether m, a model pointer, is nil.
func isNil[T any](m T) bool { return *(*unsafe.Pointer)(unsafe.Pointer(&m)) == nil }

// defaultAllocators sets the nil New, Copy and NewN of m by reflection.
// Generated code sets all three; Register calls this for a Meta that
// leaves one out, as test Metas do.
func defaultAllocators[T any](m *Meta[T]) {
	if m.New != nil && m.Copy != nil && m.NewN != nil {
		return
	}
	newFn, copyFn, newN := reflectx.PointerAllocators[T]()
	if m.New == nil {
		m.New = newFn
	}
	if m.Copy == nil {
		m.Copy = copyFn
	}
	if m.NewN == nil {
		m.NewN = newN
	}
}
