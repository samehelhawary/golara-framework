// Package parity holds Katana templates that use only the syntax
// runtime templates support. They are compiled by golara gen views (the
// generated code is checked in) and also rendered by package
// katana/dynamic; the tests check that both give the same bytes.
package parity

//go:generate go run ../../../../cmd/golara gen views .

// Item is a row of the list page.
type Item struct {
	ID    int
	Name  string
	Price float64
	Tags  []string
}

// User is a row of the flow page.
type User struct {
	Name  string
	Admin bool
	Roles []string
}

// Post is a row of the posts pages.
type Post struct {
	ID    int
	Title string
}
