---
name: add-a-route-and-controller
description: Add pages backed by a controller, with routes, validation, authorization and Katana views. Use when adding a new screen or a CRUD resource.
---

# Add a route and a controller

1. Generate the controller and form request: `golara make:controller PostController --resource` and `golara make:request PostRequest`. With a new table, start from the add-a-model-and-migration skill instead (`golara make:model Post -mfc -r --policy`).
2. Write the handlers. Each is `func(c *http.Ctx) error`:

   ```go
   func (PostController) Index(c *http.Ctx) error {
   	posts, err := strata.Query[*models.Post](c).Latest().Get(c)
   	if err != nil {
   		return err
   	}
   	return http.RenderView(c, 200, views.PostsIndex, views.PostsIndexData{Posts: posts})
   }

   func (PostController) Store(c *http.Ctx) error {
   	req, err := validation.Validated[requests.PostRequest](c) // redirects back with the errors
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

   - Read a `{post}` route parameter bound to a model with `post, _ := routebind.Get[*models.Post](c, "post")`.
   - Check a policy with `gate.Authorize(c, "update", post)`.
3. Register the routes in `routes/web.go`:

   ```go
   r.Resource("posts", controllers.PostController{}).Only("index", "show")
   r.Group(func(r *routing.Router) {
   	r.Resource("posts", controllers.PostController{}).Except("index", "show")
   }, routing.Middleware("auth"))
   ```

   A single route: `r.Get("/about", controllers.PageController{}.About).As("about")`.
4. In `app/providers/app_service_provider.go` `Boot`, bind the model and register the policies:
   - `routebind.Model[*models.Post](app.Router(), "post")`;
   - `policies.RegisterPolicies(app.Gate())`, after `golara gen policies app/policies`.
5. Write the views (see the add-a-katana-view skill), then `golara gen views resources/views`.
6. Add feature tests (see the write-a-feature-test skill), then `go build ./...` and `go test ./...`. `go run ./cmd/app route:list` shows the routes.

Read more: `golara docs basics/routing`, `golara docs basics/controllers`, `golara docs basics/validation`, `golara docs security/authorization`.
