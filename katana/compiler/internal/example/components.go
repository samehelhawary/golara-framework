package example

import "github.com/samehelhawary/golara-framework/katana"

// Badge is the data of the badge component, a class-based component:
// its exported fields are the props.
type Badge struct {
	katana.Component
	Label string
	Count int
}

// NewBadge returns the badge defaults.
func NewBadge() Badge { return Badge{Label: "new"} }

// ShouldRender skips badges without a label.
func (b Badge) ShouldRender() bool { return b.Label != "" }
