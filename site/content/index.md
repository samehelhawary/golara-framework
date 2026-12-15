# Golara

Golara is a batteries-included Go web framework modelled on Laravel: generics instead of reflection, templates compiled to Go, one fast binary. It keeps Laravel's shape: routing, middleware, controllers, validation, sessions, queues, mail, notifications, an ORM and a template engine. It moves the work that Laravel does at run time with reflection to build time, with generics and generated code.

- **Strata** is the ORM. Models are plain structs. `golara gen models` generates their metadata, so queries never use reflection.
- **Katana** is the template engine. Its syntax follows Laravel's templates, and `golara gen views` compiles templates to Go functions.
- **`golara`** is the command-line tool. It creates applications, runs the generators and serves the app while you work. The commands that need your application (migrations, queues, the scheduler, your own commands) are compiled into your application's binary.

## Where to start

- New to Golara? Read [Installation](getting-started/installation.md), then build a blog in the [tutorial](tutorial.md).
- Coming from Laravel? The [migration guide](migration-guide.md) maps its concepts to Golara's.
- Looking for one topic? Use the sidebar.

## Design in one paragraph

An application is configured once and then booted. Boot loads `.env`, builds the configuration, registers and boots the service providers, and seals the dependency container. After that, nothing is rebuilt per request: routes are compiled into a tree, middleware into one handler per route, templates into Go functions. Handlers have the signature `func(c *http.Ctx) error`; an error returned by a handler is reported and rendered by one central error handler. Everything that takes a `context.Context` accepts the request's `*http.Ctx`.

```go
func show(c *http.Ctx) error {
	post, err := strata.FindOrFail[*Post](c, c.Param("post"))
	if err != nil {
		return err // a missing post renders 404
	}
	return c.JSON(200, post)
}

type Post struct {
	strata.IDModel
	Title string
}
```
