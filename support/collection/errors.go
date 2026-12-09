package collection

import "github.com/samehelhawary/golara-framework/support/seq"

// ErrItemNotFound is returned by FirstOrFail and Sole when no item matches.
// It is the same value as seq.ErrItemNotFound, so one errors.Is check covers
// eager and lazy code.
var ErrItemNotFound = seq.ErrItemNotFound

// MultipleItemsFoundError is returned by Sole when more than one item
// matches. It is the same type as seq.MultipleItemsFoundError.
type MultipleItemsFoundError = seq.MultipleItemsFoundError
