package config

import (
	"encoding/json"
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"time"
)

// Get returns the value at the dot path converted to T, or the optional
// default (else T's zero value) when the key is missing or cannot be
// converted:
//
//	name := config.Get[string](cfg, "app.name")
//	port := config.Get(cfg, "database.port", 5432)
//
// A value that already has type T is returned as is. Otherwise these
// conversions apply:
//   - string: from integers, floats and bools.
//   - int, int64: from integer types, integral floats and numeric strings.
//   - float64: from numbers and numeric strings.
//   - bool: from strconv.ParseBool strings and integers (non-zero is true).
//   - time.Duration: from integers (seconds) and time.ParseDuration strings.
//   - []string: from a list whose items are all strings.
func Get[T any](r *Repository, key string, def ...T) T {
	if v, ok := r.Lookup(key); ok {
		if t, ok := convert[T](v); ok {
			return t
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	var zero T
	return zero
}

func convert[T any](v any) (T, bool) {
	if t, ok := v.(T); ok {
		return t, true
	}
	var out T
	ok := false
	switch p := any(&out).(type) {
	case *string:
		*p, ok = stringValue(v)
	case *int:
		*p, ok = intValue(v)
	case *int64:
		var n int
		n, ok = intValue(v)
		*p = int64(n)
	case *float64:
		*p, ok = floatValue(v)
	case *bool:
		*p, ok = boolValue(v)
	case *time.Duration:
		*p, ok = durationValue(v)
	case *[]string:
		*p, ok = stringsValue(v)
	}
	return out, ok
}

func stringValue(v any) (string, bool) {
	switch x := v.(type) {
	case string:
		return x, true
	case bool:
		return strconv.FormatBool(x), true
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(x), 'f', -1, 32), true
	case json.Number:
		return string(x), true
	}
	if n, ok := intValue(v); ok {
		return strconv.Itoa(n), true
	}
	return "", false
}

func intValue(v any) (int, bool) {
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
	case float64:
		return int(n), n == math.Trunc(n) && math.Abs(n) <= math.MaxInt
	case float32:
		f := float64(n)
		return int(f), f == math.Trunc(f) && math.Abs(f) <= math.MaxInt
	case string:
		i, err := strconv.Atoi(n)
		return i, err == nil
	case json.Number:
		i, err := strconv.Atoi(string(n))
		return i, err == nil
	}
	return 0, false
}

func floatValue(v any) (float64, bool) {
	switch f := v.(type) {
	case float64:
		return f, true
	case float32:
		return float64(f), true
	case string:
		x, err := strconv.ParseFloat(f, 64)
		return x, err == nil
	case json.Number:
		x, err := f.Float64()
		return x, err == nil
	}
	if n, ok := intValue(v); ok {
		return float64(n), true
	}
	return 0, false
}

func boolValue(v any) (bool, bool) {
	switch b := v.(type) {
	case bool:
		return b, true
	case string:
		x, err := strconv.ParseBool(b)
		return x, err == nil
	}
	if n, ok := intValue(v); ok {
		return n != 0, true
	}
	return false, false
}

func durationValue(v any) (time.Duration, bool) {
	if s, ok := v.(string); ok {
		if n, err := strconv.Atoi(s); err == nil {
			return time.Duration(n) * time.Second, true
		}
		d, err := time.ParseDuration(s)
		return d, err == nil
	}
	if n, ok := intValue(v); ok {
		return time.Duration(n) * time.Second, true
	}
	return 0, false
}

func stringsValue(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, len(list))
	for i, item := range list {
		s, ok := item.(string)
		if !ok {
			return nil, false
		}
		out[i] = s
	}
	return out, true
}

// Register stores a typed configuration section, usually a struct built from
// env values in code:
//
//	config.Register(cfg, "cache", cache.Config{Default: env.String("CACHE_STORE", "file")})
//
// Sections are kept apart from the dot-path data: their fields are not
// reachable with Get, because walking struct fields would need reflection.
// Registering a section again replaces it. It returns ErrFrozen after Freeze.
func Register[T any](r *Repository, section string, value T) error {
	return r.write(func() error {
		r.sections[section] = value
		return nil
	})
}

// Load returns the typed section registered under section. When none was
// registered, a dot-path value of type T under that key is returned instead,
// so Load[map[string]any] works on plain data. Any other case is an error
// wrapping ErrNoSection or ErrType.
func Load[T any](r *Repository, section string) (T, error) {
	var zero T
	locked := r.rlock()
	v, ok := r.sections[section]
	r.runlock(locked)
	if !ok {
		if v, ok = r.Lookup(section); !ok {
			return zero, fmt.Errorf("%w: [%s]", ErrNoSection, section)
		}
	}
	t, ok := v.(T)
	if !ok {
		return zero, fmt.Errorf("%w: section [%s] is %T, not %T", ErrType, section, v, zero)
	}
	return t, nil
}

// MustLoad is Load that panics on error. Use it in boot code, where a
// missing section is a programming error.
func MustLoad[T any](r *Repository, section string) T {
	t, err := Load[T](r, section)
	if err != nil {
		panic(err)
	}
	return t
}

// Section returns the typed section registered under name.
func (r *Repository) Section(name string) (any, bool) {
	locked := r.rlock()
	defer r.runlock(locked)
	v, ok := r.sections[name]
	return v, ok
}

// Sections returns the names of the registered typed sections, sorted.
func (r *Repository) Sections() []string {
	locked := r.rlock()
	defer r.runlock(locked)
	return slices.Sorted(maps.Keys(r.sections))
}
