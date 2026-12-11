// Package example holds structs marked //golara:schema; its zz_schemas.go is
// written by golara gen schemas and checked by the jsonschema tests.
package example

import "time"

// Status is a post's state.
type Status string

// Base carries the fields every record has.
type Base struct {
	ID      int64     `json:"id"`
	Created time.Time `json:"created_at"`
}

// Post is a blog post.
//
//golara:schema
type Post struct {
	Base
	// The headline.
	Title  string   `json:"title" jsonschema:"min=1,max=120"`
	Body   string   `json:"body,omitempty"`
	Status Status   `json:"status" jsonschema:"enum=draft|published,title=State"`
	Tags   []string `json:"tags" jsonschema:"unique,max=5"`
	Rating *float64 `json:"rating" jsonschema:"min=0,max=5,multipleOf=0.5"`
	Author Author   `json:"author"`
	Extra  map[string]int
	Email  string `json:"email,omitempty" jsonschema:"format=email,pattern=^.+@.+$,required"`
	Draft  bool   `json:"draft" jsonschema:"optional,description=Not yet published."`
	Skip   string `json:"-"`
}

// Author writes posts.
//
//golara:schema
type Author struct {
	Name     string    `json:"name"`
	Comments []*string `json:"comments,omitzero" jsonschema:"nullable"`
	Raw      []byte    `json:"raw"`
}
