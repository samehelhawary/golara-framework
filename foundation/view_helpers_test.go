package foundation_test

import (
	"bytes"
	"fmt"
	"testing"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
	"github.com/samehelhawary/golara-framework/view"
)

// helperPage is what a template calling the view helpers compiles to.
func helperPage(w *katana.Writer, _ struct{}) error {
	fmt.Fprintf(w, "%s|%s|%s|%v|%v", katana.Route(w, "posts.show", 5), katana.URL(w, "about"),
		katana.Asset(w, "css/app.css"), katana.Config(w, "app.name"), katana.Config(w, "app.missing", "def"))
	return w.Err()
}

func noEnv(string) (string, bool) { return "", false }

const appKey = "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="

// Source: the url(), route(), asset() and config() helpers in views.
func TestViewHelpersUseTheApplication(t *testing.T) {
	app := gtest.NewApp(t, func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(t.TempDir())).WithEnvLookup(noEnv).WithRouting(func(r *routing.Router) {
			r.Get("/posts/{post}", func(c *http.Ctx) error { return c.String(200, "post") }).As("posts.show")
			r.Get("/page", func(c *http.Ctx) error { return http.RenderView(c, 200, helperPage, struct{}{}) })
		})
	}, gtest.Config("app.key", appKey), gtest.Config("app.name", "Helpers"), gtest.Config("app.url", "https://example.com"))

	app.Get("/page").AssertOk().AssertContent("https://example.com/posts/5|https://example.com/about|https://example.com/css/app.css|Helpers|def")

	// Outside a request (mail views) the application's root URL is used.
	var buf bytes.Buffer
	if err := view.RenderFunc(app.Context(), &buf, helperPage, struct{}{}); err != nil {
		t.Fatal(err)
	}
	if got := buf.String(); got != "https://example.com/posts/5|https://example.com/about|https://example.com/css/app.css|Helpers|def" {
		t.Errorf("outside a request: %q", got)
	}

	// An unknown route fails the render.
	err := view.RenderFunc(app.Context(), &buf, func(w *katana.Writer, _ struct{}) error {
		katana.Route(w, "nope")
		return w.Err()
	}, struct{}{})
	if err == nil {
		t.Error("an unknown route should fail the render")
	}
}
