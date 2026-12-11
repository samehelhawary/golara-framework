// Package example holds models for the golara gen models tests; the
// generated file is committed and checked against the generator.
package example

import (
	"time"

	orm "github.com/samehelhawary/golara-framework/database/strata"
)

//go:generate go run ../../../../../cmd/golara gen models

// User is a model with the common id and timestamps.
//
//golara:model
type User struct {
	orm.IDModel
	Name    string     `db:"name" fillable:""`
	Email   string     `db:"email" fillable:""`
	Bio     *string    `db:"bio" fillable:""`
	Admin   bool       `db:"is_admin"`
	Age     int        `db:"age"`
	Score   float64    `db:"score"`
	Small   int8       `db:"small"`
	Count   uint32     `db:"count"`
	Meta    []byte     `db:"meta"`
	Born    time.Time  `db:"born"`
	Seen    *time.Time `db:"seen"`
	Role    Role       `db:"role"`
	Level   Level      `db:"level"`
	Status  Status     `db:"status"`
	Tags    Tags       `db:"tags"`
	Temp    string     `db:"-"`
	Posts   []*Post    `rel:"hasMany"`
	private string     // unexported: not a column
}

// Private returns the unexported field, which is not a column.
func (u *User) Private() string { return u.private }

// Role is a named string type: it scans through the string adapter, so
// NULL is "".
type Role string

// Level is a named type over another named type.
type Level Role

// Status scans itself, so the generator leaves it alone.
type Status int

// Scan implements sql.Scanner.
func (s *Status) Scan(v any) error {
	if v == nil {
		*s = -1
		return nil
	}
	n, _ := v.(int64)
	*s = Status(n)
	return nil
}

// Tags is a named slice; it is scanned as is.
type Tags []byte

// Address is flattened into the models that embed it.
type Address struct {
	City string
	Zip  string `db:"postal_code"`
}

// Post is a model with its own key, a string key type and custom
// timestamp columns.
//
//golara:model table=blog_posts connection=blog key=uuid keytype=string updated_at= notrack
type Post struct {
	orm.Model
	UUID      string    `db:"uuid"`
	Title     string    `db:"title"`
	CreatedAt time.Time `db:"created_at"`
	Address
}

// PostComment has no timestamps.
//
//golara:model notimestamps
type PostComment struct {
	orm.Model
	ID   int64  `db:"id"`
	Body string `db:"body"`
}

// NotAModel has no directive and gets no code.
type NotAModel struct {
	Name string
}
