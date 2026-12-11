package http

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFile(t *testing.T) {
	// Source: HttpUploadedFileTest / Illuminate\Http\File (hashName,
	// guessExtension through Symfony's File)
	dir := t.TempDir()
	png := filepath.Join(dir, "image.bin")
	if err := os.WriteFile(png, []byte("\x89PNG\r\n\x1a\n0000000000"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := NewFile(png)
	if f.Path() != png || f.Size() != 18 || f.MimeType() != "image/png" || f.Extension() != "png" {
		t.Errorf("File = %q %d %q %q", f.Path(), f.Size(), f.MimeType(), f.Extension())
	}
	name := f.HashName()
	if len(name) != 44 || !strings.HasSuffix(name, ".png") {
		t.Errorf("HashName = %q", name)
	}
	r, err := f.Open()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if len(b) != 18 {
		t.Errorf("Open read %d bytes", len(b))
	}

	bin := filepath.Join(dir, "data.CSV")
	if err := os.WriteFile(bin, []byte{0, 1, 2}, 0o600); err != nil {
		t.Fatal(err)
	}
	if e := NewFile(bin).Extension(); e != "csv" {
		t.Errorf("binary falls back to the name's extension: %q", e)
	}
	noext := filepath.Join(dir, "noext")
	if err := os.WriteFile(noext, []byte{0, 1}, 0o600); err != nil {
		t.Fatal(err)
	}
	if h := NewFile(noext).HashName(); len(h) != 40 {
		t.Errorf("HashName without extension = %q", h)
	}
	missing := NewFile(filepath.Join(dir, "missing"))
	if missing.Size() != -1 || missing.MimeType() != "application/octet-stream" {
		t.Errorf("missing file = %d %q", missing.Size(), missing.MimeType())
	}
	if guessExtension("application/wasm", "x") != "wasm" {
		t.Error("guessExtension from the mime tables")
	}
	if guessExtension("application/x-unknown-golara", "Bin") != "bin" {
		t.Error("guessExtension fallback")
	}
}
