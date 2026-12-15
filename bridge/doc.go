// Package bridge builds single-page applications with React, Vue or
// Svelte on server-side routing and controllers: Golara Bridge. A
// controller answers with a page, the name of a frontend component and
// its props, instead of a view:
//
//	func (PostController) Index(c *http.Ctx) error {
//		posts, err := strata.Query[*models.Post](c).Latest().Get(c)
//		if err != nil {
//			return err
//		}
//		return bridge.Render(c, "Posts/Index", bridge.Props{"posts": posts})
//	}
//
// The first visit gets the root view, a Katana view that prints the page
// as JSON in the data-page attribute of the element the frontend mounts
// on. The Bridge client (the npm packages @golara/bridge and
// @golara/bridge-react, -vue or -svelte) then makes every later visit an
// XHR with the X-Bridge header, and the server answers with the page as
// JSON; the client swaps the component and keeps the browser history.
//
// [Middleware] handles the protocol on the server: it answers a visit
// made with an old version of the assets with 409 and X-Bridge-Location,
// so the client reloads the page, and turns the 302 after a PUT, PATCH
// or DELETE into a 303, so the browser follows it with a GET. Every page
// carries an "errors" prop with the validation errors of the redirect
// that led to it (the first message of each field), so forms show them
// without anything else to do.
//
// Props are values, or functions resolved when the page is sent: a
// partial reload (the X-Bridge-Partial-* headers) asks for some props
// only, and the others are not computed. [Optional] props are sent only
// when asked for, and [Always] props even when not.
//
// With [Config].SSR, first visits are rendered on a Node server (the
// createServer of the npm packages): the root view prints the HTML it
// returns, and the client hydrates it. When the server fails, the client
// renders the page.
//
// The protocol is described in the documentation, under Bridge; it is
// what the clients implement.
package bridge
