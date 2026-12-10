package strata

import (
	"context"
	"errors"
)

// Helpers for slices of models: the source framework's Eloquent
// Collection methods that compare models by key. Keys compare loosely,
// as the source's ==: an int64 1 and a string "1" are the same key.

// ModelKeys returns the primary keys of models (the source's modelKeys).
func ModelKeys[T any](models []T) []any {
	out := make([]any, len(models))
	for i := range models {
		out[i] = Key(&models[i])
	}
	return out
}

// FindIn returns the model of models whose key is key (the source's
// Collection::find); ok is false when there is none.
func FindIn[T any](models []T, key any) (*T, bool) {
	k := dictKey(key)
	for i := range models {
		if dictKey(Key(&models[i])) == k {
			return &models[i], true
		}
	}
	return nil, false
}

// ContainsKey reports whether a model of models has key (the source's
// Collection::contains with a key or a model; pass Key(&m) for a model).
func ContainsKey[T any](models []T, key any) bool {
	_, ok := FindIn(models, key)
	return ok
}

// Dictionary maps the keys of models (normalized, so an int key and its
// string form are one entry) to the models (the source's getDictionary).
func Dictionary[T any](models []T) map[any]*T {
	out := make(map[any]*T, len(models))
	for i := range models {
		out[dictKey(Key(&models[i]))] = &models[i]
	}
	return out
}

// dictKey is the comparable map key of a model key: its string form for
// the integer and string keys, else the normalized key.
func dictKey(k any) any {
	if s, ok := asKeyString(k); ok {
		return s
	}
	return normalizeKey(k)
}

// asKeyString renders integer and string keys alike.
func asKeyString(k any) (string, bool) {
	a, _, ok := matchKey(k)
	if !ok {
		return "", false
	}
	s, err := asString(a)
	return s, err == nil
}

// UniqueModels returns models without the later models with a key seen
// before (the source's unique on keys).
func UniqueModels[T any](models []T) []T {
	seen := map[any]bool{}
	out := make([]T, 0, len(models))
	for i := range models {
		k := dictKey(Key(&models[i]))
		if !seen[k] {
			seen[k] = true
			out = append(out, models[i])
		}
	}
	return out
}

// DuplicateModels returns the models whose key an earlier model has (the
// source's duplicates on keys).
func DuplicateModels[T any](models []T) []T {
	seen := map[any]bool{}
	var out []T
	for i := range models {
		k := dictKey(Key(&models[i]))
		if seen[k] {
			out = append(out, models[i])
		}
		seen[k] = true
	}
	return out
}

// DiffModels returns the models of a whose key no model of b has (the
// source's diff).
func DiffModels[T any](a, b []T) []T {
	return filterByKeys(a, Dictionary(b), false)
}

// IntersectModels returns the models of a whose key a model of b has
// (the source's intersect).
func IntersectModels[T any](a, b []T) []T {
	return filterByKeys(a, Dictionary(b), true)
}

// MergeModels returns a with the models of b added, a model of b
// replacing the model of a with its key (the source's merge).
func MergeModels[T any](a, b []T) []T {
	out := make([]T, len(a), len(a)+len(b))
	copy(out, a)
	at := map[any]int{}
	for i := range out {
		at[dictKey(Key(&out[i]))] = i
	}
	for i := range b {
		k := dictKey(Key(&b[i]))
		if j, ok := at[k]; ok {
			out[j] = b[i]
			continue
		}
		at[k] = len(out)
		out = append(out, b[i])
	}
	return out
}

// OnlyKeys returns the models whose key is one of keys (the source's
// only); no keys returns models.
func OnlyKeys[T any](models []T, keys ...any) []T {
	if len(keys) == 0 {
		return models
	}
	return filterByKeys(models, keySet(keys), true)
}

// ExceptKeys returns the models whose key is none of keys (the source's
// except).
func ExceptKeys[T any](models []T, keys ...any) []T {
	return filterByKeys(models, keySet(keys), false)
}

func keySet(keys []any) map[any]bool {
	set := make(map[any]bool, len(keys))
	for _, k := range keys {
		set[dictKey(k)] = true
	}
	return set
}

// filterByKeys keeps the models whose key is (keep) or is not (!keep) in
// set, a map keyed by dictKey.
func filterByKeys[T any, V any](models []T, set map[any]V, keep bool) []T {
	var out []T
	for i := range models {
		_, in := set[dictKey(Key(&models[i]))]
		if in == keep {
			out = append(out, models[i])
		}
	}
	return out
}

// FreshModels reloads models from the database, in their order, leaving
// out those that no longer exist (the source's Collection::fresh), with
// the relations of with eager loaded.
func FreshModels[T any](ctx context.Context, models []T, with ...any) ([]T, error) {
	if len(models) == 0 {
		return nil, nil
	}
	q, err := QueryFor(ctx, models)
	if err != nil {
		return nil, err
	}
	if len(with) > 0 {
		q = q.With(with...)
	}
	found, err := q.Get(ctx)
	if err != nil {
		return nil, err
	}
	byKey := Dictionary(found)
	out := make([]T, 0, len(found))
	for i := range models {
		if m, ok := byKey[dictKey(Key(&models[i]))]; ok {
			out = append(out, *m)
		}
	}
	return out, nil
}

// ErrEmptyCollection is returned by QueryFor for no models.
var ErrEmptyCollection = errors.New("strata: unable to create a query for an empty collection")

// QueryFor returns a query for models, by key (the source's
// Collection::toQuery). No models is ErrEmptyCollection.
func QueryFor[T any](ctx context.Context, models []T) (*Q[T], error) {
	if len(models) == 0 {
		return nil, ErrEmptyCollection
	}
	q := Query[T](ctx)
	if err := q.Err(); err != nil {
		return nil, err
	}
	return q.WhereKey(ModelKeys(models)), nil
}
