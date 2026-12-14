package models

import "github.com/samehelhawary/golara-framework/database/strata"

// Post is a row of the shared posts table.
//
//golara:model
type Post struct {
	strata.IDModel
	Title string `db:"title"`
	Body  string `db:"body"`
}
