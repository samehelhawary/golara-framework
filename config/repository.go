package config

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/support/arr"
	"github.com/samehelhawary/golara-framework/support/omap"
)

var (
	// ErrFrozen is returned by writes made after Freeze.
	ErrFrozen = errors.New("config: repository is frozen")
	// ErrType is wrapped by the errors typed getters return for a value of
	// the wrong type.
	ErrType = errors.New("config: value has the wrong type")
	// ErrNoSection is wrapped by the error Load returns for an unknown section.
	ErrNoSection = errors.New("config: section is not registered")
)

// Repository holds the application configuration: nested, JSON-like values
// addressed with dot paths ("database.connections.pgsql.host"), plus typed
// sections registered with Register.
//
// A Repository is filled during boot and then frozen. Before Freeze, all
// methods are safe for concurrent use. After Freeze, writes return ErrFrozen
// and reads take no lock.
//
// Containers returned by reads (maps and slices) are shared with the
// repository; do not modify them.
type Repository struct {
	mu       sync.RWMutex
	frozen   atomic.Bool
	items    map[string]any
	sections map[string]any
}

// New returns a repository holding a deep copy of items.
func New(items map[string]any) *Repository {
	r := &Repository{items: map[string]any{}, sections: map[string]any{}}
	if items != nil {
		r.items = arr.DeepClone(items).(map[string]any)
	}
	return r
}

// rlock takes the read lock unless the repository is frozen, and reports
// whether it did.
func (r *Repository) rlock() bool {
	if r.frozen.Load() {
		return false
	}
	r.mu.RLock()
	return true
}

func (r *Repository) runlock(locked bool) {
	if locked {
		r.mu.RUnlock()
	}
}

// Freeze makes the repository read-only. It is called once boot completes.
func (r *Repository) Freeze() {
	r.mu.Lock()
	r.frozen.Store(true)
	r.mu.Unlock()
}

// Frozen reports whether Freeze has been called.
func (r *Repository) Frozen() bool { return r.frozen.Load() }

// Lookup returns the value at the dot path and whether it exists. A key that
// contains dots is first tried verbatim at the top level, as in the source.
func (r *Repository) Lookup(key string) (any, bool) {
	locked := r.rlock()
	v, ok := arr.Get(r.items, key)
	r.runlock(locked)
	return v, ok
}

// Get returns the value at the dot path, or the optional default when it is
// missing. A present nil value is returned as nil.
func (r *Repository) Get(key string, def ...any) any {
	if v, ok := r.Lookup(key); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// Has reports whether the dot path exists, even when its value is nil.
func (r *Repository) Has(key string) bool {
	_, ok := r.Lookup(key)
	return ok
}

// GetMany returns the values of keys. Missing keys map to nil.
func (r *Repository) GetMany(keys ...string) map[string]any {
	out := make(map[string]any, len(keys))
	for _, k := range keys {
		out[k] = r.Get(k)
	}
	return out
}

// GetManyOr returns the value of each key in defaults, or its default when
// the key is missing.
func (r *Repository) GetManyOr(defaults map[string]any) map[string]any {
	out := make(map[string]any, len(defaults))
	for k, def := range defaults {
		out[k] = r.Get(k, def)
	}
	return out
}

// All returns a deep copy of the dot-path data. Typed sections are not
// included; see Sections.
func (r *Repository) All() map[string]any {
	locked := r.rlock()
	defer r.runlock(locked)
	return arr.DeepClone(r.items).(map[string]any)
}

// write runs fn under the write lock unless the repository is frozen.
func (r *Repository) write(fn func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.frozen.Load() {
		return ErrFrozen
	}
	return fn()
}

// Set stores value at the dot path, creating intermediate maps.
func (r *Repository) Set(key string, value any) error {
	return r.write(func() error {
		arr.Set(r.items, key, value)
		return nil
	})
}

// SetMany stores each value at its dot path.
func (r *Repository) SetMany(values map[string]any) error {
	return r.write(func() error {
		for k, v := range values {
			arr.Set(r.items, k, v)
		}
		return nil
	})
}

// Unset sets the dot path to nil, the equivalent of unsetting an offset on
// the source repository. The key stays present.
func (r *Repository) Unset(key string) error { return r.Set(key, nil) }

// Prepend adds value to the front of the list at key, creating the list
// when it is missing.
func (r *Repository) Prepend(key string, value any) error {
	return r.write(func() error {
		list, err := r.listLocked(key)
		if err != nil {
			return err
		}
		arr.Set(r.items, key, append([]any{value}, list...))
		return nil
	})
}

// Push appends values to the list at key, creating the list when it is
// missing.
func (r *Repository) Push(key string, values ...any) error {
	return r.write(func() error {
		list, err := r.listLocked(key)
		if err != nil {
			return err
		}
		arr.Set(r.items, key, append(slices.Clip(list), values...))
		return nil
	})
}

func (r *Repository) listLocked(key string) ([]any, error) {
	v, ok := arr.Get(r.items, key)
	if !ok || v == nil {
		return nil, nil
	}
	list, isList := v.([]any)
	if !isList {
		return nil, typeError(key, "an array", v)
	}
	return list, nil
}

// valueOr returns the value at key, or the first default when it is missing.
func valueOr[T any](r *Repository, key string, def []T) any {
	if v, ok := r.Lookup(key); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// String returns the string at key. The optional default applies when the
// key is missing. Any other type is an error wrapping ErrType, as the source
// throws InvalidArgumentException.
func (r *Repository) String(key string, def ...string) (string, error) {
	v := valueOr(r, key, def)
	if s, ok := v.(string); ok {
		return s, nil
	}
	return "", typeError(key, "a string", v)
}

// Integer returns the integer at key. Any Go integer type is accepted.
func (r *Repository) Integer(key string, def ...int) (int, error) {
	v := valueOr(r, key, def)
	if n, ok := intValue(v); ok {
		return n, nil
	}
	return 0, typeError(key, "an integer", v)
}

// Float returns the float at key.
func (r *Repository) Float(key string, def ...float64) (float64, error) {
	v := valueOr(r, key, def)
	switch f := v.(type) {
	case float64:
		return f, nil
	case float32:
		return float64(f), nil
	}
	return 0, typeError(key, "a float", v)
}

// Boolean returns the bool at key.
func (r *Repository) Boolean(key string, def ...bool) (bool, error) {
	v := valueOr(r, key, def)
	if b, ok := v.(bool); ok {
		return b, nil
	}
	return false, typeError(key, "a boolean", v)
}

// Array returns the container (map, ordered map or list) at key.
func (r *Repository) Array(key string, def ...any) (any, error) {
	v := valueOr(r, key, def)
	if arr.Accessible(v) {
		return v, nil
	}
	return nil, typeError(key, "an array", v)
}

// Map returns the map at key.
func (r *Repository) Map(key string, def ...map[string]any) (map[string]any, error) {
	v := valueOr(r, key, def)
	if m, ok := v.(map[string]any); ok {
		return m, nil
	}
	return nil, typeError(key, "a map", v)
}

// Slice returns the list at key.
func (r *Repository) Slice(key string, def ...[]any) ([]any, error) {
	v := valueOr(r, key, def)
	if s, ok := v.([]any); ok {
		return s, nil
	}
	return nil, typeError(key, "a list", v)
}

func typeError(key, want string, v any) error {
	return fmt.Errorf("%w: configuration value for key [%s] must be %s, %s given", ErrType, key, want, typeName(v))
}

// typeName mirrors the type names the source framework reports.
func typeName(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case string:
		return "string"
	case bool:
		return "bool"
	case int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
		return "int"
	case float32, float64:
		return "float"
	case map[string]any, []any, *omap.Map[string, any]:
		return "array"
	}
	return fmt.Sprintf("%T", v)
}
