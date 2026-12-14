package models

import "github.com/goravel/framework/database/orm"

// Post is a row of the shared posts table.
type Post struct {
	orm.Model
	Title string `json:"title"`
	Body  string `json:"body"`
}
