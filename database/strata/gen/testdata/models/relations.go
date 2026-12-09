package models

import (
	shop "example.com/shop/models"
	s "github.com/samehelhawary/golara-framework/database/strata"
)

// Club has relations of every kind, one to a model of another package.
//
//golara:model
type Club struct {
	s.IDModel
	OwnerID int64           `db:"owner_id"`
	Owner   *shop.Customer  `rel:"belongsTo,foreignKey=owner_id,ownerKey=uuid,touch,withDefault"`
	Crest   *Crest          `rel:"hasOne,foreignKey=club_ref,localKey=id"`
	Crests  []Crest         `rel:"hasMany"`
	Fans    []shop.Customer `rel:"belongsToMany,table=club_fans,foreignPivotKey=club,relatedPivotKey=fan,parentKey=id,relatedKey=uuid,withPivot=since|level,timestamps,as=membership,touch"`
	URLPath []Crest         `rel:"hasMany,foreignKey=path_id"`
}

// Crest belongs to a club.
//
//golara:model
type Crest struct {
	s.IDModel
	ClubID int64 `db:"club_id"`
	Club   *Club `rel:"belongsTo"`
}
