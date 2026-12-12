package example

import (
	orm "github.com/samehelhawary/golara-framework/database/strata"
)

// Region has many sales and one first sale through its stores, and its
// latest and its biggest sale across them.
//
//golara:model
type Region struct {
	orm.IDModel
	Name        string  `db:"name" fillable:""`
	Sales       []*Sale `rel:"hasManyThrough,through=Store"`
	FirstSale   *Sale   `rel:"hasOneThrough,through=Store,withDefault"`
	LatestSale  *Sale   `rel:"hasOneThrough,through=Store,latestOfMany"`
	BiggestSale *Sale   `rel:"hasOneThrough,through=Store,ofMany=amount|id:max"`
}

// Store belongs to a region; it has its latest and its biggest sale.
//
//golara:model
type Store struct {
	orm.IDModel
	RegionID    int64  `db:"region_id"`
	Name        string `db:"name" fillable:""`
	LatestSale  *Sale  `rel:"hasOne,latestOfMany"`
	BiggestSale *Sale  `rel:"hasOne,ofMany=amount:max"`
}

// Sale belongs to a store.
//
//golara:model
type Sale struct {
	orm.IDModel
	StoreID int64 `db:"store_id"`
	Amount  int64 `db:"amount" fillable:""`
}
