package arr

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// ErrType is wrapped by the errors the typed getters return when a value
// has the wrong type.
var ErrType = errors.New("arr: value has the wrong type")

func typeError(key, want string, v any) error {
	return fmt.Errorf("%w: Array value for key [%s] must be %s, %s found", ErrType, key, want, typeName(v))
}

// typeName mirrors the type names the source framework reports.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "NULL"
	case string:
		return "string"
	case bool:
		return "boolean"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return "integer"
	case float32, float64:
		return "double"
	case map[string]any, []any, *omap.Map[string, any]:
		return "array"
	}
	return fmt.Sprintf("%T", v)
}

func lookupDefault[T any](data any, key string, def []T) any {
	if v, ok := Get(data, key); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// String returns the string at key. The optional default is used when the
// key is missing; any non-string value is an error.
func String(data any, key string, def ...string) (string, error) {
	v := lookupDefault(data, key, def)
	s, ok := v.(string)
	if !ok {
		return "", typeError(key, "a string", v)
	}
	return s, nil
}

// Integer returns the integer at key. Go integer types and json.Number
// values holding an integer are accepted; floats are not.
func Integer(data any, key string, def ...int) (int, error) {
	v := lookupDefault(data, key, def)
	if n, ok := toInt(v); ok {
		return n, nil
	}
	return 0, typeError(key, "an integer", v)
}

func toInt(v any) (int, bool) {
	switch n := v.(type) {
	case int:
		return n, true
	case int8:
		return int(n), true
	case int16:
		return int(n), true
	case int32:
		return int(n), true
	case int64:
		return int(n), true
	case uint:
		return int(n), n <= math.MaxInt
	case uint8:
		return int(n), true
	case uint16:
		return int(n), true
	case uint32:
		return int(n), true
	case uint64:
		return int(n), n <= math.MaxInt
	case json.Number:
		i, err := strconv.Atoi(string(n))
		return i, err == nil
	}
	return 0, false
}

// Float returns the float at key. Float types and json.Number are accepted.
func Float(data any, key string, def ...float64) (float64, error) {
	v := lookupDefault(data, key, def)
	switch f := v.(type) {
	case float64:
		return f, nil
	case float32:
		return float64(f), nil
	case json.Number:
		if x, err := f.Float64(); err == nil {
			return x, nil
		}
	}
	return 0, typeError(key, "a float", v)
}

// Boolean returns the bool at key.
func Boolean(data any, key string, def ...bool) (bool, error) {
	v := lookupDefault(data, key, def)
	b, ok := v.(bool)
	if !ok {
		return false, typeError(key, "a boolean", v)
	}
	return b, nil
}

// Array returns the container (map, ordered map or list) at key.
func Array(data any, key string, def ...any) (any, error) {
	v := lookupDefault(data, key, def)
	if !Accessible(v) {
		return nil, typeError(key, "an array", v)
	}
	return v, nil
}

func keyString(v any) string {
	switch k := v.(type) {
	case string:
		return k
	case nil:
		return ""
	case bool:
		if k {
			return "1"
		}
		return ""
	case fmt.Stringer:
		return k.String()
	}
	return fmt.Sprint(v)
}
