package reflectx

import "reflect"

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
