package forms

import "time"

// StorePost is a form request.
type StorePost struct {
	Title   string    `json:"title" validate:"required|string|max:255"`
	Body    string    `json:"body,omitempty" validate:"required"`
	Tags    []string  `json:"tags" validate:"array|max:5" each:"string|distinct"`
	Publish time.Time `json:"publish_at" validate:"nullable|date"`
	Author  Author    `json:"author" validate:"required|array"`
	Items   []Item    `json:"items" validate:"array"`
	Meta    *Meta     `json:"meta"`
	Ignored string    `json:"-" validate:"required"`
	secret  string    `validate:"required"`
	Count   int       `validate:"integer"`
	Timestamps
}

// Author is nested.
type Author struct {
	Name  string `json:"name" validate:"required"`
	Email string `json:"email" validate:"email"`
}

// Item is nested under a list.
type Item struct {
	SKU string `json:"sku" validate:"required"`
	Qty int    `json:"qty" validate:"integer|min:1"`
}

// Meta has no rules of its own.
type Meta struct {
	Note string `json:"note"`
}

// Timestamps is embedded.
type Timestamps struct {
	Created string `json:"created" validate:"date"`
}

// Custom declares its own rules and is skipped.
type Custom struct {
	Name string `validate:"required"`
}

// Rules is hand-written.
func (c *Custom) Rules() map[string]any { return nil }

// OwnDecode keeps its DecodeValidated.
type OwnDecode struct {
	Name string `json:"name" validate:"required"`
}

// DecodeValidated is hand-written.
func (o *OwnDecode) DecodeValidated(map[string]any) error { return nil }

// Tree recurses and stops.
type Tree struct {
	Name     string `json:"name" validate:"required"`
	Children []Tree `json:"children"`
}

var _ = time.Now
