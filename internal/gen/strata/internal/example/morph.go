package example

import (
	orm "github.com/samehelhawary/golara-framework/database/strata"
)

// The morph models: photos and clips have reactions (morphMany), a
// cover (morphOne, the latest of many) and labels (morphToMany); a
// reaction and a cover point back at a photo or a clip (morphTo); a
// label lists its photos (morphedByMany).

// Photo is reactable, coverable and labelable.
//
//golara:model
type Photo struct {
	orm.IDModel
	Title     string      `db:"title" fillable:""`
	Reactions []*Reaction `rel:"morphMany,name=reactable"`
	Cover     *Cover      `rel:"morphOne,name=coverable,latestOfMany"`
	Labels    []*Label    `rel:"morphToMany,name=labelable"`
}

// Clip is reactable.
//
//golara:model
type Clip struct {
	orm.IDModel
	Title     string      `db:"title" fillable:""`
	Reactions []*Reaction `rel:"morphMany,name=reactable"`
}

// Reaction belongs to a photo or a clip.
//
//golara:model
type Reaction struct {
	orm.IDModel
	ReactableType string     `db:"reactable_type"`
	ReactableID   int64      `db:"reactable_id"`
	Body          string     `db:"body" fillable:""`
	Reactable     *orm.Morph `rel:"morphTo"`
}

// Cover belongs to a photo.
//
//golara:model
type Cover struct {
	orm.IDModel
	CoverableType string     `db:"coverable_type"`
	CoverableID   int64      `db:"coverable_id"`
	URL           string     `db:"url" fillable:""`
	Coverable     *orm.Morph `rel:"morphTo"`
}

// Label is attached to photos through the labelables pivot.
//
//golara:model
type Label struct {
	orm.IDModel
	Name   string   `db:"name" fillable:""`
	Secret string   `db:"secret" hidden:""`
	Photos []*Photo `rel:"morphedByMany,name=labelable"`
}
