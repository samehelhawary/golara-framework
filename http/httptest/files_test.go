package httptest

import (
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
)

func TestFakeFiles(t *testing.T) {
	// Source: HttpTestingFileFactoryTest (create, createWithContent, image)
	f := CreateFile("document.pdf", 2, "application/pdf")
	if f.ClientName() != "document.pdf" || f.Size() != 2048 || f.ClientMimeType() != "application/pdf" {
		t.Errorf("CreateFile = %q %d %q", f.ClientName(), f.Size(), f.ClientMimeType())
	}
	if f.Extension() != "pdf" {
		t.Errorf("Extension = %q", f.Extension())
	}
	if g := CreateFile("plain.txt", 0); g.ClientMimeType() != "text/plain; charset=utf-8" || g.Size() != 0 {
		t.Errorf("guessed type = %q", g.ClientMimeType())
	}
	if g := CreateFile("noext", 0); g.ClientMimeType() != "application/octet-stream" {
		t.Errorf("unknown type = %q", g.ClientMimeType())
	}
	c := CreateFileWithContent("hello.txt", []byte("hello"))
	r, _ := c.Open()
	b, _ := io.ReadAll(r)
	_ = r.Close()
	if string(b) != "hello" {
		t.Errorf("CreateFileWithContent = %q", b)
	}
	for name, format := range map[string]string{"a.png": "png", "b.jpg": "jpeg", "c.jpeg": "jpeg", "d.gif": "gif"} {
		img := Image(name, 7, 5)
		r, _ := img.Open()
		cfg, got, err := image.DecodeConfig(r)
		_ = r.Close()
		if err != nil || got != format || cfg.Width != 7 || cfg.Height != 5 {
			t.Errorf("Image(%s) = %s %dx%d %v", name, got, cfg.Width, cfg.Height, err)
		}
	}
	if img := Image("default.png"); img.Size() == 0 {
		t.Error("default image empty")
	}
	func() {
		defer func() {
			if recover() == nil {
				t.Error("Image(.bmp) did not panic")
			}
		}()
		Image("x.bmp")
	}()

	req := MultipartRequest("POST", "/upload", map[string]string{"title": "t"}, map[string]*http.UploadedFile{"avatar": Image("me.png")})
	c2 := httpKit.Acquire(nil, req)
	defer httpKit.Release(c2)
	up, err := c2.FormFile("avatar")
	if err != nil || up.ClientName() != "me.png" || up.Extension() != "png" || c2.Input("title") != "t" {
		t.Errorf("MultipartRequest: %v %v", up, err)
	}
}
