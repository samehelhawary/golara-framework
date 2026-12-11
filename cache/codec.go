package cache

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/samehelhawary/golara-framework/queue/phpserial"
)

// Codec turns the values of the typed helpers (Get, Put, Remember…) into
// the bytes the stores keep.
type Codec interface {
	Marshal(v any) ([]byte, error)
	Unmarshal(data []byte, v any) error
}

// JSONCodec encodes values as JSON, the default: integers are stored as
// plain digits, so Increment works on them. A []byte is stored as is.
type JSONCodec struct{}

// Marshal encodes v.
func (JSONCodec) Marshal(v any) ([]byte, error) {
	switch x := v.(type) {
	case []byte:
		return x, nil
	case int:
		return strconv.AppendInt(nil, int64(x), 10), nil
	case int64:
		return strconv.AppendInt(nil, x, 10), nil
	}
	return json.Marshal(v)
}

// Unmarshal decodes data into v, a pointer.
func (JSONCodec) Unmarshal(data []byte, v any) error {
	switch p := v.(type) {
	case *[]byte:
		*p = data
		return nil
	case *int:
		// The fast path of counters; anything else goes through JSON.
		if n, err := strconv.ParseInt(string(data), 10, 64); err == nil {
			*p = int(n)
			return nil
		}
	case *int64:
		if n, err := strconv.ParseInt(string(data), 10, 64); err == nil {
			*p = n
			return nil
		}
	}
	return json.Unmarshal(data, v)
}

// PHPCodec encodes values in PHP's serialize() format, as the source
// framework stores them, so strings, integers, floats, booleans, arrays
// and maps are shared with PHP applications using the same store and
// prefix. Objects are not: a struct is written as an array of its JSON
// fields and read back through JSON.
type PHPCodec struct {
	// RawNumbers writes integers and floats as plain digits, as the
	// source framework's Redis store does (so INCRBY works on them).
	RawNumbers bool
}

// Marshal encodes v.
func (c PHPCodec) Marshal(v any) ([]byte, error) {
	if c.RawNumbers {
		switch x := v.(type) {
		case int:
			return strconv.AppendInt(nil, int64(x), 10), nil
		case int64:
			return strconv.AppendInt(nil, x, 10), nil
		case int32:
			return strconv.AppendInt(nil, int64(x), 10), nil
		case float64:
			return strconv.AppendFloat(nil, x, 'g', -1, 64), nil
		}
	}
	if b, ok := v.([]byte); ok {
		v = string(b)
	}
	s, err := phpserial.Marshal(v)
	return []byte(s), err
}

// errPHPType is returned when a PHP value does not fit the target.
var errPHPType = errors.New("cache: the cached PHP value does not fit the target type")

// Unmarshal decodes data, serialized or plain digits, into v, a pointer.
func (PHPCodec) Unmarshal(data []byte, v any) error {
	native, err := phpserial.Unmarshal(string(data))
	if err != nil {
		if n, perr := strconv.ParseInt(string(data), 10, 64); perr == nil {
			native = n
		} else if f, perr := strconv.ParseFloat(string(data), 64); perr == nil {
			native = f
		} else {
			return err
		}
	}
	native = phpserial.Native(native)
	switch p := v.(type) {
	case *any:
		*p = native
		return nil
	case *string:
		switch x := native.(type) {
		case string:
			*p = x
		case int64:
			*p = strconv.FormatInt(x, 10)
		default:
			return fmt.Errorf("%w: %T into string", errPHPType, native)
		}
		return nil
	case *[]byte:
		s, ok := native.(string)
		if !ok {
			return fmt.Errorf("%w: %T into []byte", errPHPType, native)
		}
		*p = []byte(s)
		return nil
	case *int:
		n, ok := native.(int64)
		if !ok {
			return fmt.Errorf("%w: %T into int", errPHPType, native)
		}
		*p = int(n)
		return nil
	case *int64:
		n, ok := native.(int64)
		if !ok {
			return fmt.Errorf("%w: %T into int64", errPHPType, native)
		}
		*p = n
		return nil
	case *float64:
		switch x := native.(type) {
		case float64:
			*p = x
		case int64:
			*p = float64(x)
		default:
			return fmt.Errorf("%w: %T into float64", errPHPType, native)
		}
		return nil
	case *bool:
		b, ok := native.(bool)
		if !ok {
			return fmt.Errorf("%w: %T into bool", errPHPType, native)
		}
		*p = b
		return nil
	}
	// Arrays, maps and structs go through their JSON form.
	b, err := json.Marshal(native)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
