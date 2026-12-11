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
	OwnerID int64            `db:"owner_id"`
	Owner   *shop.Customer   `rel:"belongsTo,foreignKey=owner_id,ownerKey=uuid,touch,withDefault"`
	Crest   *Crest           `rel:"hasOne,foreignKey=club_ref,localKey=id"`
	Crests  []*Crest         `rel:"hasMany"`
	Fans    []*shop.Customer `rel:"belongsToMany,table=club_fans,foreignPivotKey=club,relatedPivotKey=fan,parentKey=id,relatedKey=uuid,withPivot=since|level,timestamps,as=membership,touch"`
	URLPath []*Crest         `rel:"hasMany,foreignKey=path_id"`
}

// Crest belongs to a club.
//
//golara:model
type Crest struct {
	s.IDModel
	ClubID int64 `db:"club_id"`
	Club   *Club `rel:"belongsTo"`
}

// League reaches crests through its clubs and has polymorphic relations.
//
//golara:model
type League struct {
	s.IDModel
	Crests      []*Crest         `rel:"hasManyThrough,through=Club"`
	FirstCrest  *Crest           `rel:"hasOneThrough,through=Club,firstKey=league_id,secondKey=club_id,localKey=id,secondLocalKey=id,withDefault"`
	Buyers      []*shop.Customer `rel:"hasManyThrough,through=shop.Order"`
	Logo        *Crest           `rel:"morphOne,name=imageable,latestOfMany"`
	Badges      []*Crest         `rel:"morphMany,name=badgeable,type=kind,id=ref,localKey=id"`
	Owner       *s.Morph         `rel:"morphTo,type=owner_kind,id=owner_ref,ownerKey=id"`
	Commentable *s.Morph         `rel:"morphTo"`
	Tags        []*Crest         `rel:"morphToMany,name=taggable,table=taggables,withPivot=weight,timestamps"`
	Fans        []*shop.Customer `rel:"morphedByMany,name=likeable,foreignPivotKey=like_id,relatedPivotKey=likeable_id"`
	Newest      *Crest           `rel:"hasOne,oldestOfMany=created_at"`
	Priciest    *Crest           `rel:"hasOne,ofMany=price:MAX"`
	Newest2     *Crest           `rel:"morphOne,name=x,latestOfMany=created_at"`
}
