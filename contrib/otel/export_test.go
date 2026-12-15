package otel_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	stdhttp "net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	gotel "go.opentelemetry.io/otel"

	"github.com/samehelhawary/golara-framework/contrib/otel"
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
	gtest "github.com/samehelhawary/golara-framework/testing"
)

// With no TracerProvider, the provider exports over OTLP/HTTP to the
// endpoint of the OTEL_* variables, which may be in .env, and flushes
// when the application shuts down.
func TestExportsOverOTLP(t *testing.T) {
	var mu sync.Mutex
	var bodies [][]byte
	collector := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		var body io.Reader = r.Body
		if r.Header.Get("Content-Encoding") == "gzip" {
			zr, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			body = zr
		}
		b, _ := io.ReadAll(body)
		if r.URL.Path != "/v1/traces" {
			t.Errorf("exported to %s", r.URL.Path)
		}
		mu.Lock()
		bodies = append(bodies, b)
		mu.Unlock()
	}))
	defer collector.Close()

	// The variables the .env file sets are copied into the process
	// environment; t.Setenv restores them (unset) after the test.
	for _, k := range []string{"OTEL_SERVICE_NAME", "OTEL_EXPORTER_OTLP_ENDPOINT"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	prev := gotel.GetTracerProvider()
	t.Cleanup(func() { gotel.SetTracerProvider(prev) })

	base := t.TempDir()
	dotenv := "OTEL_SERVICE_NAME=billing\nOTEL_EXPORTER_OTLP_ENDPOINT=" + collector.URL + "\n"
	if err := os.WriteFile(filepath.Join(base, ".env"), []byte(dotenv), 0o600); err != nil {
		t.Fatal(err)
	}
	build := func() *foundation.Builder {
		return foundation.Configure(foundation.UseBasePath(base)).
			WithEnvLookup(func(string) (string, bool) { return "", false }).
			WithRouting(func(r *routing.Router) {
				r.Get("/hello", func(c *http.Ctx) error { return c.String(200, "hi") })
			}).
			WithProviders(otel.Provider{})
	}
	app := gtest.NewApp(t, build, gtest.Config("app.key", testKey))
	app.Get("/hello").AssertOk()
	if err := app.Shutdown(context.Background()); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	defer mu.Unlock()
	all := bytes.Join(bodies, nil)
	for _, want := range []string{"billing", "GET /hello", "/hello"} {
		if !bytes.Contains(all, []byte(want)) {
			t.Errorf("the export has no %q (%d requests)", want, len(bodies))
		}
	}
}
