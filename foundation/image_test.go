package foundation

import (
	"bytes"
	"context"
	"io"
	"mime/multipart"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/filesystem"
	"github.com/samehelhawary/golara-framework/http"
	fakes "github.com/samehelhawary/golara-framework/http/httptest"
	"github.com/samehelhawary/golara-framework/image"
	"github.com/samehelhawary/golara-framework/routing"
)

// Source: ImageServiceProvider (the manager binding and its disks) and
// InteractsWithInput::image.
func TestImageWiring(t *testing.T) {
	ctx := context.Background()
	var stored string
	app, _ := httpApp(t, func(r *routing.Router) {
		r.Post("/avatar", func(c *http.Ctx) error {
			img, err := image.FromRequest(c, "avatar")
			if err != nil {
				return c.String(422, err.Error())
			}
			p, err := img.Cover(4, 4).ToPng().StorePublicly(c, "avatars", "public")
			if err != nil {
				return err
			}
			stored = p
			return c.String(201, p)
		})
	})
	m := app.Images()
	if m == nil || image.Default() != m || m.DefaultDriverName() != image.DefaultDriver {
		t.Fatalf("image manager = %v (default %v)", m, image.Default())
	}
	if got, err := container.Make[*image.Manager](app.Container()); err != nil || got != m {
		t.Errorf("container binding = %v, %v", got, err)
	}

	upload := fakes.Image("me.jpg", 20, 10)
	f, err := upload.Open()
	if err != nil {
		t.Fatal(err)
	}
	content, _ := io.ReadAll(f)
	_ = f.Close()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("avatar", "me.jpg")
	_, _ = fw.Write(content)
	_ = mw.Close()
	req := httptest.NewRequest(stdhttp.MethodPost, "/avatar", &body)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, req)
	if w.Code != 201 || !strings.HasPrefix(stored, "avatars/") || !strings.HasSuffix(stored, ".png") {
		t.Fatalf("POST /avatar = %d %q (stored %q)", w.Code, w.Body, stored)
	}
	public := app.Storage().MustDisk("public")
	if v, err := public.Visibility(ctx, stored); err != nil || v != filesystem.Public {
		t.Errorf("stored visibility = %s, %v", v, err)
	}
	wd, ht, err := image.FromStorage(stored, "public").Dimensions(ctx)
	if err != nil || wd != 4 || ht != 4 {
		t.Errorf("stored dimensions = %dx%d, %v", wd, ht, err)
	}
	// The default disk, and a private write.
	p, err := image.FromBytes(content).Store(ctx, "private")
	if err != nil {
		t.Fatal(err)
	}
	if ok, _ := app.Storage().MustDisk().Exists(ctx, p); !ok {
		t.Errorf("%s is not on the default disk", p)
	}
	if _, err := image.FromStorage("x.png", "missing-disk").ToBytes(ctx); err == nil {
		t.Error("an unknown disk was resolved")
	}

	// No upload: the request helper reports it.
	w = httptest.NewRecorder()
	req = httptest.NewRequest(stdhttp.MethodPost, "/avatar", strings.NewReader("a=b"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	app.Handler().ServeHTTP(w, req)
	if w.Code != 422 {
		t.Errorf("POST /avatar without a file = %d %q", w.Code, w.Body)
	}
}
