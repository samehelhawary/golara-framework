package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/auth"
	"github.com/samehelhawary/golara-framework/database/strata"
	"github.com/samehelhawary/golara-framework/errors"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	"github.com/samehelhawary/golara-framework/translation"
	"github.com/samehelhawary/golara-framework/vite"
)

// The application builds a translator over the framework's lines and its
// own lang directory, in the configured locales, and makes it the default.
func TestTranslatorIsWired(t *testing.T) {
	base := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("lang/fr/messages.json", `{"welcome": "Bienvenue, :name"}`)
	write("lang/en/messages.json", `{"welcome": "Welcome, :name", "bye": "Goodbye"}`)

	prev := translation.Default()
	t.Cleanup(func() { translation.SetDefault(prev) })
	env := map[string]string{"APP_LOCALE": "fr", "APP_FALLBACK_LOCALE": "en"}
	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))

	tr := app.Translator()
	if tr == nil || translation.Default() != tr {
		t.Fatal("the application's translator should be the package default")
	}
	ctx := context.Background()
	if got := translation.T(ctx, "messages.welcome", translation.Args{"name": "Ann"}); got != "Bienvenue, Ann" {
		t.Errorf("app.locale line = %q", got)
	}
	if got := translation.T(ctx, "messages.bye"); got != "Goodbye" {
		t.Errorf("fallback line = %q", got)
	}
	// The framework's own lines are there without any file.
	if got := translation.T(ctx, "auth.failed"); got == "auth.failed" || got == "" {
		t.Errorf("framework line = %q", got)
	}
}

// The application's Vite reads the public directory and app.asset_url.
func TestViteIsWired(t *testing.T) {
	prev := vite.Default()
	t.Cleanup(func() { vite.SetDefault(prev) })
	env := map[string]string{"ASSET_URL": "https://cdn.example.com", "APP_ENV": "production", "APP_KEY": "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(func(k string) (string, bool) {
		v, ok := env[k]
		return v, ok
	}))
	v := app.Vite()
	if v == nil || vite.Default() != v {
		t.Fatal("the application's Vite should be the package default")
	}
	cfg := v.Config()
	if cfg.PublicPath != app.PublicPath() || cfg.AssetURL != "https://cdn.example.com" || !cfg.NoHotFile {
		t.Errorf("config = %+v", cfg)
	}
}

// A fake installed before the application boots stays the default, and
// is the application's Vite.
func TestViteFakeBeforeBoot(t *testing.T) {
	prev := vite.Default()
	t.Cleanup(func() { vite.SetDefault(prev) })
	fake := vite.Fake(t)
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv))
	if app.Vite() != fake || vite.Default() != fake {
		t.Fatal("booting the application replaced the fake")
	}
	if !fake.IsFake() || vite.New(vite.Config{}).IsFake() {
		t.Error("IsFake")
	}
}

// With ShouldRenderJSONWhen, a request that fails authentication gets a
// JSON 401 even without an Accept header, not a redirect to a login route.
func TestUnauthenticatedHonoursShouldRenderJSONWhen(t *testing.T) {
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithRouting(func(r *routing.Router) {
			r.Get("/api/me", func(*http.Ctx) error { return &auth.AuthenticationError{} })
		}).
		WithExceptions(func(h *errors.Handler) {
			http.ShouldRenderJSONWhen(h, func(*http.Ctx, error) bool { return true })
		}))
	w := do(app, "GET", "/api/me")
	if w.Code != 401 || !strings.Contains(w.Header().Get("Content-Type"), "application/json") {
		t.Errorf("status = %d, content type = %q, body = %s", w.Code, w.Header().Get("Content-Type"), w.Body.String())
	}
}

// Strata sets timestamps in the application timezone.
func TestStrataUsesTheApplicationTimezone(t *testing.T) {
	prev := strata.Location()
	t.Cleanup(func() { strata.SetLocation(prev) })
	app, err := Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(func(k string) (string, bool) {
			if k == "APP_TIMEZONE" {
				return "Asia/Tokyo", true
			}
			return "", false
		}).Create()
	if err != nil {
		t.Fatal(err)
	}
	_ = app
	if loc := strata.Location(); loc == nil || loc.String() != "Asia/Tokyo" {
		t.Errorf("strata.Location() = %v, want Asia/Tokyo", loc)
	}
}
