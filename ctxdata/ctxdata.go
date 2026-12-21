package ctxdata

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"sort"
)

var (
	// ErrNotList is returned by Push and Pop when the existing value under the
	// key is not a list ([]any).
	ErrNotList = errors.New("ctxdata: value is not a list")
	// ErrEmptyStack is returned by Pop when the list is empty.
	ErrEmptyStack = errors.New("ctxdata: stack is empty")
	// ErrMissingKey is returned by Pop when the key is not set.
	ErrMissingKey = errors.New("ctxdata: key not found")
)

type entry struct {
	key string
	val any
}

// store is never modified after it is put into a context.
type store struct {
	vis []entry
	hid []entry
}

type ctxKey struct{}

var emptyStore = &store{}

func load(ctx context.Context) *store {
	if s, ok := ctx.Value(ctxKey{}).(*store); ok {
		return s
	}
	return emptyStore
}

func with(ctx context.Context, s *store) context.Context {
	return context.WithValue(ctx, ctxKey{}, s)
}

func find(es []entry, key string) int {
	for i := range es {
		if es[i].key == key {
			return i
		}
	}
	return -1
}

// set returns a copy of es with key set to val. An existing key keeps its
// position.
func set(es []entry, key string, val any) []entry {
	out := make([]entry, len(es), len(es)+1)
	copy(out, es)
	if i := find(out, key); i >= 0 {
		out[i].val = val
		return out
	}
	return append(out, entry{key, val})
}

func remove(es []entry, keys []string) []entry {
	out := make([]entry, 0, len(es))
	for _, e := range es {
		if !slices.Contains(keys, e.key) {
			out = append(out, e)
		}
	}
	return out
}

func get(es []entry, key string) (any, bool) {
	if i := find(es, key); i >= 0 {
		return es[i].val, true
	}
	return nil, false
}

func toMap(es []entry) map[string]any {
	m := make(map[string]any, len(es))
	for _, e := range es {
		m[e.key] = e.val
	}
	return m
}

// sortedKeys returns the keys of m in sorted order, so that adding a map is
// deterministic.
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Add returns a context with key set to value.
func Add(ctx context.Context, key string, value any) context.Context {
	s := load(ctx)
	return with(ctx, &store{vis: set(s.vis, key, value), hid: s.hid})
}

// AddMany returns a context with all of values added. New keys are added in
// sorted order.
func AddMany(ctx context.Context, values map[string]any) context.Context {
	s := load(ctx)
	vis := s.vis
	for _, k := range sortedKeys(values) {
		vis = set(vis, k, values[k])
	}
	return with(ctx, &store{vis: vis, hid: s.hid})
}

// AddHidden returns a context with the hidden key set to value.
func AddHidden(ctx context.Context, key string, value any) context.Context {
	s := load(ctx)
	return with(ctx, &store{vis: s.vis, hid: set(s.hid, key, value)})
}

// AddHiddenMany returns a context with all of values added as hidden data.
func AddHiddenMany(ctx context.Context, values map[string]any) context.Context {
	s := load(ctx)
	hid := s.hid
	for _, k := range sortedKeys(values) {
		hid = set(hid, k, values[k])
	}
	return with(ctx, &store{vis: s.vis, hid: hid})
}

// AddIf adds key only when it is not already set.
func AddIf(ctx context.Context, key string, value any) context.Context {
	if Has(ctx, key) {
		return ctx
	}
	return Add(ctx, key, value)
}

// AddHiddenIf adds the hidden key only when it is not already set.
func AddHiddenIf(ctx context.Context, key string, value any) context.Context {
	if HasHidden(ctx, key) {
		return ctx
	}
	return AddHidden(ctx, key, value)
}

// Forget returns a context without the given keys.
func Forget(ctx context.Context, keys ...string) context.Context {
	s := load(ctx)
	return with(ctx, &store{vis: remove(s.vis, keys), hid: s.hid})
}

// ForgetHidden returns a context without the given hidden keys.
func ForgetHidden(ctx context.Context, keys ...string) context.Context {
	s := load(ctx)
	return with(ctx, &store{vis: s.vis, hid: remove(s.hid, keys)})
}

// Flush returns a context with no data, visible or hidden.
func Flush(ctx context.Context) context.Context {
	return with(ctx, emptyStore)
}

// Get returns the value for key.
func Get(ctx context.Context, key string) (any, bool) { return get(load(ctx).vis, key) }

// GetHidden returns the hidden value for key.
func GetHidden(ctx context.Context, key string) (any, bool) { return get(load(ctx).hid, key) }

// Value returns the value for key as a T. It returns false when the key is
// missing or holds another type. A whole number converts between Go's
// integer types when it fits: a queued job restores the numbers of its
// dispatcher's context as int, so a value added as an int64 is still read
// with Value[int64] in the job.
func Value[T any](ctx context.Context, key string) (T, bool) {
	v, ok := Get(ctx, key)
	if !ok {
		var zero T
		return zero, false
	}
	if t, ok := v.(T); ok {
		return t, true
	}
	return convertWhole[T](v)
}

// convertWhole converts a whole number of any integer type to the integer
// type T, when T is one and the number fits in it.
func convertWhole[T any](v any) (T, bool) {
	var zero T
	n, neg, ok := wholeNumber(v)
	if !ok {
		return zero, false
	}
	var out any
	switch any(zero).(type) {
	case int:
		out, ok = fitSigned[int](n, neg, math.MinInt, math.MaxInt)
	case int8:
		out, ok = fitSigned[int8](n, neg, math.MinInt8, math.MaxInt8)
	case int16:
		out, ok = fitSigned[int16](n, neg, math.MinInt16, math.MaxInt16)
	case int32:
		out, ok = fitSigned[int32](n, neg, math.MinInt32, math.MaxInt32)
	case int64:
		out, ok = fitSigned[int64](n, neg, math.MinInt64, math.MaxInt64)
	case uint:
		out, ok = fitUnsigned[uint](n, neg, math.MaxUint)
	case uint8:
		out, ok = fitUnsigned[uint8](n, neg, math.MaxUint8)
	case uint16:
		out, ok = fitUnsigned[uint16](n, neg, math.MaxUint16)
	case uint32:
		out, ok = fitUnsigned[uint32](n, neg, math.MaxUint32)
	case uint64:
		out, ok = fitUnsigned[uint64](n, neg, math.MaxUint64)
	default:
		return zero, false
	}
	if !ok {
		return zero, false
	}
	return out.(T), true
}

// wholeNumber splits an integer of any type into its magnitude and sign.
func wholeNumber(v any) (n uint64, neg bool, ok bool) {
	signed := func(x int64) (uint64, bool, bool) {
		if x < 0 {
			return uint64(-(x + 1)) + 1, true, true
		}
		return uint64(x), false, true
	}
	switch x := v.(type) {
	case int:
		return signed(int64(x))
	case int8:
		return signed(int64(x))
	case int16:
		return signed(int64(x))
	case int32:
		return signed(int64(x))
	case int64:
		return signed(x)
	case uint:
		return uint64(x), false, true
	case uint8:
		return uint64(x), false, true
	case uint16:
		return uint64(x), false, true
	case uint32:
		return uint64(x), false, true
	case uint64:
		return x, false, true
	}
	return 0, false, false
}

func fitSigned[T int | int8 | int16 | int32 | int64](n uint64, neg bool, minimum int64, maximum int64) (T, bool) {
	if neg {
		if n > uint64(-(minimum+1))+1 {
			return 0, false
		}
		return T(-int64(n-1) - 1), true
	}
	if n > uint64(maximum) {
		return 0, false
	}
	return T(n), true
}

func fitUnsigned[T uint | uint8 | uint16 | uint32 | uint64](n uint64, neg bool, maximum uint64) (T, bool) {
	if neg || n > maximum {
		return 0, false
	}
	return T(n), true
}

// Has reports whether key is set. A key set to nil counts as set.
func Has(ctx context.Context, key string) bool { return find(load(ctx).vis, key) >= 0 }

// HasHidden reports whether the hidden key is set.
func HasHidden(ctx context.Context, key string) bool { return find(load(ctx).hid, key) >= 0 }

// Missing reports whether key is not set.
func Missing(ctx context.Context, key string) bool { return !Has(ctx, key) }

// MissingHidden reports whether the hidden key is not set.
func MissingHidden(ctx context.Context, key string) bool { return !HasHidden(ctx, key) }

// IsEmpty reports whether the context holds no data, visible or hidden.
func IsEmpty(ctx context.Context) bool {
	s := load(ctx)
	return len(s.vis) == 0 && len(s.hid) == 0
}

// All returns a copy of the visible data.
func All(ctx context.Context) map[string]any { return toMap(load(ctx).vis) }

// AllHidden returns a copy of the hidden data.
func AllHidden(ctx context.Context) map[string]any { return toMap(load(ctx).hid) }

// Only returns the visible values for the given keys that are set.
func Only(ctx context.Context, keys ...string) map[string]any { return only(load(ctx).vis, keys) }

// OnlyHidden returns the hidden values for the given keys that are set.
func OnlyHidden(ctx context.Context, keys ...string) map[string]any {
	return only(load(ctx).hid, keys)
}

// Except returns the visible data without the given keys.
func Except(ctx context.Context, keys ...string) map[string]any {
	return toMap(remove(load(ctx).vis, keys))
}

// ExceptHidden returns the hidden data without the given keys.
func ExceptHidden(ctx context.Context, keys ...string) map[string]any {
	return toMap(remove(load(ctx).hid, keys))
}

func only(es []entry, keys []string) map[string]any {
	m := map[string]any{}
	for _, k := range keys {
		if v, ok := get(es, k); ok {
			m[k] = v
		}
	}
	return m
}

// Pull returns the value for key and a context without it.
func Pull(ctx context.Context, key string) (context.Context, any, bool) {
	v, ok := Get(ctx, key)
	if !ok {
		return ctx, nil, false
	}
	return Forget(ctx, key), v, true
}

// PullHidden returns the hidden value for key and a context without it.
func PullHidden(ctx context.Context, key string) (context.Context, any, bool) {
	v, ok := GetHidden(ctx, key)
	if !ok {
		return ctx, nil, false
	}
	return ForgetHidden(ctx, key), v, true
}

// Remember returns the value for key. When the key is not set, it calls fn,
// stores the result, and returns the new context with it.
func Remember(ctx context.Context, key string, fn func() any) (context.Context, any) {
	if v, ok := Get(ctx, key); ok {
		return ctx, v
	}
	v := fn()
	return Add(ctx, key, v), v
}

// RememberHidden is Remember for hidden data.
func RememberHidden(ctx context.Context, key string, fn func() any) (context.Context, any) {
	if v, ok := GetHidden(ctx, key); ok {
		return ctx, v
	}
	v := fn()
	return AddHidden(ctx, key, v), v
}

// Push appends values to the list stored under key, creating it when the key
// is missing. It returns ErrNotList when the key holds something else.
func Push(ctx context.Context, key string, values ...any) (context.Context, error) {
	s := load(ctx)
	vis, err := push(s.vis, key, values)
	if err != nil {
		return ctx, err
	}
	return with(ctx, &store{vis: vis, hid: s.hid}), nil
}

// PushHidden is Push for hidden data.
func PushHidden(ctx context.Context, key string, values ...any) (context.Context, error) {
	s := load(ctx)
	hid, err := push(s.hid, key, values)
	if err != nil {
		return ctx, err
	}
	return with(ctx, &store{vis: s.vis, hid: hid}), nil
}

func push(es []entry, key string, values []any) ([]entry, error) {
	var list []any
	if v, ok := get(es, key); ok {
		l, isList := v.([]any)
		if !isList {
			return nil, fmt.Errorf("%w: [%s]", ErrNotList, key)
		}
		list = l
	}
	next := make([]any, 0, len(list)+len(values))
	next = append(append(next, list...), values...)
	return set(es, key, next), nil
}

// Pop removes the last value from the list under key and returns it with the
// new context.
func Pop(ctx context.Context, key string) (context.Context, any, error) {
	s := load(ctx)
	vis, v, err := pop(s.vis, key)
	if err != nil {
		return ctx, nil, err
	}
	return with(ctx, &store{vis: vis, hid: s.hid}), v, nil
}

// PopHidden is Pop for hidden data.
func PopHidden(ctx context.Context, key string) (context.Context, any, error) {
	s := load(ctx)
	hid, v, err := pop(s.hid, key)
	if err != nil {
		return ctx, nil, err
	}
	return with(ctx, &store{vis: s.vis, hid: hid}), v, nil
}

func pop(es []entry, key string) ([]entry, any, error) {
	v, ok := get(es, key)
	if !ok {
		return nil, nil, fmt.Errorf("%w: [%s]", ErrMissingKey, key)
	}
	list, isList := v.([]any)
	if !isList {
		return nil, nil, fmt.Errorf("%w: [%s]", ErrNotList, key)
	}
	if len(list) == 0 {
		return nil, nil, fmt.Errorf("%w: [%s]", ErrEmptyStack, key)
	}
	last := list[len(list)-1]
	return set(es, key, slices.Clone(list[:len(list)-1])), last, nil
}

// StackContains reports whether the list under key contains value.
func StackContains(ctx context.Context, key string, value any) bool {
	return StackContainsFunc(ctx, key, func(v any) bool { return equal(v, value) })
}

// StackContainsFunc reports whether fn returns true for any value in the list
// under key.
func StackContainsFunc(ctx context.Context, key string, fn func(any) bool) bool {
	return stackContains(load(ctx).vis, key, fn)
}

// HiddenStackContains reports whether the hidden list under key contains value.
func HiddenStackContains(ctx context.Context, key string, value any) bool {
	return HiddenStackContainsFunc(ctx, key, func(v any) bool { return equal(v, value) })
}

// HiddenStackContainsFunc is StackContainsFunc for hidden data.
func HiddenStackContainsFunc(ctx context.Context, key string, fn func(any) bool) bool {
	return stackContains(load(ctx).hid, key, fn)
}

func stackContains(es []entry, key string, fn func(any) bool) bool {
	v, _ := get(es, key)
	list, ok := v.([]any)
	return ok && slices.ContainsFunc(list, fn)
}

// equal compares two values with ==. Values of types that cannot be
// compared, such as slices and maps, are never equal.
func equal(a, b any) (eq bool) {
	defer func() {
		if recover() != nil {
			eq = false
		}
	}()
	return a == b
}

// Increment adds by (default 1) to the integer under key, starting from 0.
func Increment(ctx context.Context, key string, by ...int) context.Context {
	n := 1
	if len(by) > 0 {
		n = by[0]
	}
	cur, _ := Get(ctx, key)
	return Add(ctx, key, toInt(cur)+n)
}

// Decrement subtracts by (default 1) from the integer under key.
func Decrement(ctx context.Context, key string, by ...int) context.Context {
	n := 1
	if len(by) > 0 {
		n = by[0]
	}
	return Increment(ctx, key, -n)
}

func toInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	default:
		return 0
	}
}

// Scope runs fn with data and hidden added to ctx. Because contexts are
// immutable, the caller's context is unchanged afterwards, which is the
// "restore" step the source framework performs by hand.
func Scope(ctx context.Context, data, hidden map[string]any, fn func(ctx context.Context) error) error {
	if len(data) > 0 {
		ctx = AddMany(ctx, data)
	}
	if len(hidden) > 0 {
		ctx = AddHiddenMany(ctx, hidden)
	}
	return fn(ctx)
}

// Attrs returns the visible data as slog attributes, in insertion order. It
// returns nil when there is none.
func Attrs(ctx context.Context) []slog.Attr {
	s := load(ctx)
	if len(s.vis) == 0 {
		return nil
	}
	attrs := make([]slog.Attr, len(s.vis))
	for i, e := range s.vis {
		attrs[i] = slog.Any(e.key, e.val)
	}
	return attrs
}

// Len returns the number of visible keys. The log handler uses it to skip
// work when there is no data.
func Len(ctx context.Context) int { return len(load(ctx).vis) }

// Each calls fn for each visible key and value in insertion order, without
// allocating.
func Each(ctx context.Context, fn func(key string, value any)) {
	for _, e := range load(ctx).vis {
		fn(e.key, e.val)
	}
}
