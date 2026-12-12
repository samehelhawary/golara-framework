package katana

import "github.com/samehelhawary/golara-framework/internal/reflectx"

// hasLen is a value with a length, such as a collection.
type hasLen interface{ Len() int }

// Empty reports whether v is empty (the template's @empty(v)): nil, a
// zero number, false, an empty string, or a slice, map or value with a
// Len method of length zero; other values are empty when they are their type's zero
// value. Unlike the source framework's empty(), the string "0" is not
// empty.
func Empty[T any](v T) bool {
	switch x := any(v).(type) {
	case nil:
		return true
	case string:
		return x == ""
	case bool:
		return !x
	case int:
		return x == 0
	case int64:
		return x == 0
	case float64:
		return x == 0
	case HTML:
		return x == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case []int:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	case map[string]string:
		return len(x) == 0
	case hasLen:
		return x.Len() == 0
	default:
		return reflectx.IsEmpty(x)
	}
}

// Isset reports whether v is set (the template's @isset(v)): not nil,
// and not a nil pointer, map, slice, channel, function or interface.
// Values of other types are always set.
func Isset[T any](v T) bool {
	switch any(v).(type) {
	case nil:
		return false
	case string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64, HTML:
		return true
	default:
		return !reflectx.IsNil(v)
	}
}
