package collection

import (
	"cmp"
	"encoding/json"
	"iter"
	"slices"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// KeyedCollection is an insertion-ordered keyed collection, the counterpart
// of a source framework collection with meaningful keys. It wraps an
// *omap.Map.
//
// Put, Forget and Pull change the collection in place (as in the source);
// every other method returns a new collection. The zero value is ready to
// use for reading; use NewKeyed or Keyed before calling Put on it.
type KeyedCollection[K comparable, V any] struct {
	m *omap.Map[K, V]
}

// NewKeyed returns an empty keyed collection.
func NewKeyed[K comparable, V any]() KeyedCollection[K, V] {
	return KeyedCollection[K, V]{m: omap.New[K, V](0)}
}

// Keyed wraps m without copying it. Changes through Put, Forget and Pull are
// visible in m.
func Keyed[K comparable, V any](m *omap.Map[K, V]) KeyedCollection[K, V] {
	if m == nil {
		m = omap.New[K, V](0)
	}
	return KeyedCollection[K, V]{m: m}
}

// KeyedOf builds a keyed collection from pairs, in order.
func KeyedOf[K comparable, V any](pairs ...omap.Pair[K, V]) KeyedCollection[K, V] {
	return KeyedCollection[K, V]{m: omap.Of(pairs...)}
}

// KeyedFromMap builds a keyed collection from a Go map, sorting the keys so
// the order is deterministic.
func KeyedFromMap[K cmp.Ordered, V any](src map[K]V) KeyedCollection[K, V] {
	keys := make([]K, 0, len(src))
	for k := range src {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	m := omap.New[K, V](len(keys))
	for _, k := range keys {
		m.Set(k, src[k])
	}
	return KeyedCollection[K, V]{m: m}
}

func (kc KeyedCollection[K, V]) build(capacity int, keep func(K, V) bool) KeyedCollection[K, V] {
	out := omap.New[K, V](capacity)
	for k, v := range kc.All() {
		if keep(k, v) {
			out.Set(k, v)
		}
	}
	return KeyedCollection[K, V]{m: out}
}

// Map returns the underlying ordered map.
func (kc KeyedCollection[K, V]) Map() *omap.Map[K, V] { return kc.m }

// All returns an iterator over key/value pairs in order.
func (kc KeyedCollection[K, V]) All() iter.Seq2[K, V] {
	if kc.m == nil {
		return func(func(K, V) bool) {}
	}
	return kc.m.All()
}

// Count returns the number of entries.
func (kc KeyedCollection[K, V]) Count() int { return kc.m.Len() }

// IsEmpty reports whether there are no entries.
func (kc KeyedCollection[K, V]) IsEmpty() bool { return kc.m.Len() == 0 }

// IsNotEmpty reports whether there are entries.
func (kc KeyedCollection[K, V]) IsNotEmpty() bool { return kc.m.Len() > 0 }

// Get returns the value stored under k.
func (kc KeyedCollection[K, V]) Get(k K) (V, bool) {
	if kc.m == nil {
		var zero V
		return zero, false
	}
	return kc.m.Get(k)
}

// GetOr returns the value stored under k, or def.
func (kc KeyedCollection[K, V]) GetOr(k K, def V) V {
	if v, ok := kc.Get(k); ok {
		return v
	}
	return def
}

// Has reports whether every key exists.
func (kc KeyedCollection[K, V]) Has(keys ...K) bool {
	if len(keys) == 0 || kc.m == nil {
		return false
	}
	for _, k := range keys {
		if !kc.m.Has(k) {
			return false
		}
	}
	return true
}

// HasAny reports whether at least one key exists.
func (kc KeyedCollection[K, V]) HasAny(keys ...K) bool {
	if kc.m == nil {
		return false
	}
	return slices.ContainsFunc(keys, kc.m.Has)
}

// Keys returns the keys in order.
func (kc KeyedCollection[K, V]) Keys() Collection[K] {
	if kc.m == nil {
		return Collection[K]{}
	}
	return Collection[K]{items: kc.m.Keys()}
}

// Values returns the values in order.
func (kc KeyedCollection[K, V]) Values() Collection[V] {
	if kc.m == nil {
		return Collection[V]{}
	}
	return Collection[V]{items: kc.m.Values()}
}

// First returns the first entry.
func (kc KeyedCollection[K, V]) First() (K, V, bool) {
	if kc.m == nil {
		var k K
		var v V
		return k, v, false
	}
	return kc.m.First()
}

// Last returns the last entry.
func (kc KeyedCollection[K, V]) Last() (K, V, bool) {
	if kc.m == nil {
		var k K
		var v V
		return k, v, false
	}
	return kc.m.Last()
}

// Put stores v under k in place. An existing key keeps its position.
func (kc KeyedCollection[K, V]) Put(k K, v V) KeyedCollection[K, V] {
	kc.m.Set(k, v)
	return kc
}

// GetOrPut returns the value under k, storing the result of fn first when
// the key is missing.
func (kc KeyedCollection[K, V]) GetOrPut(k K, fn func() V) V {
	if v, ok := kc.m.Get(k); ok {
		return v
	}
	v := fn()
	kc.m.Set(k, v)
	return v
}

// Forget removes the keys in place.
func (kc KeyedCollection[K, V]) Forget(keys ...K) KeyedCollection[K, V] {
	if kc.m == nil {
		return kc
	}
	for _, k := range keys {
		kc.m.Delete(k)
	}
	return kc
}

// Pull removes the key and returns its value.
func (kc KeyedCollection[K, V]) Pull(k K) (V, bool) {
	v, ok := kc.Get(k)
	if ok {
		kc.m.Delete(k)
	}
	return v, ok
}

// Only returns the entries whose key is one of keys, in collection order.
func (kc KeyedCollection[K, V]) Only(keys ...K) KeyedCollection[K, V] {
	set := setOf([][]K{keys})
	return kc.build(len(keys), func(k K, _ V) bool { _, ok := set[k]; return ok })
}

// Except returns the entries whose key is none of keys.
func (kc KeyedCollection[K, V]) Except(keys ...K) KeyedCollection[K, V] {
	set := setOf([][]K{keys})
	return kc.build(kc.m.Len(), func(k K, _ V) bool { _, ok := set[k]; return !ok })
}

// Filter returns the entries for which fn returns true.
func (kc KeyedCollection[K, V]) Filter(fn func(k K, v V) bool) KeyedCollection[K, V] {
	return kc.build(kc.m.Len(), fn)
}

// Reject returns the entries for which fn returns false.
func (kc KeyedCollection[K, V]) Reject(fn func(k K, v V) bool) KeyedCollection[K, V] {
	return kc.build(kc.m.Len(), func(k K, v V) bool { return !fn(k, v) })
}

// Transform returns the entries with each value replaced by fn's result. Use
// the package function MapValues to change the value type.
func (kc KeyedCollection[K, V]) Transform(fn func(k K, v V) V) KeyedCollection[K, V] {
	out := omap.New[K, V](kc.m.Len())
	for k, v := range kc.All() {
		out.Set(k, fn(k, v))
	}
	return KeyedCollection[K, V]{m: out}
}

// Each calls fn for each entry in order and stops when fn returns false.
func (kc KeyedCollection[K, V]) Each(fn func(k K, v V) bool) KeyedCollection[K, V] {
	for k, v := range kc.All() {
		if !fn(k, v) {
			break
		}
	}
	return kc
}

// Merge returns the entries with other's entries added: existing keys take
// other's value and keep their position, new keys are appended.
func (kc KeyedCollection[K, V]) Merge(other KeyedCollection[K, V]) KeyedCollection[K, V] {
	out := kc.clone()
	for k, v := range other.All() {
		out.m.Set(k, v)
	}
	return out
}

// Union returns the entries with other's entries for keys not already
// present appended.
func (kc KeyedCollection[K, V]) Union(other KeyedCollection[K, V]) KeyedCollection[K, V] {
	out := kc.clone()
	for k, v := range other.All() {
		if !out.m.Has(k) {
			out.m.Set(k, v)
		}
	}
	return out
}

// DiffKeys returns the entries whose key is not in other.
func (kc KeyedCollection[K, V]) DiffKeys(other KeyedCollection[K, V]) KeyedCollection[K, V] {
	return kc.build(kc.m.Len(), func(k K, _ V) bool { return !other.Has(k) })
}

// IntersectByKeys returns the entries whose key is in other.
func (kc KeyedCollection[K, V]) IntersectByKeys(other KeyedCollection[K, V]) KeyedCollection[K, V] {
	return kc.build(kc.m.Len(), func(k K, _ V) bool { return other.Has(k) })
}

// SortKeysFunc returns the entries ordered by cmp applied to the keys.
func (kc KeyedCollection[K, V]) SortKeysFunc(cmp func(a, b K) int) KeyedCollection[K, V] {
	keys := kc.Keys().items
	slices.SortStableFunc(keys, cmp)
	return kc.reorder(keys)
}

// SortFunc returns the entries ordered by cmp applied to the values,
// keeping each value's key.
func (kc KeyedCollection[K, V]) SortFunc(cmp func(a, b V) int) KeyedCollection[K, V] {
	keys := kc.Keys().items
	slices.SortStableFunc(keys, func(a, b K) int {
		va, _ := kc.m.Get(a)
		vb, _ := kc.m.Get(b)
		return cmp(va, vb)
	})
	return kc.reorder(keys)
}

func (kc KeyedCollection[K, V]) reorder(keys []K) KeyedCollection[K, V] {
	out := omap.New[K, V](len(keys))
	for _, k := range keys {
		v, _ := kc.m.Get(k)
		out.Set(k, v)
	}
	return KeyedCollection[K, V]{m: out}
}

func (kc KeyedCollection[K, V]) clone() KeyedCollection[K, V] {
	if kc.m == nil {
		return NewKeyed[K, V]()
	}
	return KeyedCollection[K, V]{m: kc.m.Clone()}
}

// Clone returns a copy of the collection.
func (kc KeyedCollection[K, V]) Clone() KeyedCollection[K, V] { return kc.clone() }

// ToMap returns the entries as a Go map, losing the order.
func (kc KeyedCollection[K, V]) ToMap() map[K]V {
	if kc.m == nil {
		return map[K]V{}
	}
	return kc.m.ToMap()
}

// MarshalJSON encodes the entries as a JSON object in order.
func (kc KeyedCollection[K, V]) MarshalJSON() ([]byte, error) {
	if kc.m == nil {
		return []byte("{}"), nil
	}
	return kc.m.MarshalJSON()
}

// UnmarshalJSON decodes a JSON object, keeping the key order.
func (kc *KeyedCollection[K, V]) UnmarshalJSON(data []byte) error {
	m := omap.New[K, V](0)
	if err := json.Unmarshal(data, m); err != nil {
		return err
	}
	kc.m = m
	return nil
}

// MapValues returns the entries with each value converted by fn.
func MapValues[K comparable, V, U any](kc KeyedCollection[K, V], fn func(k K, v V) U) KeyedCollection[K, U] {
	out := omap.New[K, U](kc.Count())
	for k, v := range kc.All() {
		out.Set(k, fn(k, v))
	}
	return KeyedCollection[K, U]{m: out}
}

// FlipKeyed swaps keys and values. A repeated value keeps its first position
// and its last key.
func FlipKeyed[K, V comparable](kc KeyedCollection[K, V]) KeyedCollection[V, K] {
	out := omap.New[V, K](kc.Count())
	for k, v := range kc.All() {
		out.Set(v, k)
	}
	return KeyedCollection[V, K]{m: out}
}

// SortKeys returns the entries ordered by key.
func SortKeys[K cmp.Ordered, V any](kc KeyedCollection[K, V]) KeyedCollection[K, V] {
	return kc.SortKeysFunc(cmp.Compare[K])
}

// SortKeysDesc returns the entries ordered by key, descending.
func SortKeysDesc[K cmp.Ordered, V any](kc KeyedCollection[K, V]) KeyedCollection[K, V] {
	return kc.SortKeysFunc(func(a, b K) int { return cmp.Compare(b, a) })
}

// DiffAssoc returns the entries of kc whose key/value pair is not in other.
func DiffAssoc[K, V comparable](kc, other KeyedCollection[K, V]) KeyedCollection[K, V] {
	return kc.Filter(func(k K, v V) bool {
		ov, ok := other.Get(k)
		return !ok || ov != v
	})
}

// IntersectAssoc returns the entries of kc whose key/value pair is also in
// other.
func IntersectAssoc[K, V comparable](kc, other KeyedCollection[K, V]) KeyedCollection[K, V] {
	return kc.Filter(func(k K, v V) bool {
		ov, ok := other.Get(k)
		return ok && ov == v
	})
}
