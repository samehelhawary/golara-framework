// Package routing matches requests to handlers: the router, route groups,
// resource controllers, the middleware registry and route introspection.
// It is the Golara form of the source framework's Routing component.
//
//	r := routing.New()
//	r.AliasMiddleware("auth", routing.Simple(auth.Middleware))
//	r.Get("/", home)
//	r.Get("/posts/{post}", posts.Show).As("posts.show").WhereNumber("post")
//	r.Group(func(r *routing.Router) {
//		r.Resource("photos", photos.Controller{})
//	}, routing.Prefix("admin"), routing.Name("admin."), routing.Middleware("auth"))
//	if err := r.Compile(); err != nil { ... }
//	http.ListenAndServe(":8080", r)
//
// # Matching
//
// Compile builds an immutable tree of path segments per host. A segment is
// static text, a parameter ({post}, optionally constrained with Where), a
// mixed segment ({id}.{ext}), or a catch-all: a last-segment parameter whose
// constraint matches slashes, such as Where("path", ".*"). Optional trailing
// parameters ({page?}) are expanded into one route per form. Matching tries
// static children first, then mixed segments, then constrained parameters,
// then unconstrained ones, then catch-alls, and backtracks when a branch
// fails. A request for an ordinary route does not allocate.
//
// This precedence differs from the source framework, which tries routes in
// registration order: here /posts/create beats /posts/{post} whichever was
// registered first.
//
// A path that matches only other methods gets 405 with an Allow header, and
// an OPTIONS request for it gets 200 with Allow. GET routes also answer
// HEAD. Trailing slashes are ignored.
//
// # Middleware
//
// Middleware entries are alias names (registered with AliasMiddleware,
// optionally with parameters: "throttle:60,1"), group names (MiddlewareGroup)
// or http.Middleware values. At Compile each route's list is expanded,
// filtered by WithoutMiddleware, sorted by the priority list exactly like the
// source's SortedMiddleware, deduplicated, and composed into one handler, so
// no work is repeated per request. Global middleware added with Use runs
// before routing for every request.
//
// # Resources
//
// Resource, APIResource, Singleton and APISingleton register the source
// framework's conventional routes. A controller gets a route for each of the
// Indexer, Creator, Storer, Shower, Editor, Updater and Destroyer interfaces
// it implements. Parameter names are singular forms of the resource name.
//
// # Names
//
// Routes are named with As (Name is the getter that RouteInfo requires).
// Inside a group with routing.Name("admin."), As("users") produces
// "admin.users". Unlike the source, a route that is never named has no name,
// even inside a named group.
package routing
