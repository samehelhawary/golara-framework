package katana

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
)

// URLs generates URLs for views: the source framework's url(), route()
// and asset() helpers. The application installs the router's URL
// generator with [UseURLs] when it boots; katana does not import routing.
type URLs interface {
	// Route returns the URL of the named route.
	Route(w *Writer, name string, params ...any) (string, error)
	// To returns the absolute URL of path, extra segments appended.
	To(w *Writer, path string, extra ...string) string
	// Asset returns the URL of a public asset; SecureAsset the https one.
	Asset(w *Writer, path string) string
	SecureAsset(w *Writer, path string) string
}

type urlsBox struct{ u URLs }

var defaultURLs atomic.Pointer[urlsBox]

// UseURLs sets the URL generator views use. The application calls it
// when it boots.
func UseURLs(u URLs) { defaultURLs.Store(&urlsBox{u}) }

func urls() URLs {
	if b := defaultURLs.Load(); b != nil {
		return b.u
	}
	return nil
}

// ErrNoURLs is the error route() fails a render with when no URL
// generator is installed: the view is rendered without a booted
// application.
var ErrNoURLs = errors.New("katana: no URL generator: boot the application or call katana.UseURLs")

// Route returns the URL of the named route, failing the render when
// there is no such route (the source framework's route() helper; the
// template form is route("name", params...)).
func Route(w *Writer, name string, params ...any) string {
	u := urls()
	if u == nil {
		w.Fail(ErrNoURLs)
		return ""
	}
	s, err := u.Route(w, name, params...)
	if err != nil {
		w.Fail(err)
	}
	return s
}

// URL returns the absolute URL of path (the source framework's url()
// helper; the template form is url("path")).
func URL(w *Writer, path string, extra ...string) string {
	if u := urls(); u != nil {
		return u.To(w, path, extra...)
	}
	return "/" + strings.TrimPrefix(path, "/")
}

// Asset returns the URL of a public asset (asset("css/app.css")).
func Asset(w *Writer, path string) string {
	if u := urls(); u != nil {
		return u.Asset(w, path)
	}
	return "/" + strings.TrimPrefix(path, "/")
}

// SecureAsset returns the https URL of a public asset (secure_asset()).
func SecureAsset(w *Writer, path string) string {
	if u := urls(); u != nil {
		return u.SecureAsset(w, path)
	}
	return "/" + strings.TrimPrefix(path, "/")
}

// ConfigFunc reads a configuration value for a render context.
type ConfigFunc func(ctx context.Context, key string) (any, bool)

type configBox struct{ fn ConfigFunc }

var defaultConfig atomic.Pointer[configBox]

// UseConfig sets how views read configuration values; the foundation
// package installs the application's configuration.
func UseConfig(fn ConfigFunc) { defaultConfig.Store(&configBox{fn}) }

// Config returns the configuration value for key (dot notation), or def
// (nil without one) when it is not set: the source framework's config()
// helper.
func Config(w *Writer, key string, def ...any) any {
	if b := defaultConfig.Load(); b != nil && b.fn != nil {
		if v, ok := b.fn(w.Context(), key); ok {
			return v
		}
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// SessionGet returns the session value for key, or def (nil without one):
// the source framework's session('key', default) helper.
func SessionGet(w *Writer, key string, def ...any) any {
	if v, ok := Session(w, key); ok {
		return v
	}
	if len(def) > 0 {
		return def[0]
	}
	return nil
}

// CSRFFieldHTML returns the hidden _token input (csrf_field()).
func CSRFFieldHTML(w *Writer) HTML {
	return HTML(`<input type="hidden" name="_token" value="` + EscapeString(CSRFToken(w)) + `" autocomplete="off">`)
}

// MethodFieldHTML returns the hidden _method input (method_field()).
func MethodFieldHTML(method string) HTML {
	return HTML(`<input type="hidden" name="_method" value="` + EscapeString(strings.ToUpper(method)) + `">`)
}
