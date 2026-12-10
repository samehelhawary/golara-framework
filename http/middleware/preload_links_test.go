package middleware

import (
	"context"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/vite"
)

func servePreloads(t *testing.T, limit int, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	http.StdHandler(AddLinkHeadersForPreloadedAssets(limit)(h), nil).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	return w
}

// preloading returns a handler that records assets, as rendering @vite
// does, then responds.
func preloading(assets []vite.PreloadedAsset, extraLink string) http.Handler {
	return func(c *http.Ctx) error {
		p := vite.PreloadsFrom(c.Context())
		for _, a := range assets {
			p.Add(a.URL, a.Attributes)
		}
		if extraLink != "" {
			c.W.Header().Add("Link", extraLink)
		}
		return c.String(200, "Hello Laravel")
	}
}

func TestAddLinkHeadersForPreloadedAssets(t *testing.T) {
	appJS := vite.PreloadedAsset{URL: "https://laravel.com/app.js", Attributes: []string{`rel="modulepreload"`, `foo="bar"`}}
	font := func(w string) vite.PreloadedAsset {
		return vite.PreloadedAsset{URL: "https://example.com/build/assets/inter-" + w + ".woff2", Attributes: []string{`rel="preload"`, `as="font"`}}
	}

	// Source: VitePreloadingTest::testItDoesNotSetLinkTagWhenNoTagsHaveBeenPreloaded
	if got := servePreloads(t, 0, preloading(nil, "")).Header().Values("Link"); got != nil {
		t.Errorf("Link = %q", got)
	}
	// Source: VitePreloadingTest::testItAddsPreloadLinkHeader
	if got := servePreloads(t, 0, preloading([]vite.PreloadedAsset{appJS}, "")).Header().Get("Link"); got != `<https://laravel.com/app.js>; rel="modulepreload"; foo="bar"` {
		t.Errorf("Link = %q", got)
	}
	// Source: VitePreloadingTest::testItDoesNotOverwriteOtherLinkHeaders
	got := servePreloads(t, 0, preloading([]vite.PreloadedAsset{appJS}, `<https://laravel.com/logo.png>; rel="preload"; as="image"`)).Header().Values("Link")
	if !reflect.DeepEqual(got, []string{`<https://laravel.com/logo.png>; rel="preload"; as="image"`, `<https://laravel.com/app.js>; rel="modulepreload"; foo="bar"`}) {
		t.Errorf("Link = %q", got)
	}
	// Source: VitePreloadingTest::testItCanLimitNumberOfAssetsPreloaded
	// Source: VitePreloadingTest::testLimitAppliesToCombinedJsAndFontPreloads
	// Source: VitePreloadingTest::testFontPreloadsDoNotOverwriteExistingJsPreloads
	got = servePreloads(t, 2, preloading([]vite.PreloadedAsset{appJS, font("400"), font("700")}, "")).Header().Values("Link")
	if !reflect.DeepEqual(got, []string{`<https://laravel.com/app.js>; rel="modulepreload"; foo="bar", <https://example.com/build/assets/inter-400.woff2>; rel="preload"; as="font"`}) {
		t.Errorf("Link = %q", got)
	}

	// Source: VitePreloadingTest::testFontPreloadEntriesResultInLinkHeaders
	// End to end: assets rendered by the vite package reach the header.
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "build"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"version": 1, "style": {"inline": "x"}, "families": {"sans": {}}, "preloads": [{"alias": "sans", "file": "assets/inter-400.woff2", "as": "font", "type": "font/woff2", "crossorigin": "anonymous"}]}`
	if err := os.WriteFile(filepath.Join(dir, "build", "fonts-manifest.json"), []byte(manifest), 0o600); err != nil {
		t.Fatal(err)
	}
	v := vite.New(vite.Config{PublicPath: dir, AssetURL: "https://example.com", NoHotFile: true})
	w := servePreloads(t, 0, func(c *http.Ctx) error {
		_, err := v.Fonts(c.Context())
		if err != nil {
			return err
		}
		if vite.PreloadsFrom(c.Context()) == nil || vite.PreloadsFrom(context.Background()) != nil {
			t.Error("collector")
		}
		return c.String(200, "ok")
	})
	want := `<https://example.com/build/assets/inter-400.woff2>; rel="preload"; as="font"; type="font/woff2"; crossorigin="anonymous"`
	if w.Code != 200 || w.Header().Get("Link") != want {
		t.Errorf("fonts: %d %q", w.Code, w.Header().Get("Link"))
	}
}
