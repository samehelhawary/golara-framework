package foundation

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samehelhawary/golara-framework/feature"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

type featureUser struct{ id int64 }

func (u *featureUser) AuthIdentifier() any { return u.id }

func TestFeaturesAreWired(t *testing.T) {
	t.Cleanup(func() { feature.SetDefault(nil) })
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(noEnv).
		WithRouting(func(r *routing.Router) {
			r.Get("/beta", func(c *http.Ctx) error { return c.String(200, "beta") }).Middleware(feature.Using("beta"))
		}))
	if feature.Default() != app.Features() {
		t.Fatal("the application's manager is not the default")
	}
	if _, ok := app.Features().Store().(*feature.Memory); !ok {
		t.Errorf("default store %T, want the array store", app.Features().Store())
	}

	// Checks are for the gate's user; a guest gets the null scope.
	user := &featureUser{id: 7}
	app.Features().Define("beta", feature.Func(func(_ context.Context, u *featureUser) bool { return u.id == 7 }))
	if w := do(app, "GET", "/beta"); w.Code != 400 {
		t.Errorf("a guest: %d", w.Code)
	}
	app.Gate().ResolveUsersUsing(func(context.Context) (any, error) { return user, nil })
	if w := do(app, "GET", "/beta"); w.Code != 200 {
		t.Errorf("the user: %d %s", w.Code, w.Body.String())
	}

	// Views see the application's manager.
	var vf viewFeatures
	if v, err := vf.Value(context.Background(), "beta"); err != nil || v != true {
		t.Errorf("views: %v, %v", v, err)
	}

	// feature:purge.
	app.Features().Define("other", feature.Static(true))
	ctx := context.Background()
	app.Features().For(1).Active(ctx, "other")
	app.Features().For(1).Active(ctx, "gone")
	_ = app.Features().For(1).Activate(ctx, "gone")
	out, code := call(t, app, "feature:purge --except-registered")
	if code != 0 || !strings.Contains(out, "[gone] successfully purged") {
		t.Errorf("purge --except-registered: %d %s", code, out)
	}
	if stored, _ := app.Features().Stored(ctx); strings.Join(stored, ",") != "beta,other" {
		t.Errorf("stored after purge: %v", stored)
	}
	if out, code := call(t, app, "feature:purge"); code != 0 || !strings.Contains(out, "All features") {
		t.Errorf("purge: %d %s", code, out)
	}
	if stored, _ := app.Features().Stored(ctx); len(stored) != 0 {
		t.Errorf("stored after purging all: %v", stored)
	}
}

func TestFeatureStoreConfiguration(t *testing.T) {
	t.Cleanup(func() { feature.SetDefault(nil) })
	env := func(k string) (string, bool) {
		return map[string]string{"FEATURE_STORE": "database", "DB_CONNECTION": "sqlite", "DB_DATABASE": ":memory:"}[k],
			k == "FEATURE_STORE" || k == "DB_CONNECTION" || k == "DB_DATABASE"
	}
	app := mustCreate(t, Configure(UseBasePath(t.TempDir())).WithEnvLookup(env))
	if _, ok := app.Features().Store().(*feature.Database); !ok {
		t.Errorf("FEATURE_STORE=database: store %T", app.Features().Store())
	}

	bad := func(k string) (string, bool) { return "redis", k == "FEATURE_STORE" }
	if _, err := Configure(UseBasePath(t.TempDir())).WithEnvLookup(bad).Create(); err == nil ||
		!strings.Contains(err.Error(), `feature store "redis"`) {
		t.Errorf("an unknown store: %v", err)
	}
}

func TestMakeFeaturesTable(t *testing.T) {
	t.Cleanup(func() { feature.SetDefault(nil) })
	base := t.TempDir()
	app := mustCreate(t, Configure(UseBasePath(base)).WithEnvLookup(noEnv))
	if out, code := call(t, app, "make:features-table"); code != 0 {
		t.Fatalf("%d %s", code, out)
	}
	files, _ := filepath.Glob(filepath.Join(base, "database", "migrations", "*_create_features_table.go"))
	if len(files) != 1 {
		t.Fatalf("migrations: %v", files)
	}
	b, _ := os.ReadFile(files[0])
	if !strings.Contains(string(b), `s.Create(ctx, "features"`) || !strings.Contains(string(b), `t.Unique([]string{"name", "scope"})`) {
		t.Errorf("migration:\n%s", b)
	}
	if _, code := call(t, app, "features:table"); code == 0 {
		t.Error("a second run wrote another migration")
	}
}
