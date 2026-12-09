package strata

import (
	"context"
	"errors"

	"github.com/samehelhawary/golara-framework/database"
)

// ThroughModel describes the intermediate model of a HasOneThrough or
// HasManyThrough relation. The generator emits ThroughOf[M]() for the
// through=M option; the related Meta is looked up on first use, so M may
// live in another package.
type ThroughModel struct {
	meta func() (*throughMeta, error)
}

// throughMeta is the part of the intermediate model's Meta a through
// relation needs.
type throughMeta struct {
	Name, Table, PrimaryKey, SoftDelete string
}

// ThroughOf returns the ThroughModel of model type M.
func ThroughOf[M any]() *ThroughModel {
	return &ThroughModel{meta: func() (*throughMeta, error) {
		m, err := MetaOf[M]()
		if err != nil {
			return nil, err
		}
		return &throughMeta{Name: m.Name, Table: m.Table, PrimaryKey: m.PrimaryKey, SoftDelete: m.SoftDelete}, nil
	}}
}

// errThroughTODO is returned by the through stubs until they are built.
var errThroughTODO = errors.New("strata: through relations are not implemented yet")

// resolveThrough resolves a HasOneThrough or HasManyThrough relation.
// Stub: implemented by the through work.
func (r *Relation[P, R]) resolveThrough() error { return errThroughTODO }

// throughQuery returns R joined to the intermediate table, constrained
// to p. Stub.
func (r *Relation[P, R]) throughQuery(ctx context.Context, p *P) *Q[R] {
	return errQ[R](errThroughTODO)
}

// throughEager loads the relation for all parents with one query. Stub.
func (r *Relation[P, R]) throughEager(ctx context.Context, conn *database.Connection, parents []*P, n *eagerNode[P]) error {
	return errThroughTODO
}
