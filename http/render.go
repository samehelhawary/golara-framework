package http

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	stdhttp "net/http"
	"slices"
	"strings"

	"github.com/samehelhawary/golara-framework/errors"
)

// Renderer is implemented by errors that render their own response, the
// equivalent of a render() method on an exception. Returning nil without
// writing anything lets the default rendering continue, as returning null
// does in the source framework.
//
// The callbacks registered with Render are tried first, so an application
// can replace the response of a self-rendering error, including the
// framework's own (failed validation, unauthenticated requests, AbortWith).
type Renderer interface {
	error
	Render(c *Ctx) error
}

// ResponseError carries a ready response, the source framework's
// HttpResponseException: returning it from a handler (or anywhere below)
// sends the response instead of an error page.
//
//	return http.AbortWith(func(c *http.Ctx) error { return c.JSON(409, conflict) })
type ResponseError struct {
	Handler Handler
}

// AbortWith returns a *ResponseError that renders with h.
func AbortWith(h Handler) *ResponseError { return &ResponseError{Handler: h} }

func (e *ResponseError) Error() string { return "http: response error" }

// Render sends the carried response.
func (e *ResponseError) Render(c *Ctx) error { return e.Handler(c) }

// Render registers a renderer for errors of type T, the source framework's
// $exceptions->render(fn (T $e, Request $request) => ...). A renderer that
// returns nil without writing a response declines, and rendering continues
// with the next renderer, then the error's own Render method (see
// Renderer), then the default. An error it returns is rendered with the
// default rendering in place of the original.
//
// Renderers run before the error's own Render method, so a renderer for a
// broad type (error itself) also receives failed validations,
// unauthenticated requests and AbortWith responses, as in the source
// framework: decline (return nil) for the errors it does not mean to
// replace.
//
//	http.Render(h, func(c *http.Ctx, err *billing.DeclinedError) error {
//		return c.JSON(402, map[string]string{"message": err.Reason})
//	})
func Render[T error](h *errors.Handler, fn func(c *Ctx, err T) error) {
	h.AddRenderer(func(ctx context.Context, err error) (bool, error) {
		c, ok := ctx.(*Ctx)
		if !ok {
			return false, nil
		}
		t, ok := errors.AsType[T](err)
		if !ok {
			return false, nil
		}
		rerr := fn(c, t)
		return rerr != nil || c.W.Written(), rerr
	})
}

// ShouldRenderJSONWhen decides whether errors are rendered as JSON, the
// source framework's shouldRenderJsonWhen. By default an error is rendered
// as JSON when the request expects JSON (Ctx.ExpectsJSON).
func ShouldRenderJSONWhen(h *errors.Handler, fn func(c *Ctx, err error) bool) {
	h.SetRenderJSONWhen(func(ctx context.Context, err error) bool {
		if c, ok := ctx.(*Ctx); ok {
			return fn(c, err)
		}
		return false
	})
}

// Respond wraps the rendering of every error, the source framework's
// respond(). fn may set headers and call render, or write a response of its
// own instead:
//
//	http.Respond(h, func(c *http.Ctx, err error, render func() error) error {
//		if errors.StatusOf(err) == 419 {
//			return routing.Redirect(c).Back().With("message", "The page expired.").Send()
//		}
//		return render()
//	})
func Respond(h *errors.Handler, fn func(c *Ctx, err error, render func() error) error) {
	h.SetResponder(func(ctx context.Context, err error, render func() error) error {
		if c, ok := ctx.(*Ctx); ok {
			return fn(c, err, render)
		}
		return render()
	})
}

// RenderOptions configures RenderError.
type RenderOptions struct {
	// Debug shows error details: the error type, message and stack in JSON
	// responses, and the debug page for errors that carry no HTTP status
	// (app.debug in the source framework).
	Debug bool
	// View renders a status-specific error page (errors/404 and so on), the
	// hook for the template engine. It reports whether it rendered one; when
	// nil or declining, the built-in minimal page is used.
	View func(c *Ctx, status int, err error) (bool, error)
}

// RenderError renders err for the request, following the source framework's
// exception handler:
//
//  1. The handler's Map callbacks are applied.
//  2. Render callbacks registered with Render run in order; the first
//     that writes a response or returns an error ends the rendering.
//  3. An error implementing Renderer renders itself.
//  4. Otherwise the default response: JSON ({"message": ...}) when the
//     request expects JSON (see ShouldRenderJSONWhen), else an HTML error
//     page. Errors without an HTTP status are 500 "Server Error"; with
//     Debug, the details are shown instead.
//
// A Respond callback wraps all of it. h may be nil. Nothing is rendered
// when the response has already started.
func RenderError(c *Ctx, h *errors.Handler, err error, o RenderOptions) {
	if err == nil || c.W.Written() {
		return
	}
	if h != nil {
		err = h.MapError(err)
		c.Set(errorHandlerKey{}, h)
	}
	render := func() error { return renderError(c, h, err, &o) }
	if h != nil {
		if respond := h.Responder(); respond != nil {
			if rerr := respond(c, err, render); rerr != nil && !c.W.Written() {
				renderDefault(c, h, rerr, &o)
			}
			return
		}
	}
	if rerr := render(); rerr != nil && !c.W.Written() {
		renderDefault(c, h, rerr, &o)
	}
}

func renderError(c *Ctx, h *errors.Handler, err error, o *RenderOptions) error {
	if h != nil {
		for _, fn := range h.Renderers() {
			if handled, rerr := fn(c, err); handled {
				return rerr
			}
		}
	}
	if r, ok := errors.AsType[Renderer](err); ok {
		if rerr := r.Render(c); rerr != nil || c.W.Written() {
			return rerr
		}
	}
	renderDefault(c, h, err, o)
	return nil
}

// renderDefault writes the built-in JSON or HTML response for err.
func renderDefault(c *Ctx, h *errors.Handler, err error, o *RenderOptions) {
	if c.W.Written() {
		return
	}
	status := errors.StatusOf(err)
	isHTTP := hasStatus(err)
	if he, ok := errors.AsType[*errors.HTTPError](err); ok {
		for k, vs := range he.Headers {
			for _, v := range vs {
				c.W.Header().Add(k, v)
			}
		}
	}

	if wantsJSON(c, h, err) {
		_ = c.JSON(status, errorJSON(err, isHTTP, o.Debug))
		return
	}
	if !isHTTP && o.Debug {
		_ = c.HTML(status, debugPage(c, err, status))
		return
	}
	if o.View != nil {
		if ok, verr := o.View(c, status, err); ok || c.W.Written() {
			if verr != nil && !c.W.Written() {
				_ = c.HTML(status, minimalPage(status, err, isHTTP))
			}
			return
		}
	}
	_ = c.HTML(status, minimalPage(status, err, isHTTP))
}

// hasStatus reports whether err carries an HTTP status of its own.
func hasStatus(err error) bool {
	_, ok := errors.AsType[errors.StatusCoder](err)
	return ok
}

func wantsJSON(c *Ctx, h *errors.Handler, err error) bool {
	if h != nil {
		if fn := h.RenderJSONWhen(); fn != nil {
			return fn(c, err)
		}
	}
	return c.ExpectsJSON()
}

// errorJSON builds the source framework's convertExceptionToArray payload.
func errorJSON(err error, isHTTP, debug bool) map[string]any {
	if !debug {
		msg := "Server Error"
		if isHTTP {
			msg = err.Error()
		}
		return map[string]any{"message": msg}
	}
	out := map[string]any{
		"message":   err.Error(),
		"exception": fmt.Sprintf("%T", err),
		"trace":     traceLines(err),
	}
	return out
}

// traceLines returns the stack of a recovered panic, one frame per entry,
// or an empty list: Go errors carry no stack of their own.
func traceLines(err error) []string {
	pe, ok := errors.AsType[*errors.PanicError](err)
	if !ok || len(pe.Stack) == 0 {
		return []string{}
	}
	lines := strings.Split(strings.TrimSpace(string(pe.Stack)), "\n")
	return slices.DeleteFunc(lines, func(s string) bool { return strings.TrimSpace(s) == "" })
}

// statusMessage is the message the source framework's error views show:
// the status text, except that 403 shows the error's own message.
func statusMessage(status int, err error, isHTTP bool) string {
	if status == stdhttp.StatusForbidden && isHTTP {
		if he, ok := errors.AsType[*errors.HTTPError](err); ok && he.Message != "" {
			return he.Message
		}
	}
	if status == 419 {
		return "Page Expired"
	}
	if text := stdhttp.StatusText(status); text != "" {
		return text
	}
	return "Error"
}

var minimalTmpl = template.Must(template.New("minimal").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
body{margin:0;font-family:ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,"Helvetica Neue",Arial,sans-serif;background:#fff;color:#000;-webkit-font-smoothing:antialiased}
main{display:flex;min-height:100vh;align-items:center;justify-content:center}
.code{padding:0 1rem;font-size:1.125rem;border-right:1px solid #cbd5e0}
.message{margin-left:1rem;font-size:1.125rem}
@media (prefers-color-scheme:dark){body{background:#1a202c;color:#e2e8f0}.code{border-color:#4a5568}}
</style>
</head>
<body>
<main role="main"><div class="code">{{.Status}}</div><div class="message">{{.Message}}</div></main>
</body>
</html>
`))

func minimalPage(status int, err error, isHTTP bool) string {
	msg := statusMessage(status, err, isHTTP)
	if !isHTTP {
		msg = "Server Error"
	}
	var buf bytes.Buffer
	_ = minimalTmpl.Execute(&buf, map[string]any{"Title": msg, "Status": status, "Message": msg})
	return buf.String()
}

var debugTmpl = template.Must(template.New("debug").Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Message}}</title>
<style>
body{margin:0;font-family:ui-sans-serif,system-ui,-apple-system,"Segoe UI",Roboto,Arial,sans-serif;background:#f3f4f6;color:#111827}
header{background:#fff;padding:2rem;border-bottom:1px solid #e5e7eb}
.type{font-size:.875rem;color:#dc2626;font-family:ui-monospace,Menlo,Consolas,monospace}
h1{margin:.5rem 0 0;font-size:1.5rem;font-weight:600;word-break:break-word}
.meta{margin-top:.75rem;font-size:.875rem;color:#6b7280}
section{background:#fff;margin:1.5rem 2rem;padding:1.25rem 1.5rem;border-radius:.5rem;box-shadow:0 1px 2px rgba(0,0,0,.06)}
h2{margin:0 0 .75rem;font-size:.75rem;text-transform:uppercase;letter-spacing:.05em;color:#6b7280}
pre{margin:0;font-size:.8125rem;line-height:1.5;overflow-x:auto;font-family:ui-monospace,Menlo,Consolas,monospace}
table{border-collapse:collapse;font-size:.8125rem;width:100%}
td{padding:.25rem .5rem;vertical-align:top;border-top:1px solid #f3f4f6;font-family:ui-monospace,Menlo,Consolas,monospace;word-break:break-all}
td:first-child{width:14rem;color:#6b7280}
</style>
</head>
<body>
<header>
<div class="type">{{.Type}}</div>
<h1>{{.Message}}</h1>
<div class="meta">{{.Status}} · {{.Method}} {{.URL}}{{if .Route}} · route {{.Route}}{{end}}</div>
</header>
{{if .Chain}}<section><h2>Error chain</h2><table>{{range .Chain}}<tr><td>{{.Type}}</td><td>{{.Message}}</td></tr>{{end}}</table></section>{{end}}
{{if .Stack}}<section><h2>Stack</h2><pre>{{.Stack}}</pre></section>{{end}}
<section><h2>Request headers</h2><table>{{range .Headers}}<tr><td>{{.Name}}</td><td>{{.Value}}</td></tr>{{end}}</table></section>
</body>
</html>
`))

type debugRow struct{ Type, Message string }
type headerRow struct{ Name, Value string }

// redactedHeaders are never shown on the debug page.
var redactedHeaders = []string{"Authorization", "Cookie", "Proxy-Authorization", "X-Csrf-Token", "X-Xsrf-Token"}

func debugPage(c *Ctx, err error, status int) string {
	var chain []debugRow
	for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
		chain = append(chain, debugRow{Type: fmt.Sprintf("%T", e), Message: e.Error()})
	}
	var stack string
	if pe, ok := errors.AsType[*errors.PanicError](err); ok {
		stack = string(pe.Stack)
	}
	names := make([]string, 0, len(c.R.Header))
	for k := range c.R.Header {
		names = append(names, k)
	}
	slices.Sort(names)
	headers := make([]headerRow, 0, len(names))
	for _, k := range names {
		v := strings.Join(c.R.Header[k], ", ")
		if slices.Contains(redactedHeaders, k) {
			v = "[redacted]"
		}
		headers = append(headers, headerRow{Name: k, Value: v})
	}
	route := ""
	if r := c.Route(); r != nil {
		route = r.Name()
	}
	var buf bytes.Buffer
	_ = debugTmpl.Execute(&buf, map[string]any{
		"Type": fmt.Sprintf("%T", err), "Message": err.Error(), "Status": status,
		"Method": c.R.Method, "URL": c.R.URL.String(), "Route": route,
		"Chain": chain, "Stack": stack, "Headers": headers,
	})
	return buf.String()
}

type errorHandlerKey struct{}

// ErrorHandler returns the error handler rendering the current error, for
// errors that render themselves and need its settings (DontFlash keys,
// ShouldRenderJSONWhen). It is nil outside RenderError or when rendering
// without a handler.
func ErrorHandler(c *Ctx) *errors.Handler {
	v, _ := c.Get(errorHandlerKey{})
	h, _ := v.(*errors.Handler)
	return h
}

// ErrorWantsJSON reports whether err should be rendered as JSON for this
// request: the handler's ShouldRenderJSONWhen callback when one is set,
// otherwise Ctx.ExpectsJSON. Self-rendering errors use it to match the
// default rendering. Ctx.WantsJSON answers a different question: whether
// JSON is the most acceptable response type.
func ErrorWantsJSON(c *Ctx, err error) bool { return wantsJSON(c, ErrorHandler(c), err) }
