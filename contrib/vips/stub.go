//go:build !vips

package vips

import "github.com/samehelhawary/golara-framework/image"

// New returns ErrNotBuilt: the package was compiled without the vips tag.
func New(Options) (image.Driver, error) { return nil, ErrNotBuilt }

// Register returns ErrNotBuilt: the package was compiled without the vips
// tag.
func Register(*image.Manager, Options) error { return ErrNotBuilt }
