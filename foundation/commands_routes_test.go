package foundation

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRouteListFiltersAndSorts(t *testing.T) {
	app := routeListApp(t)
	uris := func(args ...string) []string {
		t.Helper()
		out, code := runCommand(t, app, append([]string{"route:list", "--json"}, args...)...)
		var rows []routeRow
		if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &rows); err != nil || code != 0 {
			t.Fatalf("%v: %v %d %s", args, err, code, out)
		}
		var got []string
		for _, r := range rows {
			got = append(got, r.URI)
		}
		return got
	}
	if got := uris("--middleware=auth"); len(got) != 1 || got[0] != "/posts" {
		t.Errorf("--middleware = %q", got)
	}
	if got := uris("--action=Closure", "--path=posts"); len(got) != 2 {
		t.Errorf("--action = %q", got)
	}
	if got := uris("--action=nothing"); len(got) != 0 {
		t.Errorf("--action=nothing = %q", got)
	}
	// definition keeps the registration order (the served local disk's
	// routes come first).
	if got := uris("--sort=definition"); len(got) != 7 || got[2] != "/" || got[3] != "/posts" || got[6] != "/any" {
		t.Errorf("--sort=definition = %q", got)
	}
	if got := uris("--sort=middleware,uri"); len(got) < 2 || got[len(got)-1] != "/posts" {
		t.Errorf("--sort=middleware,uri = %q", got)
	}
	if got := uris("--only-vendor"); len(got) != 0 {
		t.Errorf("--only-vendor = %q", got)
	}
}

func TestRouteListPathsAndVendor(t *testing.T) {
	base := t.TempDir()
	app := &App{paths: paths{base: base}}
	c := &routeListCommand{app: app}
	if got := c.relativePath(filepath.ToSlash(filepath.Join(base, "routes", "web.go"))); got != "routes/web.go" {
		t.Errorf("relativePath in base = %q", got)
	}
	if got := c.relativePath("Z:/elsewhere/x.go"); got != "Z:/elsewhere/x.go" {
		t.Errorf("relativePath outside = %q", got)
	}
	for file, want := range map[string]bool{
		"/home/u/go/pkg/mod/example.com/pkg@v1/routes.go":            true,
		filepath.ToSlash(filepath.Join(base, "vendor", "x", "r.go")): true,
		filepath.ToSlash(filepath.Join(base, "routes", "web.go")):    false,
	} {
		if got := c.isVendorFile(file); got != want {
			t.Errorf("isVendorFile(%q) = %v", file, got)
		}
	}
	if f, _, _ := handlerSource(nil); f != "" {
		t.Errorf("handlerSource(nil) = %q", f)
	}
}

func TestShortPathDropsTheModuleCache(t *testing.T) {
	for in, want := range map[string]string{
		"C:/Users/someone/go/pkg/mod/github.com/samehelhawary/golara-framework@v1.7.33/filesystem/routes.go:40": "github.com/samehelhawary/golara-framework@v1.7.33/filesystem/routes.go:40",
		"/home/someone/go/pkg/mod/example.com/m@v1.0.0/x.go:3":                                                  "example.com/m@v1.0.0/x.go:3",
		"routes/web.go:12": "routes/web.go:12",
	} {
		if got := shortPath(in); got != want {
			t.Errorf("shortPath(%q) = %q, want %q", in, got, want)
		}
	}
}
