package example

import (
	orm "github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/internal/gen/strata/internal/example/enums"
)

// Task uses enum types of another package, which the generator cannot see
// into: strata assigns them by their kind.
//
//golara:model
type Task struct {
	orm.IDModel
	Stage enums.Stage  `db:"stage" fillable:""`
	Rank  enums.Rank   `db:"rank" fillable:""`
	Was   *enums.Stage `db:"was" fillable:""`
}
