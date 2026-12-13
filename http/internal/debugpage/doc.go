// Package debugpage renders the developer error page that package http
// shows for errors without an HTTP status when app.debug is on: the error
// and its chain, the stack frames with source snippets, the request and the
// runtime context, as one self-contained HTML document (inline CSS and a
// little inline JavaScript, no external assets).
//
// The package knows nothing about http.Ctx: package http collects the data
// into a Page, and this package parses stacks, reads source snippets, masks
// sensitive values and renders the HTML.
package debugpage
