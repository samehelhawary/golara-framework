package example

import (
	"context"
	"errors"

	orm "github.com/samehelhawary/golara-framework/database/strata"
)

// Article has ULID keys, soft deletes, a creating hook and a prune
// query.
//
//golara:model
type Article struct {
	orm.ULIDModel
	orm.SoftDeletes
	Title string `db:"title" fillable:""`
	Views int    `db:"views"`
}

// errNoTitle is returned when an article without a title is created.
var errNoTitle = errors.New("example: an article needs a title")

// Creating refuses articles without a title.
func (a *Article) Creating(context.Context) error {
	if a.Title == "" {
		return errNoTitle
	}
	return nil
}

// Prunable prunes the trashed articles.
func (*Article) Prunable(q *orm.Q[*Article]) *orm.Q[*Article] { return q.OnlyTrashed() }
