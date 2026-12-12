// Package views holds the application's Katana templates
// (*.katana.html) and the Go code "golara gen views" compiles them into
// (zz_*.katana.go, one file per template). Importing the package
// registers every view by name (welcome, auth.login, …); handlers render
// them with their generated functions:
//
//	return http.RenderView(c, 200, views.Welcome, views.WelcomeData{})
//
// Templates call the source framework's view helpers by name: route,
// url, asset, old, config, session, csrf_token, __ and the others listed
// in the Katana documentation. The functions below add helpers of the
// application's own.
package views

import (
	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/katana"
	"github.com/samehelhawary/golara-framework/routing"
)

// ctxOf returns the request a view renders for; nil outside a request.
func ctxOf(w *katana.Writer) *http.Ctx {
	c, _ := katana.RequestOf(w).(*http.Ctx)
	return c
}

// routeIs reports whether the current route has one of the names (the
// source framework's request()->routeIs()).
func routeIs(w *katana.Writer, names ...string) bool {
	c := ctxOf(w)
	if c == nil {
		return false
	}
	rt := routing.CurrentRoute(c)
	return rt != nil && rt.Named(names...)
}

// hasRoute reports whether a route has the name (Route::has).
func hasRoute(w *katana.Writer, name string) bool {
	c := ctxOf(w)
	if c == nil {
		return false
	}
	_, err := routing.URLFor(c).Route(name)
	return err == nil
}

// version is the framework version.
func version() string { return foundation.FrameworkVersion() }
