package image

import (
	"errors"
	"testing"
)

func TestDetectMimeType(t *testing.T) {
	cases := map[string]string{
		"\xFF\xD8\xFF\xE0":                   "image/jpeg",
		"\x89PNG\r\n\x1a\n....":              "image/png",
		"GIF89a....":                         "image/gif",
		"GIF87a....":                         "image/gif",
		"RIFF\x00\x00\x00\x00WEBPVP8L":       "image/webp",
		"BM" + string(make([]byte, 30)):      "image/bmp",
		"II*\x00....":                        "image/tiff",
		"MM\x00*....":                        "image/tiff",
		"\xFF\x0A....":                       "image/jxl",
		"\x00\x00\x00\x0cJXL \r\n\x87\n":     "image/jxl",
		"\x00\x00\x00\x1cftypavif....":       "image/avif",
		"\x00\x00\x00\x1cftypavis....":       "image/avif",
		"\x00\x00\x00\x1cftypheic....":       "image/heic",
		"\x00\x00\x00\x1cftypmif1....":       "image/heif",
		"\x00\x00\x00\x1cftypisom....":       "application/octet-stream",
		"<svg xmlns='x'></svg>":              "image/svg+xml",
		"<?xml version='1.0'?>\n<svg></svg>": "image/svg+xml",
		"not-an-image":                       "text/plain",
		"":                                   "text/plain",
	}
	for in, want := range cases {
		if got := DetectMimeType([]byte(in)); got != want {
			t.Errorf("%q = %s, want %s", in, got, want)
		}
	}
}

func TestExtensions(t *testing.T) {
	// Source: ImageTest::test_extension_returns_jpg_for_jpeg, _avif_for_avif, _jxl_for_jxl, _bin_for_unknown_mime
	cases := map[string]string{
		"image/jpeg": "jpg", "image/png": "png", "image/gif": "gif", "image/webp": "webp",
		"image/avif": "avif", "image/x-avif": "avif", "image/heic": "heic", "image/heif": "heic",
		"image/x-heic": "heic", "image/jxl": "jxl", "image/x-jxl": "jxl", "image/bmp": "bmp",
		"image/svg+xml": "svg", "image/tiff": "tiff", "text/plain": "bin",
	}
	for in, want := range cases {
		if got := extensionFor(in); got != want {
			t.Errorf("%s = %s, want %s", in, got, want)
		}
	}
}

func TestFormats(t *testing.T) {
	if f, err := parseFormat(HEIF); f != HEIC || err != nil {
		t.Errorf("heif = %s %v", f, err)
	}
	if _, err := parseFormat("tiff"); !errors.Is(err, ErrUnsupportedFormat) {
		t.Errorf("tiff err = %v", err)
	}
	cases := map[Format]string{JPG: "image/jpeg", JPEG: "image/jpeg", PNG: "image/png", WebP: "image/webp", HEIF: "image/heic", AVIF: "image/avif", "": ""}
	for f, want := range cases {
		if got := f.MimeType(); got != want {
			t.Errorf("%s = %s", f, got)
		}
	}
	if formatOf("image/png") != PNG || formatOf("image/gif") != GIF || formatOf("image/bmp") != BMP || formatOf("image/webp") != WebP || formatOf("image/jpeg") != JPG {
		t.Error("formatOf")
	}
}
