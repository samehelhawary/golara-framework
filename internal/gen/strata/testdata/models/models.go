package models

import (
	"time"

	s "github.com/samehelhawary/golara-framework/database/strata"
)

// Account uses an aliased strata import and every basic kind.
//
//golara:model table=accounts
type Account struct {
	s.IDModel
	Name     string
	Flag     bool      `db:"flag"`
	I8       int8      `db:"i8"`
	I16      int16     `db:"i16"`
	I32      int32     `db:"i32"`
	U        uint      `db:"u"`
	U8       uint8     `db:"u8"`
	U16      uint16    `db:"u16"`
	U64      uint64    `db:"u64"`
	F32      float32   `db:"f32"`
	B        byte      `db:"b"`
	R        rune      `db:"r"`
	Note     *string   `db:"note"`
	Payload  []byte    `db:"payload"`
	Settings Settings  `db:"settings"`
	Stamp    time.Time `db:"stamp"`
	Kind     Kind      `db:"kind"`
	Blob     Blob      `db:"blob"`
	Custom   Custom    `db:"custom"`
	When     Moment    `db:"moment"`
	Maybe    *Custom   `db:"maybe"`
}

// Kind is a named int.
type Kind int16

// Blob is a named byte slice.
type Blob []uint8

// Custom scans itself.
type Custom string

// Scan implements sql.Scanner.
func (c *Custom) Scan(any) error { return nil }

// Moment is a named time.
type Moment time.Time

// Settings is stored as one column.
type Settings struct{ Theme string }

type (
	// Tag is in a grouped declaration with its own directive.
	//golara:model notimestamps
	Tag struct {
		s.Model
		ID   int64
		Name string
	}
	// Plain is not a model.
	Plain struct{ X int }
)

// Doc uses ULID keys, soft deletes, mass-assignment tags and a read-only
// aggregate column.
//
//golara:model uniqueids=id,ref
type Doc struct {
	s.ULIDModel
	s.SoftDeletes
	Ref        string `db:"ref"`
	Title      string `db:"title" fillable:""`
	Body       string `db:"body" fillable:""`
	PagesCount int64  `readonly:""`
}

// Secret guards one column and soft deletes with its own column.
//
//golara:model uuid4 notimestamps softdeletes=removed_at
type Secret struct {
	s.Model
	ID        string     `db:"id"`
	Admin     bool       `db:"is_admin" guarded:""`
	RemovedAt *time.Time `db:"removed_at"`
	Meta      Settings   `db:"meta" fillable:""`
}

// Open is not guarded.
//
//golara:model unguarded notimestamps
type Open struct {
	s.Model
	ID int64
}
