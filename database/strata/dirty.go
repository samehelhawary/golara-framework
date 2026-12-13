package strata

import (
	"bytes"
	"database/sql/driver"
	"time"
)

// equivalent reports whether two column values are the same, the
// source framework's originalIsEquivalent without casts: comparable
// values compare with ==, bytes with bytes.Equal, times with Equal and
// driver.Valuer values by their database value (a nil pointer to a cast
// is NULL, as database/sql binds it); casts implementing
// CastComparer decide for themselves. Values of other kinds
// (slices, maps...) are never equivalent, so they always count as dirty.
func equivalent(a, b any) bool {
	if c, ok := a.(CastComparer); ok && !nilPointer(a) {
		return c.StrataEquivalent(b)
	}
	if va, ok := a.(driver.Valuer); ok {
		x, err := callValuer(va)
		if err != nil {
			return false
		}
		a = x
	}
	if vb, ok := b.(driver.Valuer); ok {
		x, err := callValuer(vb)
		if err != nil {
			return false
		}
		b = x
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case []byte:
		y, ok := b.([]byte)
		return ok && bytes.Equal(x, y)
	case time.Time:
		y, ok := b.(time.Time)
		return ok && x.Equal(y)
	case *time.Time:
		y, ok := b.(*time.Time)
		return ok && (x == nil && y == nil || x != nil && y != nil && x.Equal(*y))
	case *string:
		y, ok := b.(*string)
		return ok && (x == nil && y == nil || x != nil && y != nil && *x == *y)
	case *int64:
		y, ok := b.(*int64)
		return ok && (x == nil && y == nil || x != nil && y != nil && *x == *y)
	case *int:
		y, ok := b.(*int)
		return ok && (x == nil && y == nil || x != nil && y != nil && *x == *y)
	case *float64:
		y, ok := b.(*float64)
		return ok && (x == nil && y == nil || x != nil && y != nil && *x == *y)
	case *bool:
		y, ok := b.(*bool)
		return ok && (x == nil && y == nil || x != nil && y != nil && *x == *y)
	case string, bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64, float32, float64:
		return a == b
	}
	return comparableEqual(a, b)
}

// comparableEqual compares other values with ==, such as named types
// (type Status int). Values whose type cannot be compared (slices, maps)
// make == panic; they count as changed.
func comparableEqual(a, b any) (eq bool) {
	defer func() {
		if recover() != nil {
			eq = false
		}
	}()
	return a == b
}

// snapshot returns a copy of m to keep as its original, with a cleared
// State so it does not retain the previous original.
//
// The copy is shallow: pointer, slice and map fields share their targets
// with m, so changing *m.Bio or m.Tags[0] in place is not seen as dirty,
// while assigning a new value to the field is. Casts implementing
// CastSnapshotter (JSON, Encrypted) record their encoded value in the
// copy, so in-place changes to their maps and slices are seen.
func (meta *Meta[T]) snapshot(m T) T {
	orig := meta.New()
	meta.Copy(orig, m)
	*meta.Model(orig).st() = modelState{}
	for i := range meta.Columns {
		if s, ok := meta.Ptr(orig, i).(CastSnapshotter); ok {
			s.StrataSnapshot()
		}
	}
	return orig
}

// syncOriginal records the current values as the original ones.
func (meta *Meta[T]) syncOriginal(m T) {
	if meta.Track {
		meta.Model(m).st().original = meta.snapshot(m)
	}
}

// orig returns the original copy of m, or nil.
func (meta *Meta[T]) orig(m T) T {
	o, _ := meta.Model(m).st().original.(T)
	return o
}

// dirty returns the indexes of the columns whose value differs from the
// original. Without tracking (or before the model was loaded) every
// column is dirty.
func (meta *Meta[T]) dirty(m T) []int {
	o := meta.orig(m)
	ro := meta.readOnlyMask()
	out := make([]int, 0, len(meta.Columns))
	for i := range meta.Columns {
		if ro != nil && ro[i] {
			continue
		}
		if !meta.Track || isNil(o) || !equivalent(meta.Value(m, i), meta.Value(o, i)) {
			out = append(out, i)
		}
	}
	return out
}

// isDirtyColumn reports whether column i changed; ReadOnly columns never
// do.
func (meta *Meta[T]) isDirtyColumn(m T, i int) bool {
	if meta.isReadOnly(i) {
		return false
	}
	o := meta.orig(m)
	return !meta.Track || isNil(o) || !equivalent(meta.Value(m, i), meta.Value(o, i))
}

// IsDirty reports whether m has changed since it was loaded or saved: any
// column, or one of columns when given (the source framework's isDirty).
func IsDirty[T any](m T, columns ...string) bool {
	meta, err := MetaOf[T]()
	if err != nil {
		return false
	}
	if len(columns) == 0 {
		return len(meta.dirty(m)) > 0
	}
	for _, c := range columns {
		if i, ok := meta.column(c); ok && meta.isDirtyColumn(m, i) {
			return true
		}
	}
	return false
}

// IsClean is the opposite of IsDirty.
func IsClean[T any](m T, columns ...string) bool { return !IsDirty(m, columns...) }

// Dirty returns the changed columns and their current values.
func Dirty[T any](m T) map[string]any {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	out := map[string]any{}
	for _, i := range meta.dirty(m) {
		out[meta.Columns[i]] = meta.Value(m, i)
	}
	return out
}

// Original returns the original values, by column (without the
// ReadOnly columns); nil when the model does not track changes or was not
// loaded.
func Original[T any](m T) map[string]any {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	o := meta.orig(m)
	if isNil(o) {
		return nil
	}
	ro := meta.readOnlyMask()
	out := make(map[string]any, len(meta.Columns))
	for i, c := range meta.Columns {
		if ro == nil || !ro[i] {
			out[c] = meta.Value(o, i)
		}
	}
	return out
}

// OriginalModel returns a copy of m as it was last loaded or saved; ok is
// false when the model does not track changes or was not loaded. Pointer,
// slice and map fields are shared with m (see SyncOriginal).
func OriginalModel[T any](m T) (T, bool) {
	var zero T
	meta, err := MetaOf[T]()
	if err != nil {
		return zero, false
	}
	o := meta.orig(m)
	if isNil(o) {
		return zero, false
	}
	c := meta.New()
	meta.Copy(c, o)
	return c, true
}

// SyncOriginal records the current values of m as its original values.
// The original is a shallow copy: changing the target of a pointer, slice
// or map field in place (*m.Bio = "x") is not detected as dirty; assign
// a new value to the field instead (m.Bio = &x).
func SyncOriginal[T any](m T) {
	if meta, err := MetaOf[T](); err == nil {
		meta.syncOriginal(m)
	}
}

// WasChanged reports whether the last save changed any column, or one of
// columns when given.
func WasChanged[T any](m T, columns ...string) bool {
	meta, err := MetaOf[T]()
	if err != nil {
		return false
	}
	changes := meta.Model(m).st().changes
	if len(columns) == 0 {
		return len(changes) > 0
	}
	for _, c := range columns {
		if _, ok := changes[c]; ok {
			return true
		}
	}
	return false
}

// Changes returns the columns written by the last save.
func Changes[T any](m T) map[string]any {
	meta, err := MetaOf[T]()
	if err != nil {
		return nil
	}
	out := make(map[string]any, len(meta.Model(m).st().changes))
	for k, v := range meta.Model(m).st().changes {
		out[k] = v
	}
	return out
}
