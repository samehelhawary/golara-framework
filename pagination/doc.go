// Package pagination provides the source framework's paginators: the
// length-aware paginator (with a total and page links), the simple
// paginator (previous/next only) and the cursor paginator, together with
// their JSON shapes and HTML link views.
//
// The paginators are generic over the item type:
//
//	p := pagination.NewLengthAware(users, total, 15, page, pagination.Options{Path: "/users"})
//	p.NextPageURL()   // "/users?page=3"
//	json.Marshal(p)   // {"current_page":2,"data":[...],"first_page_url":...}
//	p.Links()         // the default (Tailwind) HTML links, as katana.HTML
//
// The query builder's Paginate, SimplePaginate and CursorPaginate methods
// (package database/query) build them from a query.
//
// # Request resolution
//
// Without an explicit page, cursor or path, the paginators read them from
// the request carried by ctx, like the source framework's
// PaginationState: the page from the "page" input, the cursor from the
// "cursor" input, the path from the request URL and the query string for
// WithQueryString. ctx may be the framework's *http.Ctx (or any value with
// its URL and InputString methods), or a context made by WithRequest. The
// Set*Resolver functions replace the resolution.
//
// # Differences from the source framework
//
//   - Options replace the constructor's options array; OnEachSide 0 in
//     Options means the default (3); call OnEachSide(0) for zero.
//   - FirstItem and LastItem return 0 where the source returns null; URL
//     methods return "" where it returns null. JSON still has nulls.
//   - JSON is encoded by encoding/json: "/" is not escaped as "\/", and
//     json.Marshal escapes "&" in the link labels as "\u0026" (an encoder
//     with SetEscapeHTML(false) keeps it). Both decode to the same values.
//     Cursors are encoded exactly like the source, so they interoperate.
//
// # Views
//
// The link views are Katana ports of the source's Blade views, in package
// pagination/views and registered as pagination::tailwind,
// pagination::bootstrap-5 and so on. Links returns katana.HTML, which a
// Katana template echoes unescaped ({{ users.Links() }}). UseBootstrap and
// the other Use functions pick the default views; RegisterView adds a
// custom View (any Render(io.Writer, *ViewData)).
package pagination
