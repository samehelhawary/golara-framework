package reflectx

import (
	"reflect"
	"sync"
	"unsafe"
)

// IsNil reports whether v is nil or a nil pointer, map, slice, channel,
// function or interface. It backs Katana's @isset for types the
// runtime's type switch does not cover.
func IsNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Pointer, reflect.Map, reflect.Slice, reflect.Chan, reflect.Func, reflect.Interface, reflect.UnsafePointer:
		return rv.IsNil()
	default:
		return false
	}
}

// IsEmpty reports whether v is nil, has length zero (string, slice, map,
// array, channel) or is its type's zero value. It backs Katana's @empty
// for types the runtime's type switch does not cover.
func IsEmpty(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array, reflect.Chan:
		return rv.Len() == 0
	case reflect.Pointer, reflect.Interface, reflect.Func, reflect.UnsafePointer:
		return rv.IsNil()
	default:
		return rv.IsZero()
	}
}

// PointerAllocators returns functions that allocate and copy values of
// T, a pointer type such as *Post: new returns a new zero *Post, copy
// does *dst = *src, and newN returns the first of n new zero values
// stored contiguously in one allocation. Strata uses them for
// hand-written model metadata; generated code supplies its own.
func PointerAllocators[T any]() (newFn func() T, copyFn func(dst, src T), newN func(n int) T) {
	elem := reflect.TypeFor[T]().Elem()
	newFn = func() T { return reflect.New(elem).Interface().(T) }
	copyFn = func(dst, src T) { reflect.ValueOf(dst).Elem().Set(reflect.ValueOf(src).Elem()) }
	var (
		mu     sync.RWMutex
		arrays = map[int]reflect.Type{}
	)
	newN = func(n int) T {
		mu.RLock()
		at, ok := arrays[n]
		mu.RUnlock()
		if !ok {
			at = reflect.ArrayOf(n, elem)
			mu.Lock()
			arrays[n] = at
			mu.Unlock()
		}
		p := reflect.New(at).UnsafePointer()
		return *(*T)(unsafe.Pointer(&p))
	}
	return newFn, copyFn, newN
}

// ElemSize returns the size of the type T points to.
func ElemSize[T any]() uintptr { return reflect.TypeFor[T]().Elem().Size() }
