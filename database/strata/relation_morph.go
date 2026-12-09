package strata

import (
	"context"
	"errors"

	"github.com/samehelhawary/golara-framework/database"
)

// Morph is the field type of a MorphTo relation: the parent model of
// whatever type the row's type column names.
//
//	//golara:model
//	type Comment struct {
//		strata.IDModel
//		CommentableType string
//		CommentableID   int64
//		Commentable     *strata.Morph `rel:"morphTo"`
//	}
//
//	post, ok := strata.As[Post](comment.Commentable)
type Morph struct {
	// Type is the morph alias of the model (see MorphAlias).
	Type string
	// Model is a *T of the model type registered for Type.
	Model any
}

// As returns the model of a MorphTo field as a *T; ok is false when m is
// nil or holds another type.
func As[T any](m *Morph) (*T, bool) {
	if m == nil {
		return nil, false
	}
	t, ok := m.Model.(*T)
	return t, ok
}

// errMorphTODO is returned by the morph stubs until they are built.
var errMorphTODO = errors.New("strata: morph relations are not implemented yet")

// MorphAlias registers alias as the morph type stored for model type T
// (the source's Relation::morphMap / enforceMorphMap): polymorphic
// relations store aliases, never Go type names, and using a model with no
// alias in one is an error. Register aliases at boot. Stub.
func MorphAlias[T any](alias string) {}

// MorphAliasOf returns the morph alias of T. Stub.
func MorphAliasOf[T any]() (string, error) { return "", errMorphTODO }

// resolveMorph resolves a morph relation. Stub: implemented by the morph
// work.
func (r *Relation[P, R]) resolveMorph() error { return errMorphTODO }

// morphQuery returns the relation's query for one parent. Stub.
func (r *Relation[P, R]) morphQuery(ctx context.Context, p *P) *Q[R] {
	return errQ[R](errMorphTODO)
}

// morphEager eager loads a morph relation for all parents. Stub.
func (r *Relation[P, R]) morphEager(ctx context.Context, conn *database.Connection, parents []*P, n *eagerNode[P]) error {
	return errMorphTODO
}

// morphToLoadMissing loads a MorphTo relation where it is missing and
// the nested relations of the loaded ones. Stub.
func (r *Relation[P, R]) morphToLoadMissing(ctx context.Context, conn *database.Connection, parents []*P, n *eagerNode[P]) error {
	return errMorphTODO
}

// setMorphForeign sets m's morph id and type columns to p (MorphOne,
// MorphMany saves). Stub.
func (r *Relation[P, R]) setMorphForeign(p *P, m *R) error { return errMorphTODO }
