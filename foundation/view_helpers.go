package foundation

import (
	"context"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
)

// Views generate URLs (route(), url(), asset()) with the router of the
// request they render for, else with that of their render context's
// application (mail and notification views), and read config() from that
// application's configuration.
func init() {
	katana.SetURLs(viewURLs{})
	katana.SetConfig(func(ctx context.Context, key string) (any, bool) {
		a := FromContext(ctx)
		if a == nil || a.config == nil || !a.config.Has(key) {
			return nil, false
		}
		return a.config.Get(key), true
	})
}

type viewURLs struct{}

// url returns the URL generator for the view w renders: that of the
// request's route; before a route matched, such as on the error page of a
// global middleware (a body too large, maintenance), the application's
// router with the request.
func (viewURLs) url(w *katana.Writer) (routing.URL, bool) {
	c, _ := katana.RequestOf(w).(*http.Ctx)
	if c != nil && routing.CurrentRoute(c) != nil {
		return routing.URLFor(c), true
	}
	if a := FromContext(w.Context()); a != nil && a.router != nil {
		return a.router.URL().For(c), true
	}
	if c != nil {
		return routing.URLFor(c), true
	}
	return routing.URL{}, false
}

func (v viewURLs) Route(w *katana.Writer, name string, params ...any) (string, error) {
	u, ok := v.url(w)
	if !ok {
		return "", katana.ErrNoURLs
	}
	return u.Route(name, params...)
}

func (v viewURLs) To(w *katana.Writer, path string, extra ...string) string {
	if u, ok := v.url(w); ok {
		return u.To(path, extra...)
	}
	return path
}

func (v viewURLs) Asset(w *katana.Writer, path string) string {
	if u, ok := v.url(w); ok {
		return u.Asset(path)
	}
	return path
}

func (v viewURLs) SecureAsset(w *katana.Writer, path string) string {
	if u, ok := v.url(w); ok {
		return u.SecureAsset(path)
	}
	return path
}
