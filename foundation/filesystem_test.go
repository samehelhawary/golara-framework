package foundation

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/samehelhawary/golara-framework/cache"
	"github.com/samehelhawary/golara-framework/config"
	"github.com/samehelhawary/golara-framework/container"
	"github.com/samehelhawary/golara-framework/filesystem"
)

// Source: FilesystemServiceProvider (the manager binding, the served
// local disk and its routes) and config/filesystems.php.
func TestFilesystemWiring(t *testing.T) {
	ctx := context.Background()
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).
		WithEnvLookup(lookupOf(map[string]string{"APP_KEY": testAppKey, "APP_URL": "http://app.test"})).
		WithConfig(func(r *config.Repository) error {
			return r.Set("cache.stores.disk", map[string]any{"driver": "storage", "disk": "local", "path": "framework/cache"})
		}))
	m := app.Storage()
	if m == nil || filesystem.Default() != m {
		t.Fatal("manager not registered as the package default")
	}
	if got, err := container.Make[*filesystem.Manager](app.Container()); err != nil || got != m {
		t.Errorf("container binding = %v, %v", got, err)
	}
	local := m.MustDisk()
	if local.Name() != "local" || local.Config()["root"] != app.StoragePath("app", "private") {
		t.Errorf("default disk = %q at %v", local.Name(), local.Config()["root"])
	}
	public := m.MustDisk("public")
	if u, _ := public.URL("a.png"); u != "http://app.test/storage/a.png" {
		t.Errorf("public URL = %q", u)
	}
	links, _ := app.Config().Get("filesystems.links").(map[string]any)
	if links[app.PublicPath("storage")] != app.StoragePath("app", "public") {
		t.Errorf("links = %v", links)
	}

	// The served local disk: a signed URL downloads through the app.
	if err := local.PutString(ctx, "docs/a.txt", "secret"); err != nil {
		t.Fatal(err)
	}
	u, err := local.TemporaryURL(ctx, "docs/a.txt", time.Now().Add(time.Minute))
	if err != nil || !strings.HasPrefix(u, "http://app.test/storage/docs/a.txt?expires=") {
		t.Fatalf("TemporaryURL = %q, %v", u, err)
	}
	w := httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest("GET", u, nil))
	if w.Code != 200 || w.Body.String() != "secret" {
		t.Errorf("served download = %d %q", w.Code, w.Body)
	}
	w = httptest.NewRecorder()
	app.Handler().ServeHTTP(w, httptest.NewRequest("GET", "/storage/docs/a.txt", nil))
	if w.Code != 404 { // production hides the file (403 elsewhere)
		t.Errorf("unsigned download in production = %d", w.Code)
	}

	// The "storage" cache driver.
	store, err := app.Cache().Store("disk")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Put(ctx, "k", []byte("v"), time.Minute); err != nil {
		t.Fatal(err)
	}
	s, ok := store.(*cache.Storage)
	if !ok {
		t.Fatalf("store = %T", store)
	}
	if !strings.HasPrefix(s.Path("k"), "framework/cache/") {
		t.Errorf("cache path = %q", s.Path("k"))
	}
	if ok, _ := local.Exists(ctx, s.Path("k")); !ok {
		t.Error("cache file not on the disk")
	}
}

func TestFilesystemServedConflict(t *testing.T) {
	_, err := Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithConfig(func(r *config.Repository) error {
			return r.Set("filesystems.disks.public.serve", true)
		}).Create()
	if err == nil || !strings.Contains(err.Error(), "conflicts with") {
		t.Errorf("conflicting served disks = %v", err)
	}
}
