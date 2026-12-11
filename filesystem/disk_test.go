package filesystem

import (
	"errors"
	"testing"
)

func TestNormalizePath(t *testing.T) {
	// Source: Flysystem WhitespacePathNormalizerTest, via
	// FilesystemAdapterTest::testPathResolvesRelativeSegmentsTheSameWayTheDriverDoes
	cases := map[string]string{
		"":                   "",
		"/":                  "",
		"a.txt":              "a.txt",
		"/a/b.txt":           "a/b.txt",
		"a/b/":               "a/b",
		`a\b\c.txt`:          "a/b/c.txt",
		"a/./b.txt":          "a/b.txt",
		"a//b.txt":           "a/b.txt",
		"foo/baz/../bar.txt": "foo/bar.txt",
		"a/..":               "",
		"..dots/x..y":        "..dots/x..y",
		".hidden":            ".hidden",
		"a b/c d.txt":        "a b/c d.txt",
	}
	for in, want := range cases {
		got, err := NormalizePath(in)
		if err != nil || got != want {
			t.Errorf("NormalizePath(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"..", "../a", "a/../../b", `..\a`, "/../a"} {
		if _, err := NormalizePath(in); !errors.Is(err, ErrPathTraversal) {
			t.Errorf("NormalizePath(%q) = %v, want ErrPathTraversal", in, err)
		}
	}
	for _, in := range []string{"a\x00b", "a\nb", "a\tb", "a\u200bb"} {
		if _, err := NormalizePath(in); !errors.Is(err, ErrCorruptedPath) {
			t.Errorf("NormalizePath(%q) = %v, want ErrCorruptedPath", in, err)
		}
	}
}

func TestJoinPathAndVisibility(t *testing.T) {
	if got := JoinPath("", "/a/", "", "b/", "/c.txt"); got != "a/b/c.txt" {
		t.Errorf("JoinPath = %q", got)
	}
	if v, err := ParseVisibility("private"); err != nil || v != Private {
		t.Errorf("ParseVisibility(private) = %q, %v", v, err)
	}
	if _, err := ParseVisibility("secret"); err == nil || err.Error() != "filesystem: unknown visibility: secret." {
		t.Errorf("ParseVisibility(secret) = %v", err)
	}
	o := ApplyPutOptions([]PutOption{WithVisibility(Public), WithMimeType("text/plain"), WithMetadata(map[string]string{"a": "1"}), WithOption("CacheControl", "max-age=1"), nil})
	if o.Visibility != Public || o.MimeType != "text/plain" || o.Metadata["a"] != "1" || o.Extra["CacheControl"] != "max-age=1" {
		t.Errorf("ApplyPutOptions = %+v", o)
	}
	u := ApplyURLOptions([]URLOption{WithURLParam("ResponseContentType", "text/plain"), nil})
	if u.Params["ResponseContentType"] != "text/plain" {
		t.Errorf("ApplyURLOptions = %+v", u)
	}
}

func TestDetectMimeType(t *testing.T) {
	// Source: FilesystemAdapterTest::testMimeTypeNotDetected and Flysystem's
	// FinfoMimeTypeDetector (inconclusive types fall back to the extension).
	cases := []struct {
		path string
		head []byte
		want string
	}{
		{"a.png", []byte("\x89PNG\r\n\x1a\n0000"), "image/png"},
		{"a.txt", []byte("hello"), "text/plain"},
		{"a.css", []byte("body{}"), "text/css"},
		{"a.json", []byte(`{"a":1}`), "application/json"},
		{"a.unknownext", []byte("hello"), "text/plain"},
		{"empty.txt", nil, "text/plain"},
		{"empty", nil, "application/x-empty"},
		{"x.bin", []byte{0, 1, 2, 3}, "application/octet-stream"},
		{"x.pdf", []byte{0, 1, 2, 3}, "application/pdf"},
	}
	for _, tt := range cases {
		if got := DetectMimeType(tt.path, tt.head); got != tt.want {
			t.Errorf("DetectMimeType(%q) = %q, want %q", tt.path, got, tt.want)
		}
	}
	if MimeTypeByExtension("noext") != "" || MimeTypeByExtension("a.WEBP") != "image/webp" {
		t.Error("MimeTypeByExtension")
	}
}
