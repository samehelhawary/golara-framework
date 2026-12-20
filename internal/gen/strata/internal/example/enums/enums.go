// Package enums holds enum types of another package than the models, as
// golara make:enum writes them in app/enums.
package enums

// Stage is a string-backed enum.
type Stage string

// The stages.
const (
	StageNew  Stage = "new"
	StageDone Stage = "done"
)

// Rank is an integer-backed enum.
type Rank int
