package image

import (
	"bytes"
	"fmt"
	"mime"
	"net/http"
)

// Format is an output image format.
type Format string

// The output formats the source framework accepts.
const (
	WebP Format = "webp"
	JPG  Format = "jpg"
	JPEG Format = "jpeg"
	PNG  Format = "png"
	GIF  Format = "gif"
	AVIF Format = "avif"
	HEIC Format = "heic"
	HEIF Format = "heif"
	JXL  Format = "jxl"
	BMP  Format = "bmp"
)

// DefaultQuality is the output quality used when none is set
// (ImageOutputOptions::DEFAULT_QUALITY).
const DefaultQuality = 70

// parseFormat validates f and normalises heif to heic.
func parseFormat(f Format) (Format, error) {
	switch f {
	case WebP, JPG, JPEG, PNG, GIF, AVIF, HEIC, JXL, BMP:
		return f, nil
	case HEIF:
		return HEIC, nil
	}
	return "", fmt.Errorf("%w: the [%s] format is not supported", ErrUnsupportedFormat, f)
}

// MimeType returns the MIME type of an encoded format.
func (f Format) MimeType() string {
	switch f {
	case JPG, JPEG:
		return "image/jpeg"
	case HEIF:
		return "image/heic"
	case "":
		return ""
	}
	return "image/" + string(f)
}

// DetectMimeType sniffs the MIME type of image data, as finfo does for the
// image formats: jpeg, png, gif, webp, bmp, tiff, avif, heic, jxl and svg.
// Anything else falls back to net/http's sniffing, without parameters.
func DetectMimeType(b []byte) string {
	switch {
	case bytes.HasPrefix(b, []byte{0xFF, 0xD8, 0xFF}):
		return "image/jpeg"
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		return "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		return "image/webp"
	case bytes.HasPrefix(b, []byte("BM")) && len(b) >= 26:
		return "image/bmp"
	case bytes.HasPrefix(b, []byte("II*\x00")), bytes.HasPrefix(b, []byte("MM\x00*")):
		return "image/tiff"
	case bytes.HasPrefix(b, []byte{0xFF, 0x0A}),
		bytes.HasPrefix(b, []byte("\x00\x00\x00\x0cJXL \r\n\x87\n")):
		return "image/jxl"
	}
	if len(b) >= 12 && string(b[4:8]) == "ftyp" {
		switch string(b[8:12]) {
		case "avif", "avis":
			return "image/avif"
		case "heic", "heix", "hevc", "hevx", "heim", "heis":
			return "image/heic"
		case "mif1", "msf1":
			return "image/heif"
		}
	}
	head := b
	if len(head) > 512 {
		head = head[:512]
	}
	trimmed := bytes.TrimSpace(head)
	if bytes.HasPrefix(trimmed, []byte("<svg")) ||
		(bytes.HasPrefix(trimmed, []byte("<?xml")) && bytes.Contains(head, []byte("<svg"))) {
		return "image/svg+xml"
	}
	t, _, err := mime.ParseMediaType(http.DetectContentType(b))
	if err != nil {
		return "application/octet-stream"
	}
	return t
}

// extensionFor maps a MIME type to a file extension (Image::extension).
func extensionFor(mimeType string) string {
	switch mimeType {
	case "image/jpeg":
		return "jpg"
	case "image/png":
		return "png"
	case "image/gif":
		return "gif"
	case "image/webp":
		return "webp"
	case "image/avif", "image/x-avif":
		return "avif"
	case "image/heic", "image/x-heic", "image/heif":
		return "heic"
	case "image/jxl", "image/x-jxl":
		return "jxl"
	case "image/bmp":
		return "bmp"
	case "image/svg+xml":
		return "svg"
	case "image/tiff":
		return "tiff"
	}
	return "bin"
}

// supportedInput lists the input types the source's drivers accept.
func supportedInput(mimeType string) bool {
	switch mimeType {
	case "image/jpeg", "image/png", "image/bmp", "image/gif", "image/webp",
		"image/avif", "image/x-avif", "image/heic", "image/x-heic", "image/heif",
		"image/jxl", "image/x-jxl":
		return true
	}
	return false
}
