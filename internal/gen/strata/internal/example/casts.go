package example

import orm "github.com/samehelhawary/golara-framework/database/strata"

// Profile is a model whose fields are casts.
//
//golara:model
type Profile struct {
	orm.IDModel
	Settings orm.JSON[map[string]any] `db:"settings"`
	Roles    orm.JSON[[]Role]         `db:"roles"`
	Secret   orm.Encrypted[string]    `db:"secret"`
	Balance  orm.Decimal[orm.Scale2]  `db:"balance"`
	Birthday orm.Date                 `db:"birthday"`
	Website  orm.URI                  `db:"website"`
	Ref      orm.BinaryUUID           `db:"ref"`
	// Discount is a nullable cast: the generated Assign fills it.
	Discount *orm.Decimal[orm.Scale2] `db:"discount"`
}
