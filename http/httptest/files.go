package httptest

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	stdhttp "net/http"
	"net/textproto"
	"path/filepath"
	"strings"

	"github.com/samehelhawary/golara-framework/http"
)

// CreateFile returns a fake upload of kilobytes kilobytes (zero bytes)
// named name: the source framework's UploadedFile::fake()->create(). The
// part's Content-Type is mimeType, or guessed from the name.
func CreateFile(name string, kilobytes int, mimeType ...string) *http.UploadedFile {
	mt := ""
	if len(mimeType) > 0 {
		mt = mimeType[0]
	}
	return upload(name, make([]byte, kilobytes*1024), mt)
}

// CreateFileWithContent returns a fake upload holding content: the
// source framework's createWithContent().
func CreateFileWithContent(name string, content []byte) *http.UploadedFile {
	return upload(name, content, "")
}

// Image returns a fake upload of a width by height image in the format
// of the name's extension (png, jpg/jpeg or gif): the source framework's
// UploadedFile::fake()->image(). Width and height default to 10.
func Image(name string, size ...int) *http.UploadedFile {
	w, h := 10, 10
	if len(size) > 0 {
		w = size[0]
	}
	if len(size) > 1 {
		h = size[1]
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		for y := range h {
			img.Set(x, y, color.Black)
		}
	}
	var buf bytes.Buffer
	var err error
	switch ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), ".")); ext {
	case "jpg", "jpeg":
		err = jpeg.Encode(&buf, img, nil)
	case "gif":
		err = gif.Encode(&buf, img, nil)
	case "png":
		err = png.Encode(&buf, img)
	default:
		panic(fmt.Sprintf("httptest: cannot generate a %q image; use png, jpg or gif", ext))
	}
	if err != nil {
		panic(err)
	}
	return upload(name, buf.Bytes(), "")
}

// upload builds an UploadedFile by parsing a one-part multipart form, as
// a real request would produce it.
func upload(name string, content []byte, mt string) *http.UploadedFile {
	if mt == "" {
		mt = mime.TypeByExtension(filepath.Ext(name))
		if mt == "" {
			mt = "application/octet-stream"
		}
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	hdr := textproto.MIMEHeader{}
	hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, name))
	hdr.Set("Content-Type", mt)
	part, err := w.CreatePart(hdr)
	if err == nil {
		_, err = part.Write(content)
	}
	if err == nil {
		err = w.Close()
	}
	if err != nil {
		panic(err)
	}
	form, err := multipart.NewReader(&body, w.Boundary()).ReadForm(int64(len(content)) + 1<<20)
	if err != nil {
		panic(err)
	}
	return http.NewUploadedFile(form.File["file"][0])
}

// MultipartRequest returns a multipart/form-data request with the given
// fields and files (keyed by field name).
func MultipartRequest(method, target string, fields map[string]string, files map[string]*http.UploadedFile) *stdhttp.Request {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			panic(err)
		}
	}
	for field, f := range files {
		hdr := textproto.MIMEHeader{}
		hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, f.ClientName()))
		hdr.Set("Content-Type", f.ClientMimeType())
		part, err := w.CreatePart(hdr)
		if err != nil {
			panic(err)
		}
		src, err := f.Open()
		if err != nil {
			panic(err)
		}
		_, err = io.Copy(part, src)
		_ = src.Close()
		if err != nil {
			panic(err)
		}
	}
	if err := w.Close(); err != nil {
		panic(err)
	}
	r := NewRequest(method, target, body.Bytes())
	r.Header.Set("Content-Type", w.FormDataContentType())
	return r
}
