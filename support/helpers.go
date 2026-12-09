package support

import (
	"fmt"
	"strings"
)

// PanicError wraps a value recovered from a panic by [Rescue].
type PanicError struct {
	Value any
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Unwrap returns the panic value when it is an error.
func (e *PanicError) Unwrap() error {
	err, _ := e.Value.(error)
	return err
}

// Rescue calls fn and returns its value. If fn returns an error or panics,
// it returns rescue(err) instead (the zero value when rescue is nil). A panic
// is passed to rescue as a *[PanicError].
func Rescue[T any](fn func() (T, error), rescue func(error) T) (result T) {
	defer func() {
		if r := recover(); r != nil {
			result = rescued(&PanicError{Value: r}, rescue)
		}
	}()
	v, err := fn()
	if err != nil {
		return rescued(err, rescue)
	}
	return v
}

func rescued[T any](err error, rescue func(error) T) T {
	if rescue == nil {
		var zero T
		return zero
	}
	return rescue(err)
}

// Tap calls fn with v and returns v.
func Tap[T any](v T, fn func(T)) T {
	fn(v)
	return v
}

// With returns fn(v).
func With[T, R any](v T, fn func(T) R) R { return fn(v) }

// Transform returns fn(v) when v is [Filled], otherwise def.
func Transform[T, R any](v T, fn func(T) R, def R) R {
	if Filled(v) {
		return fn(v)
	}
	return def
}

// When returns v when cond holds, otherwise def.
func When[T any](cond bool, v, def T) T {
	if cond {
		return v
	}
	return def
}

// Unless returns v when cond does not hold, otherwise def.
func Unless[T any](cond bool, v, def T) T { return When(!cond, v, def) }

// Blanker lets a type decide whether it is blank.
type Blanker interface {
	IsBlank() bool
}

// Blank reports whether v is "empty": nil, a string of only whitespace, an
// empty slice or map of a common type, something with Len() == 0, a
// fmt.Stringer rendering only whitespace, or a [Blanker] that says so.
// Booleans and numbers, including false and 0, are never blank. A typed nil
// pointer is only blank if its type implements [Blanker].
func Blank(v any) bool {
	switch x := v.(type) {
	case nil:
		return true
	case Blanker:
		return x.IsBlank()
	case string:
		return strings.TrimSpace(x) == ""
	case []any:
		return len(x) == 0
	case []string:
		return len(x) == 0
	case []byte:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	case map[string]string:
		return len(x) == 0
	case interface{ Len() int }:
		return x.Len() == 0
	case fmt.Stringer:
		return strings.TrimSpace(x.String()) == ""
	}
	return false
}

// Filled is the inverse of [Blank].
func Filled(v any) bool { return !Blank(v) }
