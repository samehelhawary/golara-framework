package bridge

import (
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"sort"
	"strings"
	"sync/atomic"

	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/http/middleware"
	"github.com/samehelhawary/golara-framework/internal/httpkit"
	"github.com/samehelhawary/golara-framework/vite"
)

// The protocol's headers.
const (
	// HeaderBridge marks a Bridge visit, and a response with a page as
	// JSON: "true".
	HeaderBridge = "X-Bridge"
	// HeaderVersion is the asset version the client was loaded with.
	HeaderVersion = "X-Bridge-Version"
	// HeaderLocation is the URL the client loads with a full page visit
	// (with status 409).
	HeaderLocation = "X-Bridge-Location"
	// HeaderPartialComponent is the component of a partial reload; the
	// other two partial headers apply only when it is the page's.
	HeaderPartialComponent = "X-Bridge-Partial-Component"
	// HeaderPartialData lists the props a partial reload asks for,
	// separated by commas.
	HeaderPartialData = "X-Bridge-Partial-Data"
	// HeaderPartialExcept lists the props a partial reload leaves out.
	HeaderPartialExcept = "X-Bridge-Partial-Except"
	// HeaderErrorBag names the error bag whose errors the page's
	// "errors" prop holds, for a page with several forms.
	HeaderErrorBag = "X-Bridge-Error-Bag"
)

// Page is the page object of the protocol: what the root view prints
// in data-page and what a Bridge visit gets as JSON.
type Page struct {
	// Component is the frontend component, such as "Posts/Index".
	Component string `json:"component"`
	// Props are the component's props.
	Props map[string]any `json:"props"`
	// URL is the page's path and query string.
	URL string `json:"url"`
	// Version is the asset version.
	Version string `json:"version"`
}

// Props are the props of a page. A value can be a function, resolved
// only when the prop is sent: func() any, func() (any, error),
// func(*http.Ctx) any or func(*http.Ctx) (any, error).
type Props map[string]any

// optional is a prop sent only when a partial reload asks for it.
type optional struct{ v any }

// Optional marks a prop sent only when a partial reload asks for it by
// name, never on the first visit or a full one: data that is expensive
// and needed later. v is usually a function.
func Optional(v any) any { return optional{v} }

// always is a prop sent even when a partial reload leaves it out.
type always struct{ v any }

// Always marks a prop sent with every response, partial reloads
// included, as the "errors" prop is.
func Always(v any) any { return always{v} }

// Config configures a Bridge.
type Config struct {
	// RootView is the Katana view of the first visit, rendered with the
	// prop "page", the page as JSON; "" means "app".
	RootView string
	// Version returns the asset version: a client loaded with another
	// version reloads the page. nil means the hash of the Vite build
	// manifest, "" while the Vite dev server runs.
	Version func(c *http.Ctx) string
	// Share returns props every page gets; a page's own props win.
	Share func(c *http.Ctx) (Props, error)
	// SSR renders first visits on the server; off unless its URL is set.
	SSR SSR
}

// Bridge renders pages with a Config. The package functions use the
// default one, which SetDefault replaces.
type Bridge struct{ cfg Config }

// New returns a Bridge with cfg.
func New(cfg Config) *Bridge {
	if cfg.RootView == "" {
		cfg.RootView = "app"
	}
	return &Bridge{cfg: cfg}
}

// Config returns the Bridge's configuration, to build a variant of it.
func (b *Bridge) Config() Config { return b.cfg }

var def atomic.Pointer[Bridge]

func init() { def.Store(New(Config{})) }

// Default returns the default Bridge.
func Default() *Bridge { return def.Load() }

// SetDefault replaces the default Bridge, usually in a service
// provider's Boot.
func SetDefault(b *Bridge) { def.Store(b) }

// Render sends a page with the default Bridge.
func Render(c *http.Ctx, component string, props Props) error {
	return Default().Render(c, component, props)
}

// Version returns the asset version of the request.
func (b *Bridge) Version(c *http.Ctx) string {
	if b.cfg.Version != nil {
		return b.cfg.Version(c)
	}
	v := vite.Default()
	if v == nil || v.IsRunningHot() {
		return ""
	}
	return v.ManifestHash()
}

type sharedKey struct{}

// Share adds props to the pages the request renders, as the
// application's middleware does for the signed-in user; a page's own
// props win.
func Share(c *http.Ctx, props Props) {
	shared, _ := c.Get(sharedKey{})
	m, _ := shared.(Props)
	if m == nil {
		m = Props{}
	}
	for k, v := range props {
		m[k] = v
	}
	c.Set(sharedKey{}, m)
}

// IsBridge reports whether the request is a Bridge visit.
func IsBridge(c *http.Ctx) bool { return c.Header(HeaderBridge) == "true" }

// Render sends the page: as JSON to a Bridge visit, otherwise as the
// root view, with the props "page" (the page as JSON) and, when the page
// was rendered on the server (Config.SSR), "ssrHead" and "ssrBody": the
// HTML for the document's head and for the element the client mounts
// on.
func (b *Bridge) Render(c *http.Ctx, component string, props Props) error {
	page, err := b.Page(c, component, props)
	if err != nil {
		return err
	}
	addVary(c)
	if IsBridge(c) {
		c.SetHeader(HeaderBridge, "true")
		return c.JSON(stdhttp.StatusOK, page)
	}
	data, err := json.Marshal(page)
	if err != nil {
		return err
	}
	view := map[string]any{"page": string(data)}
	if head, body, ok := b.ssrData(c, data); ok {
		view["ssrHead"], view["ssrBody"] = head, body
	}
	return c.View(stdhttp.StatusOK, b.cfg.RootView, view)
}

// Page builds the page object of a response: the shared props, the
// props given and the errors prop, filtered for a partial reload and
// with the functions among them resolved.
func (b *Bridge) Page(c *http.Ctx, component string, props Props) (Page, error) {
	all := Props{}
	if b.cfg.Share != nil {
		shared, err := b.cfg.Share(c)
		if err != nil {
			return Page{}, err
		}
		for k, v := range shared {
			all[k] = v
		}
	}
	if shared, ok := c.Get(sharedKey{}); ok {
		for k, v := range shared.(Props) {
			all[k] = v
		}
	}
	all["errors"] = Always(errorsOf(c))
	for k, v := range props {
		all[k] = v
	}

	partial := c.Header(HeaderPartialComponent) == component && IsBridge(c)
	only := splitList(c.Header(HeaderPartialData))
	except := splitList(c.Header(HeaderPartialExcept))
	out := make(map[string]any, len(all))
	for k, v := range all {
		_, isAlways := v.(always)
		_, isOptional := v.(optional)
		switch {
		case isAlways:
		case partial && len(only) > 0 && !only[k]:
			continue
		case partial && except[k]:
			continue
		case isOptional && (!partial || !only[k]):
			continue
		}
		r, err := resolve(c, v)
		if err != nil {
			return Page{}, fmt.Errorf("bridge: prop %q: %w", k, err)
		}
		out[k] = r
	}
	return Page{Component: component, Props: out, URL: c.R.URL.RequestURI(), Version: b.Version(c)}, nil
}

// resolve returns a prop's value, calling it when it is a function.
func resolve(c *http.Ctx, v any) (any, error) {
	switch x := v.(type) {
	case always:
		return resolve(c, x.v)
	case optional:
		return resolve(c, x.v)
	case func() any:
		return x(), nil
	case func() (any, error):
		return x()
	case func(*http.Ctx) any:
		return x(c), nil
	case func(*http.Ctx) (any, error):
		return x(c)
	}
	return v, nil
}

func splitList(s string) map[string]bool {
	if s == "" {
		return nil
	}
	out := map[string]bool{}
	for _, p := range strings.Split(s, ",") {
		if p = strings.TrimSpace(p); p != "" {
			out[p] = true
		}
	}
	return out
}

// errorsOf returns the validation errors the previous request flashed:
// the first message of each field of the default bag or, when the
// X-Bridge-Error-Bag header names a bag, nested under its name. That bag
// is the one the server flashed under the name or, as in the source
// framework, the default bag: a form request without a bag of its own
// flashes there.
func errorsOf(c *http.Ctx) map[string]any {
	out := map[string]any{}
	v, _ := c.Get(httpkit.ViewErrorsKey{})
	bags, _ := v.(middleware.ErrorBags)
	if bag := c.Header(HeaderErrorBag); bag != "" {
		messages := bags[bag]
		if len(messages) == 0 {
			messages = bags["default"]
		}
		out[bag] = firstMessages(messages)
		return out
	}
	for k, m := range firstMessages(bags["default"]) {
		out[k] = m
	}
	return out
}

func firstMessages(b middleware.ErrorBag) map[string]any {
	out := map[string]any{}
	fields := make([]string, 0, len(b))
	for f := range b {
		fields = append(fields, f)
	}
	sort.Strings(fields)
	for _, f := range fields {
		if len(b[f]) > 0 {
			out[f] = b[f][0]
		}
	}
	return out
}

// Location sends the client to url with a full page visit: a 409 with
// X-Bridge-Location to a Bridge visit, which the client follows with
// window.location, and a redirect otherwise. Use it for pages outside
// the single-page application, such as another site's.
func Location(c *http.Ctx, url string) error {
	if IsBridge(c) {
		c.SetHeader(HeaderLocation, url)
		return c.NoContent(stdhttp.StatusConflict)
	}
	return c.Redirect(stdhttp.StatusFound, url)
}

// Middleware handles the protocol for the routes it wraps, with the
// default Bridge; use it in the "web" group.
func Middleware(next http.Handler) http.Handler { return Default().Middleware(next) }

// Middleware handles the protocol: a Bridge visit with another asset
// version gets 409 and X-Bridge-Location (the flashed session data is
// kept for the reload), and a 302 after a PUT, PATCH or DELETE becomes
// a 303.
func (b *Bridge) Middleware(next http.Handler) http.Handler {
	return func(c *http.Ctx) error {
		addVary(c)
		if !IsBridge(c) {
			return next(c)
		}
		if c.Method() == stdhttp.MethodGet && c.Header(HeaderVersion) != b.Version(c) {
			if s := c.Session(); s != nil {
				s.Reflash()
			}
			return Location(c, c.FullURL())
		}
		switch c.Method() {
		case stdhttp.MethodPut, stdhttp.MethodPatch, stdhttp.MethodDelete:
			c.W.BeforeWriteHeader(func() {
				if c.W.Status() == stdhttp.StatusFound {
					c.W.SetStatus(stdhttp.StatusSeeOther)
				}
			})
		}
		return next(c)
	}
}

// addVary adds X-Bridge to the Vary header once: the same URL answers
// with HTML or JSON.
func addVary(c *http.Ctx) {
	h := c.W.Header()
	for _, v := range h.Values("Vary") {
		for _, p := range strings.Split(v, ",") {
			if strings.EqualFold(strings.TrimSpace(p), HeaderBridge) {
				return
			}
		}
	}
	h.Add("Vary", HeaderBridge)
}
