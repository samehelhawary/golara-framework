// Package vips is the libvips image driver for Golara's image package,
// the fast path that also encodes WebP, AVIF, HEIC and JPEG XL (the source
// framework's imagick driver).
//
// It is a separate Go module, so applications that do not use it do not
// need cgo or libvips. The driver is compiled only with the "vips" build
// tag, which requires cgo and libvips (8.10 or later) with its development
// headers:
//
//	apt-get install libvips-dev    # Debian, Ubuntu
//	brew install vips              # macOS
//	go build -tags vips ./...
//
// Register it on the image manager and select it with images.default =
// "vips" or Image.Using("vips"):
//
//	if err := vips.Register(image.Default(), vips.Options{}); err != nil { … }
//	b, err := image.FromUpload(f).Cover(400, 400).ToWebp().ToBytes(ctx)
//
// Without the tag, Register and New return ErrNotBuilt, so code that
// registers the driver still compiles everywhere.
//
// Custom transformation handlers receive and return *vips.ImageRef from
// github.com/davidbyttow/govips/v2/vips.
package vips

import "errors"

// Name is the driver name the image manager knows the driver by.
const Name = "vips"

// ErrNotBuilt is returned when the package was compiled without the vips
// build tag.
var ErrNotBuilt = errors.New("vips: the libvips driver is not compiled in; build with -tags vips (needs cgo and libvips)")

// Options configures the driver.
type Options struct {
	// MaxPixels bounds width × height; 0 means image.DefaultMaxPixels, a
	// negative value disables the check.
	MaxPixels int64
	// ConcurrencyLevel, MaxCacheMem and MaxCacheSize tune libvips at its
	// first start; zero values keep libvips' defaults.
	ConcurrencyLevel int
	MaxCacheMem      int
	MaxCacheSize     int
}
