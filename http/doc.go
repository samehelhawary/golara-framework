// Package http provides the per-request context (Ctx): lazily parsed input,
// uploads, request information, content negotiation and response helpers.
//
// A Handler receives a pooled *Ctx and returns an error:
//
//	func show(c *http.Ctx) error {
//		post, err := posts.Find(c, c.Param("post"))
//		if err != nil {
//			return err // rendered by the application's error handler
//		}
//		return c.JSON(200, post)
//	}
//
// Ctx implements context.Context, so it can be passed to any API that takes
// a ctx. It is only valid during the request: use context.WithoutCancel(c)
// for work that outlives it.
//
// Input is parsed on first use and cached for the rest of the request.
// The query string and the body (JSON, form or multipart) are merged, and
// the body wins per top-level key, as in the source framework's input().
// Bracket-style form names (a[]=1, user[name]=x) become nested data.
// Trimming and empty-to-nil conversion are applied while the input is
// parsed (see InputOptions); middleware sets them, so the input is never
// rewritten.
//
// Several source framework names are adjusted to avoid clashes between
// input getters and response helpers: the string() getter is InputString,
// json() is JSONBody, and file()/allFiles() are FormFile/FormFiles. String,
// JSON and File write responses.
//
// The routing package builds on this package. Ctx sees routes only through
// the RouteInfo interface, so http does not import routing. The
// http/httptest package has request builders and response assertions for
// tests.
package http
