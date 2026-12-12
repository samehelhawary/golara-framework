// Package example holds Katana templates compiled by golara gen views,
// with their generated code checked in: the tests render them, check
// that regenerating changes nothing, and benchmark rendering against
// hand-written code.
package example

//go:generate go run ../../../../../../cmd/golara gen views .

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
