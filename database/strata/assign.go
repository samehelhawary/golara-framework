package strata

import (
	"bytes"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"reflect"
	"strconv"
	"time"
)

// assign stores v in dest, a scan destination returned by Meta.Ptr. It is
// a small, reflection-free version of database/sql's conversion, used
// where values do not come from sql.Rows: keys returned by inserts,
// timestamps, attribute maps (FirstOrNew, FirstOrCreate...) and records
// from the query builder (cursor pagination). A nil v stores the zero
// value.
func assign(dest, v any) error {
	if s, ok := dest.(sql.Scanner); ok {
		return s.Scan(v)
	}
	if vr, ok := v.(driver.Valuer); ok {
		var err error
		if v, err = callValuer(vr); err != nil {
			return err
		}
	}
	switch d := dest.(type) {
	case *any:
		*d = v
		return nil
	case *string:
		s, err := asString(v)
		*d = s
		return err
	case *[]byte:
		switch x := v.(type) {
		case nil:
			*d = nil
		case []byte:
			*d = bytes.Clone(x)
		case string:
			*d = []byte(x)
		default:
			s, err := asString(v)
			if err != nil {
				return err
			}
			*d = []byte(s)
		}
		return nil
	case *int64:
		n, err := asInt(v)
		*d = n
		return err
	case *int:
		n, err := asInt(v)
		*d = int(n)
		return err
	case *int32:
		n, err := asInt(v)
		*d = int32(n) //nolint:gosec // database values of an int32 column fit
		return err
	case *int16:
		n, err := asInt(v)
		*d = int16(n) //nolint:gosec // database values of an int16 column fit
		return err
	case *int8:
		n, err := asInt(v)
		*d = int8(n) //nolint:gosec // database values of an int8 column fit
		return err
	case *uint64:
		n, err := asInt(v)
		*d = uint64(n) //nolint:gosec // non-negative keys
		return err
	case *uint:
		n, err := asInt(v)
		*d = uint(n) //nolint:gosec // non-negative keys
		return err
	case *uint32:
		n, err := asInt(v)
		*d = uint32(n) //nolint:gosec // database values of a uint32 column fit
		return err
	case *float64:
		f, err := asFloat(v)
		*d = f
		return err
	case *float32:
		f, err := asFloat(v)
		*d = float32(f)
		return err
	case *bool:
		b, err := asBool(v)
		*d = b
		return err
	case *time.Time:
		t, err := asTime(v)
		*d = t
		return err
	case **string:
		return assignPtr(d, v, asString)
	case **int64:
		return assignPtr(d, v, asInt)
	case **int:
		return assignPtr(d, v, func(v any) (int, error) { n, err := asInt(v); return int(n), err })
	case **float64:
		return assignPtr(d, v, asFloat)
	case **bool:
		return assignPtr(d, v, asBool)
	case **time.Time:
		return assignPtr(d, v, asTime)
	}
	return assignReflect(dest, v)
}

// assignReflect covers the destinations the type switch does not: a
// pointer field (**T) whose *T is an sql.Scanner, such as a nullable
// cast, gets a new value scanned from v, or nil for NULL; a value of the
// field's own type is stored as is.
//
// It is the rare-type fallback after the reflection-free conversions
// above (the role internal/reflectx plays for Katana): allocating a T
// for a **T destination needs the type, which only reflection gives.
//
//nolint:forbidigo // rare-type fallback, never reached for generated destinations
func assignReflect(dest, v any) error {
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("strata: cannot assign %T to %T", v, dest)
	}
	field := rv.Elem()
	if v != nil && reflect.TypeOf(v) == field.Type() {
		field.Set(reflect.ValueOf(v))
		return nil
	}
	if field.Kind() == reflect.Pointer {
		if v == nil {
			field.SetZero()
			return nil
		}
		p := reflect.New(field.Type().Elem())
		if s, ok := p.Interface().(sql.Scanner); ok {
			if err := s.Scan(v); err != nil {
				return err
			}
			field.Set(p)
			return nil
		}
	}
	return fmt.Errorf("strata: cannot assign %T to %T", v, dest)
}

func assignPtr[V any](d **V, v any, conv func(any) (V, error)) error {
	if v == nil {
		*d = nil
		return nil
	}
	x, err := conv(v)
	if err != nil {
		return err
	}
	*d = &x
	return nil
}

func asString(v any) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", nil
	case string:
		return x, nil
	case []byte:
		return string(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case int:
		return strconv.Itoa(x), nil
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64), nil
	case bool:
		if x {
			return "1", nil
		}
		return "0", nil
	case time.Time:
		return x.Format(time.RFC3339Nano), nil
	case fmt.Stringer:
		return x.String(), nil
	}
	return "", fmt.Errorf("strata: cannot convert %T to string", v)
}

func asInt(v any) (int64, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case int64:
		return x, nil
	case int:
		return int64(x), nil
	case int32:
		return int64(x), nil
	case int16:
		return int64(x), nil
	case int8:
		return int64(x), nil
	case uint64:
		return int64(x), nil //nolint:gosec // database integers fit int64
	case uint:
		return int64(x), nil //nolint:gosec // database integers fit int64
	case uint32:
		return int64(x), nil
	case uint16:
		return int64(x), nil
	case uint8:
		return int64(x), nil
	case float64:
		return int64(x), nil
	case float32:
		return int64(x), nil
	case bool:
		if x {
			return 1, nil
		}
		return 0, nil
	case []byte:
		return strconv.ParseInt(string(x), 10, 64)
	case string:
		return strconv.ParseInt(x, 10, 64)
	}
	return 0, fmt.Errorf("strata: cannot convert %T to an integer", v)
}

func asFloat(v any) (float64, error) {
	switch x := v.(type) {
	case nil:
		return 0, nil
	case float64:
		return x, nil
	case float32:
		return float64(x), nil
	case []byte:
		return strconv.ParseFloat(string(x), 64)
	case string:
		return strconv.ParseFloat(x, 64)
	}
	n, err := asInt(v)
	return float64(n), err
}

func asBool(v any) (bool, error) {
	switch x := v.(type) {
	case nil:
		return false, nil
	case bool:
		return x, nil
	case []byte:
		return strconv.ParseBool(string(x))
	case string:
		return strconv.ParseBool(x)
	}
	n, err := asInt(v)
	return n != 0, err
}

// timeLayouts are the layouts databases return dates in as text.
var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02T15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func asTime(v any) (time.Time, error) {
	switch x := v.(type) {
	case nil:
		return time.Time{}, nil
	case time.Time:
		return x, nil
	case []byte:
		return parseTime(string(x))
	case string:
		return parseTime(x)
	}
	return time.Time{}, fmt.Errorf("strata: cannot convert %T to a time", v)
}

func parseTime(s string) (time.Time, error) {
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t, nil
		}
	}
	return time.Time{}, fmt.Errorf("strata: cannot parse %q as a time", s)
}
