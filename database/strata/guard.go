package strata

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/support/str"
)

// MassAssignmentError is returned when mass assignment sets a guarded
// attribute of a totally guarded model, or discards attributes while
// PreventSilentlyDiscardingAttributes is on (the source framework's
// MassAssignmentException).
type MassAssignmentError struct {
	// Model is the model name.
	Model string
	// Keys are the attributes that were refused.
	Keys []string
	// discarded is true for the "silently discarded" form of the message.
	discarded bool
}

// Error returns the source framework's message.
func (e *MassAssignmentError) Error() string {
	if e.discarded {
		return fmt.Sprintf("Add fillable property [%s] to allow mass assignment on [%s].", strings.Join(e.Keys, ", "), e.Model)
	}
	return fmt.Sprintf("Add [%s] to fillable property to allow mass assignment on [%s].", strings.Join(e.Keys, ", "), e.Model)
}

type unguardedKey struct{}

// Unguarded returns a context in which mass assignment accepts every
// column (the source framework's Model::unguarded).
func Unguarded(ctx context.Context) context.Context {
	return context.WithValue(ctx, unguardedKey{}, true)
}

func isUnguarded(ctx context.Context) bool {
	on, _ := ctx.Value(unguardedKey{}).(bool)
	return on
}

var preventDiscarding atomic.Bool

// PreventSilentlyDiscardingAttributes makes mass assignment return a
// *MassAssignmentError instead of ignoring attributes that are not
// fillable (the source framework's Model::preventSilentlyDiscardingAttributes).
// It is process-wide; turn it on at boot, typically outside production.
func PreventSilentlyDiscardingAttributes(on bool) { preventDiscarding.Store(on) }

// totallyGuarded reports whether no attribute is fillable: no fillable
// list and Guarded is ["*"].
func (meta *Meta[T]) totallyGuarded() bool {
	return len(meta.Fillable) == 0 && len(meta.Guarded) == 1 && meta.Guarded[0] == "*"
}

// isFillable reports whether key may be mass assigned, the source
// framework's isFillable.
func (meta *Meta[T]) isFillable(ctx context.Context, key string) bool {
	if i, ok := meta.column(key); ok && meta.isReadOnly(i) {
		// ReadOnly columns are filled by queries only (ForceFill aside),
		// even when unguarded.
		return false
	}
	if isUnguarded(ctx) {
		return true
	}
	if slices.Contains(meta.Fillable, key) {
		return true
	}
	if meta.isGuarded(key) {
		return false
	}
	return len(meta.Fillable) == 0 && !strings.Contains(key, ".") && !strings.HasPrefix(key, "_")
}

// isGuarded reports whether key is guarded: Guarded is ["*"], lists the
// key (compared case-insensitively and in its studly form, so "is-admin"
// cannot bypass "is_admin"), or the key is not a column of the model.
func (meta *Meta[T]) isGuarded(key string) bool {
	if len(meta.Guarded) == 0 {
		return false
	}
	if len(meta.Guarded) == 1 && meta.Guarded[0] == "*" {
		return true
	}
	studly := str.Studly(key)
	for _, g := range meta.Guarded {
		if strings.EqualFold(key, g) || strings.EqualFold(studly, str.Studly(g)) {
			return true
		}
	}
	_, ok := meta.column(key)
	return !ok
}

// fillGuarded is the source framework's fill: it assigns the fillable
// attributes in key order and refuses or ignores the others.
func (meta *Meta[T]) fillGuarded(ctx context.Context, m *T, attrs map[string]any) error {
	unguarded := isUnguarded(ctx)
	keys := slices.Sorted(maps.Keys(attrs))
	fillable := keys
	if len(meta.Fillable) > 0 && !unguarded {
		fillable = slices.DeleteFunc(slices.Clone(keys), func(k string) bool { return !slices.Contains(meta.Fillable, k) })
	}
	totally := meta.totallyGuarded()
	prevent := preventDiscarding.Load()
	for _, k := range fillable {
		switch {
		case meta.isFillable(ctx, k):
			i, ok := meta.column(k)
			if !ok {
				return fmt.Errorf("strata: %s has no column %q", meta.Name, k)
			}
			if err := meta.set(m, i, attrs[k]); err != nil {
				return err
			}
		case totally || prevent:
			if err := discardViolation(m, &MassAssignmentError{Model: meta.Name, Keys: []string{k}}); err != nil {
				return err
			}
		}
	}
	if len(fillable) != len(keys) && prevent {
		var dropped []string
		for _, k := range keys {
			if !slices.Contains(fillable, k) {
				dropped = append(dropped, k)
			}
		}
		return discardViolation(m, &MassAssignmentError{Model: meta.Name, Keys: dropped, discarded: true})
	}
	return nil
}

// DiscardedAttributeHandler handles a mass-assignment violation in place
// of returning it: model is the *T being filled and err the violation.
// Returning nil lets the fill go on; returning an error stops it.
type DiscardedAttributeHandler func(model any, keys []string, err *MassAssignmentError) error

var discardedHandler atomic.Pointer[DiscardedAttributeHandler]

// HandleDiscardedAttributeViolationUsing installs a handler for the
// *MassAssignmentError that mass assignment would return (the source
// framework's Model::handleDiscardedAttributeViolationUsing); nil
// removes it. It is process-wide; set it at boot.
func HandleDiscardedAttributeViolationUsing(fn DiscardedAttributeHandler) {
	if fn == nil {
		discardedHandler.Store(nil)
		return
	}
	discardedHandler.Store(&fn)
}

// discardViolation passes a violation to the handler, or returns it.
func discardViolation(model any, err *MassAssignmentError) error {
	if h := discardedHandler.Load(); h != nil {
		return (*h)(model, err.Keys, err)
	}
	return err
}

// Fill assigns attributes to m by column name, obeying the model's
// mass-assignment rules (the source framework's fill): fillable columns
// are set; on a totally guarded model any other key is a
// *MassAssignmentError; otherwise the others are ignored, unless
// PreventSilentlyDiscardingAttributes is on. ForceFill skips the rules;
// the attribute-map helpers that take a context (Q.Create, Update...)
// also skip them in a context made by Unguarded.
func Fill[T any](m *T, attrs map[string]any) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	return meta.fillGuarded(context.Background(), m, attrs)
}

// ForceFill assigns attributes to m by column name without the
// mass-assignment rules; an unknown column is an error.
func ForceFill[T any](m *T, attrs map[string]any) error {
	meta, err := MetaOf[T]()
	if err != nil {
		return err
	}
	return meta.fill(m, attrs)
}

// IsFillable reports whether key may be mass assigned on models of type
// T in ctx.
func IsFillable[T any](ctx context.Context, key string) bool {
	meta, err := MetaOf[T]()
	return err == nil && meta.isFillable(ctx, key)
}

// TotallyGuarded reports whether models of type T accept no mass
// assignment.
func TotallyGuarded[T any]() bool {
	meta, err := MetaOf[T]()
	return err == nil && meta.totallyGuarded()
}
