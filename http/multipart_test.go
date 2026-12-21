package http

import (
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/errors"
)

// browserForm is a multipart body as a browser sends it.
func browserForm(parts ...string) *stdhttp.Request {
	body := ""
	for _, p := range parts {
		body += "--XyZ\r\n" + p + "\r\n"
	}
	body += "--XyZ--\r\n"
	r := httptest.NewRequest("POST", "/tickets?from=query", strings.NewReader(body))
	r.Header.Set("Content-Type", "multipart/form-data; boundary=XyZ")
	return r
}

const (
	emptyFilePart = "Content-Disposition: form-data; name=\"files[]\"; filename=\"\"\r\nContent-Type: application/octet-stream\r\n\r\n"
	subjectField  = "Content-Disposition: form-data; name=\"subject\"\r\n\r\nBrakes"
	emptyField    = "Content-Disposition: form-data; name=\"note\"\r\n\r\n"
	photoFile     = "Content-Disposition: form-data; name=\"files[]\"; filename=\"pads.jpg\"\r\nContent-Type: image/jpeg\r\n\r\n\xff\xd8\xff photo"
)

// A file input left empty is sent as a part with filename="" and no
// content. As in the source framework (PHP's UPLOAD_ERR_NO_FILE), it is
// no input at all, not a text field "".
func TestAnEmptyFileInputIsNoInput(t *testing.T) {
	c, _ := newCtx(t, browserForm(subjectField, emptyFilePart, emptyField))
	if err := c.ParseInput(); err != nil {
		t.Fatal(err)
	}
	if c.Has("files") || c.HasFile("files") || len(c.FormFiles("files")) != 0 {
		t.Errorf("files = %#v, want no input", c.Input("files"))
	}
	if c.Input("subject") != "Brakes" || !c.Has("note") || c.Input("from") != "query" {
		t.Errorf("input = %#v", c.All())
	}
	if c.R.PostForm.Get("subject") != "Brakes" || c.R.FormValue("from") != "query" {
		t.Errorf("PostForm = %v, Form = %v", c.R.PostForm, c.R.Form)
	}

	// Beside a real file, only the empty one goes.
	c, _ = newCtx(t, browserForm(emptyFilePart, photoFile, subjectField))
	if err := c.ParseInput(); err != nil {
		t.Fatal(err)
	}
	files := c.FormFiles("files")
	if len(files) != 1 || files[0].ClientName() != "pads.jpg" || files[0].Size() != 9 {
		t.Fatalf("files = %v", files)
	}
	if c.Has("files") && c.Input("files") != nil {
		if s, ok := c.Input("files").([]any); ok && len(s) > 0 && s[0] == "" {
			t.Errorf("files input = %#v", c.Input("files"))
		}
	}

	// A file part with content keeps it, even without a name.
	c, _ = newCtx(t, browserForm(strings.Replace(photoFile, "pads.jpg", "", 1)))
	if err := c.ParseInput(); err != nil {
		t.Fatal(err)
	}
	if c.Input("files") == nil && len(c.FormFiles("files")) == 0 {
		t.Error("a nameless part with content was dropped")
	}
}

func TestTooLargeMultipartBodies(t *testing.T) {
	c, _ := newCtx(t, browserForm(subjectField, emptyFilePart, strings.Replace(photoFile, "photo", strings.Repeat("x", 4096), 1)))
	c.SetMaxBodyBytes(512)
	if err := c.ParseInput(); errors.StatusOf(err) != 413 {
		t.Errorf("ParseInput = %v, want 413", err)
	}
	c, _ = newCtx(t, browserForm("Content-Disposition: form-data; name=\"a\""))
	if err := c.ParseInput(); errors.StatusOf(err) != 400 {
		t.Errorf("malformed: ParseInput = %v, want 400", err)
	}
}
