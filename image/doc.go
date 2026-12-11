// Package image is the source framework's Image component: an immutable,
// lazy image pipeline over pluggable drivers.
//
//	img := image.FromUpload(upload).Orient().Cover(400, 400).Sharpen(10).ToJpg().Quality(80)
//	b, err := img.ToBytes(ctx)
//	path, err := img.Store(ctx, "avatars")
//
// Every method that changes the image returns a new *Image: variants made
// from one source are independent. Nothing is read or decoded until an
// output method (ToBytes, Encode, Dimensions, MimeType, Store…) runs, and
// the source's bytes are read at most once, even across variants.
//
// # Drivers
//
// The default "pure" driver is pure Go (image/*, golang.org/x/image and
// disintegration/imaging): it decodes JPEG, PNG, GIF, BMP and WebP and
// encodes JPEG, PNG, GIF and BMP. WebP, AVIF, HEIC and JPEG XL output need
// the libvips driver from contrib/vips. Drivers are chosen with the
// images.default configuration key, Manager.Extend and Image.Using.
//
// Decoding is guarded against decompression bombs: an image larger than
// MaxPixels (Options.MaxPixels; 100 megapixels by default) is refused
// before its pixels are decoded.
//
// # Differences from the source framework
//
// Errors are returned rather than thrown: a builder call with invalid
// arguments (Resize with no dimension, an unknown format) records the
// error, and the next output method returns it. The gd and imagick
// drivers become pure and vips. Images refuse JSON marshalling, as the
// source refuses serialization.
package image
