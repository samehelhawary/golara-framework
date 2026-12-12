package validation

import (
	"bytes"
	"context"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
)

var httpKit = httpkit.Load[*http.Ctx, http.RouteInfo, http.Session]()

func TestFromRequest(t *testing.T) {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("name", "Taylor")
	_ = mw.WriteField("tags[]", "a")
	fw, _ := mw.CreateFormFile("avatar", "me.png")
	_, _ = fw.Write([]byte("png"))
	_ = mw.Close()
	r := httptest.NewRequest("POST", "/?page=2", &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	c := httpKit.Acquire(httptest.NewRecorder(), r)
	defer httpKit.Release(c)

	data := FromRequest(c)
	if data["name"] != "Taylor" || data["page"] != "2" {
		t.Errorf("data = %v", data)
	}
	if _, ok := data["avatar"].(*http.UploadedFile); !ok {
		t.Fatalf("avatar = %T", data["avatar"])
	}
	res := Rules{"name": "required", "avatar": "required", "tags.*": "required"}.MustCompile().Validate(context.Background(), data)
	if res.Fails() {
		t.Errorf("failures = %v", res.Failures())
	}
	if !isRequired(data["avatar"]) {
		t.Error("an uploaded file is present")
	}
}
