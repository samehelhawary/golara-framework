package models

import (
	"time"

	s "github.com/samehelhawary/golara-framework/database/strata"
)

// Member covers the serialization settings: hidden, visible and format
// tags, the hidden, appends and quoted dateformat options, and the JSON
// kinds of its fields.
//
//golara:model hidden=updated_at appends=full_name|is_new dateformat="2006-01-02 15:04:05"
type Member struct {
	s.IDModel
	First    string     `hidden:""`
	Last     string     `visible:""`
	Born     s.Date     `format:"2006-01-02"`
	Seen     *time.Time `format:"15:04"`
	Level    Level
	Grade    *Level
	Mood     Mood
	Nick     *string
	Age      *int
	Weight   *float32
	Active   *bool
	Raw      []byte
	Blob     Blob
	Prefs    s.JSON[map[string]any]
	Counter  uint32
	Ratio    float64
	Settings *Settings
}

// Level is a named string written directly.
type Level string

// Mood marshals itself, so it is written through AppendJSONValue.
type Mood int

// MarshalText implements encoding.TextMarshaler.
func (m Mood) MarshalText() ([]byte, error) { return []byte("ok"), nil }

// FullName is an append.
func (m *Member) FullName() string { return m.First + " " + m.Last }

// IsNew is an append.
func (m Member) IsNew() bool { return m.ID == 0 }

// Raw declares its own MarshalJSON and so sets nojson.
//
//golara:model nojson notimestamps
type Raw struct {
	s.Model
	ID int64
}

// MarshalJSON is the model's own.
func (r Raw) MarshalJSON() ([]byte, error) { return []byte(`{}`), nil }
