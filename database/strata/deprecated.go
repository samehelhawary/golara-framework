package strata

import (
	"context"

	"github.com/samehelhawary/golara-framework/support/omap"
)

// Deprecated names, kept until 1.0. Each forwards to its replacement.

// FreshModels is FreshMany.
//
// Deprecated: use FreshMany. FreshModels will be removed in 1.0.
func FreshModels[T any](ctx context.Context, models []T, with ...any) ([]T, error) {
	return FreshMany(ctx, models, with...)
}

// QueueableIDs is QueueableIDMany.
//
// Deprecated: use QueueableIDMany. QueueableIDs will be removed in 1.0.
func QueueableIDs[T any](models []T) []any { return QueueableIDMany(models) }

// MarshalJSONSlice is MarshalJSONMany.
//
// Deprecated: use MarshalJSONMany. MarshalJSONSlice will be removed in 1.0.
func MarshalJSONSlice[T any](models []T) ([]byte, error) { return MarshalJSONMany(models) }

// ToMaps is ToMapMany.
//
// Deprecated: use ToMapMany. ToMaps will be removed in 1.0.
func ToMaps[T any](models []T) ([]*omap.Map[string, any], error) { return ToMapMany(models) }

// AssociateMorph is RelAssociateMorph.
//
// Deprecated: use RelAssociateMorph. AssociateMorph will be removed in 1.0.
func AssociateMorph[P, T any](r *Relation[P, *Morph], p P, m T) error {
	return RelAssociateMorph(r, p, m)
}

// DissociateMorph is RelDissociateMorph.
//
// Deprecated: use RelDissociateMorph. DissociateMorph will be removed in
// 1.0.
func DissociateMorph[P any](r *Relation[P, *Morph], p P) error { return RelDissociateMorph(r, p) }

// MorphQuery is RelMorphQuery.
//
// Deprecated: use RelMorphQuery. MorphQuery will be removed in 1.0.
func MorphQuery[T, P any](ctx context.Context, r *Relation[P, *Morph], p P) *Q[T] {
	return RelMorphQuery[T](ctx, r, p)
}

// GetDirty is Dirty.
//
// Deprecated: use Dirty. GetDirty will be removed in 1.0.
func GetDirty[T any](m T) map[string]any { return Dirty(m) }

// GetOriginal is Original.
//
// Deprecated: use Original. GetOriginal will be removed in 1.0.
func GetOriginal[T any](m T) map[string]any { return Original(m) }

// GetChanges is Changes.
//
// Deprecated: use Changes. GetChanges will be removed in 1.0.
func GetChanges[T any](m T) map[string]any { return Changes(m) }
