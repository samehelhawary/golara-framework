package image

import (
	"errors"
	"fmt"
)

var (
	// ErrUnsupportedFormat is returned for an input the driver cannot decode
	// or an output format it cannot encode.
	ErrUnsupportedFormat = errors.New("image: format not supported")
	// ErrUnsupportedTransformation is returned for a transformation the
	// driver has no handler for.
	ErrUnsupportedTransformation = errors.New("image: transformation not supported")
	// ErrTooLarge is returned when an image has more pixels than the
	// driver's MaxPixels.
	ErrTooLarge = errors.New("image: image too large")
	// ErrInvalidArgument is returned for invalid builder arguments, such as
	// Resize with no dimension.
	ErrInvalidArgument = errors.New("image: invalid argument")
	// ErrInvalidData is returned when the source data cannot be read, such
	// as invalid base64.
	ErrInvalidData = errors.New("image: invalid image data")
	// ErrNoDimensions is returned when the dimensions of the image cannot be
	// determined.
	ErrNoDimensions = errors.New("image: unable to determine the dimensions of the image")
	// ErrNotSerializable is returned when an image is marshalled.
	ErrNotSerializable = errors.New("image: images cannot be serialized; store the image first and serialize the path instead")
)

// Error is a failure while processing an image: the source framework's
// ImageException wrapping a driver failure.
type Error struct {
	Msg string
	Err error
}

func (e *Error) Error() string { return "image: " + e.Msg }

// Unwrap returns the underlying error.
func (e *Error) Unwrap() error { return e.Err }

// imageError reports whether err already comes from this package.
func imageError(err error) bool {
	var e *Error
	if errors.As(err, &e) {
		return true
	}
	for _, s := range []error{ErrUnsupportedFormat, ErrUnsupportedTransformation, ErrTooLarge, ErrInvalidArgument, ErrInvalidData, ErrNoDimensions} {
		if errors.Is(err, s) {
			return true
		}
	}
	return false
}

// wrapProcess wraps a driver failure as the source's "Failed to process
// image" exception, leaving the package's own errors alone.
func wrapProcess(err error) error {
	if err == nil || imageError(err) {
		return err
	}
	return &Error{Msg: fmt.Sprintf("failed to process image: %v", err), Err: err}
}
