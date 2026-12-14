package main

import (
	"net/http"
	"net/http/httptest"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

type discardWriter struct{ h http.Header }

func (d *discardWriter) Header() http.Header               { return d.h }
func (d *discardWriter) Write(p []byte) (int, error)       { return len(p), nil }
func (d *discardWriter) WriteHeader(int)                   {}
func (d *discardWriter) WriteString(s string) (int, error) { return len(s), nil }

func BenchmarkHelloWorld(b *testing.B) {
	for k, v := range map[string]string{"APP_ENV": "production", "APP_DEBUG": "false", "APP_URL": "http://example.com",
		"LOG_LEVEL": "error", "SESSION_DRIVER": "cookie", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "DATABASE_URL": ""} {
		b.Setenv(k, v)
	}
	app, err := laravel.New(laravel.Options{Routes: laravel.Routes{Bare: func(route *routing.Router, _ *config.Config) {
		route.Get("/", func(*web.Request) *web.Response { return web.Text("Hello, World!") })
	}}})
	if err != nil {
		b.Fatal(err)
	}
	defer app.Close()
	req := httptest.NewRequest("GET", "/", nil)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 200 || rec.Body.String() != "Hello, World!" {
		b.Fatalf("response = %d %q", rec.Code, rec.Body.String())
	}
	b.ReportAllocs()
	w := &discardWriter{h: http.Header{}}
	for b.Loop() {
		clear(w.h)
		app.ServeHTTP(w, req)
	}
}
