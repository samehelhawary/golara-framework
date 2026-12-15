---
name: add-a-route-and-controller
description: Add pages backed by a controller that renders Golara Bridge pages, with routes, validation and authorization. Use when adding a new screen or a CRUD resource.
---

# Add a route and a controller

1. Generate the controller and form request: `golara make:controller PostController --resource` and `golara make:request PostRequest`. With a new table, start from the add-a-model-and-migration skill instead (`golara make:model Post -mfc -r --policy`).
2. Write the handlers. Each is `func(c *http.Ctx) error`, and a page is `bridge.Render(c, component, props)`:

   ```go
   func (PostController) Index(c *http.Ctx) error {
   	posts, err := strata.Query[*models.Post](c).Latest().Get(c)
   	if err != nil {
   		return err
   	}
   	return bridge.Render(c, "Posts/Index", bridge.Props{"posts": posts})
   }

   func (PostController) Store(c *http.Ctx) error {
   	req, err := validation.Validated[requests.PostRequest](c) // back to the form, errors in the errors prop
   	if err != nil {
   		return err
   	}
   	post := &models.Post{Title: req.Title, Body: req.Body}
   	if err := strata.Save(c, post); err != nil {
   		return err
   	}
   	return routing.Redirect(c).Route("posts.index").With("status", "Post created.").Send()
   }
   ```

   - Props are encoded as JSON. Models use their column names as keys (`post.title`), so pass only what the page needs.
   - A prop that is a `func(c *http.Ctx) any` is computed only when it is sent.
   - Read a bound `{post}` parameter with `post, _ := routebind.Get[*models.Post](c, "post")`.
   - Check a policy with `gate.Authorize(c, "update", post)`.
3. Register the routes in `routes/web.go`, inside the group that uses `middleware.HandleBridgeRequests`:

   ```go
   r.Resource("posts", controllers.PostController{}).Only("index", "show")
   r.Group(func(r *routing.Router) {
   	r.Resource("posts", controllers.PostController{}).Except("index", "show")
   }, routing.Middleware("auth"))
   ```

4. In `app/providers/app_service_provider.go` `Boot`, bind the model and register the policies:
   - `routebind.Model[*models.Post](app.Router(), "post")`;
   - `policies.RegisterPolicies(app.Gate())`, after `golara gen policies app/policies`.
5. Write the page components (see the add-a-bridge-page skill).
6. Add feature tests with `AssertBridge` (see the write-a-feature-test skill), then `go build ./...`, `go test ./...` and `npm run build`.

Read more: `golara docs basics/bridge`, `golara docs basics/routing`, `golara docs basics/validation`, `golara docs security/authorization`.
